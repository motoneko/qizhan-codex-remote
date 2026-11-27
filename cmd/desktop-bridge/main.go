// desktop-bridge preserves the desktop app's stdio contract while launching the
// same Codex backend on an authenticated loopback WebSocket. It never attaches
// to, kills, or restarts a pre-existing desktop process.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"github.com/motoneko/qizhan-codex-remote/internal/bridge"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type config struct {
	RealCodex    string `json:"realCodex"`
	EndpointFile string `json:"endpointFile"`
}

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, "Qizhan desktop bridge:", e)
		os.Exit(1)
	}
}
func run() error {
	home, _ := os.UserHomeDir()
	path := os.Getenv("QIZHAN_DESKTOP_CONFIG")
	if path == "" {
		path = filepath.Join(home, ".qizhan-codex", "desktop.json")
	}
	b, e := bridge.ReadPrivate(path)
	if e != nil {
		return fmt.Errorf("private desktop configuration unavailable")
	}
	var cfg config
	if json.Unmarshal(b, &cfg) != nil || cfg.RealCodex == "" || cfg.EndpointFile == "" {
		return fmt.Errorf("invalid desktop configuration")
	}
	exe, _ := os.Executable()
	if strings.EqualFold(filepath.Clean(exe), filepath.Clean(cfg.RealCodex)) {
		return fmt.Errorf("recursive executable configuration")
	}
	args := os.Args[1:]
	isServer := len(args) > 0 && args[0] == "app-server"
	for _, a := range args {
		if a == "--help" || a == "-h" {
			isServer = false
		}
	}
	if !isServer {
		cmd := exec.Command(cfg.RealCodex, args...)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	// Preserve native desktop overrides (plugins, tools, cwd) exactly. Only transport changes.
	for _, a := range args {
		if a == "--listen" || strings.HasPrefix(a, "--listen=") || strings.HasPrefix(a, "--ws-") {
			return fmt.Errorf("unexpected explicit transport; refusing to override it")
		}
	}
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		return e
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	endpoint := "ws://127.0.0.1:" + strconv.Itoa(port)
	token := bridge.Token()
	args = append(args, "--listen", endpoint, "--ws-auth", "capability-token", "--ws-token-sha256", bridge.Hash(token))
	cmd := exec.Command(cfg.RealCodex, args...)
	cmd.Stderr = os.Stderr
	if e = cmd.Start(); e != nil {
		return e
	}
	defer cmd.Process.Kill()
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	var ws *websocket.Conn
	for i := 0; i < 100; i++ {
		select {
		case <-exited:
			return fmt.Errorf("Codex backend exited before connecting")
		default:
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		ws, _, e = websocket.DefaultDialer.DialContext(ctx, endpoint, http.Header{"Authorization": []string{"Bearer " + token}})
		cancel()
		if e == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if e != nil {
		return fmt.Errorf("Codex backend did not accept authenticated connection")
	}
	defer ws.Close()
	ws.SetReadLimit(bridge.MaxMessage)
	descriptor := bridge.Raw(map[string]any{"endpoint": endpoint, "token": token, "pid": cmd.Process.Pid, "created": time.Now().UTC()})
	if e = bridge.WritePrivate(cfg.EndpointFile, descriptor); e != nil {
		return e
	}
	defer os.Remove(cfg.EndpointFile)
	done := make(chan error, 2)
	go func() {
		scan := bufio.NewScanner(os.Stdin)
		scan.Buffer(make([]byte, 4096), bridge.MaxMessage)
		for scan.Scan() {
			if e := ws.WriteMessage(websocket.TextMessage, scan.Bytes()); e != nil {
				done <- e
				return
			}
		}
		done <- scan.Err()
	}()
	go func() {
		for {
			_, b, e := ws.ReadMessage()
			if e != nil {
				done <- e
				return
			}
			if _, e = os.Stdout.Write(append(b, '\n')); e != nil {
				done <- e
				return
			}
		}
	}()
	select {
	case <-done:
		return nil
	case <-exited:
		return nil
	}
}
