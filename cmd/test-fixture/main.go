package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/motoneko/qizhan-codex-remote/internal/bridge"
	"github.com/motoneko/qizhan-codex-remote/internal/testcodex"
	"github.com/motoneko/qizhan-codex-remote/internal/testshare"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func main() {
	live := flag.String("live-endpoint", "", "opt-in real Codex endpoint; uses only a new temporary project")
	listen := flag.String("listen", "127.0.0.1:8095", "loopback listener")
	flag.Parse()
	if !strings.HasPrefix(*listen, "127.0.0.1:") {
		log.Fatal("fixture must use loopback")
	}
	dir, e := os.MkdirTemp("", "qizhan-fixture-")
	if e != nil {
		log.Fatal(e)
	}
	defer os.RemoveAll(dir)
	key := strings.Repeat("test-gateway", 5)
	secret := "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	origin := "http://" + *listen
	r, e := bridge.NewRelay(filepath.Join(dir, "state.json"), origin, key, secret, "web/dist")
	if e != nil {
		log.Fatal(e)
	}
	r.DownloadDir = "bin/installers"
	r.State.Devices["fixture-device"] = &bridge.Device{ID: "fixture-device", Name: "本机测试环境", TokenHash: bridge.Hash(strings.Repeat("t", 64))}
	r.State.Devices[testshare.Device] = &bridge.Device{ID: testshare.Device, Name: "Share fixture", TokenHash: bridge.Hash(testshare.Token), Info: bridge.Info{Provider: "agy"}}
	rs := httptest.NewServer(r)
	defer rs.Close()
	peer, e := testshare.Connect(rs.URL)
	if e != nil {
		log.Fatal(e)
	}
	defer peer.Close()
	cs := httptest.NewServer(testcodex.New(dir))
	defer cs.Close()
	a, e := bridge.NewAgent(bridge.AgentConfig{Relay: rs.URL, ID: "fixture-device", Token: strings.Repeat("t", 64), Name: "本机测试环境", Endpoint: func() string {
		if *live != "" {
			return *live
		}
		return "ws" + strings.TrimPrefix(cs.URL, "http")
	}(), Projects: []string{dir}, Journal: filepath.Join(dir, "journal")})
	if e != nil {
		log.Fatal(e)
	}
	go a.Run(context.Background())
	fmt.Println("fixture ready on loopback")
	log.Fatal(http.ListenAndServe(*listen, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/test/login" {
			http.SetCookie(w, &http.Cookie{Name: "test_session", Value: "fixture", Path: "/", HttpOnly: true})
			w.WriteHeader(204)
			return
		}
		if req.URL.Path == "/test/logout" {
			http.SetCookie(w, &http.Cookie{Name: "test_session", Value: "", Path: "/", MaxAge: -1})
			return
		}
		if req.URL.Path == "/codex/agent/enroll" || req.URL.Path == "/codex/agent/connect" {
			r.ServeHTTP(w, req)
			return
		}
		if strings.HasPrefix(req.URL.Path, "/agy/s/") {
			session := bridge.Hash("agy-share-gateway")
			ts := strconv.FormatInt(time.Now().Unix(), 10)
			req.Header.Set("X-Qizhan-Time", ts)
			req.Header.Set("X-Qizhan-Session", session)
			req.Header.Set("X-Qizhan-Signature", bridge.GatewaySignature(key, ts, session, req.Method, req.URL.RequestURI()))
			r.ServeHTTP(w, req)
			return
		}
		if c, e := req.Cookie("test_session"); e != nil || c.Value != "fixture" {
			bridge.Fail(w, 401, "请先登录")
			return
		}
		if req.URL.Path == "/portal-api/navigation" {
			bridge.JSON(w, 200, []map[string]string{{"id": "home", "title": "首页", "href": "/"}, {"id": "notes", "title": "Obsidian 笔记", "href": "/notes/"}, {"id": "codex", "title": "Codex 遥控台", "href": "/codex/"}})
			return
		}
		if req.URL.Path == "/portal-api/session" {
			bridge.JSON(w, 200, map[string]bool{"authenticated": true})
			return
		}
		if req.URL.Path == "/portal-assets/session-guard.js" {
			w.Header().Set("Content-Type", "text/javascript")
			return
		}
		if req.URL.Path == "/test/codex-endpoint" {
			bridge.JSON(w, 200, map[string]string{"endpoint": "ws" + strings.TrimPrefix(cs.URL, "http")})
			return
		}
		session := bridge.Hash("fixture")
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		req.Header.Set("X-Qizhan-Time", ts)
		req.Header.Set("X-Qizhan-Session", session)
		req.Header.Set("X-Qizhan-Signature", bridge.GatewaySignature(key, ts, session, req.Method, req.URL.RequestURI()))
		r.ServeHTTP(w, req)
	})))
}
