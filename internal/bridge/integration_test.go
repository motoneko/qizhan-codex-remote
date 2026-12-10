package bridge_test

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/motoneko/qizhan-codex-remote/internal/bridge"
	"github.com/motoneko/qizhan-codex-remote/internal/testcodex"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testKey = "gateway-test-key-64-characters-long-for-protocol-test-only-00000000"
const testSecret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"

type harness struct {
	t       *testing.T
	s       *httptest.Server
	cookie  *http.Cookie
	session string
	codex   *testcodex.Server
}

func (h *harness) request(method, path string, body any) (int, []byte) {
	req, _ := http.NewRequest(method, h.s.URL+"/codex"+path, bytes.NewReader(bridge.Raw(body)))
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("X-Qizhan-Time", ts)
	req.Header.Set("X-Qizhan-Session", h.session)
	req.Header.Set("X-Qizhan-Signature", bridge.GatewaySignature(testKey, ts, h.session, method, req.URL.RequestURI()))
	if method != "GET" {
		req.Header.Set("Origin", "https://portal.test")
	}
	if h.cookie != nil {
		req.AddCookie(h.cookie)
	}
	resp, e := http.DefaultClient.Do(req)
	if e != nil {
		h.t.Fatal(e)
	}
	defer resp.Body.Close()
	for _, c := range resp.Cookies() {
		h.cookie = c
	}
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}
func (h *harness) rpc(command, method string, p any) bridge.RPC {
	status, b := h.request("POST", "/api/rpc", map[string]any{"device": "device", "command": command, "tab": "test-tab-123456789", "rpc": map[string]any{"method": method, "params": p}})
	if status != 200 {
		h.t.Fatalf("rpc HTTP %d: %s", status, b)
	}
	var r bridge.RPC
	if e := json.Unmarshal(b, &r); e != nil {
		h.t.Fatal(e)
	}
	return r
}
func newHarness(t *testing.T) *harness {
	t.Helper()
	root := t.TempDir()
	r, e := bridge.NewRelay(filepath.Join(root, "state"), "https://portal.test", testKey, testSecret, "")
	if e != nil {
		t.Fatal(e)
	}
	token := strings.Repeat("d", 64)
	r.State.Devices["device"] = &bridge.Device{ID: "device", Name: "test", TokenHash: bridge.Hash(token)}
	s := httptest.NewServer(r)
	t.Cleanup(s.Close)
	mock := testcodex.New(root)
	cs := httptest.NewServer(mock)
	t.Cleanup(cs.Close)
	a, e := bridge.NewAgent(bridge.AgentConfig{Relay: s.URL, ID: "device", Token: token, Projects: []string{root}, Endpoint: "ws" + strings.TrimPrefix(cs.URL, "http"), Journal: filepath.Join(root, "journal")})
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go a.Run(ctx)
	h := &harness{t: t, s: s, session: bridge.Hash("test-session"), codex: mock}
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, b := h.request("GET", "/api/devices", nil)
		if bytes.Contains(b, []byte(`"ready":true`)) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("agent not ready")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return h
}
func TestReadFullItemsWithoutUnlock(t *testing.T) {
	h := newHarness(t)
	r := h.rpc(bridge.Token(), "thread/items/list", map[string]any{"threadId": "fixture-thread", "turnId": "turn-history", "limit": 20, "sortDirection": "desc"})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	var page struct {
		Data []struct {
			TurnID string         `json:"turnId"`
			Item   map[string]any `json:"item"`
		}
	}
	if json.Unmarshal(r.Result, &page) != nil || len(page.Data) != 1 || page.Data[0].TurnID != "turn-history" || page.Data[0].Item["type"] != "agentMessage" {
		t.Fatal("full item history not forwarded")
	}
	if h.codex.Count("turn/start") != 0 {
		t.Fatal("read created work")
	}
}
func TestRelayAgentRoundtripApprovalAndDedup(t *testing.T) {
	h := newHarness(t)
	read := h.rpc("read-command-123456", "thread/list", map[string]any{})
	if read.Error != nil {
		t.Fatal(read.Error)
	}
	s, _ := h.request("POST", "/api/rpc", map[string]any{"device": "device", "command": "write-command-123456", "tab": "test-tab-123456789", "rpc": map[string]any{"method": "thread/resume", "params": map[string]string{"threadId": "fixture-thread"}}})
	if s != 403 {
		t.Fatal("write accepted without second factor", s)
	}
	s, b := h.request("POST", "/api/unlock", map[string]string{"code": bridge.TOTP(testSecret, time.Now().Unix()/30)})
	if s != 200 {
		t.Fatalf("unlock %d %s", s, b)
	}
	input := map[string]any{"threadId": "fixture-thread", "input": []any{map[string]string{"type": "text", "text": "test"}}}
	r := h.rpc("command-unique-123456", "turn/start", input)
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	r = h.rpc("command-unique-123456", "turn/start", input)
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	if h.codex.Count("turn/start") != 1 {
		t.Fatal("duplicate executed")
	}
	changed := map[string]any{"threadId": "fixture-thread", "input": []any{map[string]string{"type": "text", "text": "changed"}}}
	if r = h.rpc("command-unique-123456", "turn/start", changed); r.Error == nil {
		t.Fatal("identifier reused for different payload")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		r = h.rpc(bridge.Token(), "bridge/state", map[string]any{})
		if bytes.Contains(r.Result, []byte("approval-fixture")) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("approval not forwarded")
		}
		time.Sleep(20 * time.Millisecond)
	}
	r = h.rpc(bridge.Token(), "bridge/respond", map[string]any{"requestId": "approval-fixture", "result": map[string]string{"decision": "acceptForSession"}})
	if r.Error == nil {
		t.Fatal("broad approval accepted")
	}
	r = h.rpc(bridge.Token(), "bridge/respond", map[string]any{"requestId": "approval-fixture", "result": map[string]string{"decision": "accept"}})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	time.Sleep(100 * time.Millisecond)
	r = h.rpc(bridge.Token(), "bridge/respond", map[string]any{"requestId": "approval-fixture", "result": map[string]string{"decision": "accept"}})
	if r.Error == nil {
		t.Fatal("stale approval accepted")
	}
	h.session = bridge.Hash("different-session")
	s, _ = h.request("POST", "/api/rpc", map[string]any{"device": "device", "command": bridge.Token(), "tab": "test-tab-123456789", "rpc": map[string]any{"method": "thread/resume", "params": map[string]string{"threadId": "fixture-thread"}}})
	if s != 403 {
		t.Fatal("control cookie not bound to portal session")
	}
}
func TestPairCodeOneUseAndRevocation(t *testing.T) {
	h := newHarness(t)
	s, _ := h.request("POST", "/api/unlock", map[string]string{"code": bridge.TOTP(testSecret, time.Now().Unix()/30)})
	if s != 200 {
		t.Fatal(s)
	}
	s, b := h.request("POST", "/api/pair", map[string]string{"name": "new-device"})
	if s != 200 {
		t.Fatal(s)
	}
	var pair map[string]string
	json.Unmarshal(b, &pair)
	post := func() int {
		resp, e := http.Post(h.s.URL+"/codex/agent/enroll", "application/json", bytes.NewReader(bridge.Raw(map[string]any{"code": pair["code"], "info": map[string]any{"name": "new", "projects": []string{}}})))
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if s = post(); s != 200 {
		t.Fatal(s)
	}
	if s = post(); s != 403 {
		t.Fatal("pair code reused", s)
	}
	s, _ = h.request("POST", "/api/revoke", map[string]string{"device": "device"})
	if s != 200 {
		t.Fatal(s)
	}
	time.Sleep(100 * time.Millisecond)
	s, _ = h.request("POST", "/api/rpc", map[string]any{"device": "device", "command": bridge.Token(), "tab": "test-tab-123456789", "rpc": map[string]any{"method": "thread/list", "params": map[string]any{}}})
	if s != 409 {
		t.Fatal("revoked device still connected", s)
	}
}

func TestQueueRunsOnlyAfterCompletionAndCanCancel(t *testing.T) {
	h := newHarness(t)
	s, _ := h.request("POST", "/api/unlock", map[string]string{"code": bridge.TOTP(testSecret, time.Now().Unix()/30)})
	if s != 200 {
		t.Fatal(s)
	}
	r := h.rpc(bridge.Token(), "turn/start", map[string]any{"threadId": "fixture-thread", "input": []any{map[string]string{"type": "text", "text": "first"}}})
	var out struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	json.Unmarshal(r.Result, &out)
	p := map[string]any{"threadId": "fixture-thread", "waitForTurn": out.Turn.ID, "input": []any{map[string]string{"type": "text", "text": "queued"}}}
	qid := bridge.Token()
	r = h.rpc(qid, "bridge/queue/add", p)
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	if h.codex.Count("turn/start") != 1 {
		t.Fatal("queued command ran early")
	}
	r = h.rpc(bridge.Token(), "bridge/queue/remove", map[string]string{"threadId": "fixture-thread", "id": qid})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	qid = bridge.Token()
	r = h.rpc(qid, "bridge/queue/add", p)
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		r = h.rpc(bridge.Token(), "bridge/state", map[string]any{})
		if bytes.Contains(r.Result, []byte("approval-fixture")) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no approval")
		}
		time.Sleep(20 * time.Millisecond)
	}
	r = h.rpc(bridge.Token(), "bridge/respond", map[string]any{"requestId": "approval-fixture", "result": map[string]string{"decision": "accept"}})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	for h.codex.Count("turn/start") < 2 {
		if time.Now().After(deadline) {
			t.Fatal("queue not advanced")
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if h.codex.Count("turn/start") != 2 {
		t.Fatal("queue submitted more than once")
	}
}

func TestInteractiveSettingsAreAuthenticatedAndConfirmed(t *testing.T) {
	h := newHarness(t)
	params := map[string]any{"threadId": "fixture-thread", "effort": "high", "serviceTier": "priority"}
	status, _ := h.request("POST", "/api/rpc", map[string]any{"device": "device", "command": bridge.Token(), "tab": "test-tab-123456789", "rpc": map[string]any{"method": "thread/settings/update", "params": params}})
	if status != 403 {
		t.Fatal("settings accepted without unlock", status)
	}
	status, _ = h.request("POST", "/api/unlock", map[string]string{"code": bridge.TOTP(testSecret, time.Now().Unix()/30)})
	if status != 200 {
		t.Fatal("unlock failed")
	}
	command := bridge.Token()
	for range 2 {
		if r := h.rpc(command, "thread/settings/update", params); r.Error != nil {
			t.Fatal(r.Error)
		}
	}
	if h.codex.Count("thread/settings/update") != 1 {
		t.Fatal("settings replayed")
	}
	read := h.rpc(bridge.Token(), "thread/read", map[string]any{"threadId": "fixture-thread"})
	if !bytes.Contains(read.Result, []byte(`"serviceTier":"priority"`)) || !bytes.Contains(read.Result, []byte(`"reasoningEffort":"high"`)) {
		t.Fatal("confirmed settings lost on refresh", string(read.Result))
	}
	if r := h.rpc(bridge.Token(), "turn/settings/update", map[string]any{"threadId": "fixture-thread", "turnId": "turn", "serviceTier": nil}); r.Error != nil || !bytes.Contains(r.Result, []byte("applied")) {
		t.Fatal("active turn controls not forwarded", r)
	}
	if h.codex.Count("turn/start") != 0 {
		t.Fatal("settings created a model request")
	}
}

func TestBlockingQuestionRoundtripAndValidation(t *testing.T) {
	h := newHarness(t)
	h.request("POST", "/api/unlock", map[string]string{"code": bridge.TOTP(testSecret, time.Now().Unix()/30)})
	h.rpc(bridge.Token(), "turn/start", map[string]any{"threadId": "fixture-thread", "input": []any{map[string]string{"type": "text", "text": "fixture:question"}}})
	deadline := time.Now().Add(5 * time.Second)
	for {
		r := h.rpc(bridge.Token(), "bridge/state", map[string]any{})
		if bytes.Contains(r.Result, []byte("question-fixture")) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("question not delivered")
		}
		time.Sleep(20 * time.Millisecond)
	}
	bad := h.rpc(bridge.Token(), "bridge/respond", map[string]any{"requestId": "question-fixture", "result": map[string]any{"answers": map[string]any{}}})
	if bad.Error == nil {
		t.Fatal("missing answer submitted")
	}
	result := map[string]any{"answers": map[string]any{"environment": map[string]any{"answers": []string{"预览环境"}}}}
	if good := h.rpc(bridge.Token(), "bridge/respond", map[string]any{"requestId": "question-fixture", "result": result}); good.Error != nil {
		t.Fatal(good.Error)
	}
	if again := h.rpc(bridge.Token(), "bridge/respond", map[string]any{"requestId": "question-fixture", "result": result}); again.Error == nil {
		t.Fatal("question submitted twice")
	}
}

func TestQuestionRecoveryFiltersNativeHistory(t *testing.T) {
	h := newHarness(t)
	h.request("POST", "/api/unlock", map[string]string{"code": bridge.TOTP(testSecret, time.Now().Unix()/30)})
	r := h.rpc(bridge.Token(), "turn/start", map[string]any{"threadId": "fixture-thread", "input": []any{map[string]string{"type": "text", "text": "fixture:async"}}})
	var start struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	json.Unmarshal(r.Result, &start)
	deadline := time.Now().Add(5 * time.Second)
	for {
		r = h.rpc(bridge.Token(), "bridge/questions", map[string]any{"threadId": "fixture-thread", "turnId": start.Turn.ID})
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		if bytes.Contains(r.Result, []byte("async-question")) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("question history missing")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if bytes.Contains(r.Result, []byte("fixture:async")) {
		t.Fatal("ordinary transcript leaked into question-only history")
	}
	h.rpc(bridge.Token(), "turn/steer", map[string]any{"threadId": "fixture-thread", "expectedTurnId": start.Turn.ID, "input": []any{map[string]string{"type": "text", "text": "<send_user_message_question_reply>\n[{\"answer\":\"Green\",\"question\":\"Color?\",\"questionItemId\":\"id\"}]\n</send_user_message_question_reply>"}}})
	r = h.rpc(bridge.Token(), "bridge/questions", map[string]any{"threadId": "fixture-thread", "turnId": start.Turn.ID})
	if !bytes.Contains(r.Result, []byte("questionItemId")) {
		t.Fatal("answer omitted from recovery")
	}
}

func TestConversationRecoveryPagesWithoutToolOutputOrControlUnlock(t *testing.T) {
	h := newHarness(t)
	items := []any{map[string]any{"id": "question", "type": "agentMessage", "questions": []any{map[string]string{"title": "Which?"}}}}
	for i := 0; i < 70; i++ {
		items = append(items, map[string]any{"id": "tool-" + strconv.Itoa(i), "type": "commandExecution", "aggregatedOutput": "PRIVATE_TOOL_OUTPUT"})
	}
	items = append(items,
		map[string]any{"id": "reply", "type": "userMessage", "content": []any{map[string]string{"type": "text", "text": "<send_user_message_question_reply>[]</send_user_message_question_reply>"}}},
		map[string]any{"id": "steer", "type": "userMessage", "content": []any{map[string]string{"type": "text", "text": "WSL supplement"}}})
	h.codex.SetTurns([]map[string]any{{"id": "long", "status": "inProgress", "items": items}})
	p := map[string]any{"threadId": "fixture-thread", "turnId": "long"}
	ids := []string{}
	pages := 0
	for {
		r := h.rpc(bridge.Token(), "bridge/messages", p)
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		if bytes.Contains(r.Result, []byte("PRIVATE_TOOL_OUTPUT")) {
			t.Fatal("tool output leaked")
		}
		var page struct {
			Items      []map[string]any
			NextCursor *string
			After      string
		}
		if err := json.Unmarshal(r.Result, &page); err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			ids = append(ids, item["id"].(string))
		}
		pages++
		if pages > 5 {
			t.Fatal("unbounded pagination")
		}
		p["after"] = page.After
		if page.NextCursor == nil {
			delete(p, "cursor")
			break
		}
		p["cursor"] = *page.NextCursor
	}
	if strings.Join(ids, ",") != "question,reply,steer" || pages != 3 {
		t.Fatalf("missing conversation items: %v (%d pages)", ids, pages)
	}
	// The last item is reread so an in-flight item can acquire questions later.
	r := h.rpc(bridge.Token(), "bridge/messages", p)
	if r.Error != nil || !bytes.Contains(r.Result, []byte("WSL supplement")) || bytes.Contains(r.Result, []byte(`"id":"question"`)) {
		t.Fatal("incremental item anchor failed", r.Error)
	}
	if h.codex.Count("turn/start") != 0 || h.codex.Count("thread/resume") != 0 {
		t.Fatal("read recovery mutated the user's session")
	}
	if r := h.rpc(bridge.Token(), "bridge/messages", map[string]any{"threadId": "outside-scope", "turnId": "long"}); r.Error == nil {
		t.Fatal("unscoped history accepted")
	}
}

func TestSessionControlsRequireUnlockAndEnforceScope(t *testing.T) {
	h := newHarness(t)
	params := map[string]any{"threadId": "fixture-thread", "approvalMode": "yolo"}
	code, _ := h.request("POST", "/api/rpc", map[string]any{"device": "device", "command": bridge.Token(), "tab": "test-tab-controls", "rpc": map[string]any{"method": "bridge/session/settings/update", "params": params}})
	if code != 403 {
		t.Fatal("settings accepted without unlock", code)
	}
	r := h.rpc(bridge.Token(), "bridge/session/settings/read", map[string]any{"threadId": "fixture-thread"})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	if h.codex.Count("thread/resume") != 0 {
		t.Fatal("reading controls loaded native thread")
	}
	code, _ = h.request("POST", "/api/unlock", map[string]string{"code": bridge.TOTP(testSecret, time.Now().Unix()/30)})
	if code != 200 {
		t.Fatal(code)
	}
	for _, mode := range []string{"yolo", "default", "readonly"} {
		params["approvalMode"] = mode
		r = h.rpc(bridge.Token(), "bridge/session/settings/update", params)
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		var result map[string]any
		json.Unmarshal(r.Result, &result)
		if result["approvalMode"] != mode {
			t.Fatal(result)
		}
	}
	params["threadId"] = "outside-scope"
	before := h.codex.Count("thread/settings/update")
	if r = h.rpc(bridge.Token(), "bridge/session/settings/update", params); r.Error == nil || h.codex.Count("thread/settings/update") != before {
		t.Fatal("out of scope settings executed")
	}
}
