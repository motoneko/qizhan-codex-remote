package bridge

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAssetCompressionRevalidationAndSessionGate(t *testing.T) {
	dir := t.TempDir()
	if e := os.Mkdir(filepath.Join(dir, "assets"), 0700); e != nil {
		t.Fatal(e)
	}
	name := "app-ABCDEFG2.js"
	data := []byte(strings.Repeat("console.log('asset');", 100))
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	gz.Write(data)
	gz.Close()
	for suffix, body := range map[string][]byte{"": data, ".gz": compressed.Bytes(), ".br": []byte("precompressed-brotli")} {
		if e := os.WriteFile(filepath.Join(dir, "assets", name+suffix), body, 0600); e != nil {
			t.Fatal(e)
		}
	}
	relay, e := NewRelay(filepath.Join(dir, "state"), "https://portal.test", strings.Repeat("k", 64), "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP", dir)
	if e != nil {
		t.Fatal(e)
	}
	relay.now = func() time.Time { return time.Unix(1000, 0) }
	call := func(method, path, encoding, etag string, authenticated bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/codex/assets/"+path, nil)
		req.Header.Set("Accept-Encoding", encoding)
		req.Header.Set("If-None-Match", etag)
		if authenticated {
			req.Header.Set("X-Qizhan-Time", "1000")
			req.Header.Set("X-Qizhan-Session", strings.Repeat("s", 64))
			req.Header.Set("X-Qizhan-Signature", GatewaySignature(relay.gateway, "1000", strings.Repeat("s", 64), method, req.URL.RequestURI()))
		}
		w := httptest.NewRecorder()
		relay.ServeHTTP(w, req)
		return w
	}
	for encoding, want := range map[string]string{"br, gzip": "br", "gzip": "gzip", "br;q=0,gzip;q=0": "", "*;q=0.4, br;q=0": "gzip", "br;q=0.1,gzip;q=0.8": "gzip"} {
		w := call("GET", name, encoding, "", true)
		if w.Code != 200 || w.Header().Get("Content-Encoding") != want || w.Header().Get("Cache-Control") != "private, no-cache" || w.Header().Get("Vary") != "Accept-Encoding" {
			t.Fatalf("bad encoding %s: %d %v", encoding, w.Code, w.Header())
		}
		if want == "gzip" {
			r, e := gzip.NewReader(w.Body)
			if e != nil {
				t.Fatal(e)
			}
			got, _ := io.ReadAll(r)
			r.Close()
			if !bytes.Equal(got, data) {
				t.Fatal("corrupted gzip")
			}
		}
		etag := w.Header().Get("ETag")
		cached := call("GET", name, encoding, etag, true)
		if cached.Code != 304 || cached.Body.Len() != 0 || cached.Header().Get("X-Portal-Cache") != "revalidate" {
			t.Fatal("revalidation failed")
		}
		anonymous := call("GET", name, encoding, etag, false)
		if anonymous.Code != 401 || anonymous.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cache bypassed session")
		}
		head := call("HEAD", name, encoding, "", true)
		if head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("Content-Length") == "" {
			t.Fatal("HEAD failed")
		}
	}
	for _, bad := range []string{"missing-ABCDEFG2.js", "app.js", "app-ABCDEFG2.js.gz", "../state", "nested/app-ABCDEFG2.js", "meta.json"} {
		w := call("GET", bad, "gzip", "", true)
		if w.Code != 404 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unsafe/missing file %s: %d", bad, w.Code)
		}
	}
}
