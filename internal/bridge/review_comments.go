package bridge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var reviewHunk = regexp.MustCompile(`^@@ -[0-9]+(?:,[0-9]+)? \+([0-9]+)(?:,[0-9]+)? @@`)

func reviewAnchor(diff string, line int) bool {
	current := 0
	inHunk := false
	for _, row := range strings.Split(diff, "\n") {
		if strings.HasPrefix(row, "diff --git ") {
			inHunk = false
			continue
		}
		if match := reviewHunk.FindStringSubmatch(row); match != nil {
			current, _ = strconv.Atoi(match[1])
			inHunk = true
			continue
		}
		if !inHunk || row == "" {
			continue
		}
		if row[0] == ' ' || row[0] == '+' {
			if current == line {
				return true
			}
			current++
		}
	}
	return false
}
func reviewPath(value string) bool {
	return value != "" && value != "." && len(value) < 2000 && !strings.ContainsAny(value, "\\\x00\r\n") &&
		!strings.HasPrefix(value, "/") && path.Clean(value) == value && value != ".." && !strings.HasPrefix(value, "../") && !strings.Contains(value, ":")
}

// Native code, not model prose, verifies the current PR SHA, diff anchor and
// quoted source. Credentials stay in repository.request on the project device.
func (r repository) publishReviewComment(ctx context.Context, p map[string]any) (any, error) {
	number, _ := p["number"].(float64)
	lineValue, _ := p["line"].(float64)
	line := int(lineValue)
	file := str(p["path"])
	sha := str(p["sha"])
	body := str(p["body"])
	marker := str(p["marker"])
	if number < 1 || float64(line) != lineValue || line < 1 || !reviewPath(file) || !commitID.MatchString(sha) || !workID.MatchString(marker) || len(body) == 0 || len(body) > 40000 {
		return nil, errors.New("代码检视意见参数无效")
	}
	endpoint := r.path() + "/pulls/" + strconv.Itoa(int(number))
	raw, err := r.request(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, err
	}
	pr := obj(raw)
	if str(obj(pr["head"])["sha"]) != sha {
		return nil, errors.New("PR head 已改变，禁止向过期代码发布检视意见")
	}
	base := str(obj(pr["base"])["sha"])
	if !commitID.MatchString(base) {
		return nil, errors.New("PR 缺少基线提交，无法核对代码位置")
	}
	// The PR base may be newer than the local checkout. Fetch only the
	// verified target repository's commit; never switch the user's branch.
	if _, err := repoCommand(ctx, r.Cwd, "git", "cat-file", "-e", base+"^{commit}"); err != nil {
		remote := "https://" + r.host() + "/" + r.Owner + "/" + r.Name + ".git"
		if _, err = repoCommand(ctx, r.Cwd, "git", "fetch", "--no-tags", remote, base); err != nil {
			return nil, err
		}
	}
	diff, err := repoCommand(ctx, r.Cwd, "git", "diff", "--no-ext-diff", "--no-textconv", "--unified=3", base+"..."+sha, "--", file)
	if err != nil {
		return nil, err
	}
	if !reviewAnchor(diff, line) {
		return nil, errors.New("检视位置不在当前 PR 的代码差异中，请由主持人重新定位")
	}
	source, err := reviewSource(ctx, r.Cwd, sha+":"+file)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(source, "\n")
	if line > len(lines) {
		return nil, errors.New("代码行号超出锁定提交的文件范围")
	}
	start, end := line-1, line+2
	if end > len(lines) {
		end = len(lines)
	}
	excerpt := strings.Join(lines[start:end], "\n")
	if len(excerpt) > 12000 {
		return nil, errors.New("代码引用过长，请重新选择位置")
	}
	parts := strings.Split(file, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	link := "https://" + r.host() + "/" + r.Owner + "/" + r.Name + "/blob/" + sha + "/" + strings.Join(parts, "/") + "#L" + strconv.Itoa(line)
	// A long fence avoids accidentally treating a source-code backtick as prose.
	fence := "````"
	for strings.Contains(excerpt, fence) {
		fence += "`"
	}
	full := body + fmt.Sprintf("\n\n代码依据：[%s:%d](%s)（提交 `%s`）\n\n%s\n%s\n%s\n\n<!-- qizhan:%s -->", strings.NewReplacer("[", "\\[", "]", "\\]").Replace(file), line, link, sha, fence, excerpt, fence, marker)
	payload := map[string]any{"body": full, "path": file}
	if r.Provider == "github" {
		payload["commit_id"] = sha
		payload["line"] = line
		payload["side"] = "RIGHT"
	} else {
		payload["position"] = line
		payload["position_type"] = "text"
	}
	result, err := r.request(ctx, "POST", endpoint+"/comments", payload)
	if err != nil {
		return nil, err
	}
	created := obj(result)
	return map[string]any{"id": created["id"], "html_url": created["html_url"], "path": file, "line": line, "sha": sha}, nil
}

// repoCommand trims output for Git metadata; source quotations must preserve
// leading blank lines and indentation so the referenced line stays exact.
func reviewSource(ctx context.Context, cwd, object string) (string, error) {
	kind, err := repoCommand(ctx, cwd, "git", "cat-file", "-t", object)
	if err != nil || kind != "blob" {
		return "", errors.New("引用目标不是代码文件")
	}
	rawSize, err := repoCommand(ctx, cwd, "git", "cat-file", "-s", object)
	if err != nil {
		return "", err
	}
	size, err := strconv.ParseInt(rawSize, 10, 64)
	if err != nil || size < 0 || size > 4<<20 {
		return "", errors.New("代码文件过大，无法引用")
	}
	cmd := exec.CommandContext(ctx, "git", "show", object)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=Never")
	var output bytes.Buffer
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return "", errors.New("无法读取锁定提交的代码")
	}
	b := output.Bytes()
	if len(b) > 4<<20 || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return "", errors.New("代码文件过大或不是文本，无法引用")
	}
	return string(b), nil
}
