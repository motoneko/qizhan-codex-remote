package bridge

import (
	"bytes"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestShareExpiryRevokedDevicePasswordRateLimit(t *testing.T) {
	r, e := NewRelay(filepath.Join(t.TempDir(), "state"), "https://portal.test", "share-test-key-00000000000000000000000000", "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP", "")
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	r.now = func() time.Time { return now }
	id := Token()[:32]
	secret := Token()
	password, _ := bcrypt.GenerateFromPassword([]byte(Hash("correct-password")), bcrypt.MinCost)
	r.State.Devices["d"] = &Device{ID: "d", Info: Info{Provider: "agy"}}
	r.State.Shares[id] = SessionShare{ID: id, Device: "d", Thread: "t", SecretHash: Hash(secret), PasswordHash: string(password), Expires: now.Unix() + 60}
	r.State.ShareGuests[Hash("guest")] = ShareGuest{id, now.Unix() + 60}
	req := httptest.NewRequest("GET", "/agy/s/"+id+"/api/session", nil)
	req.AddCookie(&http.Cookie{Name: "qizhan_share", Value: "guest"})
	if _, _, ok := r.guestShare(req, id); !ok {
		t.Fatal("valid rejected")
	}
	r.State.Devices["d"].Revoked = true
	if _, _, ok := r.guestShare(req, id); ok {
		t.Fatal("revoked device accepted")
	}
	r.State.Devices["d"].Revoked = false
	now = now.Add(time.Minute)
	if _, _, ok := r.guestShare(req, id); ok {
		t.Fatal("expired share accepted")
	}
	now = now.Add(-time.Minute)
	for i := 0; i < 11; i++ {
		req := httptest.NewRequest("POST", "/agy/s/"+id+"/api/join", bytes.NewReader(Raw(map[string]string{"secret": secret, "password": "wrong"})))
		req.Header.Set("Origin", r.origin)
		ts := strconv.FormatInt(now.Unix(), 10)
		session := Hash("agy-share-gateway")
		req.Header.Set("X-Qizhan-Time", ts)
		req.Header.Set("X-Qizhan-Session", session)
		req.Header.Set("X-Qizhan-Signature", GatewaySignature(r.gateway, ts, session, req.Method, req.URL.RequestURI()))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		want := 403
		if i == 10 {
			want = 429
		}
		if w.Code != want {
			t.Fatal(i, w.Code, want)
		}
	}
}
