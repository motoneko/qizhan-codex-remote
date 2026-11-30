// Package testcodex is a deterministic protocol fixture; never imported by relay or agent binaries.
package testcodex

import (
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"github.com/motoneko/qizhan-codex-remote/internal/bridge"
	"net/http"
	"sync"
	"time"
)

type Server struct {
	Root    string
	mu      sync.Mutex
	clients map[*bridge.Socket]bool
	turns   []map[string]any
	Calls   map[string]int
	next    int
}

func New(root string) *Server {
	return &Server{Root: root, clients: map[*bridge.Socket]bool{}, Calls: map[string]int{}, turns: []map[string]any{{"id": "turn-history", "status": "completed", "items": []any{map[string]any{"id": "history", "type": "agentMessage", "text": "## 本机测试会话\n\n张量 $X \\in \\mathbb{R}^{L \\times d}$。\n\n```python\nprint('hello')\n```\n\n<script>window.xss=true</script>"}}}}}
}
func (s *Server) thread() map[string]any {
	return map[string]any{"updatedAt": time.Now().Unix(), "id": "fixture-thread", "name": "协议集成测试", "cwd": s.Root, "status": map[string]string{"type": "idle"}, "modelProvider": "fixture", "model": "fixture-model", "gitInfo": map[string]string{"branch": "test"}}
}
func (s *Server) Broadcast(r bridge.RPC) {
	s.mu.Lock()
	cs := []*bridge.Socket{}
	for c := range s.clients {
		cs = append(cs, c)
	}
	s.mu.Unlock()
	for _, c := range cs {
		c.Write(r)
	}
}
func (s *Server) Count(m string) int { s.mu.Lock(); defer s.mu.Unlock(); return s.Calls[m] }
func (s *Server) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	u := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	c, e := u.Upgrade(w, req, nil)
	if e != nil {
		return
	}
	defer c.Close()
	socket := &bridge.Socket{C: c}
	s.mu.Lock()
	s.clients[socket] = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.clients, socket); s.mu.Unlock() }()
	for {
		var r bridge.RPC
		if c.ReadJSON(&r) != nil {
			return
		}
		if r.Method == "initialized" {
			continue
		}
		if r.Method == "" {
			s.complete()
			continue
		}
		var p map[string]any
		json.Unmarshal(r.Params, &p)
		s.mu.Lock()
		s.Calls[r.Method]++
		var result any = map[string]any{}
		startedTurnID := ""
		switch r.Method {
		case "initialize":
			result = map[string]string{"userAgent": "fixture"}
		case "thread/list":
			result = map[string]any{"data": []any{s.thread()}}
		case "thread/loaded/list":
			result = map[string]any{"data": []string{"fixture-thread"}}
		case "thread/read", "thread/resume", "thread/start", "thread/fork":
			result = map[string]any{"thread": s.thread()}
		case "thread/turns/list":
			ts := []map[string]any{}
			for i := len(s.turns) - 1; i >= 0; i-- {
				ts = append(ts, s.turns[i])
			}
			result = map[string]any{"data": ts}
		case "thread/items/list":
			items := []map[string]any{}
			for _, turn := range s.turns {
				if turn["id"] == p["turnId"] {
					for _, item := range turn["items"].([]any) {
						items = append(items, map[string]any{"turnId": turn["id"], "item": item})
					}
				}
			}
			for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
				items[i], items[j] = items[j], items[i]
			}
			result = map[string]any{"data": items}
		case "model/list":
			result = map[string]any{"data": []any{map[string]string{"id": "fixture-model", "displayName": "Fixture"}}}
		case "turn/start":
			s.next++
			startedTurnID = fmt.Sprintf("turn-live-%d", s.next)
			turn := map[string]any{"id": startedTurnID, "status": "inProgress", "items": []any{map[string]any{"id": "user-live", "type": "userMessage", "content": p["input"]}}}
			s.turns = append(s.turns, turn)
			result = map[string]any{"turn": turn}
		case "turn/steer":
			result = map[string]string{"turnId": "turn-live"}
		case "turn/interrupt":
			if len(s.turns) > 0 {
				s.turns[len(s.turns)-1]["status"] = "interrupted"
			}
		}
		b := bridge.Raw(result)
		s.mu.Unlock()
		socket.Write(bridge.RPC{ID: r.ID, Result: b})
		if r.Method == "turn/start" {
			go func() {
				time.Sleep(100 * time.Millisecond)
				s.Broadcast(bridge.RPC{Method: "turn/started", Params: bridge.Raw(map[string]any{"threadId": "fixture-thread", "turn": map[string]string{"id": startedTurnID, "status": "inProgress"}})})
				time.Sleep(100 * time.Millisecond)
				s.Broadcast(bridge.RPC{ID: bridge.Raw("approval-fixture"), Method: "item/commandExecution/requestApproval", Params: bridge.Raw(map[string]any{"threadId": "fixture-thread", "turnId": startedTurnID, "itemId": "cmd-fixture", "command": "printf fixture-approved", "cwd": s.Root, "reason": "测试审批消息转发"})})
			}()
		}
	}
}
func (s *Server) complete() {
	s.mu.Lock()
	if len(s.turns) == 0 {
		s.mu.Unlock()
		return
	}
	t := s.turns[len(s.turns)-1]
	t["status"] = "completed"
	t["items"] = append(t["items"].([]any), map[string]any{"id": "agent-live", "type": "agentMessage", "text": "审批响应已收到，测试完成。"})
	tid := t["id"].(string)
	s.mu.Unlock()
	s.Broadcast(bridge.RPC{Method: "serverRequest/resolved", Params: bridge.Raw(map[string]string{"threadId": "fixture-thread", "requestId": "approval-fixture"})})
	s.Broadcast(bridge.RPC{Method: "turn/completed", Params: bridge.Raw(map[string]any{"threadId": "fixture-thread", "turn": map[string]string{"id": tid, "status": "completed"}})})
}
