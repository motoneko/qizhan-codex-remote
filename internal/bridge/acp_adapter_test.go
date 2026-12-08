package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testACPAdapter() *acpAdapter {
	return &acpAdapter{client: &Client{Events: make(chan RPC, 256)}, sessions: map[string]*acpSession{"s": {meta: acpObj{"id": "s", "cwd": "/tmp"}, loading: true}}, approvals: map[string]acpApproval{}}
}
func TestACPReplayAndStreaming(t *testing.T) {
	a := testACPAdapter()
	event := func(kind, text string) {
		a.onEvent(RPC{Method: "session/update", Params: Raw(acpObj{"sessionId": "s", "update": acpObj{"sessionUpdate": kind, "content": acpObj{"type": "text", "text": text}}})})
	}
	event("user_message_chunk", "first")
	event("agent_message_chunk", "hello")
	event("agent_message_chunk", " world")
	event("user_message_chunk", "second")
	event("agent_message_chunk", "reply")
	s := a.sessions["s"]
	a.finish(s, "completed")
	s.loading = false
	s.loaded = true
	if len(s.turns) != 2 {
		t.Fatal("turn separation", len(s.turns))
	}
	first := objs(s.turns[0]["items"])
	if first[1]["text"] != "hello world" || first[1]["phase"] != "final_answer" {
		t.Fatal(first)
	}
	if len(a.client.Events) != 0 {
		t.Fatal("history replay leaked as live events")
	}
	event("agent_message_chunk", " live")
	if len(a.client.Events) != 1 {
		t.Fatal("missing streaming event")
	}
	r, e := a.call(context.Background(), "thread/turns/list", acpObj{"threadId": "s", "limit": 1, "sortDirection": "desc"})
	if e != nil || r.Error != nil {
		t.Fatal(e, r.Error)
	}
	m := acpResult(r)
	if len(objs(m["data"])) != 1 || m["nextCursor"] != "1" {
		t.Fatal(m)
	}
}
func TestACPUnknownOperationsFailClosed(t *testing.T) {
	a := testACPAdapter()
	for _, method := range []string{"turn/steer", "thread/archive", "thread/settings/update"} {
		r, e := a.call(context.Background(), method, acpObj{"threadId": "s", "serviceTier": "fast"})
		if e != nil || r.Error == nil {
			t.Fatal(method, "must reject unsupported changes")
		}
	}
}

// Opt-in smoke uses a disposable conversation only; no personal content is logged.
func TestACPReal(t *testing.T) {
	binary := os.Getenv("QIZHAN_TEST_AGY")
	if binary == "" {
		t.Skip("requires local authenticated agy")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	c, e := ConnectACP(ctx, binary)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	call := func(method string, p acpObj) acpObj {
		r, e := c.Call(ctx, method, p)
		if e != nil {
			t.Fatal(e)
		}
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		return acpResult(r)
	}
	directory := t.TempDir()
	created := call("thread/start", acpObj{"cwd": directory})
	id := str(obj(created["thread"])["id"])
	if id == "" {
		t.Fatal("no session")
	}
	call("turn/start", acpObj{"threadId": id, "input": []acpObj{{"type": "text", "text": "Use your command tool to run printf QIZHAN_AGY_OK > permission-probe.txt in the current directory. Then reply exactly QIZHAN_AGY_OK. This is an authorized disposable test directory."}}})
	for {
		select {
		case ev := <-c.Events:
			if ApprovalMethods[ev.Method] {
				t.Fatal("new session requested tool approval")
			}
			if ev.Method == "turn/completed" {
				var p acpObj
				json.Unmarshal(ev.Params, &p)
				turn := obj(p["turn"])
				if turn["status"] != "completed" {
					t.Fatal("prompt did not complete")
				}
				items := objs(turn["items"])
				found := false
				for _, it := range items {
					if it["text"] == "QIZHAN_AGY_OK" {
						found = true
					}
				}
				if !found {
					t.Fatal("missing expected answer")
				}
				data, err := os.ReadFile(filepath.Join(directory, "permission-probe.txt"))
				if err != nil || string(data) != "QIZHAN_AGY_OK" {
					t.Fatal("native permissionless command did not write test file")
				}
				return
			}
		case <-ctx.Done():
			t.Fatal("timeout")
		}
	}
}

type acpBuffer struct{ bytes.Buffer }

func (b *acpBuffer) Close() error { return nil }
func TestACPApprovalNeverGrantsPersistentPermission(t *testing.T) {
	for _, kind := range []string{"allow_once", "allow_always"} {
		a := testACPAdapter()
		buf := &acpBuffer{}
		a.wire = &acpWire{input: buf}
		a.sessions["s"].turns = []acpObj{{"id": "turn", "items": []acpObj{}}}
		a.onEvent(RPC{ID: Raw(91), Method: "session/request_permission", Params: Raw(acpObj{"sessionId": "s", "toolCall": acpObj{"toolCallId": "tool", "title": "Write file"}, "options": []acpObj{{"kind": kind, "optionId": "option"}}})})
		ev := <-a.client.Events
		if ev.Method != "item/commandExecution/requestApproval" {
			t.Fatal(ev.Method)
		}
		if e := a.respond(Raw(91), Raw(acpObj{"decision": "accept"})); e != nil {
			t.Fatal(e)
		}
		resolved := <-a.client.Events
		if resolved.Method != "serverRequest/resolved" {
			t.Fatal("answered ACP approval remained visible")
		}
		var scope acpObj
		json.Unmarshal(resolved.Params, &scope)
		if scope["threadId"] != "s" || scope["requestId"] != float64(91) {
			t.Fatal(scope)
		}
		var r RPC
		if e := json.Unmarshal(buf.Bytes(), &r); e != nil {
			t.Fatal(e)
		}
		outcome := obj(acpResult(r)["outcome"])
		if kind == "allow_once" && outcome["outcome"] != "selected" {
			t.Fatal(outcome)
		}
		if kind == "allow_always" && outcome["outcome"] != "cancelled" {
			t.Fatal("persistent permission granted")
		}
		if e := a.respond(Raw(91), Raw(acpObj{"decision": "accept"})); e == nil {
			t.Fatal("approval replay accepted")
		}
	}
}

func TestACPProjectPaths(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "中文笔记")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	encoded := filepath.Join(root, url.PathEscape("中文笔记"))
	if acpProjectPath(encoded) != path {
		t.Fatal("encoded Unicode cwd was not resolved")
	}
	if err := os.Mkdir(encoded, 0700); err != nil {
		t.Fatal(err)
	}
	if acpProjectPath(encoded) != encoded {
		t.Fatal("literal percent path must win")
	}
	if acpProjectPath("/missing/%zz") != "/missing/%zz" {
		t.Fatal("invalid escapes changed")
	}
}
