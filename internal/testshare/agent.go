// Package testshare provides an isolated deterministic agy protocol peer for tests.
// It is not included in production relay or agent binaries.
package testshare

import (
	"encoding/json"
	"github.com/gorilla/websocket"
	"github.com/motoneko/qizhan-codex-remote/internal/bridge"
	"net/http"
	"strings"
	"sync"
	"time"
)

const Device = "share-fixture"
const Thread = "share-thread"
const Other = "private-other-thread"
const Token = "share-fixture-device-token-00000000000000000000000000000000000000"

type Peer struct {
	socket  *bridge.Socket
	mu      sync.Mutex
	Calls   map[string]int
	pending []bridge.RPC
	turns   []map[string]any
}

func Connect(url string) (*Peer, error) {
	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(url, "http")+"/codex/agent/connect?id="+Device, http.Header{"Authorization": []string{"Bearer " + Token}})
	if err != nil {
		return nil, err
	}
	p := &Peer{socket: &bridge.Socket{C: c}, Calls: map[string]int{}, pending: []bridge.RPC{{ID: bridge.Raw("foreign-approval"), Method: "item/commandExecution/requestApproval", Params: bridge.Raw(map[string]any{"threadId": Other, "command": "PRIVATE OTHER COMMAND"})}}, turns: []map[string]any{{"id": "history", "status": "completed", "items": []any{map[string]any{"id": "answer", "type": "agentMessage", "text": "## Shared history\n\n```go\nfmt.Println(1)\n```"}}}}}
	p.socket.Write(bridge.Envelope{Kind: "hello", Info: &bridge.Info{Provider: "agy", Name: "Share fixture", Ready: true, Projects: []string{"/fixture"}}})
	go p.loop()
	return p, nil
}
func (p *Peer) Close()                  { p.socket.C.Close() }
func (p *Peer) Count(method string) int { p.mu.Lock(); defer p.mu.Unlock(); return p.Calls[method] }
func (p *Peer) event(r bridge.RPC)      { p.socket.Write(bridge.Envelope{Kind: "event", RPC: &r}) }
func (p *Peer) loop() {
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				p.socket.Write(bridge.Envelope{Kind: "heartbeat"})
			}
		}
	}()
	for {
		var m bridge.Envelope
		if p.socket.C.ReadJSON(&m) != nil {
			return
		}
		if m.RPC == nil {
			continue
		}
		var params map[string]any
		json.Unmarshal(m.RPC.Params, &params)
		p.mu.Lock()
		p.Calls[m.RPC.Method]++
		out := map[string]any{}
		var events []bridge.RPC
		thread := map[string]any{"id": Thread, "name": "共享测试会话", "cwd": "/fixture", "status": map[string]string{"type": "idle"}}
		switch m.RPC.Method {
		case "thread/read", "thread/resume":
			out["thread"] = thread
		case "bridge/projects":
			out = map[string]any{"snapshot": "fixture", "directories": []any{map[string]any{"path": "/fixture", "count": 1}}}
		case "bridge/project/threads":
			out["data"] = []any{thread}
		case "thread/turns/list":
			rows := []any{}
			for i := len(p.turns) - 1; i >= 0; i-- {
				rows = append(rows, p.turns[i])
			}
			out["data"] = rows
		case "thread/items/list":
			rows := []any{}
			for _, t := range p.turns {
				if t["id"] == params["turnId"] {
					for _, it := range t["items"].([]any) {
						rows = append(rows, map[string]any{"item": it})
					}
				}
			}
			out["data"] = rows
		case "bridge/state":
			out = map[string]any{"pending": p.pending, "queue": []any{map[string]any{"id": "foreign-queue", "threadId": Other, "input": "PRIVATE QUEUE"}}, "info": map[string]any{"projects": []string{"PRIVATE PROJECT"}}}
		case "turn/start":
			t := map[string]any{"id": "live", "status": "inProgress", "items": []any{map[string]any{"id": "user", "type": "userMessage", "content": params["input"]}}}
			p.turns = append(p.turns, t)
			out["turn"] = t
			approval := bridge.RPC{ID: bridge.Raw("share-approval"), Method: "item/commandExecution/requestApproval", Params: bridge.Raw(map[string]any{"threadId": Thread, "turnId": "live", "command": "printf share-test", "reason": "Shared execution approval"})}
			p.pending = append(p.pending, approval)
			events = append(events, bridge.RPC{Method: "turn/started", Params: bridge.Raw(map[string]any{"threadId": Thread, "turn": t})}, approval, bridge.RPC{Method: "item/agentMessage/delta", Params: bridge.Raw(map[string]any{"threadId": Other, "turnId": "other", "itemId": "other", "delta": "PRIVATE OTHER RESPONSE"})})
		case "bridge/respond":
			keep := []bridge.RPC{}
			for _, v := range p.pending {
				if string(v.ID) != string(bridge.Raw(params["requestId"])) {
					keep = append(keep, v)
				}
			}
			p.pending = keep
			out["submitted"] = true
			events = append(events, bridge.RPC{Method: "serverRequest/resolved", Params: bridge.Raw(map[string]any{"threadId": Thread, "requestId": params["requestId"]})})
			if params["requestId"] == "share-approval" {
				q := bridge.RPC{ID: bridge.Raw("share-question"), Method: "item/tool/requestUserInput", Params: bridge.Raw(map[string]any{"threadId": Thread, "turnId": "live", "questions": []any{map[string]any{"id": "choice", "question": "Choose fixture option", "options": []any{map[string]string{"label": "Continue"}}}}})}
				p.pending = append(p.pending, q)
				events = append(events, q)
			} else {
				t := p.turns[len(p.turns)-1]
				t["status"] = "completed"
				t["items"] = append(t["items"].([]any), map[string]any{"id": "final", "type": "agentMessage", "text": "Shared task completed"})
				events = append(events, bridge.RPC{Method: "turn/completed", Params: bridge.Raw(map[string]any{"threadId": Thread, "turn": t})})
			}
		}
		result := bridge.RPC{Result: bridge.Raw(out)}
		p.mu.Unlock()
		p.socket.Write(bridge.Envelope{Kind: "result", ID: m.ID, RPC: &result})
		for _, ev := range events {
			p.event(ev)
		}
	}
}
