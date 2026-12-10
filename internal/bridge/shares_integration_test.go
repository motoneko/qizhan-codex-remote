package bridge_test

import (
	"bytes"
	"encoding/json"
	"github.com/motoneko/qizhan-codex-remote/internal/bridge"
	"github.com/motoneko/qizhan-codex-remote/internal/testshare"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSharedSessionPasswordScopeAndRevocation(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state")
	relay, err := bridge.NewRelay(file, "https://portal.test", testKey, testSecret, "")
	if err != nil {
		t.Fatal(err)
	}
	relay.State.Devices[testshare.Device] = &bridge.Device{ID: testshare.Device, TokenHash: bridge.Hash(testshare.Token), Info: bridge.Info{Provider: "agy"}}
	server := httptest.NewServer(relay)
	defer server.Close()
	peer, err := testshare.Connect(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	call := func(method, path string, body any, identity string, cookie *http.Cookie) (int, []byte, []*http.Cookie) {
		req, _ := http.NewRequest(method, server.URL+path, bytes.NewReader(bridge.Raw(body)))
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		req.Header.Set("Origin", "https://portal.test")
		if identity != "" {
			req.Header.Set("X-Qizhan-Time", ts)
			req.Header.Set("X-Qizhan-Session", identity)
			req.Header.Set("X-Qizhan-Signature", bridge.GatewaySignature(testKey, ts, identity, method, req.URL.RequestURI()))
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, data, resp.Cookies()
	}
	owner, guest := bridge.Hash("owner"), bridge.Hash("agy-share-gateway")
	status, _, cookies := call("POST", "/codex/api/unlock", map[string]string{"code": bridge.TOTP(testSecret, time.Now().Unix()/30)}, owner, nil)
	if status != 200 {
		t.Fatal("unlock", status)
	}
	control := cookies[0]
	create := map[string]any{"device": testshare.Device, "thread": testshare.Thread, "hours": 24, "password": "share-pass-test-123"}
	if code, _, _ := call("POST", "/codex/api/shares", create, owner, nil); code != 403 {
		t.Fatal("unlocked control required", code)
	}
	create["password"] = "short"
	if code, _, _ := call("POST", "/codex/api/shares", create, owner, control); code != 400 {
		t.Fatal("short password", code)
	}
	create["password"] = "share-pass-test-123"
	status, data, _ := call("POST", "/codex/api/shares", create, owner, control)
	if status != 200 {
		t.Fatalf("create %d %s", status, data)
	}
	var made struct {
		URL   string              `json:"url"`
		Share bridge.SessionShare `json:"share"`
	}
	json.Unmarshal(data, &made)
	link, _ := url.Parse(made.URL)
	base := link.Path
	if made.Share.PasswordHash != "" || made.Share.SecretHash != "" {
		t.Fatal("hash exposed")
	}
	if code, _, _ := call("GET", base+"api/session", nil, guest, nil); code != 403 {
		t.Fatal("anonymous metadata", code)
	}
	if code, _, _ := call("POST", base+"api/join", map[string]string{"secret": link.Fragment, "password": "wrong"}, guest, nil); code != 403 {
		t.Fatal("wrong password", code)
	}
	if code, _, _ := call("POST", base+"api/join", map[string]string{"secret": link.Fragment}, guest, nil); code != 403 {
		t.Fatal("missing password", code)
	}
	status, _, cookies = call("POST", base+"api/join", map[string]string{"secret": link.Fragment, "password": "share-pass-test-123"}, guest, nil)
	if status != 200 || len(cookies) != 1 {
		t.Fatal("join", status)
	}
	g := cookies[0]
	if !g.Secure || !g.HttpOnly || g.Path != base || g.SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe cookie")
	}
	saved, _ := os.ReadFile(file)
	for _, secret := range []string{link.Fragment, g.Value, "share-pass-test-123"} {
		if bytes.Contains(saved, []byte(secret)) {
			t.Fatal("plaintext secret persisted")
		}
	}
	for _, path := range []string{"/codex/api/devices", "/codex/api/session", "/codex/api/shares", strings.Replace(base, made.Share.ID, strings.Repeat("f", 32), 1) + "api/session"} {
		if code, _, _ := call("GET", path, nil, guest, g); code != 403 {
			t.Fatal("scope escape", path, code)
		}
	}
	if code, _, _ := call("GET", base+"api/session", nil, "", g); code != 401 {
		t.Fatal("gateway bypass", code)
	}
	rpc := func(method string, params any) (int, []byte) {
		code, data, _ := call("POST", base+"api/rpc", map[string]any{"device": "forged-device", "command": bridge.Token(), "tab": "guest-tab-000000000000", "rpc": map[string]any{"method": method, "params": params}}, guest, g)
		return code, data
	}
	for _, method := range []string{"bridge/session/settings/read", "bridge/session/settings/update", "thread/list", "thread/start", "thread/fork", "bridge/projects", "bridge/repo/write", "bridge/workspace/start", "thread/archive"} {
		if code, _ := rpc(method, map[string]any{"threadId": testshare.Thread}); code != 403 {
			t.Fatal("unsupported method", method, code)
		}
	}
	for _, params := range []map[string]any{{"threadId": testshare.Other}, {"threadId": testshare.Thread, "cwd": "/outside"}, {"threadId": testshare.Thread, "path": "/outside"}} {
		if code, _ := rpc("thread/resume", params); code != 403 {
			t.Fatal("thread/config escape", code)
		}
	}
	if code, data := rpc("bridge/state", map[string]any{}); code != 200 || bytes.Contains(data, []byte("PRIVATE")) || bytes.Contains(data, []byte(testshare.Other)) {
		t.Fatalf("state leaked: %d %s", code, data)
	}
	if code, _ := rpc("bridge/respond", map[string]any{"requestId": "foreign-approval", "result": map[string]string{"decision": "accept"}}); code != 409 || peer.Count("bridge/respond") != 0 {
		t.Fatal("foreign approval dispatched", code)
	}
	if code, data := rpc("turn/start", map[string]any{"threadId": testshare.Thread, "input": []any{map[string]string{"type": "text", "text": "hello"}}}); code != 200 {
		t.Fatalf("send %d %s", code, data)
	}
	for _, answer := range []map[string]any{{"requestId": "share-approval", "result": map[string]string{"decision": "accept"}}, {"requestId": "share-question", "result": map[string]any{"answers": map[string]any{"choice": map[string]any{"answers": []string{"Continue"}}}}}} {
		if code, data := rpc("bridge/respond", answer); code != 200 {
			t.Fatalf("response %d %s", code, data)
		}
	}
	if peer.Count("bridge/respond") != 2 {
		t.Fatal("full operation not forwarded")
	}
	if code, _ := rpc("bridge/respond", map[string]any{"requestId": "share-question", "result": map[string]any{}}); code != 409 {
		t.Fatal("stale approval dispatched", code)
	}
	_, data, _ = call("GET", base+"api/events?after=0", nil, guest, g)
	if bytes.Contains(data, []byte("PRIVATE")) || bytes.Contains(data, []byte(testshare.Other)) {
		t.Fatal("events leaked")
	}
	status, _, _ = call("DELETE", "/codex/api/shares", map[string]string{"id": made.Share.ID}, owner, control)
	if status != 200 {
		t.Fatal("revoke", status)
	}
	if code, _, _ := call("GET", base+"api/session", nil, guest, g); code != 403 {
		t.Fatal("revoked access", code)
	}
	if code, _, _ := call("POST", base+"api/join", map[string]string{"secret": link.Fragment, "password": "share-pass-test-123"}, guest, nil); code != 403 {
		t.Fatal("revoked join", code)
	}
	restarted, e := bridge.NewRelay(file, "https://portal.test", testKey, testSecret, "")
	if e != nil || len(restarted.State.Shares) != 0 {
		t.Fatal("revocation not persistent", e)
	}
}
