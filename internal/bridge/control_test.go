package bridge

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestSevenDayControlSurvivesRestartAndHonorsLock(t *testing.T) {
	const origin = "https://portal.test"
	const key = "control-lifetime-test-key-at-least-thirty-two-characters"
	const secret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	file := filepath.Join(t.TempDir(), "state.json")
	now := time.Now().Truncate(time.Second)
	start := now
	makeRelay := func() *Relay {
		r, e := NewRelay(file, origin, key, secret, "")
		if e != nil {
			t.Fatal(e)
		}
		r.now = func() time.Time { return now }
		return r
	}
	r := makeRelay()
	session := Hash("portal-session")
	req := httptest.NewRequest("POST", "/codex/api/unlock", bytes.NewReader(Raw(map[string]string{"code": TOTP(secret, now.Unix()/30)})))
	w := httptest.NewRecorder()
	r.unlock(w, req, session)
	if w.Code != 200 {
		t.Fatal("unlock failed", w.Code)
	}
	cookie := w.Result().Cookies()[0]
	if cookie.MaxAge != 7*24*3600 || !cookie.Expires.Equal(start.Add(7*24*time.Hour)) || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("incorrect seven-day cookie")
	}
	data, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(data, []byte(cookie.Value)) {
		t.Fatal("raw control token persisted")
	}
	read := httptest.NewRequest("GET", "/codex/api/session", nil)
	read.AddCookie(cookie)
	now = start.Add(6*24*time.Hour + 23*time.Hour + 59*time.Minute)
	r = makeRelay()
	if !r.control(read, session) || r.control(read, Hash("another-session")) {
		t.Fatal("restart or portal-session binding failed")
	}
	if r.controlExpires(read, session) != start.Add(7*24*time.Hour).Unix() {
		t.Fatal("restart extended lifetime")
	}
	now = start.Add(7 * 24 * time.Hour)
	if r.control(read, session) {
		t.Fatal("grant accepted at expiration")
	}
	now = start.Add(time.Hour)
	lock := httptest.NewRequest("POST", "/codex/api/lock", bytes.NewReader([]byte("{}")))
	lock.AddCookie(cookie)
	ts := strconv.FormatInt(now.Unix(), 10)
	lock.Header.Set("Origin", origin)
	lock.Header.Set("X-Qizhan-Time", ts)
	lock.Header.Set("X-Qizhan-Session", session)
	lock.Header.Set("X-Qizhan-Signature", GatewaySignature(key, ts, session, lock.Method, lock.URL.RequestURI()))
	w = httptest.NewRecorder()
	r.ServeHTTP(w, lock)
	if w.Code != 200 {
		t.Fatal("manual lock failed")
	}
	r = makeRelay()
	if r.control(read, session) {
		t.Fatal("manual lock did not survive restart")
	}
}
