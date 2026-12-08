package bridge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func allocationRPC(r repository) RPC {
	return RPC{Method: "bridge/workspace/start", Params: Raw(map[string]any{"cwd": r.Cwd, "provider": r.Provider, "owner": r.Owner, "repo": r.Name, "runId": "12345678-1234-1234-1234-123456789012", "role": "codex-review", "sha": strings.Repeat("a", 40), "number": 1})}
}
func allocationState(t *testing.T, response RPC) string {
	t.Helper()
	if response.Error != nil {
		t.Fatal(response.Error)
	}
	var result map[string]any
	if err := json.Unmarshal(response.Result, &result); err != nil {
		t.Fatal(err)
	}
	state, _ := result["state"].(string)
	return state
}
func waitAllocation(t *testing.T, a *Agent, r repository, id string, want string) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); {
		result := a.Handle(context.Background(), "status-read", RPC{Method: "bridge/workspace/status", Params: Raw(map[string]any{"cwd": r.Cwd, "operationId": id})})
		if allocationState(t, result) == want {
			return
		}
		time.Sleep(time.Millisecond * 5)
	}
	t.Fatal("allocation did not reach", want)
}
func TestAsyncWorkspaceReceiptSurvivesSlowCheckoutAndRestart(t *testing.T) {
	a, r := repoFixture(t)
	request := allocationRPC(r)
	gate := make(chan struct{})
	entered := make(chan struct{})
	var calls atomic.Int32
	execute := func(ctx context.Context, p map[string]any) RPC {
		calls.Add(1)
		close(entered)
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) < 9*time.Minute {
			t.Error("checkout still uses short RPC deadline")
		}
		<-gate
		return RPC{Result: Raw(map[string]any{"cwd": r.Cwd, "head": strings.Repeat("a", 40)})}
	}
	result := a.workspaceOperation("allocate", request, execute)
	if allocationState(t, result) != "queued" {
		t.Fatal("not immediately accepted")
	}
	<-entered
	// An unrelated command holding the old global lock cannot block status.
	a.cmdMu.Lock()
	status := a.Handle(context.Background(), "read", RPC{Method: "bridge/workspace/status", Params: Raw(map[string]any{"cwd": r.Cwd, "operationId": "allocate"})})
	a.cmdMu.Unlock()
	if allocationState(t, status) != "preparing" {
		t.Fatal("missing progress")
	}
	if allocationState(t, a.workspaceOperation("allocate", request, execute)) != "preparing" {
		t.Fatal("duplicate lost pending state")
	}
	close(gate)
	waitAllocation(t, a, r, "allocate", "ready")
	restarted, err := NewAgent(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if allocationState(t, restarted.workspaceOperation("allocate", request, execute)) != "ready" {
		t.Fatal("lost durable receipt")
	}
	if calls.Load() != 1 {
		t.Fatal("checkout ran more than once")
	}
	raw, err := ReadPrivate(a.workspaceTaskFile("allocate"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "token") {
		t.Fatal("secret in allocation record")
	}
}
func TestAsyncWorkspaceRestartDoesNotReplayUnconfirmedCheckout(t *testing.T) {
	a, r := repoFixture(t)
	request := allocationRPC(r)
	task := &workspaceTask{Hash: Hash(string(Raw(request))), Cwd: r.Cwd, State: "preparing"}
	if err := a.saveWorkspaceTask("orphan", task); err != nil {
		t.Fatal(err)
	}
	response := a.workspaceOperation("orphan", request, func(context.Context, map[string]any) RPC { t.Fatal("replayed after restart"); return RPC{} })
	if allocationState(t, response) != "interrupted" {
		t.Fatal("unknown allocation was treated as ready")
	}
}
func TestAsyncWorkspaceRejectsScopeAndIdentityChanges(t *testing.T) {
	a, r := repoFixture(t)
	request := allocationRPC(r)
	if err := a.saveWorkspaceTask("saved", &workspaceTask{Hash: Hash(string(Raw(request))), Cwd: r.Cwd, State: "ready", Result: Raw(map[string]any{"cwd": r.Cwd})}); err != nil {
		t.Fatal(err)
	}
	changed := request
	var p map[string]any
	json.Unmarshal(changed.Params, &p)
	p["sha"] = strings.Repeat("b", 40)
	changed.Params = Raw(p)
	if a.workspaceOperation("saved", changed, nil).Error == nil {
		t.Fatal("operation ID reused for another SHA")
	}
	outside := t.TempDir()
	response := a.Handle(context.Background(), "read", RPC{Method: "bridge/workspace/status", Params: Raw(map[string]any{"cwd": outside, "operationId": "saved"})})
	if response.Error == nil {
		t.Fatal("outside project read allocation")
	}
}
func TestAsyncWorkspaceDoesNotReportFailedCheckoutAsReady(t *testing.T) {
	a, r := repoFixture(t)
	result := a.workspaceOperation("failed", allocationRPC(r), func(context.Context, map[string]any) RPC { return *Err("本机 Git 操作失败") })
	if allocationState(t, result) != "queued" {
		t.Fatal("not queued")
	}
	waitAllocation(t, a, r, "failed", "failed")
	// Restored receipts do not retry failed mutations under the same ID.
	if allocationState(t, a.workspaceOperation("failed", allocationRPC(r), func(context.Context, map[string]any) RPC { t.Fatal("retried failed checkout"); return RPC{} })) != "failed" {
		t.Fatal("lost failure")
	}
}
func TestIncompleteReviewWorktreeIsRejected(t *testing.T) {
	a, r := repoFixture(t)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(r.Cwd, "tracked.txt"), []byte("original\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "tracked.txt"}, {"commit", "-m", "tracked"}} {
		if _, err := repoCommand(ctx, r.Cwd, "git", args...); err != nil {
			t.Fatal(err)
		}
	}
	sha, err := repoCommand(ctx, r.Cwd, "git", "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	run := "12345678-1234-1234-1234-123456789012"
	dir := filepath.Join(a.cfg.Projects[0], ".qizhan-worktrees", run, "codex-review")
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := repoCommand(ctx, r.Cwd, "git", "worktree", "add", "--detach", "--no-checkout", dir, sha); err != nil {
		t.Fatal(err)
	}
	response := a.workspaceCall(ctx, map[string]any{"cwd": r.Cwd, "provider": r.Provider, "owner": r.Owner, "repo": r.Name, "runId": run, "role": "codex-review", "sha": sha}, true)
	if response.Error == nil || !strings.Contains(response.Error.Message, "不完整") {
		t.Fatal("partial checkout accepted", string(response.Result), response.Error)
	}
}
