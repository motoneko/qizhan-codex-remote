package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Secrets never appear in persisted links or request URLs. The browser exchanges
// a URL fragment for an HttpOnly cookie scoped to exactly one share.
type SessionShare struct {
	ID           string `json:"id"`
	Device       string `json:"device"`
	Thread       string `json:"thread"`
	Title        string `json:"title"`
	SecretHash   string `json:"secretHash,omitempty"`
	PasswordHash string `json:"passwordHash,omitempty"`
	Created      int64  `json:"created"`
	Expires      int64  `json:"expires"`
}
type ShareGuest struct {
	Share   string `json:"share"`
	Expires int64  `json:"expires"`
}

var sharePath = regexp.MustCompile(`^/agy/s/([a-f0-9]{32})/(.*)$`)
var shareSecret = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (r *Relay) shareValidLocked(id string) (SessionShare, bool) {
	s, ok := r.State.Shares[id]
	d := r.State.Devices[s.Device]
	return s, ok && s.Expires > r.now().Unix() && d != nil && !d.Revoked && d.Info.Provider == "agy"
}
func (r *Relay) guestShare(req *http.Request, id string) (SessionShare, string, bool) {
	c, err := req.Cookie("qizhan_share")
	if err != nil {
		return SessionShare{}, "", false
	}
	key := Hash(c.Value)
	r.mu.Lock()
	defer r.mu.Unlock()
	g, ok := r.State.ShareGuests[key]
	s, valid := r.shareValidLocked(id)
	return s, key, ok && valid && g.Share == id && g.Expires > r.now().Unix()
}
func (r *Relay) shareCall(ctx context.Context, device, method string, params any) (*RPC, int, error) {
	return r.dispatch(ctx, relayRequest{Device: device, Command: Token(), Tab: Token(), RPC: RPC{Method: method, Params: Raw(params)}}, false)
}
func (r *Relay) manageShares(w http.ResponseWriter, req *http.Request, control bool) {
	if req.Method == "GET" {
		r.mu.Lock()
		out := []SessionShare{}
		for id := range r.State.Shares {
			s, ok := r.shareValidLocked(id)
			if ok && s.Device == req.URL.Query().Get("device") && s.Thread == req.URL.Query().Get("thread") {
				s.SecretHash = ""
				s.PasswordHash = ""
				out = append(out, s)
			}
		}
		r.mu.Unlock()
		sort.Slice(out, func(i, j int) bool { return out[i].Created > out[j].Created })
		JSON(w, 200, out)
		return
	}
	if req.Method != "POST" && req.Method != "DELETE" {
		Fail(w, 405, "不支持的请求")
		return
	}
	if !control {
		Fail(w, 403, "请先解锁远程控制")
		return
	}
	var in struct {
		Device   string `json:"device"`
		Thread   string `json:"thread"`
		Hours    int64  `json:"hours"`
		ID       string `json:"id"`
		Password string `json:"password"`
	}
	if Decode(req, &in) != nil {
		Fail(w, 400, "参数无效")
		return
	}
	if req.Method == "DELETE" {
		r.mu.Lock()
		defer r.mu.Unlock()
		old, ok := r.State.Shares[in.ID]
		if !ok {
			Fail(w, 404, "分享不存在")
			return
		}
		delete(r.State.Shares, in.ID)
		delete(r.failures, "share-password:"+in.ID)
		if r.save() != nil {
			r.State.Shares[in.ID] = old
			Fail(w, 500, "无法保存撤销结果")
			return
		}
		JSON(w, 200, map[string]bool{"ok": true})
		return
	}
	if utf8.RuneCountInString(in.Password) < 8 || len(in.Password) > 512 {
		Fail(w, 400, "分享密码至少 8 个字符，最多 512 字节")
		return
	}
	if in.Hours < 1 || in.Hours > 720 || in.Thread == "" || len(in.Thread) > 256 {
		Fail(w, 400, "会话或有效期无效（1 小时至 30 天）")
		return
	}
	r.mu.Lock()
	d := r.State.Devices[in.Device]
	valid := d != nil && !d.Revoked && d.Info.Provider == "agy"
	r.mu.Unlock()
	if !valid {
		Fail(w, 400, "只能分享 agy 会话")
		return
	}
	result, code, err := r.shareCall(req.Context(), in.Device, "thread/read", map[string]any{"threadId": in.Thread})
	if err != nil {
		Fail(w, code, err.Error())
		return
	}
	var detail struct {
		Thread struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Ephemeral bool   `json:"ephemeral"`
		} `json:"thread"`
	}
	if result == nil || result.Error != nil || json.Unmarshal(result.Result, &detail) != nil || detail.Thread.ID != in.Thread || detail.Thread.Ephemeral {
		Fail(w, 400, "请先选择可读取的 agy 会话")
		return
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(Hash(in.Password)), 10)
	if err != nil {
		Fail(w, 500, "无法生成分享密码")
		return
	}
	secret := Token()
	s := SessionShare{ID: Token()[:32], Device: in.Device, Thread: in.Thread, Title: detail.Thread.Name, SecretHash: Hash(secret), PasswordHash: string(passwordHash), Created: r.now().Unix(), Expires: r.now().Unix() + in.Hours*3600}
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, old := range r.State.Shares {
		if old.Expires <= r.now().Unix() {
			delete(r.State.Shares, id)
			delete(r.failures, "share-password:"+id)
		}
	}
	if len(r.State.Shares) >= 256 {
		Fail(w, 409, "分享数量已达上限，请撤销旧链接")
		return
	}
	r.State.Shares[s.ID] = s
	if r.save() != nil {
		delete(r.State.Shares, s.ID)
		Fail(w, 500, "无法保存分享")
		return
	}
	s.SecretHash = ""
	s.PasswordHash = ""
	JSON(w, 200, map[string]any{"share": s, "url": r.origin + "/agy/s/" + s.ID + "/#" + secret})
}

func (r *Relay) sharedSession(w http.ResponseWriter, req *http.Request) {
	m := sharePath.FindStringSubmatch(req.URL.Path)
	if m == nil {
		http.NotFound(w, req)
		return
	}
	id, p := m[1], m[2]
	// Generic code contains no session metadata. It must load before redemption.
	if req.Method == "GET" && (p == "" || strings.HasPrefix(p, "assets/")) {
		name := "index.html"
		if p != "" {
			name = strings.TrimPrefix(p, "assets/")
			if !versionedAsset.MatchString(name) {
				http.NotFound(w, req)
				return
			}
			name = filepath.Join("assets", name)
		}
		http.ServeFile(w, req, filepath.Join(r.webDir, "share", name))
		return
	}
	if p == "api/join" && req.Method == "POST" {
		var in struct {
			Secret   string `json:"secret"`
			Password string `json:"password"`
		}
		if Decode(req, &in) != nil || !shareSecret.MatchString(in.Secret) || len(in.Password) > 512 {
			Fail(w, 403, "分享链接无效或已过期")
			return
		}
		// Global bounded limiter cannot be bypassed by arbitrary share IDs/IP headers.
		if r.limited("share-join", 120, 60) {
			Fail(w, 429, "访问过于频繁，请稍后重试")
			return
		}
		r.mu.Lock()
		s, ok := r.shareValidLocked(id)
		r.mu.Unlock()
		if !ok || !Equal(s.SecretHash, Hash(in.Secret)) {
			Fail(w, 403, "链接或密码无效，或分享已过期")
			return
		}
		if r.limited("share-password:"+id, 10, 300) {
			Fail(w, 429, "密码尝试过多，请 5 分钟后重试")
			return
		}
		if bcrypt.CompareHashAndPassword([]byte(s.PasswordHash), []byte(Hash(in.Password))) != nil {
			Fail(w, 403, "链接或密码无效，或分享已过期")
			return
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, ok := r.shareValidLocked(id); !ok {
			Fail(w, 403, "分享已失效")
			return
		}

		for k, g := range r.State.ShareGuests {
			if _, valid := r.shareValidLocked(g.Share); !valid || g.Expires <= r.now().Unix() {
				delete(r.State.ShareGuests, k)
			}
		}
		if len(r.State.ShareGuests) >= 4096 {
			Fail(w, 429, "访客数量已达上限")
			return
		}
		token := Token()
		key := Hash(token)
		r.State.ShareGuests[key] = ShareGuest{id, s.Expires}
		if r.save() != nil {
			delete(r.State.ShareGuests, key)
			Fail(w, 500, "无法保存访客授权")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "qizhan_share", Value: token, Path: "/agy/s/" + id + "/", HttpOnly: true, Secure: strings.HasPrefix(r.origin, "https:"), SameSite: http.SameSiteStrictMode, MaxAge: int(s.Expires - r.now().Unix())})
		JSON(w, 200, map[string]bool{"ok": true})
		return
	}
	s, guest, ok := r.guestShare(req, id)
	if !ok {
		Fail(w, 403, "分享链接无效或已过期")
		return
	}
	if p == "api/session" && req.Method == "GET" {
		r.mu.Lock()
		online := r.links[s.Device] != nil
		r.mu.Unlock()
		JSON(w, 200, map[string]any{"title": s.Title, "thread": s.Thread, "expires": s.Expires, "online": online})
		return
	}
	if p == "api/events" && req.Method == "GET" {
		cursor, _ := strconv.ParseInt(req.URL.Query().Get("after"), 10, 64)
		r.mu.Lock()
		defer r.mu.Unlock()
		out := []Event{}
		for _, ev := range r.events {
			if ev.Seq > cursor && ev.Device == s.Device && ev.RPC != nil && rpcThread(*ev.RPC) == s.Thread {
				copy := ev
				copy.Device = ""
				out = append(out, copy)
			}
		}
		gap := len(r.events) > 0 && cursor < r.events[0].Seq-1
		JSON(w, 200, map[string]any{"events": out, "cursor": r.seq, "resync": gap || cursor > r.seq})
		return
	}
	if p == "api/rpc" && req.Method == "POST" {
		if r.limited("share-rpc", 1200, 60) {
			Fail(w, 429, "操作过于频繁，请稍后重试")
			return
		}
		var in relayRequest
		if Decode(req, &in) != nil {
			Fail(w, 400, "请求无效")
			return
		}
		if err := validateShareRPC(in.RPC, s.Thread); err != nil {
			Fail(w, 403, err.Error())
			return
		}
		if in.RPC.Method == "bridge/respond" {
			state, code, err := r.shareCall(req.Context(), s.Device, "bridge/state", map[string]any{})
			if err != nil {
				Fail(w, code, err.Error())
				return
			}
			var data struct {
				Pending []RPC `json:"pending"`
			}
			var params struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			json.Unmarshal(in.RPC.Params, &params)
			owned := false
			if state != nil && state.Error == nil && json.Unmarshal(state.Result, &data) == nil {
				for _, request := range data.Pending {
					if rpcThread(request) == s.Thread && string(request.ID) == string(params.RequestID) {
						owned = true
					}
				}
			}
			if !owned {
				Fail(w, 409, "这项提问已处理或不属于分享会话，请同步")
				return
			}
		}
		if len(in.Command) < 16 || len(in.Command) > 100 || len(in.Tab) < 16 || len(in.Tab) > 100 {
			Fail(w, 400, "请求标识无效")
			return
		}
		in.Device = s.Device
		in.Command = Hash("share:" + guest + ":" + in.Command)
		in.Tab = Hash("share:" + guest + ":" + in.Tab)
		// Revalidate immediately before dispatch, including after approval lookups.
		if _, _, ok = r.guestShare(req, id); !ok {
			Fail(w, 403, "分享已撤销")
			return
		}
		result, code, err := r.dispatch(req.Context(), in, true)
		if _, _, ok = r.guestShare(req, id); !ok {
			Fail(w, 403, "分享已撤销")
			return
		}
		if err != nil {
			Fail(w, code, err.Error())
			return
		}
		if result == nil {
			Fail(w, 502, "设备响应无效")
			return
		}
		if in.RPC.Method == "bridge/state" && result.Error == nil {
			var data struct {
				Pending []RPC    `json:"pending"`
				Queue   []Queued `json:"queue"`
			}
			if json.Unmarshal(result.Result, &data) != nil {
				Fail(w, 502, "设备响应无效")
				return
			}
			pending := []RPC{}
			queue := []Queued{}
			for _, v := range data.Pending {
				if rpcThread(v) == s.Thread {
					pending = append(pending, v)
				}
			}
			for _, v := range data.Queue {
				if v.ThreadID == s.Thread {
					queue = append(queue, v)
				}
			}
			result = &RPC{Result: Raw(map[string]any{"pending": pending, "queue": queue})}
		}
		JSON(w, 200, result)
		return
	}
	http.NotFound(w, req)
}
func rpcThread(rpc RPC) string {
	var p struct {
		ThreadID string `json:"threadId"`
	}
	json.Unmarshal(rpc.Params, &p)
	return p.ThreadID
}

// Explicit fields prevent thread/resume from accepting cwd/path/config escapes.
func validateShareRPC(rpc RPC, thread string) error {
	fields := map[string]string{
		"bridge/state": "", "thread/read": "threadId", "thread/resume": "threadId",
		"thread/turns/list": "threadId cursor limit sortDirection itemsView", "thread/items/list": "threadId turnId cursor limit sortDirection",
		"bridge/questions": "threadId turnId cursor", "bridge/messages": "threadId turnId cursor after",
		"turn/start": "threadId input", "turn/steer": "threadId input expectedTurnId", "turn/interrupt": "threadId turnId",
		"bridge/queue/add": "threadId input waitForTurn", "bridge/queue/remove": "threadId id", "bridge/respond": "requestId result",
		"thread/settings/update": "threadId model effort serviceTier", "turn/settings/update": "threadId turnId model effort serviceTier", "thread/compact/start": "threadId",
	}
	allowed, ok := fields[rpc.Method]
	if !ok {
		return fmt.Errorf("此操作不属于分享会话")
	}
	var p map[string]json.RawMessage
	if json.Unmarshal(rpc.Params, &p) != nil || p == nil {
		return fmt.Errorf("参数无效")
	}
	for key := range p {
		if !strings.Contains(" "+allowed+" ", " "+key+" ") {
			return fmt.Errorf("不允许的分享参数")
		}
	}
	if strings.Contains(allowed, "threadId") && rpcThread(rpc) != thread {
		return fmt.Errorf("只能操作分享的会话")
	}
	return ValidateRPC(rpc)
}
