package bridge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionControlValidation(t *testing.T) {
	for _, p := range []acpObj{{"threadId": "s", "approvalMode": "yolo"}, {"threadId": "s", "model": "neon", "effort": "high"}} {
		if e := ValidateRPC(RPC{Method: "bridge/session/settings/update", Params: Raw(p)}); e != nil {
			t.Fatal(e)
		}
	}
	for _, p := range []acpObj{{"threadId": "s", "approvalMode": "admin"}, {"threadId": "s", "approvalMode": "yolo", "config": acpObj{}}, {"approvalMode": "yolo"}, {"threadId": "s", "sandboxPolicy": acpObj{"type": "dangerFullAccess"}}} {
		if e := ValidateRPC(RPC{Method: "bridge/session/settings/update", Params: Raw(p)}); e == nil {
			t.Fatal("unsafe setting accepted", p)
		}
	}
	if e := ValidateRPC(RPC{Method: "turn/start", Params: Raw(acpObj{"threadId": "s", "approvalMode": "yolo"})}); e == nil {
		t.Fatal("turn permission injection")
	}
}
func TestPermissionSnapshots(t *testing.T) {
	for _, mode := range []string{"readonly", "default", "yolo"} {
		approval, sandbox, ok := codexPreset(mode)
		if !ok || permissionSnapshot(acpObj{"approvalPolicy": approval, "sandboxPolicy": sandbox})["approvalMode"] != mode {
			t.Fatal(mode)
		}
	}
	if permissionSnapshot(acpObj{}) != nil {
		t.Fatal("guessed unknown")
	}
	if permissionSnapshot(acpObj{"approvalPolicy": "on-request", "sandbox": acpObj{"type": "workspaceWrite", "networkAccess": false, "writableRoots": []string{"/extra"}}})["approvalMode"] != "custom" {
		t.Fatal("lost custom roots")
	}
}
func controlFixture() acpObj {
	options := []acpObj{}
	for _, spec := range []struct {
		id     string
		values []string
	}{{"model", []string{"neon", "carbon"}}, {"thought_level", []string{"high", "low"}}, {"mode", []string{"default", "auto", "accept-edits", "plan"}}} {
		values := []acpObj{}
		for _, v := range spec.values {
			values = append(values, acpObj{"value": v, "name": v})
		}
		options = append(options, acpObj{"id": spec.id, "category": spec.id, "type": "select", "currentValue": spec.values[0], "options": values})
	}
	return acpObj{"configOptions": options}
}
func TestAGYControlsSwitchAndPersistence(t *testing.T) {
	const id = "12345678-1234-1234-1234-123456789abc"
	a := testACPAdapter()
	a.policyFile = filepath.Join(t.TempDir(), "policy")
	a.unrestricted = map[string]bool{}
	a.sessions[id] = &acpSession{loaded: true, meta: acpObj{"id": id, "cwd": t.TempDir()}, settings: controlFixture()}
	calls := make(chan string, 32)
	native := func(name string) *acpWire {
		settings := controlFixture()
		return permissionWire(t, func(r RPC) RPC {
			calls <- name + ":" + r.Method
			var p acpObj
			json.Unmarshal(r.Params, &p)
			if r.Method == "session/set_config_option" {
				for _, o := range objs(settings["configOptions"]) {
					if o["id"] == p["configId"] {
						o["currentValue"] = p["value"]
					}
				}
			}
			return RPC{Result: Raw(settings)}
		})
	}
	a.wire = native("normal")
	a.bypassWire = native("dangerous")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	call := func(p acpObj) acpObj {
		p["threadId"] = id
		r, e := a.sessionControls(ctx, "bridge/session/settings/update", p)
		if e != nil || r.Error != nil {
			t.Fatal(e, r.Error)
		}
		return acpResult(r)
	}
	call(acpObj{"model": "carbon", "effort": "low"})
	if got := call(acpObj{"approvalMode": "dangerous"}); got["approvalMode"] != "dangerous" {
		t.Fatal(got)
	}
	if a.sessionWire(id) != a.bypassWire || str(agyOption(a.sessions[id].settings, "model")["currentValue"]) != "carbon" {
		t.Fatal("lost model or wrong execution transport")
	}
	b := testACPAdapter()
	b.policyFile = a.policyFile
	if e := b.readSessionPolicy(); e != nil || !b.unrestricted[id] {
		t.Fatal("policy lost after restart", e)
	}
	if got := call(acpObj{"approvalMode": "auto"}); got["approvalMode"] != "auto" {
		t.Fatal(got)
	}
	if a.sessionWire(id) != a.wire {
		t.Fatal("dangerous still active")
	}
	b.readSessionPolicy()
	if b.unrestricted[id] {
		t.Fatal("disabled flag persisted")
	}
	before := len(calls)
	a.sessions[id].busy = true
	r, _ := a.sessionControls(ctx, "bridge/session/settings/update", acpObj{"threadId": id, "approvalMode": "dangerous"})
	if r.Error == nil || len(calls) != before {
		t.Fatal("changed active session")
	}
	a.sessions[id].busy = false
	r, _ = a.sessionControls(ctx, "bridge/session/settings/update", acpObj{"threadId": id, "model": "invented"})
	if r.Error == nil || len(calls) != before {
		t.Fatal("accepted unknown model")
	}
	a.policyFile = filepath.Join(a.policyFile, "invalid")
	r, _ = a.sessionControls(ctx, "bridge/session/settings/update", acpObj{"threadId": id, "approvalMode": "dangerous"})
	if r.Error == nil || a.unrestricted[id] {
		t.Fatal("persistence failure exposed bypass")
	}
}

// Real local settings round-trip, no model prompt or existing conversation touched.
func TestAGYRealSessionControls(t *testing.T) {
	binary := os.Getenv("QIZHAN_TEST_AGY_CONTROLS")
	if binary == "" {
		t.Skip("local authenticated agy required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	c, e := ConnectACP(ctx, binary)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	r, e := c.Call(ctx, "thread/start", acpObj{"cwd": t.TempDir(), "approvalMode": "default"})
	if e != nil || r.Error != nil {
		t.Fatal(e, r.Error)
	}
	id := str(obj(acpResult(r)["thread"])["id"])
	for _, mode := range []string{"dangerous", "auto", "default"} {
		r, e = c.acp.sessionControls(ctx, "bridge/session/settings/update", acpObj{"threadId": id, "approvalMode": mode})
		if e != nil || r.Error != nil || acpResult(r)["approvalMode"] != mode {
			t.Fatal("native approval roundtrip", mode, e, r.Error)
		}
	}
	c.acp.mu.Lock()
	settings := c.acp.sessions[id].settings
	model := str(agyOption(settings, "model")["currentValue"])
	efforts := optionValues(agyOption(settings, "thought_level"))
	c.acp.mu.Unlock()
	r, e = c.acp.sessionControls(ctx, "bridge/session/settings/update", acpObj{"threadId": id, "model": model, "effort": str(efforts[0]["value"])})
	if e != nil || r.Error != nil {
		t.Fatal("native model/thinking roundtrip", e, r.Error)
	}
}

func TestCodexRealSessionControls(t *testing.T) {
	endpoint := os.Getenv("QIZHAN_TEST_CODEX_CONTROLS")
	if endpoint == "" {
		t.Skip("local Codex endpoint required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	c, e := Connect(ctx, endpoint, "")
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	root := t.TempDir()
	a, e := NewAgent(AgentConfig{Relay: "http://localhost", ID: "controls-probe", Token: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Projects: []string{root}, Journal: filepath.Join(root, "journal")})
	if e != nil {
		t.Fatal(e)
	}
	a.client = c
	go func() {
		for {
			select {
			case event := <-c.Events:
				a.onEvent(event)
			case <-c.Done:
				return
			case <-ctx.Done():
				return
			}
		}
	}()
	r := a.Handle(ctx, Token(), RPC{Method: "thread/start", Params: Raw(acpObj{"cwd": root, "approvalMode": "readonly"})})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	id := str(obj(acpResult(r)["thread"])["id"])
	defer c.Call(context.Background(), "thread/archive", acpObj{"threadId": id})
	for _, mode := range []string{"yolo", "default", "readonly"} {
		r = a.Handle(ctx, Token(), RPC{Method: "bridge/session/settings/update", Params: Raw(acpObj{"threadId": id, "approvalMode": mode})})
		if r.Error != nil || acpResult(r)["approvalMode"] != mode {
			t.Fatal("native approval policy roundtrip", mode, r.Error, acpResult(r))
		}
	}
}
