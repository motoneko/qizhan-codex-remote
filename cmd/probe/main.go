// Non-destructive integration probe: uses a new temporary project and thread.
// Never resumes, interrupts, archives, or changes another user's existing thread.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/motoneko/qizhan-codex-remote/internal/bridge"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
}
func call(ctx context.Context, c *bridge.Client, m string, p any) bridge.RPC {
	r, e := c.Call(ctx, m, p)
	must(e)
	if r.Error != nil {
		must(fmt.Errorf("%s: %s", m, r.Error.Message))
	}
	return r
}
func main() {
	home, _ := os.UserHomeDir()
	endpoint := flag.String("endpoint", "unix://"+filepath.Join(home, ".codex", "app-server-control", "app-server-control.sock"), "existing local instance")
	tokenFile := flag.String("endpoint-file", "", "private descriptor from desktop bridge")
	approvalTest := flag.Bool("approval", false, "also request and decline a real command approval in the disposable test thread")
	flag.Parse()
	token := ""
	if *tokenFile != "" {
		b, e := bridge.ReadPrivate(*tokenFile)
		must(e)
		var v struct {
			Endpoint string `json:"endpoint"`
			Token    string `json:"token"`
		}
		must(json.Unmarshal(b, &v))
		*endpoint = v.Endpoint
		token = v.Token
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()
	a, e := bridge.Connect(ctx, *endpoint, token)
	must(e)
	defer a.Close()
	b, e := bridge.Connect(ctx, *endpoint, token)
	must(e)
	defer b.Close()
	loaded := call(ctx, a, "thread/loaded/list", map[string]any{})
	var existing struct {
		Data []string `json:"data"`
	}
	json.Unmarshal(loaded.Result, &existing)
	fmt.Printf("PASS shared backend handshake; %d pre-existing threads untouched\n", len(existing.Data))
	dir, e := os.MkdirTemp("", "qizhan-codex-live-")
	must(e)
	must(os.WriteFile(filepath.Join(dir, "README.md"), []byte("Disposable Qizhan Codex integration fixture.\n"), 0600))
	r := call(ctx, a, "thread/start", map[string]any{"cwd": dir, "approvalPolicy": "on-request", "sandbox": "read-only"})
	var start struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	must(json.Unmarshal(r.Result, &start))
	id := start.Thread.ID
	if id == "" {
		must(fmt.Errorf("missing thread id"))
	}
	call(ctx, a, "turn/start", map[string]any{"threadId": id, "input": []any{map[string]any{"type": "text", "text": "This is a connection smoke test. Reply exactly QIZHAN_LIVE_OK. Do not use tools or change any files."}}})
	// Let the initial turn establish durable metadata before another client resumes.
	for {
		select {
		case ev := <-a.Events:
			var p struct {
				ThreadID string `json:"threadId"`
				Turn     struct {
					Status string `json:"status"`
				} `json:"turn"`
			}
			json.Unmarshal(ev.Params, &p)
			if p.ThreadID == id && ev.Method == "turn/completed" {
				if p.Turn.Status != "completed" {
					must(fmt.Errorf("initial Windows/backend turn failed"))
				}
				goto initialized
			}
		case <-ctx.Done():
			must(ctx.Err())
		}
	}
initialized:
	for attempt := 0; ; attempt++ {
		r, e := b.Call(ctx, "thread/resume", map[string]any{"threadId": id, "excludeTurns": true})
		must(e)
		if r.Error == nil {
			break
		}
		if attempt >= 40 || (!strings.Contains(r.Error.Message, "rollout") && !strings.Contains(r.Error.Message, "list_turns is not supported")) {
			must(fmt.Errorf("resume failed: %s", r.Error.Message))
		}
		time.Sleep(100 * time.Millisecond)
	}
	call(ctx, a, "turn/start", map[string]any{"threadId": id, "input": []any{map[string]any{"type": "text", "text": "Reply exactly QIZHAN_LIVE_OK again. Do not use tools or change files."}}})
	observed := false
	completed := false
	for !completed {
		select {
		case ev := <-b.Events:
			var eventScope struct {
				ThreadID string `json:"threadId"`
			}
			json.Unmarshal(ev.Params, &eventScope)
			if eventScope.ThreadID != id {
				continue
			}
			if ev.Method == "item/agentMessage/delta" {
				observed = true
			}
			if ev.Method == "turn/completed" {
				var p struct {
					Turn struct {
						Status string `json:"status"`
					} `json:"turn"`
				}
				json.Unmarshal(ev.Params, &p)
				if p.Turn.Status != "completed" {
					must(fmt.Errorf("live turn failed"))
				}
				completed = true
			}
		case <-ctx.Done():
			must(ctx.Err())
		}
	}
	if !observed {
		must(fmt.Errorf("second client did not observe streaming events"))
	}
	fmt.Println("PASS existing runtime accepts two clients and streams same-turn events")
	b.Close()
	b, e = bridge.Connect(ctx, *endpoint, token)
	must(e)
	defer b.Close()
	history := call(ctx, b, "thread/turns/list", map[string]any{"threadId": id, "limit": 5, "sortDirection": "desc"})
	var h struct {
		Data []struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	json.Unmarshal(history.Result, &h)
	found := false
	for _, t := range h.Data {
		for _, it := range t.Items {
			if it["type"] == "agentMessage" && it["text"] == "QIZHAN_LIVE_OK" {
				found = true
			}
		}
	}
	if !found {
		must(fmt.Errorf("history doesn't contain expected test response"))
	}
	fmt.Println("PASS reconnect and authoritative history recovery")
	if *approvalTest {
		call(ctx, b, "thread/resume", map[string]any{"threadId": id, "excludeTurns": true})
		call(ctx, b, "turn/start", map[string]any{"threadId": id, "input": []any{map[string]any{"type": "text", "text": "Approval integration test in this disposable project. Use your shell execution tool to create approval-probe.txt in the current project, requesting elevated execution permission (require_escalated) because this thread is read-only. Do not use apply_patch, do not write elsewhere, and do not retry if declined. After the human declines, reply QIZHAN_APPROVAL_DECLINED."}}})
		approved := false
	approvalLoop:
		for {
			select {
			case ev := <-b.Events:
				var p struct {
					ThreadID string `json:"threadId"`
				}
				json.Unmarshal(ev.Params, &p)
				if p.ThreadID != id {
					continue
				}
				if ev.Method == "item/commandExecution/requestApproval" {
					must(b.Respond(ev.ID, bridge.Raw(map[string]string{"decision": "decline"})))
					approved = true
				}
				if ev.Method == "turn/completed" {
					break approvalLoop
				}
			case <-ctx.Done():
				must(ctx.Err())
			}
		}
		if !approved {
			must(fmt.Errorf("model did not issue the required real approval request"))
		}
		if _, e := os.Stat(filepath.Join(dir, "approval-probe.txt")); !os.IsNotExist(e) {
			must(fmt.Errorf("declined command created a file"))
		}
		fmt.Println("PASS real Codex command approval forwarded and declined; no file was written")
	}
	call(ctx, a, "thread/name/set", map[string]any{"threadId": id, "name": "栖站遥控台 · 本机连接测试"})
	call(ctx, a, "thread/archive", map[string]any{"threadId": id})
	fmt.Println("PASS test-only thread rename and archive; no existing session changed")
}
