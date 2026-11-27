package main

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"flag"
	"fmt"
	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/motoneko/qizhan-codex-remote/internal/bridge"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "init" {
		fs := flag.NewFlagSet("init", flag.ExitOnError)
		dir := fs.String("dir", "private", "private configuration directory")
		fs.Parse(os.Args[2:])
		path := filepath.Join(*dir, "relay.env")
		if _, e := os.Stat(path); !os.IsNotExist(e) {
			log.Fatal("configuration already exists")
		}
		b := make([]byte, 20)
		rand.Read(b)
		secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
		private, public, e := webpush.GenerateVAPIDKeys()
		if e != nil {
			log.Fatal(e)
		}
		body := "QIZHAN_VAPID_PRIVATE=" + private + "\nQIZHAN_VAPID_PUBLIC=" + public + "\nQIZHAN_GATEWAY_KEY=" + bridge.Token() + "\nQIZHAN_TOTP_SECRET=" + secret + "\nQIZHAN_ORIGIN=https://sg.996cjz.com\n"
		if e := bridge.WritePrivate(path, []byte(body)); e != nil {
			log.Fatal(e)
		}
		uri := "otpauth://totp/Qizhan:Codex?secret=" + secret + "&issuer=Qizhan&algorithm=SHA1&digits=6&period=30\n"
		if e := bridge.WritePrivate(filepath.Join(*dir, "totp-enrollment.txt"), []byte(uri)); e != nil {
			log.Fatal(e)
		}
		fmt.Println("Private configuration and authenticator enrollment file created; values are not printed.")
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		c := http.Client{Timeout: 3 * time.Second}
		resp, e := c.Get("http://127.0.0.1:8094/codex/healthz")
		if e != nil || resp.StatusCode != 200 {
			os.Exit(1)
		}
		resp.Body.Close()
		return
	}
	r, e := bridge.NewRelay(env("QIZHAN_STATE", "data/state.json"), os.Getenv("QIZHAN_ORIGIN"), os.Getenv("QIZHAN_GATEWAY_KEY"), os.Getenv("QIZHAN_TOTP_SECRET"), env("QIZHAN_WEB", "web/dist"))
	if e != nil {
		log.Fatal(e)
	}
	r.DownloadDir = env("QIZHAN_DOWNLOADS", "bin/installers")
	s := &http.Server{Addr: env("QIZHAN_LISTEN", "127.0.0.1:8094"), Handler: r, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 65 * time.Second, MaxHeaderBytes: 16 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s.Shutdown(c)
	}()
	log.Print("relay started")
	if e = s.ListenAndServe(); e != nil && e != http.ErrServerClosed {
		log.Fatal(e)
	}
}
func env(k, f string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return f
}
