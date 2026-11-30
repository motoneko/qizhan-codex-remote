package bridge

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTOTPVectorReplayAndWindow(t *testing.T) {
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	if got := TOTP(secret, 59/30); got != "287082" {
		t.Fatal(got)
	}
	if _, ok := VerifyTOTP(secret, "287082", 59, 0); !ok {
		t.Fatal("known vector rejected")
	}
	if _, ok := VerifyTOTP(secret, "287082", 59, 1); ok {
		t.Fatal("replay accepted")
	}
	if _, ok := VerifyTOTP(secret, "287082", 180, 0); ok {
		t.Fatal("old token accepted")
	}
	if TOTP("bad", 1) != "" {
		t.Fatal("short secret accepted")
	}
}
func TestRPCAllowlistAndLocalOnlyOverrides(t *testing.T) {
	for _, r := range []RPC{{Method: "command/exec", Params: Raw(map[string]any{})}, {Method: "thread/resume", Params: Raw(map[string]any{"threadId": "x", "config": map[string]any{}})}, {Method: "turn/start", Params: Raw(map[string]any{"threadId": "x", "input": []any{map[string]any{"type": "localImage", "path": "/etc/passwd"}}})}, {Method: "turn/start", Params: Raw(map[string]any{"threadId": "x", "input": []any{map[string]any{"type": "image", "url": "http://127.0.0.1/secret"}}})}} {
		if ValidateRPC(r) == nil {
			t.Fatal("unsafe RPC allowed", r.Method)
		}
	}
	if e := ValidateRPC(RPC{Method: "turn/start", Params: Raw(map[string]any{"threadId": "x", "input": []any{map[string]string{"type": "text", "text": "hello"}}})}); e != nil {
		t.Fatal(e)
	}
}
func TestScopeResolvesSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	// Exercise the production constructor: Windows temp roots may use 8.3 aliases.
	a, e := NewAgent(AgentConfig{Relay: "http://localhost", ID: "scope-test", Token: strings.Repeat("t", 64), Projects: []string{root}, Journal: filepath.Join(root, "journal")})
	if e != nil {
		t.Fatal(e)
	}
	if a.inScope("") || a.inScope(outside) {
		t.Fatal("unshared path allowed")
	}
	if !a.inScope(root) {
		t.Fatal("root rejected")
	}
	if e := os.Symlink(outside, filepath.Join(root, "escape")); e == nil && a.inScope(filepath.Join(root, "escape")) {
		t.Fatal("symlink escape allowed")
	}
}
func TestGatewaySignatureBindsSessionAndQuery(t *testing.T) {
	r, e := NewRelay(filepath.Join(t.TempDir(), "state"), "https://portal.test", strings.Repeat("k", 64), "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP", "")
	if e != nil {
		t.Fatal(e)
	}
	r.now = func() time.Time { return time.Unix(1000, 0) }
	req := httptest.NewRequest("GET", "/codex/api/events?after=1", nil)
	req.Header.Set("X-Qizhan-Time", "1000")
	req.Header.Set("X-Qizhan-Session", strings.Repeat("s", 64))
	req.Header.Set("X-Qizhan-Signature", GatewaySignature(r.gateway, "1000", strings.Repeat("s", 64), "GET", req.URL.RequestURI()))
	if r.session(req) == "" {
		t.Fatal("valid signature rejected")
	}
	req.URL.RawQuery = "after=2"
	if r.session(req) != "" {
		t.Fatal("query tampering accepted")
	}
	req.URL.RawQuery = "after=1"
	req.Header.Set("X-Qizhan-Time", "900")
	if r.session(req) != "" {
		t.Fatal("expired signature accepted")
	}
}
func TestEventBufferBounded(t *testing.T) {
	r := &Relay{}
	for i := 0; i < 600; i++ {
		r.emit("test", "rpc", &RPC{Params: json.RawMessage(`{"text":"` + strings.Repeat("x", 20000) + `"}`)})
	}
	if len(r.events) > 512 || r.eventBytes > MaxMessage {
		t.Fatal("unbounded events")
	}
	if r.events[0].Seq <= 1 {
		t.Fatal("old events not evicted")
	}
}

func TestScopeUsesFilesystemCaseIdentity(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "SharedProject")
	if e := os.MkdirAll(filepath.Join(root, "nested"), 0700); e != nil {
		t.Fatal(e)
	}
	a, e := NewAgent(AgentConfig{Relay: "http://localhost", ID: "case-test", Token: strings.Repeat("t", 64), Projects: []string{root}, Journal: filepath.Join(parent, "journal")})
	if e != nil {
		t.Fatal(e)
	}
	alias := filepath.Join(parent, "sharedproject")
	r, _ := os.Stat(root)
	v, err := os.Stat(alias)
	if err == nil && os.SameFile(r, v) {
		// Windows (and WSL on a case-insensitive mount) must accept real aliases.
		if !a.inScope(filepath.Join(alias, "nested")) {
			t.Fatal("filesystem alias rejected")
		}
	} else {
		if e := os.MkdirAll(filepath.Join(alias, "nested"), 0700); e != nil {
			t.Fatal(e)
		}
		if a.inScope(filepath.Join(alias, "nested")) {
			t.Fatal("distinct case-sensitive sibling allowed")
		}
	}
	outside := filepath.Join(parent, "SharedProjectOther")
	os.MkdirAll(outside, 0700)
	if a.inScope(outside) {
		t.Fatal("prefix sibling allowed")
	}
	if e := os.Symlink(outside, filepath.Join(root, "escape")); e == nil && a.inScope(filepath.Join(root, "escape")) {
		t.Fatal("alias fallback permitted symlink escape")
	}
}
