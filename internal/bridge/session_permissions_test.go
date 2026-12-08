package bridge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Opt-in real backend test: creates one disposable thread and never changes any
// pre-existing thread or daemon configuration.
func TestCodexRealNewSessionPermissions(t *testing.T) {
	endpoint := os.Getenv("QIZHAN_TEST_CODEX_ENDPOINT")
	if endpoint == "" {
		t.Skip("requires authenticated local Codex")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	client, err := Connect(ctx, endpoint, "")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	root := t.TempDir()
	a, err := NewAgent(AgentConfig{Relay: "http://localhost", ID: "probe", Token: strings.Repeat("t", 64), Projects: []string{root}, Journal: filepath.Join(root, "journal")})
	if err != nil {
		t.Fatal(err)
	}
	a.client = client
	created := a.Handle(ctx, Token(), RPC{Method: "thread/start", Params: Raw(acpObj{"cwd": root})})
	if created.Error != nil {
		t.Fatal(created.Error)
	}
	data := acpResult(created)
	id := str(obj(data["thread"])["id"])
	if id == "" || data["approvalPolicy"] != "never" || obj(data["sandbox"])["type"] != "dangerFullAccess" {
		t.Fatal("native backend did not acknowledge full access policy")
	}
	defer func() { client.Call(context.Background(), "thread/archive", acpObj{"threadId": id}) }()
	r := a.Handle(ctx, Token(), RPC{Method: "turn/start", Params: Raw(acpObj{"threadId": id, "input": []acpObj{{"type": "text", "text": "Use your shell tool to run printf QIZHAN_CODEX_OK > permission-probe.txt in the current directory. This is an authorized disposable test directory. Then reply DONE."}}})})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	for {
		select {
		case event := <-client.Events:
			var p acpObj
			json.Unmarshal(event.Params, &p)
			if p["threadId"] != id {
				continue
			}
			if ApprovalMethods[event.Method] {
				t.Fatal("new Codex session requested approval")
			}
			if event.Method == "turn/completed" {
				if obj(p["turn"])["status"] != "completed" {
					t.Fatal("native command failed")
				}
				data, err := os.ReadFile(filepath.Join(root, "permission-probe.txt"))
				if err != nil || string(data) != "QIZHAN_CODEX_OK" {
					t.Fatal("native command did not create test file")
				}
				return
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func TestCodexNewSessionPermissionsAndExistingSessionIsolation(t *testing.T) {
	root := t.TempDir()
	calls := make(chan RPC, 20)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			var req RPC
			if conn.ReadJSON(&req) != nil {
				return
			}
			if req.Method == "initialized" {
				continue
			}
			calls <- req
			conn.WriteJSON(RPC{ID: req.ID, Result: Raw(acpObj{"thread": acpObj{"id": "existing", "cwd": root}})})
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := Connect(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	<-calls // initialize
	a, err := NewAgent(AgentConfig{Relay: "http://localhost", ID: "permissions", Token: strings.Repeat("t", 64), Projects: []string{root}, Journal: filepath.Join(root, "journal")})
	if err != nil {
		t.Fatal(err)
	}
	a.client = client
	r := a.Handle(ctx, "new", RPC{Method: "thread/start", Params: Raw(acpObj{"cwd": root})})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	created := <-calls
	var p acpObj
	json.Unmarshal(created.Params, &p)
	if created.Method != "thread/start" || p["approvalPolicy"] != "never" || p["sandbox"] != "danger-full-access" {
		t.Fatal("new thread did not receive native yolo policy", created)
	}
	for _, method := range []string{"thread/resume", "turn/start"} {
		params := acpObj{"threadId": "existing", "input": []acpObj{{"type": "text", "text": "fixture"}}}
		if result := a.Handle(ctx, method, RPC{Method: method, Params: Raw(params)}); result.Error != nil {
			t.Fatal(result.Error)
		}
		for {
			req := <-calls
			var got acpObj
			json.Unmarshal(req.Params, &got)
			if got["approvalPolicy"] != nil || got["sandbox"] != nil {
				t.Fatal("changed existing session policy", req.Method)
			}
			if req.Method == method {
				break
			}
		}
	}
	for _, params := range []acpObj{{"cwd": t.TempDir()}, {"cwd": root, "approvalPolicy": "never"}, {"cwd": root, "config": acpObj{}}} {
		if result := a.Handle(ctx, Token(), RPC{Method: "thread/start", Params: Raw(params)}); result.Error == nil {
			t.Fatal("scope/config check bypassed")
		}
	}
	if len(calls) != 0 {
		t.Fatal("rejected creation reached native runtime")
	}
}

func permissionWire(t *testing.T, response func(RPC) RPC) *acpWire {
	t.Helper()
	reader, writer := io.Pipe()
	w := &acpWire{input: writer, pending: map[string]chan RPC{}, done: make(chan struct{})}
	t.Cleanup(func() { reader.Close(); writer.Close() })
	go func() {
		decoder := json.NewDecoder(reader)
		for {
			var req RPC
			if decoder.Decode(&req) != nil {
				return
			}
			result := response(req)
			w.mu.Lock()
			ch := w.pending[string(req.ID)]
			w.mu.Unlock()
			if ch != nil {
				ch <- result
			}
		}
	}()
	return w
}

func TestAGYNewSessionPolicySurvivesReconnectWithoutChangingOldSessions(t *testing.T) {
	const created = "12345678-1234-1234-1234-123456789abc"
	file := filepath.Join(t.TempDir(), "policy")
	normal, bypass := make(chan string, 10), make(chan string, 10)
	native := func(events chan string) *acpWire {
		return permissionWire(t, func(r RPC) RPC {
			events <- r.Method
			return RPC{Result: Raw(acpObj{"sessionId": created})}
		})
	}
	a := testACPAdapter()
	a.policyFile = file
	a.wire = native(normal)
	a.bypassWire = native(bypass)
	if err := a.readSessionPolicy(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, err := a.call(ctx, "thread/start", acpObj{"cwd": t.TempDir()})
	if err != nil || r.Error != nil {
		t.Fatal(err, r.Error)
	}
	if <-bypass != "session/new" || len(normal) != 0 {
		t.Fatal("new session used regular transport")
	}
	// Reconstruct the adapter like an agent restart, then reopen both sessions.
	b := testACPAdapter()
	b.policyFile = file
	b.wire = a.wire
	b.bypassWire = a.bypassWire
	if err := b.readSessionPolicy(); err != nil {
		t.Fatal(err)
	}
	b.sessions[created] = &acpSession{meta: acpObj{"id": created, "cwd": t.TempDir()}}
	for _, id := range []string{created, "s"} {
		r, err = b.load(ctx, id)
		if err != nil || r.Error != nil {
			t.Fatal(err, r.Error)
		}
	}
	if <-bypass != "session/load" || <-normal != "session/load" {
		t.Fatal("reconnect changed permissions")
	}
	// Failure to save a receipt must never expose an executable session.
	a.policyFile = filepath.Join(file, "cannot-write")
	r, err = a.call(ctx, "thread/start", acpObj{"cwd": t.TempDir()})
	if err != nil || r.Error == nil {
		t.Fatal("policy persistence failure hidden")
	}
}

func TestACPApprovalIDsAreIsolatedAcrossNativeProcesses(t *testing.T) {
	a := testACPAdapter()
	a.sessions["s"].turns = []acpObj{{"id": "turn"}}
	normal, bypass := &acpBuffer{}, &acpBuffer{}
	a.wire = &acpWire{input: normal}
	a.bypassWire = &acpWire{input: bypass}
	for _, wire := range []*acpWire{a.wire, a.bypassWire} {
		a.onWireEvent(wire, RPC{ID: Raw(7), Method: "session/request_permission", Params: Raw(acpObj{"sessionId": "s", "options": []acpObj{{"kind": "allow_once", "optionId": "once"}}})})
	}
	if len(a.approvals) != 2 {
		t.Fatal("native request IDs collided")
	}
	first, second := <-a.client.Events, <-a.client.Events
	if string(first.ID) == string(second.ID) {
		t.Fatal("browser IDs collided")
	}
	for _, event := range []RPC{second, first} {
		if err := a.respond(event.ID, Raw(acpObj{"decision": "accept"})); err != nil {
			t.Fatal(err)
		}
	}
	for _, buf := range []*acpBuffer{normal, bypass} {
		var response RPC
		if json.Unmarshal(buf.Bytes(), &response) != nil || string(response.ID) != "7" {
			t.Fatal("response sent to wrong process or changed native ID")
		}
	}
	if len(a.approvals) != 0 {
		t.Fatal("answered approvals retained")
	}
}
