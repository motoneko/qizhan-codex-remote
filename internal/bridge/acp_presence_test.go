package bridge

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

const presenceSession = "11111111-1111-4111-8111-111111111111"
const stalePresenceSession = "22222222-2222-4222-8222-222222222222"

func TestAGYPresenceLockChild(t *testing.T) {
	path := os.Getenv("QIZHAN_PRESENCE_LOCK_TEST")
	if path == "" {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	held, release, err := agyTryPresenceLock(f, true)
	if err != nil || held || release == nil {
		t.Fatal("could not hold fixture lock", err)
	}
	defer release()
	os.Stdout.WriteString("locked\n")
	io.Copy(io.Discard, os.Stdin)
}
func holdPresence(t *testing.T, path string) func() {
	t.Helper()
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(executable, "-test.run=^TestAGYPresenceLockChild$")
	cmd.Env = append(os.Environ(), "QIZHAN_PRESENCE_LOCK_TEST="+path)
	input, _ := cmd.StdinPipe()
	output, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(output).ReadString('\n')
		done <- line
	}()
	select {
	case line := <-done:
		if line != "locked\n" {
			input.Close()
			cmd.Wait()
			t.Fatal("fixture did not acquire lock")
		}
	case <-time.After(10 * time.Second):
		cmd.Process.Kill()
		cmd.Wait()
		t.Fatal("fixture lock timeout")
	}
	stopped := false
	stop := func() {
		if !stopped {
			stopped = true
			input.Close()
			if err := cmd.Wait(); err != nil {
				t.Error(err)
			}
		}
	}
	t.Cleanup(stop)
	return stop
}
func TestAGYPresenceRequiresLiveOSLock(t *testing.T) {
	dir := t.TempDir()
	stop := holdPresence(t, filepath.Join(dir, presenceSession+".lock"))
	os.WriteFile(filepath.Join(dir, stalePresenceSession+".lock"), nil, 0600)
	os.WriteFile(filepath.Join(dir, "not-a-session.lock"), nil, 0600)
	linkedID := "33333333-3333-4333-8333-333333333333"
	if err := os.Symlink(filepath.Join(dir, presenceSession+".lock"), filepath.Join(dir, linkedID+".lock")); err == nil && agyOpenSessions(dir)[linkedID] {
		t.Fatal("symlink followed")
	}
	// Two readers checking the same stale file must not report one another as
	// a native terminal owner, even while their probe locks overlap.
	probe, err := os.Open(filepath.Join(dir, stalePresenceSession+".lock"))
	if err != nil {
		t.Fatal(err)
	}
	held, release, err := agyProbeLock(probe)
	if err != nil || held || release == nil {
		probe.Close()
		t.Fatal("shared probe", err)
	}
	if agyOpenSessions(dir)[stalePresenceSession] {
		t.Fatal("concurrent probe reported as terminal")
	}
	release()
	probe.Close()
	before, _ := os.ReadDir(dir)
	opened := agyOpenSessions(dir)
	if !opened[presenceSession] || opened[stalePresenceSession] || opened["not-a-session"] {
		t.Fatal(opened)
	}
	after, _ := os.ReadDir(dir)
	if len(before) != len(after) {
		t.Fatal("probe changed directory")
	}
	stop()
	if agyOpenSessions(dir)[presenceSession] {
		t.Fatal("stale presence remained online")
	}
	if len(agyOpenSessions(filepath.Join(dir, "missing"))) != 0 {
		t.Fatal("missing directory")
	}
}
func fakePresenceACP(t *testing.T, a *acpAdapter, rows []acpObj) {
	t.Helper()
	reader, writer := io.Pipe()
	w := &acpWire{input: writer, pending: map[string]chan RPC{}, done: make(chan struct{})}
	a.wire = w
	t.Cleanup(func() { reader.Close(); writer.Close() })
	go func() {
		decoder := json.NewDecoder(reader)
		for {
			var request RPC
			if decoder.Decode(&request) != nil {
				return
			}
			result := RPC{ID: request.ID, Result: Raw(acpObj{"sessions": rows})}
			if request.Method != "session/list" {
				result.Error = &RPCError{Code: -32601, Message: "unexpected mutation in presence discovery"}
			}
			w.mu.Lock()
			ch := w.pending[string(request.ID)]
			w.mu.Unlock()
			if ch != nil {
				ch <- result
			}
		}
	}()
}
func TestAGYOpenedDiscoveryBeforeHistoryAndPreservesBusy(t *testing.T) {
	dir := t.TempDir()
	stop := holdPresence(t, filepath.Join(dir, presenceSession+".lock"))
	os.WriteFile(filepath.Join(dir, stalePresenceSession+".lock"), nil, 0600)
	a := testACPAdapter()
	a.presenceDir = dir
	a.sessions["s"] = &acpSession{meta: acpObj{"id": "s", "cwd": dir}, loaded: true, busy: true}
	a.sessions["removed"] = &acpSession{meta: acpObj{"id": "removed", "cwd": dir, "opened": true}}
	a.sessions["idle"] = &acpSession{meta: acpObj{"id": "idle", "cwd": dir}, loaded: true}
	rows := []acpObj{}
	for _, id := range []string{presenceSession, stalePresenceSession, "s", "idle"} {
		rows = append(rows, acpObj{"sessionId": id, "cwd": dir, "title": "fixture", "updatedAt": time.Now().UTC().Format(time.RFC3339)})
	}
	fakePresenceACP(t, a, rows)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, err := a.call(ctx, "thread/loaded/list", acpObj{})
	if err != nil || r.Error != nil {
		t.Fatal(err, r.Error)
	}
	var ids struct {
		Data []string `json:"data"`
	}
	json.Unmarshal(r.Result, &ids)
	if !reflect.DeepEqual(ids.Data, []string{presenceSession, "idle", "s"}) {
		t.Fatal(ids.Data)
	}
	if a.sessions[presenceSession].loaded {
		t.Fatal("listing resumed a terminal conversation")
	}
	if obj(a.sessions["s"].meta["status"])["type"] != "active" {
		t.Fatal("listing overwrote running state")
	}
	if obj(a.sessions["idle"].meta["status"])["type"] != "idle" {
		t.Fatal("loaded idle state lost")
	}
	if obj(a.sessions[presenceSession].meta["status"])["type"] != "unknown" {
		t.Fatal("native presence fabricated runtime state")
	}
	if obj(a.sessions[stalePresenceSession].meta["status"])["type"] != "notLoaded" {
		t.Fatal("history incorrectly marked open")
	}

	a.client.acp = a
	agent := &Agent{cfg: AgentConfig{Projects: []string{dir}}}
	catalog := agent.projectDirectories(ctx, a.client, map[string]any{"mode": "loaded"}, time.Now())
	if catalog.Error != nil {
		t.Fatal(catalog.Error)
	}
	cm := acpResult(catalog)
	page := agent.projectThreads(map[string]any{"snapshot": cm["snapshot"], "cwd": dir}, time.Now())
	if page.Error != nil {
		t.Fatal(page.Error)
	}
	found := false
	for _, row := range objs(acpResult(page)["data"]) {
		if row["id"] == presenceSession {
			found = true
			if row["opened"] != true || row["openSource"] != "terminal" {
				t.Fatal("room picker metadata lost", row)
			}
		}
	}
	if !found {
		t.Fatal("native terminal missing from loaded room catalog")
	}
	stop()
	r, err = a.call(ctx, "thread/loaded/list", acpObj{})
	if err != nil || r.Error != nil {
		t.Fatal(err, r.Error)
	}
	json.Unmarshal(r.Result, &ids)
	if !reflect.DeepEqual(ids.Data, []string{"idle", "s"}) {
		t.Fatal("closed terminal retained", ids.Data)
	}
}
