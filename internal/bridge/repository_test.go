package bridge

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type repositoryTransportFunc func(*http.Request) (*http.Response, error)

func (f repositoryTransportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func repoFixture(t *testing.T) (*Agent, repository) {
	t.Helper()
	parent := t.TempDir()
	dir := filepath.Join(parent, "project")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, args := range [][]string{{"init"}, {"config", "user.name", "Fixture"}, {"config", "user.email", "fixture@example.test"}, {"commit", "--allow-empty", "-m", "initial"}, {"remote", "add", "origin", "https://github.com/test/repo.git"}} {
		if _, err := repoCommand(ctx, dir, "git", args...); err != nil {
			t.Fatal(err)
		}
	}
	a, err := NewAgent(AgentConfig{Relay: "http://localhost", ID: "repo", Token: strings.Repeat("t", 64), Projects: []string{parent}, Journal: filepath.Join(parent, "journal")})
	if err != nil {
		t.Fatal(err)
	}
	return a, repository{"github", "test", "repo", dir}
}
func TestRepositoryScopeAndTypedOperations(t *testing.T) {
	a, r := repoFixture(t)
	ctx := context.Background()
	if err := a.repositoryScope(ctx, r); err != nil {
		t.Fatal(err)
	}
	wrong := r
	wrong.Owner = "other"
	if a.repositoryScope(ctx, wrong) == nil {
		t.Fatal("unrelated repository allowed")
	}
	wrong = r
	wrong.Cwd = t.TempDir()
	if a.repositoryScope(ctx, wrong) == nil {
		t.Fatal("outside scope")
	}
	for _, p := range []map[string]any{{"cwd": r.Cwd, "origin": "https://evil.test"}, {"cwd": r.Cwd, "number": 1.5}, {"cwd": r.Cwd, "sha": "x\x00y"}} {
		if ValidateRPC(RPC{Method: "bridge/repo/read", Params: Raw(p)}) == nil {
			t.Fatal("unsafe parameters", p)
		}
	}
	p := map[string]any{"provider": "github", "owner": "test", "repo": "repo", "cwd": r.Cwd, "action": "comment", "number": float64(1), "body": "not authorized", "marker": "test-marker"}
	if a.repositoryCall(ctx, "bridge/repo/read", p).Error == nil {
		t.Fatal("read method posted a comment")
	}
}
func TestRepositoryCredentialIsolationAndCommitChecks(t *testing.T) {
	a, r := repoFixture(t)
	t.Setenv("GH_TOKEN", "fixture-secret-must-never-be-returned")
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	paths := []string{}
	http.DefaultTransport = repositoryTransportFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "api.github.com" || req.Header.Get("Authorization") != "Bearer fixture-secret-must-never-be-returned" {
			t.Error("wrong credential destination")
		}
		if req.URL.RawQuery != "" && strings.Contains(req.URL.RawQuery, "secret") {
			t.Error("token leaked into URL")
		}
		paths = append(paths, req.URL.Path)
		body := `{"check_runs":[],"statuses":[],"workflow_runs":[],"total_count":0}`
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})
	p := map[string]any{"provider": "github", "owner": "test", "repo": "repo", "cwd": r.Cwd, "action": "checks", "number": float64(1), "sha": strings.Repeat("a", 40)}
	result := a.repositoryCall(context.Background(), "bridge/repo/read", p)
	if result.Error != nil {
		t.Fatal(result.Error)
	}
	if len(paths) != 3 || strings.Contains(string(result.Result), "secret") {
		t.Fatal("missing checks or exposed credential", paths)
	}
	http.DefaultTransport = repositoryTransportFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 403, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("fixture-secret-must-never-be-returned")), Request: req}, nil
	})
	result = a.repositoryCall(context.Background(), "bridge/repo/read", p)
	if result.Error == nil || strings.Contains(result.Error.Message, "secret") {
		t.Fatal("error leaked API body")
	}
}
func TestRepositoryDoesNotFollowCredentialRedirect(t *testing.T) {
	_, r := repoFixture(t)
	t.Setenv("GH_TOKEN", "fixture-secret")
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	hits := 0
	http.DefaultTransport = repositoryTransportFunc(func(req *http.Request) (*http.Response, error) {
		hits++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://evil.test"}}, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
	})
	if _, err := r.request(context.Background(), "GET", r.path(), nil); err == nil || hits != 1 {
		t.Fatal("redirect followed")
	}
}
func TestWorkspaceRejectsSymlinksAndUnrelatedExistingDirectories(t *testing.T) {
	a, r := repoFixture(t)
	ctx := context.Background()
	head, err := repoCommand(ctx, r.Cwd, "git", "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	parent := a.cfg.Projects[0]
	base := filepath.Join(parent, ".qizhan-worktrees")
	outside := t.TempDir()
	p := map[string]any{"provider": "github", "owner": "test", "repo": "repo", "cwd": r.Cwd, "runId": "run-test-1234", "role": "agy-review", "sha": head}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(outside, base); err != nil {
			t.Fatal(err)
		}
		if a.workspaceCall(ctx, p, true).Error == nil {
			t.Fatal("symlink parent allowed")
		}
		if _, err := os.Stat(filepath.Join(outside, "run-test-1234")); !os.IsNotExist(err) {
			t.Fatal("created directory outside scope")
		}
		if err := os.Remove(base); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(base, "run-test-1234", "agy-review")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "clone", "--local", r.Cwd, dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if a.workspaceCall(ctx, p, true).Error == nil {
		t.Fatal("unrelated clone reused as worktree")
	}
}
func TestReadyRequiresExactHeadAndWriteAuthorization(t *testing.T) {
	a, r := repoFixture(t)
	t.Setenv("GH_TOKEN", "fixture-secret")
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	writes := 0
	http.DefaultTransport = repositoryTransportFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" {
			writes++
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"head":{"sha":"` + strings.Repeat("b", 40) + `"},"node_id":"test"}`)), Request: req}, nil
	})
	p := map[string]any{"provider": "github", "owner": "test", "repo": "repo", "cwd": r.Cwd, "action": "ready", "number": float64(1), "sha": strings.Repeat("a", 40)}
	if a.repositoryCall(context.Background(), "bridge/repo/write", p).Error == nil || writes != 0 {
		t.Fatal("marked stale PR ready")
	}
}
func TestAllocationReceiptSurvivesAgentRestartAndRemainsScoped(t *testing.T) {
	a, r := repoFixture(t)
	id := "allocation-test"
	rpc := RPC{Method: "thread/start", Params: Raw(map[string]any{"cwd": r.Cwd})}
	a.seen[id] = Hash(string(Raw(rpc)))
	if err := WritePrivate(a.cfg.Journal, Raw(a.seen)); err != nil {
		t.Fatal(err)
	}
	saved := RPC{Result: Raw(map[string]any{"thread": map[string]string{"id": "created-once", "cwd": r.Cwd}})}
	if err := WritePrivate(filepath.Join(a.cfg.Journal+".results", Hash(id)+".json"), Raw(saved)); err != nil {
		t.Fatal(err)
	}
	b, err := NewAgent(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	out := b.Handle(context.Background(), id, rpc)
	if out.Error != nil || !strings.Contains(string(out.Result), "created-once") {
		t.Fatal("durable allocation was not recovered", out.Error)
	}
	different := rpc
	different.Params = Raw(map[string]any{"cwd": filepath.Dir(r.Cwd)})
	if b.Handle(context.Background(), id, different).Error == nil {
		t.Fatal("receipt reused for different command")
	}
	b.cfg.Projects = []string{t.TempDir()}
	if b.Handle(context.Background(), id, rpc).Error == nil {
		t.Fatal("receipt leaked outside updated scope")
	}
}
