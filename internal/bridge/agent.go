package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gorilla/websocket"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type AgentConfig struct {
	Provider       string   `json:"provider,omitempty"`
	AgyBinary      string   `json:"agyBinary,omitempty"`
	Relay          string   `json:"relay"`
	ID             string   `json:"id"`
	Token          string   `json:"token"`
	Name           string   `json:"name"`
	Endpoint       string   `json:"endpoint"`
	EndpointFile   string   `json:"endpointFile,omitempty"`
	LocalTokenFile string   `json:"localTokenFile,omitempty"`
	Projects       []string `json:"projects"`
	Journal        string   `json:"journal"`
}
type Agent struct {
	workspaces       workspaceTasks
	cfg              AgentConfig
	mu               sync.Mutex
	client           *Client
	relay            *Socket
	pending          map[string]RPC
	permissionEpoch  map[string]uint64
	permissions      map[string]map[string]any
	speeds           map[string]json.RawMessage
	answeredRequests map[string]bool
	seen             map[string]string
	cache            map[string]RPC
	order            []string
	cacheBytes       int
	ready            bool
	diagnostic       string
	cmdMu            sync.Mutex
	scope            map[string]scopeEntry
	queue            []Queued
	catalogs         map[string]*projectCatalog
	events           chan RPC
}

func NewAgent(cfg AgentConfig) (*Agent, error) {
	if cfg.Provider != "" && cfg.Provider != "codex" && cfg.Provider != "agy" {
		return nil, errors.New("unsupported backend provider")
	}
	u, e := url.Parse(cfg.Relay)
	if e != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || (u.Scheme != "https" && (u.Scheme != "http" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost"))) {
		return nil, errors.New("relay must be an HTTPS origin")
	}
	if len(cfg.Projects) == 0 || len(cfg.Token) < 32 || cfg.ID == "" || cfg.Journal == "" {
		return nil, errors.New("incomplete agent configuration")
	}
	for i, p := range cfg.Projects {
		abs, e := filepath.Abs(p)
		if e != nil {
			return nil, e
		}
		real, e := filepath.EvalSymlinks(abs)
		if e != nil {
			return nil, e
		}
		cfg.Projects[i] = real
	}
	a := &Agent{cfg: cfg, pending: map[string]RPC{}, scope: map[string]scopeEntry{}, seen: map[string]string{}, cache: map[string]RPC{}, events: make(chan RPC, 512)}
	if b, e := ReadPrivate(cfg.Journal); e == nil {
		if e = json.Unmarshal(b, &a.seen); e != nil {
			return nil, e
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	if b, e := ReadPrivate(cfg.Journal + ".queue"); e == nil {
		if e = json.Unmarshal(b, &a.queue); e != nil {
			return nil, e
		}
		for i := range a.queue {
			if a.queue[i].Status == "queued" || a.queue[i].Status == "submitting" {
				a.queue[i].Status = "paused after restart"
			}
		}
	}
	return a, nil
}
func (a *Agent) info() Info {
	a.mu.Lock()
	defer a.mu.Unlock()
	caps := []string{"interactive-settings", "conversation-sync", "room-repository", "async-review-workspaces", "inline-review-comments", "new-session-full-access", "session-controls"}
	if a.cfg.Provider == "agy" {
		caps = []string{"agy-acp", "room-repository", "async-review-workspaces", "inline-review-comments", "native-session-presence", "native-session-status", "new-session-full-access", "session-controls"}
	}
	return Info{Provider: a.cfg.Provider, Name: a.cfg.Name, Platform: runtime.GOOS, Version: "0.6.0", Projects: a.cfg.Projects, Ready: a.ready, Diagnostic: a.diagnostic, Capabilities: caps}
}
func (a *Agent) inScope(path string) bool {
	if path == "" {
		return false
	}
	abs, e := filepath.Abs(path)
	if e != nil {
		return false
	}
	real, e := filepath.EvalSymlinks(abs)
	if e != nil {
		return false
	}
	for _, root := range a.cfg.Projects {
		rel, e := filepath.Rel(root, real)
		if e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return true
		}
		// WSL's Windows mounts can resolve differently cased paths to the same
		// directory while filepath.Rel still compares them case-sensitively.
		// Compare filesystem identities, never lowercase paths on Linux: distinct
		// case-sensitive siblings and symlink escapes must remain out of scope.
		rootInfo, err := os.Stat(root)
		if err != nil {
			continue
		}
		for parent := real; ; parent = filepath.Dir(parent) {
			info, err := os.Stat(parent)
			if err == nil && os.SameFile(rootInfo, info) {
				return true
			}
			if filepath.Dir(parent) == parent {
				break
			}
		}
	}
	return false
}
func (a *Agent) Run(ctx context.Context) {
	go a.codexLoop(ctx)
	delay := time.Second
	for ctx.Err() == nil {
		e := a.relayOnce(ctx)
		if e == nil {
			delay = time.Second
		} else if delay < 30*time.Second {
			delay *= 2
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
func (a *Agent) codexLoop(ctx context.Context) {
	for ctx.Err() == nil {
		endpoint := a.cfg.Endpoint
		token := ""
		if a.cfg.EndpointFile != "" {
			var ep struct {
				Endpoint string `json:"endpoint"`
				Token    string `json:"token"`
			}
			if b, e := ReadPrivate(a.cfg.EndpointFile); e == nil && json.Unmarshal(b, &ep) == nil {
				endpoint = ep.Endpoint
				token = ep.Token
			}
		}
		if a.cfg.LocalTokenFile != "" {
			b, _ := ReadPrivate(a.cfg.LocalTokenFile)
			token = strings.TrimSpace(string(b))
		}
		conctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		var c *Client
		var e error
		if a.cfg.Provider == "agy" {
			binary := a.cfg.AgyBinary
			if binary == "" {
				binary = "agy"
			}
			c, e = connectACP(conctx, binary, a.cfg.Journal+".unrestricted-sessions")
		} else {
			c, e = Connect(conctx, endpoint, token)
		}
		cancel()
		if e == nil {
			a.mu.Lock()
			a.client = c
			a.ready = true
			a.diagnostic = ""
			a.pending = map[string]RPC{}
			a.speeds = map[string]json.RawMessage{}
			a.permissions = map[string]map[string]any{}
			a.answeredRequests = map[string]bool{}
			a.mu.Unlock()
			a.sendInfo()
		loop:
			for {
				select {
				case <-ctx.Done():
					c.Close()
					break loop
				case <-c.Done:
					break loop
				case ev, ok := <-c.Events:
					if !ok {
						break loop
					}
					a.onEvent(ev)
				}
			}
		}
		a.mu.Lock()
		a.client = nil
		a.ready = false
		a.diagnostic = "无法连接原 Codex 实例，请检查本机端点；不会自动启动替代会话"
		if a.cfg.Provider == "agy" {
			a.diagnostic = "无法启动 agy ACP，请检查本机 agy 路径与登录状态"
		}
		a.pending = map[string]RPC{}
		a.speeds = map[string]json.RawMessage{}
		a.permissions = map[string]map[string]any{}
		a.answeredRequests = map[string]bool{}
		a.mu.Unlock()
		a.sendInfo()
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}
func (a *Agent) sendInfo() {
	a.mu.Lock()
	s := a.relay
	a.mu.Unlock()
	if s != nil {
		s.writeSnapshot(func() any {
			info := a.info()
			return Envelope{Kind: "hello", Info: &info}
		})
	}
}
func (a *Agent) onEvent(ev RPC) {
	if ev.Method == "turn/completed" {
		go a.advanceQueue(ev)
	}
	ev, resolved := a.reconcileRequests(ev)
	a.mu.Lock()
	c := a.client
	a.mu.Unlock()
	// Do not disclose events for projects not explicitly shared by the local owner.
	var p struct {
		ThreadID string `json:"threadId"`
		Thread   struct {
			ID  string `json:"id"`
			Cwd string `json:"cwd"`
		} `json:"thread"`
	}
	json.Unmarshal(ev.Params, &p)
	id := p.ThreadID
	if id == "" {
		id = p.Thread.ID
	}
	if id == "" {
		return
	}
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if !a.threadAllowed(ctx, c, id) {
		return
	}
	if ev.Method == "thread/settings/updated" {
		var settings struct {
			Settings map[string]json.RawMessage `json:"threadSettings"`
		}
		if json.Unmarshal(ev.Params, &settings) == nil {
			a.rememberSpeed(id, settings.Settings)
			var fields map[string]any
			json.Unmarshal(Raw(settings.Settings), &fields)
			a.rememberPermissions(id, fields)
		}
	}
	a.mu.Lock()
	s := a.relay
	a.mu.Unlock()
	if s != nil {
		for _, event := range resolved {
			s.Write(Envelope{Kind: "event", RPC: &event})
		}
		s.Write(Envelope{Kind: "event", RPC: &ev})
	}
}
func (a *Agent) relayOnce(ctx context.Context) error {
	u, _ := url.Parse(a.cfg.Relay)
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	u.Path = "/codex/agent/connect"
	q := u.Query()
	q.Set("id", a.cfg.ID)
	u.RawQuery = q.Encode()
	h := http.Header{"Authorization": []string{"Bearer " + a.cfg.Token}}
	c, _, e := websocket.DefaultDialer.DialContext(ctx, u.String(), h)
	if e != nil {
		return e
	}
	defer c.Close()
	c.SetReadLimit(MaxMessage)
	s := &Socket{C: c}
	a.mu.Lock()
	a.relay = s
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		if a.relay == s {
			a.relay = nil
		}
		a.mu.Unlock()
	}()
	a.sendInfo()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				c.Close()
				return
			case <-stop:
				return
			case <-t.C:
				if s.Write(Envelope{Kind: "heartbeat"}) != nil {
					c.Close()
					return
				}
			}
		}
	}()
	slots := make(chan struct{}, 8)
	for {
		var m Envelope
		if c.ReadJSON(&m) != nil {
			return errors.New("relay disconnected")
		}
		if m.Kind != "request" || m.RPC == nil {
			continue
		}
		select {
		case slots <- struct{}{}:
		default:
			s.Write(Envelope{Kind: "result", ID: m.ID, RPC: Err("本机请求队列已满")})
			continue
		}
		go func(m Envelope) {
			defer func() { <-slots }()
			r := a.Handle(ctx, m.ID, *m.RPC)
			s.Write(Envelope{Kind: "result", ID: m.ID, RPC: &r})
		}(m)
	}
}
func (a *Agent) threadAllowed(ctx context.Context, c *Client, id string) bool {
	a.mu.Lock()
	entry, ok := a.scope[id]
	a.mu.Unlock()
	if ok && time.Since(entry.at) < 5*time.Second {
		return entry.allowed
	}
	r, e := c.Call(ctx, "thread/read", map[string]any{"threadId": id})
	if e != nil || r.Error != nil {
		return false
	}
	var v struct {
		Thread struct {
			Cwd string `json:"cwd"`
		} `json:"thread"`
	}
	allowed := json.Unmarshal(r.Result, &v) == nil && v.Thread.Cwd != "" && a.inScope(v.Thread.Cwd)
	a.mu.Lock()
	if len(a.scope) > 512 {
		a.scope = map[string]scopeEntry{}
	}
	a.scope[id] = scopeEntry{allowed, time.Now()}
	a.mu.Unlock()
	return allowed
}
func (a *Agent) Handle(ctx context.Context, id string, rpc RPC) RPC {
	if rpc.Method == "bridge/workspace/start" || rpc.Method == "bridge/workspace/status" {
		return a.workspaceOperation(id, rpc, func(ctx context.Context, p map[string]any) RPC { return a.workspaceCall(ctx, p, true) })
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	a.cmdMu.Lock()
	defer a.cmdMu.Unlock()
	if ctx.Err() != nil {
		return *Err("请求已超时，未提交给 Codex")
	}
	if e := ValidateRPC(rpc); e != nil {
		return *Err(e.Error())
	}
	a.mu.Lock()
	c := a.client
	cached, ok := a.cache[id]
	seen := a.seen[id]
	a.mu.Unlock()
	if seen != "" && seen != Hash(string(Raw(rpc))) {
		return *Err("指令编号不能用于不同的操作")
	}
	if ok {
		return cached
	}
	if seen != "" {
		if rpc.Method == "thread/start" || rpc.Method == "bridge/workspace/prepare" {
			var params map[string]any
			json.Unmarshal(rpc.Params, &params)
			if a.inScope(str(params["cwd"])) {
				if data, err := ReadPrivate(filepath.Join(a.cfg.Journal+".results", Hash(id)+".json")); err == nil {
					var saved RPC
					if json.Unmarshal(data, &saved) == nil && saved.Error == nil && len(saved.Result) > 0 {
						return saved
					}
				}
			}
		}
		return *Err("该操作已提交过；请同步会话确认结果，不能重复执行")
	}
	if c == nil {
		return *Err("原 Codex 实例未连接")
	}
	var p map[string]any
	if json.Unmarshal(rpc.Params, &p) != nil {
		return *Err("invalid parameters")
	}
	if rpc.Method == "bridge/projects" {
		return a.projectDirectories(ctx, c, p, time.Now())
	}
	if rpc.Method == "bridge/project/threads" {
		r := a.projectThreads(p, time.Now())
		if c.acp != nil && r.Error == nil {
			// Directory snapshots keep pagination stable, but native execution
			// state must be current when a lazy page is opened.
			var page acpObj
			json.Unmarshal(r.Result, &page)
			c.acp.mu.Lock()
			for _, row := range objs(page["data"]) {
				id := str(row["id"])
				if s := c.acp.sessions[id]; s != nil {
					c.acp.sessionState(s, agySessionOpen(c.acp.presenceDir, id))
					for _, field := range []string{"status", "opened", "openSource"} {
						row[field] = s.meta[field]
					}
				}
			}
			r.Result = Raw(page)
			c.acp.mu.Unlock()
		}
		return r
	}
	if rpc.Method == "bridge/state" {
		a.mu.Lock()
		reqs := []RPC{}
		for key, v := range a.pending {
			if a.answeredRequests[key] {
				continue
			}
			reqs = append(reqs, v)
		}
		a.mu.Unlock()
		safe := []RPC{}
		for _, v := range reqs {
			var vp struct {
				ThreadID string `json:"threadId"`
			}
			json.Unmarshal(v.Params, &vp)
			if a.threadAllowed(ctx, c, vp.ThreadID) {
				safe = append(safe, v)
			}
		}
		return RPC{Result: Raw(map[string]any{"pending": safe, "info": a.info(), "queue": a.queueSnapshot()})}
	}
	if tid, _ := p["threadId"].(string); tid != "" && !a.threadAllowed(ctx, c, tid) {
		return *Err("会话不在本机允许的项目范围内")
	}
	if rpc.Method == "bridge/questions" {
		return a.questionHistory(ctx, c, p)
	}
	if rpc.Method == "bridge/messages" {
		return a.conversationHistory(ctx, c, p)
	}
	if cwd, ok := p["cwd"].(string); ok && !a.inScope(cwd) {
		return *Err("项目目录未授权")
	}
	if rpc.Method == "thread/start" {
		cwd, _ := p["cwd"].(string)
		if cwd == "" || !a.inScope(cwd) {
			return *Err("请选择本机允许的项目目录")
		}
		if c.acp == nil {
			mode := str(p["approvalMode"])
			if mode == "" {
				mode = "yolo"
			}
			approval, sandbox, valid := codexPreset(mode)
			if !valid {
				return *Err("此审批模式不适用于 Codex")
			}
			p["approvalPolicy"] = approval
			p["sandbox"] = map[string]string{"dangerFullAccess": "danger-full-access", "readOnly": "read-only", "workspaceWrite": "workspace-write"}[str(sandbox["type"])]
			delete(p, "approvalMode")
		}
	}
	if rpc.Method == "thread/read" {
		p["includeTurns"] = false
	}
	if rpc.Method == "thread/list" || rpc.Method == "thread/turns/list" || rpc.Method == "thread/items/list" {
		if limit, ok := p["limit"].(float64); !ok || limit > 30 || limit < 1 {
			p["limit"] = 30
		}
	}
	if rpc.Method == "thread/resume" || rpc.Method == "thread/fork" {
		p["excludeTurns"] = true
	}
	if rpc.Method == "turn/start" || rpc.Method == "turn/steer" {
		p["clientUserMessageId"] = id
	}
	write := WriteMethods[rpc.Method]
	if write {
		a.mu.Lock()
		if len(a.seen) >= 100000 {
			a.mu.Unlock()
			return *Err("指令日志达到安全上限，需要本机维护")
		}
		a.seen[id] = Hash(string(Raw(rpc)))
		b, _ := json.Marshal(a.seen)
		e := WritePrivate(a.cfg.Journal, b)
		if e != nil {
			delete(a.seen, id)
		}
		a.mu.Unlock()
		if e != nil {
			return *Err("无法持久化指令标识，已拒绝执行")
		}
	}
	var out RPC
	var e error
	if strings.HasPrefix(rpc.Method, "bridge/session/settings/") {
		out = a.sessionControls(ctx, c, rpc.Method, p)
	} else if strings.HasPrefix(rpc.Method, "bridge/repo/") {
		out = a.repositoryCall(ctx, rpc.Method, p)
	} else if strings.HasPrefix(rpc.Method, "bridge/workspace/") {
		out = a.workspaceCall(ctx, p, rpc.Method == "bridge/workspace/prepare")
	} else if strings.HasPrefix(rpc.Method, "bridge/queue/") {
		out = a.queueCommand(ctx, c, id, rpc.Method, p)
	} else if rpc.Method == "bridge/respond" {
		out = a.respond(ctx, c, p)
	} else {
		out, e = c.Call(ctx, rpc.Method, p)
		if rpc.Method == "thread/resume" {
			for n := 0; n < 30 && e == nil && out.Error != nil && (strings.Contains(out.Error.Message, "rollout") && (strings.Contains(out.Error.Message, "empty") || strings.Contains(out.Error.Message, "no rollout found"))); n++ {
				select {
				case <-ctx.Done():
					e = ctx.Err()
				case <-time.After(100 * time.Millisecond):
					out, e = c.Call(ctx, rpc.Method, p)
				}
			}
		}
		if e != nil {
			out = *Err("Codex 响应中断，请同步状态确认结果")
		}
	}
	if out.Error == nil && (rpc.Method == "thread/list" || rpc.Method == "thread/loaded/list") {
		var obj map[string]json.RawMessage
		json.Unmarshal(out.Result, &obj)
		var rows []json.RawMessage
		json.Unmarshal(obj["data"], &rows)
		filtered := []json.RawMessage{}
		for _, row := range rows {
			if rpc.Method == "thread/list" {
				var t struct {
					Cwd string `json:"cwd"`
				}
				json.Unmarshal(row, &t)
				if a.inScope(t.Cwd) {
					filtered = append(filtered, row)
				}
			} else {
				var tid string
				json.Unmarshal(row, &tid)
				if a.threadAllowed(ctx, c, tid) {
					filtered = append(filtered, row)
				}
			}
		}
		obj["data"] = Raw(filtered)
		out.Result = Raw(obj)
	}
	if out.Error == nil && (rpc.Method == "thread/read" || rpc.Method == "thread/resume" || rpc.Method == "thread/start" || rpc.Method == "thread/fork" || rpc.Method == "thread/settings/update") {
		a.captureSettings(rpc.Method, p, &out)
	}
	out.ID = nil
	if out.Error == nil && (rpc.Method == "thread/start" || rpc.Method == "bridge/workspace/prepare") {
		// Small allocation receipts survive relay/agent restarts. Never persist
		// user prompts, history, repository credentials or arbitrary tool output.
		data := Raw(out)
		if len(data) <= 128<<10 {
			if err := WritePrivate(filepath.Join(a.cfg.Journal+".results", Hash(id)+".json"), data); err != nil {
				return *Err("分配已执行，但结果持久化失败；请核对状态")
			}
		}
	}
	if write {
		a.mu.Lock()
		a.cache[id] = out
		a.cacheBytes += len(Raw(out))
		a.order = append(a.order, id)
		for len(a.order) > 64 || a.cacheBytes > 4<<20 {
			a.cacheBytes -= len(Raw(a.cache[a.order[0]]))
			delete(a.cache, a.order[0])
			a.order = a.order[1:]
		}
		a.mu.Unlock()
	}
	return out
}

type scopeEntry struct {
	allowed bool
	at      time.Time
}

var ApprovalMethods = map[string]bool{"item/commandExecution/requestApproval": true, "item/fileChange/requestApproval": true, "item/tool/requestUserInput": true, "item/permissions/requestApproval": true, "mcpServer/elicitation/request": true}

func (a *Agent) respond(ctx context.Context, c *Client, p map[string]any) RPC {
	requestID := Raw(p["requestId"])
	a.mu.Lock()
	pending, ok := a.pending[string(requestID)]
	submitted := a.answeredRequests[string(requestID)]
	a.mu.Unlock()
	if !ok || submitted {
		return *Err("审批已处理或失效，请刷新状态")
	}
	var params map[string]any
	json.Unmarshal(pending.Params, &params)
	tid, _ := params["threadId"].(string)
	if !a.threadAllowed(ctx, c, tid) {
		return *Err("会话未授权")
	}
	result, ok := p["result"].(map[string]any)
	if !ok {
		return *Err("审批响应格式错误")
	}
	switch pending.Method {
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		d, _ := result["decision"].(string)
		if d != "accept" && d != "decline" && d != "cancel" {
			return *Err("仅允许本次批准、拒绝或取消")
		}
		result = map[string]any{"decision": d}
	case "item/permissions/requestApproval":
		// Grant only the exact requested permission subset, for this turn.
		if result["allow"] == true {
			result = map[string]any{"permissions": params["permissions"], "scope": "turn"}
		} else {
			result = map[string]any{"permissions": map[string]any{}, "scope": "turn"}
		}
	case "item/tool/requestUserInput":
		if err := validateQuestionAnswers(params, result); err != nil {
			return *Err(err.Error())
		}
		result = map[string]any{"answers": result["answers"]}
	case "mcpServer/elicitation/request":
		if result["action"] != "accept" && result["action"] != "decline" && result["action"] != "cancel" {
			return *Err("响应格式错误")
		}
	default:
		return *Err("请在本机处理此请求")
	}
	if c.Respond(requestID, Raw(result)) != nil {
		return *Err("发送失败，请重新同步审批状态")
	}
	a.mu.Lock()
	if a.answeredRequests == nil {
		a.answeredRequests = map[string]bool{}
	}
	if _, exists := a.pending[string(requestID)]; exists {
		a.answeredRequests[string(requestID)] = true
	}
	a.mu.Unlock()
	return RPC{Result: Raw(map[string]bool{"submitted": true})}
}
func Enroll(ctx context.Context, relay, code string, cfg *AgentConfig) error {
	if !ValidOrigin(relay) || len(code) != 64 {
		return errors.New("valid HTTPS relay and pairing code required")
	}
	b := strings.NewReader(string(Raw(map[string]any{"code": code, "info": Info{Name: cfg.Name, Platform: runtime.GOOS, Version: "0.1.0", Projects: cfg.Projects}})))
	req, e := http.NewRequestWithContext(ctx, "POST", relay+"/codex/agent/enroll", b)
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		return e
	}
	var result struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	if e = ReadLimited(resp, &result); e != nil {
		return e
	}
	if result.ID == "" || len(result.Token) < 32 {
		return fmt.Errorf("invalid enrollment response")
	}
	cfg.ID = result.ID
	cfg.Token = result.Token
	cfg.Relay = relay
	return nil
}
