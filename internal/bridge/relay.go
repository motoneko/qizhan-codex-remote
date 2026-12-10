package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/gorilla/websocket"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Device struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	TokenHash string `json:"tokenHash,omitempty"`
	Info      Info   `json:"info"`
	LastSeen  int64  `json:"lastSeen"`
	Revoked   bool   `json:"revoked"`
}
type Event struct {
	Seq    int64  `json:"seq"`
	Device string `json:"device"`
	RPC    *RPC   `json:"rpc,omitempty"`
	Kind   string `json:"kind"`
}
type link struct {
	socket  *Socket
	pending map[string]chan Envelope
}
type grant struct {
	Session string `json:"session"`
	Expires int64  `json:"expires"`
}

const controlLifetime = 7 * 24 * time.Hour

type pairing struct {
	Hash         string
	Name         string
	Expires      int64
	Installation string
}
type lease struct {
	Tab     string
	Expires int64
}
type State struct {
	Shares        map[string]SessionShare         `json:"sessionShares,omitempty"`
	ShareGuests   map[string]ShareGuest           `json:"shareGuests,omitempty"`
	ControlGrants map[string]grant                `json:"controlGrants,omitempty"`
	Subscriptions map[string]webpush.Subscription `json:"subscriptions,omitempty"`
	Devices       map[string]*Device              `json:"devices"`
	LastTOTP      int64                           `json:"lastTOTP"`
}
type Relay struct {
	downloadMu                               sync.Mutex
	installations                            map[string]installation
	DownloadDir                              string
	mu                                       sync.Mutex
	State                                    State
	links                                    map[string]*link
	grants                                   map[string]grant
	pairs                                    map[string]pairing
	leases                                   map[string]lease
	events                                   []Event
	seq                                      int64
	eventBytes                               int
	failures                                 map[string][]int64
	stateFile, origin, gateway, totp, webDir string
	now                                      func() time.Time
}

func NewRelay(stateFile, origin, gateway, totp, webDir string) (*Relay, error) {
	if !ValidOrigin(origin) || len(gateway) < 32 || TOTP(totp, time.Now().Unix()/30) == "" {
		return nil, fmt.Errorf("gateway key and valid TOTP secret required")
	}
	r := &Relay{State: State{Devices: map[string]*Device{}}, links: map[string]*link{}, grants: map[string]grant{}, pairs: map[string]pairing{}, leases: map[string]lease{}, failures: map[string][]int64{}, stateFile: stateFile, origin: origin, gateway: gateway, totp: totp, webDir: webDir, now: time.Now}
	if b, e := os.ReadFile(stateFile); e == nil {
		if e = json.Unmarshal(b, &r.State); e != nil {
			return nil, e
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	if r.State.Devices == nil {
		r.State.Devices = map[string]*Device{}
	}
	if r.State.ControlGrants == nil {
		r.State.ControlGrants = map[string]grant{}
	}
	if r.State.Shares == nil {
		r.State.Shares = map[string]SessionShare{}
	}
	if r.State.ShareGuests == nil {
		r.State.ShareGuests = map[string]ShareGuest{}
	}
	r.grants = r.State.ControlGrants
	return r, nil
}
func (r *Relay) save() error {
	b, e := json.Marshal(r.State)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(r.stateFile), 0700); e != nil {
		return e
	}
	tmp := r.stateFile + ".tmp"
	if e = os.WriteFile(tmp, b, 0600); e != nil {
		return e
	}
	return os.Rename(tmp, r.stateFile)
}
func (r *Relay) emit(device, kind string, rpc *RPC) {
	r.seq++
	ev := Event{r.seq, device, rpc, kind}
	n := len(Raw(ev))
	if n > MaxMessage/2 {
		return
	}
	r.events = append(r.events, ev)
	r.eventBytes += n
	for len(r.events) > 512 || r.eventBytes > MaxMessage {
		r.eventBytes -= len(Raw(r.events[0]))
		r.events = r.events[1:]
	}
}
func GatewaySignature(key, ts, session, method, path string) string {
	return MAC(key, ts+"\n"+session+"\n"+method+"\n"+path)
}
func (r *Relay) session(req *http.Request) string {
	ts := req.Header.Get("X-Qizhan-Time")
	n, e := strconv.ParseInt(ts, 10, 64)
	if e != nil || n < r.now().Unix()-30 || n > r.now().Unix()+5 {
		return ""
	}
	s := req.Header.Get("X-Qizhan-Session")
	if len(s) != 64 {
		return ""
	}
	if !Equal(req.Header.Get("X-Qizhan-Signature"), GatewaySignature(r.gateway, ts, s, req.Method, req.URL.RequestURI())) {
		return ""
	}
	return s
}
func (r *Relay) control(req *http.Request, session string) bool {
	return r.controlExpires(req, session) > 0
}
func (r *Relay) controlExpires(req *http.Request, session string) int64 {
	c, e := req.Cookie("qizhan_control")
	if e != nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	g, ok := r.grants[Hash(c.Value)]
	if ok && g.Session == session && g.Expires > r.now().Unix() {
		return g.Expires
	}
	return 0
}
func (r *Relay) limited(key string, limit int, window int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now().Unix()
	a := r.failures[key]
	b := a[:0]
	for _, t := range a {
		if t > now-window {
			b = append(b, t)
		}
	}
	r.failures[key] = b
	if len(b) >= limit {
		return true
	}
	r.failures[key] = append(b, now)
	return false
}
func (r *Relay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data: blob:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	req.Body = http.MaxBytesReader(w, req.Body, MaxMessage)
	p := strings.TrimPrefix(req.URL.Path, "/codex")
	if p == "/healthz" && req.Method == "GET" {
		JSON(w, 200, map[string]bool{"ok": true})
		return
	}
	if p == "/agent/connect" {
		r.agentConnect(w, req)
		return
	}
	if p == "/agent/enroll" && req.Method == "POST" {
		r.enroll(w, req)
		return
	}
	session := r.session(req)
	if session == "" {
		Fail(w, 401, "请先登录栖站")
		return
	}
	if req.Method != "GET" && req.Method != "HEAD" && req.Header.Get("Origin") != r.origin {
		Fail(w, 403, "请求来源不匹配")
		return
	}
	if strings.HasPrefix(req.URL.Path, "/agy/s/") {
		r.sharedSession(w, req)
		return
	}
	if session == Hash("agy-share-gateway") {
		Fail(w, 403, "分享范围无效")
		return
	}
	control := r.control(req, session)
	if p == "/api/shares" {
		r.manageShares(w, req, control)
		return
	}
	if p == "/api/session" && req.Method == "GET" {
		JSON(w, 200, map[string]any{"control": control, "controlExpiresAt": r.controlExpires(req, session), "pushKey": os.Getenv("QIZHAN_VAPID_PUBLIC")})
		return
	}
	if p == "/api/unlock" && req.Method == "POST" {
		r.unlock(w, req, session)
		return
	}
	if p == "/api/push" && req.Method == "POST" {
		r.subscribe(w, req)
		return
	}
	if p == "/api/lock" && req.Method == "POST" {
		if c, e := req.Cookie("qizhan_control"); e == nil {
			r.mu.Lock()
			key := Hash(c.Value)
			if previous, ok := r.grants[key]; ok && previous.Session == session {
				delete(r.grants, key)
				if r.save() != nil {
					r.grants[key] = previous
					r.mu.Unlock()
					Fail(w, 500, "无法保存锁定状态，请重试")
					return
				}
			}
			r.mu.Unlock()
		}
		http.SetCookie(w, &http.Cookie{Name: "qizhan_control", Value: "", Path: "/codex/", MaxAge: -1, HttpOnly: true, Secure: strings.HasPrefix(r.origin, "https:"), SameSite: http.SameSiteStrictMode})
		JSON(w, 200, map[string]bool{"ok": true})
		return
	}
	if p == "/api/devices" && req.Method == "GET" {
		r.mu.Lock()
		list := []any{}
		for _, d := range r.State.Devices {
			if d.Revoked {
				continue
			}
			copy := *d
			copy.TokenHash = ""
			list = append(list, map[string]any{"device": copy, "online": r.links[d.ID] != nil})
		}
		r.mu.Unlock()
		JSON(w, 200, list)
		return
	}
	if p == "/api/events" && req.Method == "GET" {
		cursor, _ := strconv.ParseInt(req.URL.Query().Get("after"), 10, 64)
		device := req.URL.Query().Get("device")
		r.mu.Lock()
		out := []Event{}
		gap := len(r.events) > 0 && cursor < r.events[0].Seq-1
		for _, e := range r.events {
			if e.Seq > cursor && (device == "" || device == e.Device) {
				out = append(out, e)
			}
		}
		seq := r.seq
		r.mu.Unlock()
		JSON(w, 200, map[string]any{"events": out, "cursor": seq, "resync": gap || cursor > seq})
		return
	}
	if p == "/api/rpc" && req.Method == "POST" {
		r.rpc(w, req, control)
		return
	}
	if r.onboarding(w, req, p, session, control) {
		return
	}
	if p == "/api/pair" && req.Method == "POST" && control {
		var in struct {
			Name string `json:"name"`
		}
		if Decode(req, &in) != nil || len(in.Name) == 0 || len(in.Name) > 80 {
			Fail(w, 400, "设备名称无效")
			return
		}
		code := Token()
		r.mu.Lock()
		for k, v := range r.pairs {
			if v.Expires < r.now().Unix() {
				delete(r.pairs, k)
			}
		}
		if len(r.pairs) >= 8 {
			r.mu.Unlock()
			Fail(w, 429, "待配对设备过多")
			return
		}
		r.pairs[Hash(code)] = pairing{Hash: Hash(code), Name: in.Name, Expires: r.now().Add(5 * time.Minute).Unix()}
		r.mu.Unlock()
		JSON(w, 200, map[string]any{"code": code, "expiresIn": 300})
		return
	}
	if p == "/api/revoke" && req.Method == "POST" && control {
		var in struct {
			Device string `json:"device"`
		}
		if Decode(req, &in) != nil {
			Fail(w, 400, "请求无效")
			return
		}
		r.mu.Lock()
		d := r.State.Devices[in.Device]
		if d == nil {
			r.mu.Unlock()
			Fail(w, 404, "设备不存在")
			return
		}
		old := d.Revoked
		d.Revoked = true
		if r.save() != nil {
			d.Revoked = old
			r.mu.Unlock()
			Fail(w, 500, "无法保存撤销状态")
			return
		}
		if l := r.links[in.Device]; l != nil {
			l.socket.C.Close()
		}
		r.mu.Unlock()
		JSON(w, 200, map[string]bool{"ok": true})
		return
	}
	if strings.HasPrefix(p, "/api/") {
		Fail(w, 403, "请先解锁远程控制")
		return
	}
	if req.Method != "GET" && req.Method != "HEAD" {
		Fail(w, 405, "不支持的请求")
		return
	}
	if p == "" || p == "/" {
		http.ServeFile(w, req, filepath.Join(r.webDir, "index.html"))
		return
	}
	if p == "/service-worker.js" {
		w.Header().Set("Service-Worker-Allowed", "/codex/")
		http.ServeFile(w, req, filepath.Join(r.webDir, "service-worker.js"))
		return
	}
	if !strings.HasPrefix(p, "/assets/") {
		http.NotFound(w, req)
		return
	}
	r.serveAsset(w, req, strings.TrimPrefix(p, "/assets/"))
}
func (r *Relay) unlock(w http.ResponseWriter, req *http.Request, session string) {
	if r.limited("unlock", 5, 300) {
		Fail(w, 429, "验证尝试过多，请五分钟后再试")
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	if Decode(req, &in) != nil {
		Fail(w, 400, "验证格式错误")
		return
	}
	r.mu.Lock()
	step, ok := VerifyTOTP(r.totp, in.Code, r.now().Unix(), r.State.LastTOTP)
	if !ok {
		r.mu.Unlock()
		Fail(w, 403, "验证码无效或已使用")
		return
	}
	old := r.State.LastTOTP
	r.State.LastTOTP = step
	token := Token()
	for k, g := range r.grants {
		if g.Expires <= r.now().Unix() {
			delete(r.grants, k)
		}
	}
	expires := r.now().Add(controlLifetime)
	r.grants[Hash(token)] = grant{session, expires.Unix()}
	if r.save() != nil {
		delete(r.grants, Hash(token))
		r.State.LastTOTP = old
		r.mu.Unlock()
		Fail(w, 500, "无法保存验证状态")
		return
	}
	r.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "qizhan_control", Value: token, Path: "/codex/", MaxAge: int(controlLifetime.Seconds()), Expires: expires, HttpOnly: true, Secure: strings.HasPrefix(r.origin, "https:"), SameSite: http.SameSiteStrictMode})
	JSON(w, 200, map[string]any{"ok": true, "controlExpiresAt": expires.Unix()})
}
func (r *Relay) enroll(w http.ResponseWriter, req *http.Request) {
	if req.Header.Get("Origin") != "" {
		Fail(w, 403, "仅允许本机连接程序配对")
		return
	}
	var in struct {
		Code string `json:"code"`
		Info Info   `json:"info"`
	}
	if Decode(req, &in) != nil {
		Fail(w, 400, "请求无效")
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.pairs[Hash(in.Code)]
	if !ok || p.Expires <= r.now().Unix() {
		Fail(w, 403, "配对码无效或已过期")
		return
	}
	if len(r.State.Devices) >= 50 {
		Fail(w, 409, "设备数量达到上限")
		return
	}
	token := Token()
	id := Token()[:16]
	d := &Device{ID: id, Name: p.Name, TokenHash: Hash(token), Info: in.Info, LastSeen: r.now().Unix()}
	r.State.Devices[id] = d
	if r.save() != nil {
		delete(r.State.Devices, id)
		Fail(w, 500, "无法保存设备")
		return
	}
	delete(r.pairs, Hash(in.Code))
	if installation, ok := r.installations[p.Installation]; ok {
		installation.Device = id
		r.installations[p.Installation] = installation
	}
	JSON(w, 200, map[string]string{"id": id, "token": token})
}
func (r *Relay) agentConnect(w http.ResponseWriter, req *http.Request) {
	if req.Method != "GET" || req.Header.Get("Origin") != "" {
		Fail(w, 403, "连接来源不允许")
		return
	}
	id := req.URL.Query().Get("id")
	token := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
	r.mu.Lock()
	d := r.State.Devices[id]
	valid := d != nil && !d.Revoked && Equal(d.TokenHash, Hash(token))
	r.mu.Unlock()
	if !valid {
		Fail(w, 401, "设备验证失败")
		return
	}
	u := websocket.Upgrader{CheckOrigin: func(req *http.Request) bool { return req.Header.Get("Origin") == "" }, ReadBufferSize: 4096, WriteBufferSize: 4096}
	c, e := u.Upgrade(w, req, nil)
	if e != nil {
		return
	}
	defer c.Close()
	c.SetReadLimit(MaxMessage)
	l := &link{&Socket{C: c}, map[string]chan Envelope{}}
	r.mu.Lock()
	if d.Revoked {
		r.mu.Unlock()
		return
	}
	if old := r.links[id]; old != nil {
		old.socket.C.Close()
	}
	r.links[id] = l
	r.emit(id, "online", nil)
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		if r.links[id] == l {
			delete(r.links, id)
			r.emit(id, "offline", nil)
		}
		for _, ch := range l.pending {
			select {
			case ch <- Envelope{Error: "设备已离线，操作结果需重新确认"}:
			default:
			}
		}
		r.mu.Unlock()
	}()
	for {
		c.SetReadDeadline(time.Now().Add(45 * time.Second))
		var m Envelope
		if c.ReadJSON(&m) != nil {
			return
		}
		r.mu.Lock()
		d.LastSeen = r.now().Unix()
		switch m.Kind {
		case "hello":
			if m.Info != nil {
				d.Info = *m.Info
				r.emit(id, "info", nil)
			}
		case "heartbeat":
		case "result":
			if ch := l.pending[m.ID]; ch != nil {
				select {
				case ch <- m:
				default:
				}
			}
		case "event":
			if m.RPC != nil {
				r.emit(id, "rpc", m.RPC)
				if m.RPC.Method == "turn/completed" {
					go r.push("一项任务已结束，打开遥控台查看结果")
				} else if len(m.RPC.ID) > 0 && ApprovalMethods[m.RPC.Method] {
					go r.push("Codex 需要你确认一项请求")
				}
			}
		}
		r.mu.Unlock()
	}
}

type relayRequest struct {
	Device  string `json:"device"`
	Command string `json:"command"`
	Tab     string `json:"tab"`
	RPC     RPC    `json:"rpc"`
}

func (r *Relay) rpc(w http.ResponseWriter, req *http.Request, control bool) {
	var in relayRequest
	if Decode(req, &in) != nil {
		Fail(w, 400, "请求标识无效")
		return
	}
	result, status, err := r.dispatch(req.Context(), in, control)
	if err != nil {
		Fail(w, status, err.Error())
		return
	}
	JSON(w, 200, result)
}
func (r *Relay) dispatch(parent context.Context, in relayRequest, control bool) (*RPC, int, error) {

	if len(in.Command) < 16 || len(in.Command) > 100 || len(in.Tab) < 16 || len(in.Tab) > 100 {
		return nil, 400, fmt.Errorf("%s", "请求标识无效")
	}
	if e := ValidateRPC(in.RPC); e != nil {
		return nil, 400, fmt.Errorf("%s", e.Error())
	}
	write := WriteMethods[in.RPC.Method]
	if write && !control {
		return nil, 403, fmt.Errorf("%s", "请先解锁远程控制")
	}
	r.mu.Lock()
	l := r.links[in.Device]
	if l == nil {
		r.mu.Unlock()
		return nil, 409, fmt.Errorf("%s", "设备离线")
	}
	if len(l.pending) >= 8 {
		r.mu.Unlock()
		return nil, 429, fmt.Errorf("%s", "正在处理的请求过多")
	}
	if write {
		key := in.Device
		v := r.leases[key]
		if v.Expires > r.now().Unix() && v.Tab != in.Tab {
			r.mu.Unlock()
			return nil, 409, fmt.Errorf("%s", "另一个网页正在控制此设备，请稍后重试")
		}
		r.leases[key] = lease{in.Tab, r.now().Unix() + 15}
	}
	if _, ok := l.pending[in.Command]; ok {
		r.mu.Unlock()
		return nil, 409, fmt.Errorf("%s", "该请求正在处理中")
	}
	ch := make(chan Envelope, 1)
	l.pending[in.Command] = ch
	r.mu.Unlock()
	defer func() { r.mu.Lock(); delete(l.pending, in.Command); r.mu.Unlock() }()
	if write {
		if e := r.audit(in.Device, in.RPC.Method, in.Command); e != nil {
			return nil, 500, fmt.Errorf("%s", "无法记录操作审计，已拒绝执行")
		}
	}
	if l.socket.Write(Envelope{Kind: "request", ID: in.Command, RPC: &in.RPC}) != nil {
		return nil, 502, fmt.Errorf("%s", "设备连接已断开")
	}
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	select {
	case result := <-ch:
		if result.Error != "" {
			return nil, 502, fmt.Errorf("%s", result.Error)
		}
		return result.RPC, 200, nil
	case <-ctx.Done():
		return nil, 504, fmt.Errorf("响应超时，请同步会话状态；不要重复提交任务")
	}
}
func ReadLimited(resp *http.Response, v any) error {
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, MaxMessage)).Decode(v)
}

func ValidOrigin(origin string) bool {
	u, e := url.Parse(origin)
	return e == nil && u.Host != "" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && (u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"))
}
