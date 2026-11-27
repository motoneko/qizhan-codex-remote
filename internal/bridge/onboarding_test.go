package bridge

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestInstallerAuthenticationCancellationAndEnrollment(t *testing.T) {
	r, e := NewRelay(filepath.Join(t.TempDir(), "state"), "https://portal.test", strings.Repeat("k", 64), "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP", "")
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	r.now = func() time.Time { return now }
	r.DownloadDir = t.TempDir()
	template(t, filepath.Join(r.DownloadDir, "windows-amd64.zip"), "install.cmd")
	session := Hash("owner")
	cookie := &http.Cookie{Name: "qizhan_control", Value: Token()}
	r.grants[Hash(cookie.Value)] = grant{session, now.Add(time.Hour).Unix()}
	request := func(method, path string, body any, owner, origin string, auth bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(Raw(body)))
		ts := strconv.FormatInt(now.Unix(), 10)
		req.Header.Set("X-Qizhan-Time", ts)
		req.Header.Set("X-Qizhan-Session", owner)
		req.Header.Set("X-Qizhan-Signature", GatewaySignature(r.gateway, ts, owner, method, path))
		req.Header.Set("Origin", origin)
		if auth {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	payload := map[string]string{"name": "新电脑", "platform": "windows-amd64"}
	for _, c := range []struct {
		session, origin string
		auth            bool
		want            int
	}{{"", r.origin, false, 401}, {session, r.origin, false, 403}, {session, "https://evil.test", true, 403}} {
		w := request("POST", "/codex/api/install/download", payload, c.session, c.origin, c.auth)
		if w.Code != c.want {
			t.Fatal("download authorization", w.Code, c.want)
		}
	}
	if w := request("GET", "/codex/api/installers", nil, session, "", false); w.Code != 200 || !strings.Contains(w.Body.String(), `"available":true`) {
		t.Fatal("installer catalog unavailable")
	}
	if w := request("POST", "/codex/api/install/download", map[string]string{"name": "test", "platform": "../../secret"}, session, r.origin, true); w.Code != 400 {
		t.Fatal("unsafe target accepted")
	}
	download := func() (PairingBundle, string) {
		w := request("POST", "/codex/api/install/download", payload, session, r.origin, true)
		if w.Code != 200 {
			t.Fatalf("download %d", w.Code)
		}
		if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Type") != "application/zip" {
			t.Fatal("download headers")
		}
		z, e := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
		if e != nil {
			t.Fatal(e)
		}
		var bundle PairingBundle
		for _, f := range z.File {
			if f.Name == "pairing.json" {
				if f.Mode().Perm() != 0600 {
					t.Fatal("pairing capability must extract privately")
				}
				in, _ := f.Open()
				e = json.NewDecoder(in).Decode(&bundle)
				in.Close()
				if e != nil {
					t.Fatal(e)
				}
			}
		}
		if bundle.Code == "" || bundle.Relay != r.origin || bundle.Expires != now.Add(10*time.Minute).Unix() {
			t.Fatal("pairing metadata")
		}
		return bundle, w.Header().Get("X-Qizhan-Pairing-ID")
	}
	enroll := func(b PairingBundle) int {
		return request("POST", "/codex/agent/enroll", map[string]any{"code": b.Code, "info": Info{Name: "test"}}, "", "", false).Code
	}
	b, id := download()
	if w := request("GET", "/codex/api/install/status?id="+id, nil, Hash("someone-else"), "", false); w.Code != 404 {
		t.Fatal("cross-session tracking")
	}
	if w := request("POST", "/codex/api/install/cancel", map[string]string{"id": id}, session, r.origin, true); w.Code != 200 {
		t.Fatal("cancel failed")
	}
	if enroll(b) != 403 {
		t.Fatal("cancelled package enrolled")
	}
	b, id = download()
	if enroll(b) != 200 {
		t.Fatal("valid enrollment failed")
	}
	if enroll(b) != 403 {
		t.Fatal("package replay allowed")
	}
	w := request("GET", "/codex/api/install/status?id="+id, nil, session, "", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"paired"`) || strings.Contains(w.Body.String(), "token") {
		t.Fatal("paired tracking or credential disclosure")
	}
	b, _ = download()
	now = now.Add(10 * time.Minute)
	if enroll(b) != 403 {
		t.Fatal("expired package enrolled")
	}
}
func template(t *testing.T, path, name string) {
	t.Helper()
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	w, e := z.Create(name)
	if e != nil {
		t.Fatal(e)
	}
	io.WriteString(w, "test fixture, not a real installer")
	z.Close()
	f.Close()
}
func TestPersonalizeInstallerRejectsUnsafeTemplate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.zip")
	for _, name := range []string{"../secret", "pairing.json", "directory/file"} {
		template(t, p, name)
		if _, e := personalizeInstaller(p, PairingBundle{}); e == nil {
			t.Fatal("unsafe archive accepted", name)
		}
	}
}
func TestReadPairingBundleValidatesPlatformExpiryAndOrigin(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pairing.json")
	now := time.Now()
	b := PairingBundle{Version: 1, Relay: "https://portal.test", Code: Token(), Name: "test", Platform: runtime.GOOS + "-" + runtime.GOARCH, Expires: now.Add(time.Minute).Unix()}
	check := func(v PairingBundle) error {
		os.WriteFile(p, Raw(v), 0600)
		_, e := ReadPairingBundle(p, now)
		return e
	}
	if e := check(b); e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*PairingBundle){func(v *PairingBundle) { v.Expires = now.Unix() }, func(v *PairingBundle) { v.Platform = "wrong-platform" }, func(v *PairingBundle) { v.Relay = "http://public.example" }, func(v *PairingBundle) { v.Code = "invalid" }} {
		v := b
		change(&v)
		if check(v) == nil {
			t.Fatal("invalid pairing metadata accepted")
		}
	}
}
