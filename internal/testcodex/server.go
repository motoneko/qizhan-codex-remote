// Package testcodex is a deterministic protocol fixture; never imported by relay or agent binaries.
package testcodex

import (
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"github.com/motoneko/qizhan-codex-remote/internal/bridge"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Server struct {
	Root     string
	mu       sync.Mutex
	clients  map[*bridge.Socket]bool
	turns    []map[string]any
	Calls    map[string]int
	next     int
	model    string
	effort   string
	tier     any
	approval string
	sandbox  map[string]any
}

func New(root string) *Server {
	return &Server{approval: "on-request", sandbox: map[string]any{"type": "workspaceWrite", "networkAccess": false, "writableRoots": []any{}}, model: "fixture-model", effort: "low", Root: root, clients: map[*bridge.Socket]bool{}, Calls: map[string]int{}, turns: []map[string]any{{"id": "turn-history", "status": "completed", "items": []any{map[string]any{"id": "history", "type": "agentMessage", "text": "## 本机测试会话\n\n张量 $X \\in \\mathbb{R}^{L \\times d}$。\n\n```python\nprint('hello')\n```\n\n<script>window.xss=true</script>"}}}}}
}
func (s *Server) thread() map[string]any {
	return map[string]any{"updatedAt": time.Now().Unix(), "id": "fixture-thread", "name": "协议集成测试", "cwd": s.Root, "status": map[string]string{"type": "idle"}, "modelProvider": "fixture", "model": s.model, "reasoningEffort": s.effort, "gitInfo": map[string]string{"branch": "test"}}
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
			s.complete(r.ID)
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
			thread := s.thread()
			if p["threadId"] == "outside-scope" {
				thread["cwd"] = filepath.Dir(s.Root)
			}
			result = map[string]any{"thread": thread}
			if r.Method != "thread/read" {
				result = map[string]any{"thread": s.thread(), "model": s.model, "reasoningEffort": s.effort, "serviceTier": s.tier, "approvalPolicy": s.approval, "sandbox": s.sandbox}
			}
		case "thread/turns/list":
			ts := []map[string]any{}
			for i := len(s.turns) - 1; i >= 0; i-- {
				row := s.turns[i]
				if p["itemsView"] == "summary" {
					copy := map[string]any{}
					for k, v := range row {
						copy[k] = v
					}
					var first, last any
					for _, raw := range row["items"].([]any) {
						item := raw.(map[string]any)
						if first == nil && item["type"] == "userMessage" {
							first = raw
						}
						if item["type"] == "agentMessage" {
							last = raw
						}
					}
					items := []any{}
					if first != nil {
						items = append(items, first)
					}
					if last != nil {
						items = append(items, last)
					}
					copy["items"], copy["itemsView"] = items, "summary"
					row = copy
				}
				ts = append(ts, row)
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
			if p["sortDirection"] != "asc" {
				for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
					items[i], items[j] = items[j], items[i]
				}
			}
			offset := 0
			if cursor, ok := p["cursor"].(string); ok {
				offset, _ = strconv.Atoi(strings.TrimPrefix(cursor, "items:"))
			}
			if cursor, ok := p["cursor"].(map[string]any); ok {
				for i, row := range items {
					if row["item"].(map[string]any)["id"] == cursor["itemId"] {
						offset = i + 1
						break
					}
				}
			}
			if offset > len(items) {
				offset = len(items)
			}
			limit := 30
			if n, ok := p["limit"].(float64); ok && n > 0 {
				limit = int(n)
			}
			end := offset + limit
			var next any
			if end < len(items) {
				next = fmt.Sprintf("items:%d", end)
			} else {
				end = len(items)
			}
			result = map[string]any{"data": items[offset:end], "nextCursor": next}

		case "model/list":
			result = map[string]any{"data": []any{
				map[string]any{"id": "fixture-model", "model": "fixture-model", "displayName": "Fixture", "defaultReasoningEffort": "low", "supportedReasoningEfforts": []any{map[string]string{"reasoningEffort": "low"}, map[string]string{"reasoningEffort": "high"}}, "serviceTiers": []any{map[string]string{"id": "priority", "name": "Fast"}, map[string]string{"id": "ultrafast", "name": "Ultrafast"}}},
				map[string]any{"id": "standard-model", "model": "standard-model", "displayName": "Standard", "defaultReasoningEffort": "low", "supportedReasoningEfforts": []any{map[string]string{"reasoningEffort": "low"}}, "serviceTiers": []any{}},
			}}
		case "thread/settings/update":
			if v, ok := p["approvalPolicy"].(string); ok {
				s.approval = v
			}
			if v, ok := p["sandboxPolicy"].(map[string]any); ok {
				s.sandbox = v
			}
			if v, ok := p["model"].(string); ok {
				s.model = v
			}
			if v, ok := p["effort"].(string); ok {
				s.effort = v
			}
			if v, ok := p["serviceTier"]; ok {
				s.tier = v
			}
		case "turn/settings/update":
			result = map[string]string{"status": "applied"}
		case "turn/start":
			s.next++
			startedTurnID = fmt.Sprintf("turn-live-%d", s.next)
			turn := map[string]any{"id": startedTurnID, "status": "inProgress", "items": []any{map[string]any{"id": "user-live", "type": "userMessage", "content": p["input"]}}}
			s.turns = append(s.turns, turn)
			result = map[string]any{"turn": turn}
		case "turn/steer":
			if len(s.turns) > 0 {
				t := s.turns[len(s.turns)-1]
				t["items"] = append(t["items"].([]any), map[string]any{"id": fmt.Sprintf("steer-%d", s.Calls[r.Method]), "type": "userMessage", "content": p["input"]})
			}
			result = map[string]string{"turnId": "turn-live"}
		case "turn/interrupt":
			if len(s.turns) > 0 {
				s.turns[len(s.turns)-1]["status"] = "interrupted"
			}
		}
		var settingsEvent bridge.RPC
		if r.Method == "thread/settings/update" {
			settingsEvent = bridge.RPC{Method: "thread/settings/updated", Params: bridge.Raw(map[string]any{"threadId": "fixture-thread", "threadSettings": map[string]any{"model": s.model, "effort": s.effort, "serviceTier": s.tier, "approvalPolicy": s.approval, "sandbox": s.sandbox}})}
		}
		b := bridge.Raw(result)
		s.mu.Unlock()
		socket.Write(bridge.RPC{ID: r.ID, Result: b})
		if settingsEvent.Method != "" {
			s.Broadcast(settingsEvent)
		}
		if r.Method == "turn/start" {
			kind := ""
			for _, in := range p["input"].([]any) {
				if in.(map[string]any)["text"] == "fixture:question" {
					kind = "question"
				}
				if in.(map[string]any)["text"] == "fixture:async" {
					kind = "async"
				}
			}
			go func() {
				time.Sleep(100 * time.Millisecond)
				s.Broadcast(bridge.RPC{Method: "turn/started", Params: bridge.Raw(map[string]any{"threadId": "fixture-thread", "turn": map[string]string{"id": startedTurnID, "status": "inProgress"}})})
				time.Sleep(100 * time.Millisecond)
				if kind == "question" {
					s.Broadcast(bridge.RPC{ID: bridge.Raw("question-fixture"), Method: "item/tool/requestUserInput", Params: bridge.Raw(map[string]any{"threadId": "fixture-thread", "turnId": startedTurnID, "itemId": "question-item", "isBlocking": true, "questions": []any{map[string]any{"id": "environment", "header": "环境", "question": "部署到哪里？", "options": []any{map[string]string{"label": "预览环境", "description": "先验证效果"}, map[string]string{"label": "生产环境", "description": "直接面向用户"}}}}})})
					return
				}
				if kind == "async" {
					item := map[string]any{"id": "async-question", "type": "agentMessage", "phase": "commentary", "text": "我会继续检查，同时需要你选择。", "questions": []any{map[string]any{"title": "你希望采用哪种配色？", "options": []string{"原来的配色", "新的配色"}}}}
					s.mu.Lock()
					for _, t := range s.turns {
						if t["id"] == startedTurnID {
							t["items"] = append(t["items"].([]any), item)
						}
					}
					s.mu.Unlock()
					s.Broadcast(bridge.RPC{Method: "item/completed", Params: bridge.Raw(map[string]any{"threadId": "fixture-thread", "turnId": startedTurnID, "item": item})})
					return
				}
				s.Broadcast(bridge.RPC{ID: bridge.Raw("approval-fixture"), Method: "item/commandExecution/requestApproval", Params: bridge.Raw(map[string]any{"threadId": "fixture-thread", "turnId": startedTurnID, "itemId": "cmd-fixture", "command": "printf fixture-approved", "cwd": s.Root, "reason": "测试审批消息转发"})})
			}()
		}
	}
}
func (s *Server) complete(requestID json.RawMessage) {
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
	s.Broadcast(bridge.RPC{Method: "serverRequest/resolved", Params: bridge.Raw(map[string]any{"threadId": "fixture-thread", "requestId": requestID})})
	s.Broadcast(bridge.RPC{Method: "turn/completed", Params: bridge.Raw(map[string]any{"threadId": "fixture-thread", "turn": map[string]string{"id": tid, "status": "completed"}})})
}

// SetTurns seeds persisted history without broadcasting events, like a terminal
// owned by a different app-server connection.
func (s *Server) SetTurns(turns []map[string]any) { s.mu.Lock(); defer s.mu.Unlock(); s.turns = turns }
