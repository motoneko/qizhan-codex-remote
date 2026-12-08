package bridge

// Repository operations run on the paired machine. Credentials never cross the
// relay, and callers cannot choose an API origin or an executable.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var repoPart = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,150}$`)
var commitID = regexp.MustCompile(`^[a-fA-F0-9]{40,64}$`)
var workID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{7,100}$`)

type repository struct{ Provider, Owner, Name, Cwd string }

func (p repository) host() string {
	if p.Provider == "gitcode" {
		return "gitcode.com"
	}
	return "github.com"
}
func (p repository) api() string {
	if p.Provider == "gitcode" {
		return "https://api.gitcode.com/api/v5"
	}
	return "https://api.github.com"
}
func (p repository) path() string { return "/repos/" + p.Owner + "/" + p.Name }
func repoCommand(ctx context.Context, cwd, cmd string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, cmd, args...)
	c.Dir = cwd
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=Never")
	var out bytes.Buffer
	c.Stdout = &out
	if e := c.Run(); e != nil {
		return "", errors.New("本机 Git 操作失败；请检查凭证、网络和仓库权限")
	}
	if out.Len() > 4<<20 {
		return "", errors.New("仓库输出过大")
	}
	return strings.TrimSpace(out.String()), nil
}
func parseRepository(p map[string]any) (repository, error) {
	r := repository{str(p["provider"]), str(p["owner"]), str(p["repo"]), str(p["cwd"])}
	if (r.Provider != "github" && r.Provider != "gitcode") || !repoPart.MatchString(r.Owner) || !repoPart.MatchString(r.Name) || r.Cwd == "" {
		return r, errors.New("仓库参数无效")
	}
	return r, nil
}
func repositoryRemote(raw string) (host, path string) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "git@") {
		v := strings.SplitN(strings.TrimPrefix(raw, "git@"), ":", 2)
		if len(v) == 2 {
			return v[0], strings.TrimSuffix(v[1], ".git")
		}
	}
	u, e := url.Parse(raw)
	if e != nil {
		return "", ""
	}
	return u.Hostname(), strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), ".git")
}
func (a *Agent) repositoryScope(ctx context.Context, p repository) error {
	if !a.inScope(p.Cwd) {
		return errors.New("项目目录未授权")
	}
	remotes, e := repoCommand(ctx, p.Cwd, "git", "remote")
	if e != nil {
		return e
	}
	for _, remote := range strings.Fields(remotes) {
		raw, e := repoCommand(ctx, p.Cwd, "git", "remote", "get-url", remote)
		if e == nil {
			host, path := repositoryRemote(raw)
			if host == p.host() && strings.EqualFold(path, p.Owner+"/"+p.Name) {
				return nil
			}
		}
	}
	return errors.New("所选项目的 Git remote 与目标仓库不匹配")
}
func (p repository) credential(ctx context.Context) (string, error) {
	if p.Provider == "github" {
		for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
			if v := os.Getenv(name); v != "" {
				return v, nil
			}
		}
		if v, e := repoCommand(ctx, p.Cwd, "gh", "auth", "token", "--hostname", "github.com"); e == nil && v != "" {
			return v, nil
		}
	} else {
		if v := os.Getenv("GITCODE_TOKEN"); v != "" {
			return v, nil
		}
	}
	c := exec.CommandContext(ctx, "git", "-c", "credential.interactive=false", "credential", "fill")
	c.Dir = p.Cwd
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=Never")
	c.Stdin = strings.NewReader("protocol=https\nhost=" + p.host() + "\npath=" + p.Owner + "/" + p.Name + ".git\n\n")
	b, e := c.Output()
	if e == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(line, "password="); ok && v != "" {
				return v, nil
			}
		}
	}
	return "", errors.New("本机缺少仓库 API 凭证，请配置 gh 或 Git credential helper；不要在聊天中提交令牌")
}
func (p repository) request(ctx context.Context, method, path string, body any) (any, error) {
	token, e := p.credential(ctx)
	if e != nil {
		return nil, e
	}
	var input io.Reader
	if body != nil {
		input = bytes.NewReader(Raw(body))
	}
	endpoint := p.api() + path
	if p.Provider == "gitcode" && strings.HasPrefix(path, "/api/v8/repos/") {
		endpoint = "https://api.gitcode.com" + path
	}
	req, e := http.NewRequestWithContext(ctx, method, endpoint, input)
	if e != nil {
		return nil, errors.New("仓库请求无效")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "qizhan-dev-rooms")
	client := http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		return nil, errors.New("仓库 API 网络请求失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("仓库 API 返回 HTTP %d；请核对权限和资源状态", resp.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if e != nil || len(b) > 4<<20 {
		return nil, errors.New("仓库响应过大或中断")
	}
	if len(b) == 0 {
		return map[string]any{"ok": true}, nil
	}
	var data any
	if json.Unmarshal(b, &data) != nil {
		return nil, errors.New("仓库 API 返回无效 JSON")
	}
	return data, nil
}
func (a *Agent) repositoryCall(ctx context.Context, method string, p map[string]any) RPC {
	r, e := parseRepository(p)
	if e != nil {
		return *Err(e.Error())
	}
	if e = a.repositoryScope(ctx, r); e != nil {
		return *Err(e.Error())
	}
	action := str(p["action"])
	number, _ := p["number"].(float64)
	n := strconv.Itoa(int(number))
	base := r.path()
	var result any
	switch action {
	case "inspect":
		result, e = r.request(ctx, "GET", base, nil)
	case "commit":
		branch := str(p["branch"])
		if branch == "" || len(branch) > 200 || strings.ContainsAny(branch, "\x00\r\n") {
			return *Err("分支无效")
		}
		result, e = r.request(ctx, "GET", base+"/commits/"+url.PathEscape(branch), nil)
	case "issue":
		if number < 1 {
			return *Err("issue 编号无效")
		}
		result, e = r.request(ctx, "GET", base+"/issues/"+n, nil)
	case "issues":
		result, e = r.request(ctx, "GET", base+"/issues?state=open&per_page=30", nil)
	case "pr":
		if number < 1 {
			return *Err("PR 编号无效")
		}
		result, e = r.request(ctx, "GET", base+"/pulls/"+n, nil)
	case "checks":
		sha := str(p["sha"])
		if !commitID.MatchString(sha) {
			return *Err("提交 SHA 无效")
		}
		if r.Provider == "github" {
			runs, err := r.request(ctx, "GET", base+"/commits/"+sha+"/check-runs?per_page=100", nil)
			if err != nil {
				return *Err(err.Error())
			}
			statuses, err := r.request(ctx, "GET", base+"/commits/"+sha+"/status?per_page=100", nil)
			if err != nil {
				return *Err(err.Error())
			}
			workflows, err := r.request(ctx, "GET", base+"/actions/runs?head_sha="+sha+"&per_page=100", nil)
			if err != nil {
				return *Err(err.Error())
			}
			result = map[string]any{"sha": sha, "checkRuns": runs, "statuses": statuses, "workflowRuns": workflows}
		} else {
			if number < 1 {
				return *Err("PR 编号无效")
			}
			pr, err := r.request(ctx, "GET", base+"/pulls/"+n, nil)
			if err != nil {
				return *Err(err.Error())
			}
			branch := str(obj(obj(pr)["head"])["ref"])
			if branch == "" {
				return *Err("PR 源分支未知")
			}
			all := []any{}
			complete := false
			for page := 1; page <= 10; page++ {
				data, err := r.request(ctx, "GET", "/api/v8"+base+"/actions/runs?branch="+url.QueryEscape(branch)+"&per_page=100&page="+strconv.Itoa(page), nil)
				if err != nil {
					return *Err(err.Error())
				}
				rows, _ := obj(data)["workflow_runs"].([]any)
				all = append(all, rows...)
				if len(rows) < 100 {
					complete = true
					break
				}
			}
			result = map[string]any{"sha": sha, "pr": pr, "workflowRuns": all, "complete": complete}
		}
	case "find-pr":
		branch := str(p["branch"])
		if branch == "" || len(branch) > 200 {
			return *Err("分支无效")
		}
		result, e = r.request(ctx, "GET", base+"/pulls?state=open&per_page=100&head="+url.QueryEscape(r.Owner+":"+branch), nil)
	case "create-draft":
		if method != "bridge/repo/write" {
			return *Err("需要写入授权")
		}
		branch, title, body := str(p["branch"]), str(p["title"]), str(p["body"])
		if !strings.HasPrefix(branch, "qizhan/") || len(branch) > 160 || title == "" || len(title) > 240 || len(body) > 50000 {
			return *Err("Draft PR 参数无效")
		}
		payload := map[string]any{"title": title, "head": branch, "base": str(p["base"]), "body": body, "draft": true}
		if r.Provider == "gitcode" {
			payload["inner_issue_nums"] = str(p["issue"])
		}
		result, e = r.request(ctx, "POST", base+"/pulls", payload)
	case "review-comment":
		if method != "bridge/repo/write" {
			return *Err("需要 PR 写入授权")
		}
		result, e = r.publishReviewComment(ctx, p)
	case "comment":
		if method != "bridge/repo/write" || number < 1 {
			return *Err("需要 PR 写入授权")
		}
		body, marker := str(p["body"]), str(p["marker"])
		if len(body) == 0 || len(body) > 50000 || !workID.MatchString(marker) {
			return *Err("检视意见参数无效")
		}
		endpoint := base + "/pulls/" + n + "/comments"
		if r.Provider == "github" {
			endpoint = base + "/issues/" + n + "/comments"
		}
		// An exact marker is kept with the human-approved text for retry reconciliation.
		result, e = r.request(ctx, "POST", endpoint, map[string]string{"body": body + "\n\n<!-- qizhan:" + marker + " -->"})
	case "comments", "review-comments":
		if number < 1 {
			return *Err("PR 编号无效")
		}
		endpoint := base + "/pulls/" + n + "/comments"
		if r.Provider == "github" && action == "comments" {
			endpoint = base + "/issues/" + n + "/comments"
		}
		all := []any{}
		for page := 1; page <= 10; page++ {
			rows, err := r.request(ctx, "GET", endpoint+"?per_page=100&page="+strconv.Itoa(page), nil)
			if err != nil {
				return *Err(err.Error())
			}
			list, ok := rows.([]any)
			if !ok {
				return *Err("评论列表格式无效")
			}
			all = append(all, list...)
			if len(list) < 100 {
				result = all
				break
			}
		}
		if result == nil {
			return *Err("评论过多，无法完整核对发布结果")
		}
	case "ready", "draft":
		if method != "bridge/repo/write" || number < 1 {
			return *Err("需要 PR 写入授权")
		}
		raw, err := r.request(ctx, "GET", base+"/pulls/"+n, nil)
		if err != nil {
			return *Err(err.Error())
		}
		pr := obj(raw)
		if str(obj(pr["head"])["sha"]) != str(p["sha"]) || !commitID.MatchString(str(p["sha"])) {
			return *Err("PR head 已改变，需要重新审查")
		}
		if r.Provider == "gitcode" {
			result, e = r.request(ctx, "PATCH", base+"/pulls/"+n, map[string]any{"draft": str(p["action"]) == "draft"})
		} else {
			mutation := "markPullRequestReadyForReview"
			if str(p["action"]) == "draft" {
				mutation = "convertPullRequestToDraft"
			}
			query := "mutation($id:ID!){" + mutation + "(input:{pullRequestId:$id}){pullRequest{number isDraft}}}"
			result, e = r.request(ctx, "POST", "/graphql", map[string]any{"query": query, "variables": map[string]any{"id": pr["node_id"]}})
			if len(objs(obj(result)["errors"])) > 0 {
				return *Err("GitHub 未能更新 Draft 状态，请核对权限")
			}
		}
	default:
		return *Err("不支持的仓库操作")
	}
	if e != nil {
		return *Err(e.Error())
	}
	return RPC{Result: Raw(result)}
}

func (a *Agent) workspaceCall(ctx context.Context, p map[string]any, write bool) RPC {
	cwd := str(p["cwd"])
	if !a.inScope(cwd) {
		return *Err("项目目录未授权")
	}
	root, e := repoCommand(ctx, cwd, "git", "rev-parse", "--show-toplevel")
	if e != nil {
		return *Err(e.Error())
	}
	root, e = filepath.EvalSymlinks(root)
	if e != nil || !a.inScope(root) {
		return *Err("项目目录未授权")
	}
	if !write {
		head, e := repoCommand(ctx, root, "git", "rev-parse", "HEAD")
		if e != nil {
			return *Err(e.Error())
		}
		status, e := repoCommand(ctx, root, "git", "status", "--porcelain")
		if e != nil {
			return *Err(e.Error())
		}
		return RPC{Result: Raw(map[string]any{"root": root, "head": head, "clean": status == ""})}
	}
	r, e := parseRepository(p)
	if e != nil {
		return *Err(e.Error())
	}
	if e = a.repositoryScope(ctx, r); e != nil {
		return *Err(e.Error())
	}
	id, role, sha := str(p["runId"]), str(p["role"]), str(p["sha"])
	if !workID.MatchString(id) || !(role == "develop" || role == "agy-review" || role == "codex-review") || !commitID.MatchString(sha) {
		return *Err("隔离工作目录参数无效")
	}
	// Build under a configured project root, outside its repository where possible.
	parent := ""
	for _, allowed := range a.cfg.Projects {
		allowedInfo, err := os.Stat(allowed)
		if err != nil {
			continue
		}
		for candidate := root; ; candidate = filepath.Dir(candidate) {
			info, err := os.Stat(candidate)
			if err == nil && os.SameFile(info, allowedInfo) {
				parent = allowed
				break
			}
			if filepath.Dir(candidate) == candidate {
				break
			}
		}
		if parent != "" {
			break
		}
	}

	if parent == "" {
		return *Err("无法选择授权的 worktree 目录")
	}
	dir := filepath.Join(parent, ".qizhan-worktrees", id, role)

	folder := parent
	for _, part := range []string{".qizhan-worktrees", id} {
		folder = filepath.Join(folder, part)
		st, err := os.Lstat(folder)
		if err == nil && (!st.IsDir() || st.Mode()&os.ModeSymlink != 0) {
			return *Err("隔离目录必须是本机真实目录")
		}
		if os.IsNotExist(err) {
			if err = os.Mkdir(folder, 0700); err != nil {
				return *Err("无法建立隔离目录")
			}
		} else if err != nil {
			return *Err("无法检查隔离目录")
		}
	}
	resolved, e := filepath.EvalSymlinks(filepath.Dir(dir))
	if e != nil || !a.inScope(resolved) {
		return *Err("隔离目录越过授权边界")
	}
	if st, err := os.Lstat(dir); err == nil {
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || !a.inScope(dir) {
			return *Err("已有隔离目录不安全")
		}
		common, err := repoCommand(ctx, root, "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
		other, otherErr := repoCommand(ctx, dir, "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil || otherErr != nil || filepath.Clean(common) != filepath.Clean(other) {
			return *Err("已有目录不属于目标仓库")
		}
		head, err := repoCommand(ctx, dir, "git", "rev-parse", "HEAD")
		// A developer may already have committed before a lost acknowledgement.
		// Only a review workspace is immutable at the locked commit.
		if err != nil || (role != "develop" && !strings.EqualFold(head, sha)) {
			return *Err("已有审查目录提交不匹配")
		}
		if role != "develop" {
			status, err := repoCommand(ctx, dir, "git", "status", "--porcelain")
			if err != nil || status != "" {
				return *Err("审查目录不完整或有改动，不能用于审查；请重试准备新的目录")
			}
		}
		if role == "develop" {
			branch, err := repoCommand(ctx, dir, "git", "branch", "--show-current")
			if err != nil || branch != "qizhan/"+id {
				return *Err("已有开发分支不匹配")
			}
		}
		return RPC{Result: Raw(map[string]any{"cwd": dir, "head": head, "branch": "qizhan/" + id})}
	} else if !os.IsNotExist(err) {
		return *Err("无法检查隔离目录")
	}

	// Fetch only the verified remote's commit. Never alter the user's checkout.
	remote := "https://" + r.host() + "/" + r.Owner + "/" + r.Name + ".git"
	if number, ok := p["number"].(float64); ok && number > 0 {
		raw, err := r.request(ctx, "GET", r.path()+"/pulls/"+strconv.Itoa(int(number)), nil)
		if err != nil {
			return *Err(err.Error())
		}
		pr := obj(raw)
		head := obj(pr["head"])
		if str(head["sha"]) != sha {
			return *Err("PR head 已改变，请重新审查")
		}
		source := str(obj(head["repo"])["html_url"])
		if source == "" {
			source = str(pr["source_git_url"])
		}
		host, path := repositoryRemote(source)
		parts := strings.Split(path, "/")
		if host != r.host() || len(parts) != 2 || !repoPart.MatchString(parts[0]) || !repoPart.MatchString(parts[1]) {
			return *Err("无法核对 PR 源仓库")
		}
		remote = "https://" + host + "/" + path + ".git"
	}
	if _, e = repoCommand(ctx, root, "git", "fetch", "--no-tags", remote, sha); e != nil {
		return *Err(e.Error())
	}
	args := []string{"worktree", "add", "--detach", dir, sha}
	if role == "develop" {
		args = []string{"worktree", "add", "-b", "qizhan/" + id, dir, sha}
	}
	if _, e = repoCommand(ctx, root, "git", args...); e != nil {
		return *Err(e.Error())
	}
	return RPC{Result: Raw(map[string]any{"cwd": dir, "head": sha, "branch": "qizhan/" + id})}
}
