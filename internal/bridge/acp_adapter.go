package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type acpObj = map[string]any
type acpSession struct {
	meta                            acpObj
	turns                           []acpObj
	loaded, loading, busy, changing bool
	settings                        acpObj
}
type acpApproval struct {
	wire             *acpWire
	nativeID         json.RawMessage
	id               json.RawMessage
	options          []acpObj
	threadID, turnID string
}
type acpAdapter struct {
	presenceDir  string
	wire         *acpWire
	bypassWire   *acpWire
	policyFile   string
	unrestricted map[string]bool
	client       *Client
	mu           sync.Mutex
	sessions     map[string]*acpSession
	approvals    map[string]acpApproval
}

func obj(v any) acpObj {
	m, _ := v.(map[string]any)
	if m == nil {
		return acpObj{}
	}
	return m
}
func str(v any) string { s, _ := v.(string); return s }
func objs(v any) []acpObj {
	out := []acpObj{}
	switch rows := v.(type) {
	case []any:
		for _, r := range rows {
			out = append(out, obj(r))
		}
	case []acpObj:
		out = rows
	}
	return out
}
func acpResult(r RPC) acpObj { var m acpObj; json.Unmarshal(r.Result, &m); return m }
func ConnectACP(ctx context.Context, binary string) (*Client, error) {
	return connectACP(ctx, binary, "")
}
func connectACP(ctx context.Context, binary, policyFile string) (*Client, error) {
	c := &Client{Events: make(chan RPC, 256), Done: make(chan struct{})}
	a := &acpAdapter{client: c, sessions: map[string]*acpSession{}, approvals: map[string]acpApproval{}, policyFile: policyFile}
	if err := a.readSessionPolicy(); err != nil {
		return nil, err
	}
	if home, err := os.UserHomeDir(); err == nil {
		a.presenceDir = filepath.Join(home, ".gemini", "antigravity-cli", "presence")
	}
	c.acp = a
	w, err := startACP(binary, a.onWireEvent)
	if err != nil {
		return nil, err
	}
	a.wire = w
	bypass, err := startACP(binary, a.onWireEvent, "--dangerously-skip-permissions")
	if err != nil {
		w.close()
		return nil, err
	}
	a.bypassWire = bypass
	for _, transport := range []*acpWire{w, bypass} {
		r, err := transport.call(ctx, "initialize", acpObj{"protocolVersion": 1, "clientCapabilities": acpObj{}, "clientInfo": acpObj{"name": "qizhan-agy", "version": "0.5.4"}})
		if err != nil || r.Error != nil {
			a.close()
			return nil, errors.New("agy ACP handshake failed")
		}
	}
	go func() {
		select {
		case <-w.done:
		case <-bypass.done:
		}
		a.close()
		close(c.Done)
	}()
	go a.watchRuntime()
	return c, nil
}
func (a *acpAdapter) close() {
	if a.wire != nil {
		a.wire.close()
	}
	if a.bypassWire != nil {
		a.bypassWire.close()
	}
}

// Caller holds a.mu. Only sessions created here use the bypass process.
func (a *acpAdapter) sessionWire(id string) *acpWire {
	if a.unrestricted[id] {
		return a.bypassWire
	}
	return a.wire
}
func (a *acpAdapter) emit(method string, params any) {
	select {
	case a.client.Events <- RPC{Method: method, Params: Raw(params)}:
	default:
		a.close()
	}
}
func (a *acpAdapter) listing(ctx context.Context) (RPC, error) {
	opened := agyOpenSessions(a.presenceDir)
	all := []acpObj{}
	cursor := ""
	seen := map[string]bool{}
	for page := 0; page < 100; page++ {
		p := acpObj{}
		if cursor != "" {
			p["cursor"] = cursor
		}
		r, e := a.wire.call(ctx, "session/list", p)
		if e != nil || r.Error != nil {
			return r, e
		}
		m := acpResult(r)
		for _, s := range objs(m["sessions"]) {
			id := str(s["sessionId"])
			if id == "" {
				continue
			}
			updated, _ := time.Parse(time.RFC3339Nano, str(s["updatedAt"]))
			meta := acpObj{"id": id, "cwd": acpProjectPath(str(s["cwd"])), "name": s["title"], "preview": s["title"], "updatedAt": updated.Unix(), "status": acpObj{"type": "idle"}}
			a.mu.Lock()
			existing := a.sessions[id]
			if existing == nil {
				existing = &acpSession{}
				a.sessions[id] = existing
			}
			existing.meta = meta
			a.sessionState(existing, opened[id])
			var snapshot acpObj
			json.Unmarshal(Raw(meta), &snapshot)
			all = append(all, snapshot)
			a.mu.Unlock()
		}
		cursor = str(m["nextCursor"])
		if cursor == "" {
			break
		}
		if seen[cursor] {
			return *Err("agy session cursor repeated"), nil
		}
		seen[cursor] = true
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i]["updatedAt"].(float64) > all[j]["updatedAt"].(float64) })
	return RPC{Result: Raw(acpObj{"data": all})}, nil
}
func (a *acpAdapter) load(ctx context.Context, id string) (RPC, error) {
	a.mu.Lock()
	s := a.sessions[id]
	if s == nil {
		a.mu.Unlock()
		return *Err("agy 会话不存在，请刷新目录"), nil
	}
	if s.loaded {
		r := RPC{Result: Raw(acpObj{"thread": s.meta})}
		a.mu.Unlock()
		return r, nil
	}
	s.loading = true
	s.turns = nil
	cwd := s.meta["cwd"]
	wire := a.sessionWire(id)
	a.mu.Unlock()
	r, e := wire.call(ctx, "session/load", acpObj{"sessionId": id, "cwd": cwd, "mcpServers": []any{}})
	a.mu.Lock()
	defer a.mu.Unlock()
	s.loading = false
	if e != nil || r.Error != nil {
		return r, e
	}
	s.loaded = true
	a.sessionState(s, agySessionOpen(a.presenceDir, id))
	s.settings = acpResult(r)
	a.finish(s, "completed")
	return RPC{Result: Raw(acpObj{"thread": s.meta, "model": obj(s.settings["models"])["currentModelId"]})}, nil
}
func (a *acpAdapter) finish(s *acpSession, status string) {
	if len(s.turns) == 0 {
		return
	}
	t := s.turns[len(s.turns)-1]
	t["status"] = status
	items := objs(t["items"])
	for i := len(items) - 1; i >= 0; i-- {
		if items[i]["type"] == "agentMessage" {
			items[i]["phase"] = "final_answer"
			break
		}
	}
}
func (a *acpAdapter) call(ctx context.Context, method string, params any) (RPC, error) {
	var p acpObj
	json.Unmarshal(Raw(params), &p)
	id := str(p["threadId"])
	if method == "thread/list" {
		if p["archived"] == true {
			return RPC{Result: Raw(acpObj{"data": []any{}})}, nil
		}
		r, err := a.listing(ctx)
		if err != nil || r.Error != nil {
			return r, err
		}
		query := strings.ToLower(strings.TrimSpace(str(p["searchTerm"])))
		if query != "" {
			data := acpResult(r)
			rows := []acpObj{}
			for _, row := range objs(data["data"]) {
				if strings.Contains(strings.ToLower(str(row["name"])+" "+str(row["preview"])), query) {
					rows = append(rows, row)
				}
			}
			data["data"] = rows
			r.Result = Raw(data)
		}
		return r, nil
	}
	if method == "thread/start" {
		mode := str(p["approvalMode"])
		if mode == "" {
			mode = "dangerous"
		}
		if mode != "dangerous" && mode != "default" && mode != "accept-edits" && mode != "auto" && mode != "plan" {
			return *Err("此审批模式不适用于 agy"), nil
		}
		wire := a.wire
		if mode == "dangerous" {
			wire = a.bypassWire
		}
		r, e := wire.call(ctx, "session/new", acpObj{"cwd": p["cwd"], "mcpServers": []any{}})
		if e != nil || r.Error != nil {
			return r, e
		}
		m := acpResult(r)
		id = str(m["sessionId"])
		if id == "" {
			return *Err("agy returned no session id"), nil
		}
		meta := acpObj{"id": id, "cwd": p["cwd"], "name": "新 agy 会话", "updatedAt": time.Now().Unix(), "status": acpObj{"type": "idle"}}
		a.mu.Lock()
		if mode == "dangerous" {
			if err := a.rememberUnrestricted(id); err != nil {
				a.mu.Unlock()
				return *Err("会话已创建，但免审批策略保存失败；未执行任务，请检查本机配置目录"), nil
			}
		}
		a.sessions[id] = &acpSession{meta: meta, loaded: true, settings: m}
		a.sessionState(a.sessions[id], false)
		a.mu.Unlock()
		if mode != "dangerous" && mode != "default" {
			r, e = a.setNativeOption(ctx, wire, id, "mode", mode)
			if e != nil || r.Error != nil {
				return r, e
			}
		}
		return RPC{Result: Raw(acpObj{"thread": meta, "model": obj(m["models"])["currentModelId"]})}, nil
	}
	if method == "thread/resume" {
		return a.load(ctx, id)
	}
	if method == "thread/turns/list" || method == "thread/items/list" {
		r, e := a.load(ctx, id)
		if e != nil || r.Error != nil {
			return r, e
		}
	}
	if method == "thread/loaded/list" {
		// Discover terminal-owned sessions even before this adapter has listed or
		// resumed any history. Listing only records metadata; it does not load them.
		r, err := a.listing(ctx)
		if err != nil || r.Error != nil {
			return r, err
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if method == "thread/loaded/list" {
		ids := []string{}
		for id, s := range a.sessions {
			a.sessionState(s, agySessionOpen(a.presenceDir, id))
			if s.loaded || s.meta["opened"] == true {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		return RPC{Result: Raw(acpObj{"data": ids})}, nil
	}
	if method == "model/list" {
		rows := []acpObj{}
		for _, s := range a.sessions {
			for _, m := range objs(obj(s.settings["models"])["availableModels"]) {
				rows = append(rows, acpObj{"id": m["modelId"], "model": m["modelId"], "displayName": m["name"], "supportedReasoningEfforts": []any{}})
			}
			if len(rows) > 0 {
				break
			}
		}
		return RPC{Result: Raw(acpObj{"data": rows})}, nil
	}
	s := a.sessions[id]
	if s == nil {
		return *Err("agy 会话不存在，请刷新目录"), nil
	}
	switch method {
	case "thread/read":
		a.sessionState(s, agySessionOpen(a.presenceDir, id))
		return RPC{Result: Raw(acpObj{"thread": s.meta, "model": obj(s.settings["models"])["currentModelId"]})}, nil
	case "thread/turns/list":
		rows := []acpObj{}
		for _, t := range s.turns {
			copy := acpObj{}
			for k, v := range t {
				copy[k] = v
			}
			copy["itemsView"] = "full"
			rows = append(rows, copy)
		}
		return acpPage(rows, p), nil
	case "thread/items/list":
		rows := []acpObj{}
		for _, t := range s.turns {
			if t["id"] == p["turnId"] {
				for _, it := range objs(t["items"]) {
					rows = append(rows, acpObj{"turnId": t["id"], "item": it})
				}
			}
		}
		return acpPage(rows, p), nil
	case "thread/turns/items/list":
		return RPC{Result: Raw(acpObj{"data": []any{}})}, nil
	case "turn/start":
		if !s.loaded {
			return *Err("请先打开 agy 会话"), nil
		}
		if s.busy || s.changing {
			return *Err("agy 正在执行，请等待或停止当前任务"), nil
		}
		if agySessionOpen(a.presenceDir, id) {
			state := agyRuntimeState(a.presenceDir, id)
			if state == "active" {
				return *Err("原生 agy 终端正在执行此会话，请等待结束后再发送"), nil
			}
			if state != "idle" {
				return *Err("无法确认原生 agy 会话是否空闲，未发送任务，请在终端确认后重试"), nil
			}
		}
		text := ""
		for _, part := range objs(p["input"]) {
			if part["type"] != "text" {
				return *Err("agy 当前只接收文本指令"), nil
			}
			text += str(part["text"])
		}
		if strings.TrimSpace(text) == "" {
			return *Err("指令不能为空"), nil
		}
		turnID := fmt.Sprintf("%s/%d", id, len(s.turns))
		t := acpObj{"id": turnID, "status": "inProgress", "items": []acpObj{{"id": turnID + "/user", "type": "userMessage", "content": []acpObj{{"type": "text", "text": text}}}}}
		s.turns = append(s.turns, t)
		s.busy = true
		s.meta["status"] = acpObj{"type": "active"}
		a.emit("thread/status/changed", acpObj{"threadId": id, "status": s.meta["status"]})
		a.emit("turn/started", acpObj{"threadId": id, "turn": t})
		go a.prompt(id, text, turnID)
		return RPC{Result: Raw(acpObj{"turn": t})}, nil
	case "turn/interrupt":
		if !s.busy {
			return *Err("没有正在执行的 agy 任务"), nil
		}
		if len(s.turns) == 0 || p["turnId"] != s.turns[len(s.turns)-1]["id"] {
			return *Err("任务已变化，请刷新"), nil
		}
		return RPC{Result: Raw(acpObj{})}, a.sessionWire(id).send(RPC{Method: "session/cancel", Params: Raw(acpObj{"sessionId": id})})
	default:
		return *Err("agy ACP 尚不支持此操作"), nil
	}
}
func acpPage(rows []acpObj, p acpObj) RPC {
	limit := 30
	if n, ok := p["limit"].(float64); ok && n > 0 && n <= 100 {
		limit = int(n)
	}
	offset := 0
	if c := str(p["cursor"]); c != "" {
		n, e := strconv.Atoi(c)
		if e != nil || n < 0 {
			return *Err("invalid cursor")
		}
		offset = n
	}
	if p["sortDirection"] == "desc" {
		for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
			rows[i], rows[j] = rows[j], rows[i]
		}
	}
	if offset > len(rows) {
		offset = len(rows)
	}
	end := offset + limit
	if end > len(rows) {
		end = len(rows)
	}
	var next any
	if end < len(rows) {
		next = strconv.Itoa(end)
	}
	return RPC{Result: Raw(acpObj{"data": rows[offset:end], "nextCursor": next})}
}
func (a *acpAdapter) prompt(id, text, turnID string) {
	a.mu.Lock()
	wire := a.sessionWire(id)
	a.mu.Unlock()
	r, e := wire.call(context.Background(), "session/prompt", acpObj{"sessionId": id, "prompt": []acpObj{{"type": "text", "text": text}}})
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[id]
	s.busy = false
	a.sessionState(s, agySessionOpen(a.presenceDir, id))
	a.emit("thread/status/changed", acpObj{"threadId": id, "status": s.meta["status"]})
	s.meta["updatedAt"] = time.Now().Unix()
	status := "completed"
	if e != nil || r.Error != nil {
		status = "failed"
	}
	if acpResult(r)["stopReason"] == "cancelled" {
		status = "interrupted"
	}
	a.finish(s, status)
	for key, request := range a.approvals {
		if request.threadID == id && request.turnID == str(s.turns[len(s.turns)-1]["id"]) {
			delete(a.approvals, key)
			a.emit("serverRequest/resolved", acpObj{"threadId": id, "requestId": request.id})
		}
	}
	t := s.turns[len(s.turns)-1]
	if status == "failed" {
		message := "agy 请求失败，请检查本机登录与网络"
		if r.Error != nil {
			message = r.Error.Message
		}
		t["error"] = acpObj{"message": message}
	}
	a.emit("turn/completed", acpObj{"threadId": id, "turn": t})
}
func (a *acpAdapter) onEvent(r RPC) { a.onWireEvent(a.wire, r) }
func (a *acpAdapter) onWireEvent(wire *acpWire, r RPC) {
	var p acpObj
	json.Unmarshal(r.Params, &p)
	id := str(p["sessionId"])
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[id]
	if r.Method == "session/request_permission" {
		if s == nil || len(s.turns) == 0 {
			_ = wire.send(RPC{ID: r.ID, Result: Raw(acpObj{"outcome": acpObj{"outcome": "cancelled"}})})
			return
		}
		options := objs(p["options"])
		nativeID := r.ID
		if wire == a.bypassWire && wire != nil {
			r.ID = Raw("agy-yolo:" + string(r.ID))
		}
		a.approvals[string(r.ID)] = acpApproval{wire: wire, nativeID: nativeID, id: r.ID, options: options, threadID: id, turnID: str(s.turns[len(s.turns)-1]["id"])}
		tool := obj(p["toolCall"])
		turn := s.turns[len(s.turns)-1]
		ev := RPC{ID: r.ID, Method: "item/commandExecution/requestApproval", Params: Raw(acpObj{"threadId": id, "turnId": turn["id"], "itemId": tool["toolCallId"], "reason": tool["title"], "command": tool["title"]})}
		select {
		case a.client.Events <- ev:
		default:
			a.close()
		}
		return
	}
	if len(r.ID) > 0 {
		_ = wire.send(RPC{ID: r.ID, Error: &RPCError{Code: -32601, Message: "Unsupported ACP client request"}})
		return
	}
	if r.Method != "session/update" || s == nil {
		return
	}
	u := obj(p["update"])
	kind := str(u["sessionUpdate"])
	if kind == "session_info_update" {
		if title := str(u["title"]); title != "" {
			s.meta["name"] = title
		}
		return
	}
	if kind == "config_option_update" {
		if s.settings == nil {
			s.settings = acpObj{}
		}
		s.settings["configOptions"] = u["configOptions"]
		return
	}
	if kind == "user_message_chunk" {
		if !s.loading {
			return
		} // The live user item is already recorded at submission.
		a.finish(s, "completed")
		turnID := fmt.Sprintf("%s/%d", id, len(s.turns))
		s.turns = append(s.turns, acpObj{"id": turnID, "status": "completed", "items": []acpObj{{"id": turnID + "/user", "type": "userMessage", "content": []acpObj{obj(u["content"])}}}})
		return
	}
	if len(s.turns) == 0 {
		return
	}
	t := s.turns[len(s.turns)-1]
	items := objs(t["items"])
	var it acpObj
	if kind == "agent_message_chunk" || kind == "agent_thought_chunk" {
		typ := "agentMessage"
		if kind == "agent_thought_chunk" {
			typ = "reasoning"
		}
		if len(items) > 0 && items[len(items)-1]["type"] == typ {
			it = items[len(items)-1]
		} else {
			it = acpObj{"id": fmt.Sprintf("%s/%d", t["id"], len(items)), "type": typ, "text": "", "phase": "commentary"}
			items = append(items, it)
		}
		chunk := str(obj(u["content"])["text"])
		if typ == "reasoning" {
			it["summary"] = []string{str(it["text"]) + chunk}
		}
		it["text"] = str(it["text"]) + chunk
	} else if kind == "tool_call" || kind == "tool_call_update" {
		toolID := str(u["toolCallId"])
		if toolID == "" {
			return
		}
		for _, v := range items {
			if v["id"] == toolID {
				it = v
				break
			}
		}
		if it == nil {
			it = acpObj{"id": toolID, "type": "commandExecution", "command": str(u["title"]), "status": "inProgress"}
			items = append(items, it)
		}
		if title := str(u["title"]); title != "" {
			it["command"] = title
		}
		switch u["status"] {
		case "completed":
			it["status"] = "completed"
		case "failed":
			it["status"] = "failed"
		}
		if content, ok := u["content"]; ok {
			parts := []string{}
			for _, c := range objs(content) {
				switch c["type"] {
				case "content":
					parts = append(parts, str(obj(c["content"])["text"]))
				case "diff":
					parts = append(parts, str(c["path"])+"\n"+str(c["newText"]))
				}
			}
			it["aggregatedOutput"] = strings.Join(parts, "\n")
		}
	} else {
		return
	}
	t["items"] = items
	if !s.loading {
		a.emit("item/completed", acpObj{"threadId": id, "turnId": t["id"], "item": it})
	}
}
func (a *acpAdapter) respond(id json.RawMessage, result json.RawMessage) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	request, ok := a.approvals[string(id)]
	if !ok {
		return errors.New("approval expired")
	}
	var p acpObj
	json.Unmarshal(result, &p)
	wanted := "reject_once"
	if p["decision"] == "accept" {
		wanted = "allow_once"
	}
	outcome := acpObj{"outcome": "cancelled"}
	if p["decision"] != "cancel" {
		for _, option := range request.options {
			if option["kind"] == wanted {
				outcome = acpObj{"outcome": "selected", "optionId": option["optionId"]}
				break
			}
		}
	}
	if err := request.wire.send(RPC{ID: request.nativeID, Result: Raw(acpObj{"outcome": outcome})}); err != nil {
		return err
	}
	delete(a.approvals, string(id))
	a.emit("serverRequest/resolved", acpObj{"threadId": request.threadID, "requestId": id})
	return nil
}

// Some agy builds serialize non-ASCII cwd segments as URI escapes. Preserve
// real literal-percent directories first; scope checks still resolve symlinks.
func acpProjectPath(raw string) string {
	if info, err := os.Stat(raw); err == nil && info.IsDir() {
		return raw
	}
	decoded, err := url.PathUnescape(raw)
	if err == nil {
		if info, err := os.Stat(decoded); err == nil && info.IsDir() {
			return decoded
		}
	}
	return raw
}
