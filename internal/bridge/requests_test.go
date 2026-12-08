package bridge

import (
	"encoding/json"
	"io"
	"testing"
)

func TestResolutionRecoversThreadScopeAndRetiresOnlyMatchingTurn(t *testing.T) {
	a := &Agent{pending: map[string]RPC{}, answeredRequests: map[string]bool{}}
	for _, r := range []struct {
		id           any
		thread, turn string
	}{{"answered", "s", "t"}, {7, "s", "t"}, {"later", "s", "next"}, {"other", "other", "t"}} {
		a.reconcileRequests(RPC{ID: Raw(r.id), Method: "item/tool/requestUserInput", Params: Raw(acpObj{"threadId": r.thread, "turnId": r.turn})})
	}
	a.answeredRequests[`"answered"`] = true
	ev, _ := a.reconcileRequests(RPC{Method: "serverRequest/resolved", Params: Raw(acpObj{"requestId": "answered"})})
	var p acpObj
	json.Unmarshal(ev.Params, &p)
	if p["threadId"] != "s" || len(a.pending) != 3 || len(a.answeredRequests) != 0 {
		t.Fatal("lost resolution scope", p, a.pending)
	}
	_, events := a.reconcileRequests(RPC{Method: "turn/completed", Params: Raw(acpObj{"threadId": "s", "turn": acpObj{"id": "t", "status": "interrupted"}})})
	if len(a.pending) != 2 || len(events) != 1 {
		t.Fatal("wrong turn cleanup", a.pending, events)
	}
	json.Unmarshal(events[0].Params, &p)
	if p["threadId"] != "s" || p["requestId"] != float64(7) {
		t.Fatal("changed request identity", p)
	}
	_, events = a.reconcileRequests(RPC{Method: "turn/completed", Params: Raw(acpObj{"threadId": "s", "turn": acpObj{}})})
	if len(events) != 0 || len(a.pending) != 2 {
		t.Fatal("unscoped completion cleared requests")
	}
}
func TestACPCancelledPromptClearsItsApproval(t *testing.T) {
	a := testACPAdapter()
	a.sessions["s"].loading = false
	a.sessions["s"].loaded = true
	a.sessions["s"].busy = true
	a.sessions["s"].turns = []acpObj{{"id": "turn", "status": "inProgress", "items": []acpObj{}}}
	a.approvals[`"pending"`] = acpApproval{id: Raw("pending"), threadID: "s", turnID: "turn"}
	a.approvals[`"other"`] = acpApproval{id: Raw("other"), threadID: "other", turnID: "turn"}
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	a.wire = &acpWire{input: writer, pending: map[string]chan RPC{}}
	go func() {
		var r RPC
		if json.NewDecoder(reader).Decode(&r) != nil {
			return
		}
		a.wire.mu.Lock()
		ch := a.wire.pending[string(r.ID)]
		a.wire.mu.Unlock()
		ch <- RPC{Result: Raw(acpObj{"stopReason": "cancelled"})}
	}()
	a.prompt("s", "fixture", "turn")
	if len(a.approvals) != 1 || a.sessions["s"].busy || a.sessions["s"].turns[0]["status"] != "interrupted" {
		t.Fatal("cancel left actionable approval")
	}
	resolved := false
	for len(a.client.Events) > 0 {
		e := <-a.client.Events
		if e.Method == "serverRequest/resolved" {
			resolved = true
			var p acpObj
			json.Unmarshal(e.Params, &p)
			if p["requestId"] != "pending" || p["threadId"] != "s" {
				t.Fatal(p)
			}
		}
	}
	if !resolved {
		t.Fatal("no resolution event")
	}
}
