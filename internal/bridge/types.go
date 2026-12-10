package bridge

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/gorilla/websocket"
	"net/http"
	"strings"
	"sync"
	"time"
)

const MaxMessage = 8 << 20

type RPC struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *RPCError       `json:"error,omitempty"`
}
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}
type Envelope struct {
	Kind  string `json:"kind"`
	ID    string `json:"id,omitempty"`
	RPC   *RPC   `json:"rpc,omitempty"`
	Info  *Info  `json:"info,omitempty"`
	Error string `json:"error,omitempty"`
}
type Info struct {
	Provider     string   `json:"provider,omitempty"`
	Name         string   `json:"name"`
	Platform     string   `json:"platform"`
	Version      string   `json:"version"`
	Projects     []string `json:"projects"`
	Ready        bool     `json:"ready"`
	Diagnostic   string   `json:"diagnostic,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}
type Socket struct {
	C  *websocket.Conn
	mu sync.Mutex
}

func (s *Socket) Write(v any) error {
	return s.writeSnapshot(func() any { return v })
}

// Capture mutable state after earlier writers finish. A snapshot created before
// waiting for the write lock could otherwise overwrite a newer notification.
func (s *Socket) writeSnapshot(snapshot func() any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.C.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return s.C.WriteJSON(snapshot())
}
func Token() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func Hash(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func MAC(key, body string) string {
	h := hmac.New(sha256.New, []byte(key))
	h.Write([]byte(body))
	return hex.EncodeToString(h.Sum(nil))
}
func Equal(a, b string) bool { return hmac.Equal([]byte(a), []byte(b)) }
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func Decode(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	return d.Decode(v)
}
func Raw(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
func Fail(w http.ResponseWriter, status int, msg string) {
	JSON(w, status, map[string]string{"error": msg})
}
func Err(msg string) *RPC { return &RPC{Error: &RPCError{-32000, msg}} }

var ReadMethods = map[string]bool{"bridge/session/settings/read": true, "bridge/repo/read": true, "bridge/workspace/read": true, "bridge/workspace/status": true, "bridge/state": true, "bridge/questions": true, "bridge/messages": true, "bridge/projects": true, "bridge/project/threads": true, "thread/list": true, "thread/loaded/list": true, "thread/read": true, "thread/turns/list": true, "thread/items/list": true, "thread/turns/items/list": true, "model/list": true}
var WriteMethods = map[string]bool{"bridge/session/settings/update": true, "bridge/repo/write": true, "bridge/workspace/prepare": true, "bridge/workspace/start": true, "bridge/queue/add": true, "bridge/queue/remove": true, "thread/start": true, "thread/resume": true, "thread/fork": true, "thread/name/set": true, "thread/archive": true, "thread/unarchive": true, "thread/unsubscribe": true, "turn/start": true, "turn/steer": true, "turn/interrupt": true, "bridge/respond": true, "thread/settings/update": true, "turn/settings/update": true, "thread/compact/start": true}

func Allowed(method string) bool { return ReadMethods[method] || WriteMethods[method] }
func ValidateRPC(r RPC) error {
	if !Allowed(r.Method) {
		return errors.New("unsupported operation")
	}
	var p map[string]json.RawMessage
	if json.Unmarshal(r.Params, &p) != nil || p == nil {
		return errors.New("invalid parameters")
	}
	if strings.HasPrefix(r.Method, "bridge/session/settings/") {
		if err := validateSessionControls(r.Method, p); err != nil {
			return err
		}
	}
	if raw, ok := p["approvalMode"]; ok {
		var mode string
		if (r.Method != "thread/start" && r.Method != "bridge/session/settings/update") || json.Unmarshal(raw, &mode) != nil || !validApprovalMode(mode) {
			return errors.New("invalid approval mode")
		}
	}
	if r.Method == "thread/settings/update" || r.Method == "turn/settings/update" || r.Method == "thread/compact/start" {
		if err := validateInteractiveParams(r.Method, p); err != nil {
			return err
		}
	}
	if r.Method == "bridge/questions" || r.Method == "bridge/messages" {
		for key, raw := range p {
			if key != "threadId" && key != "turnId" && key != "cursor" && !(r.Method == "bridge/messages" && key == "after") {
				return errors.New("unsupported question history field")
			}
			if (key == "cursor" || key == "after") && string(raw) == "null" {
				continue
			}
			var value string
			if json.Unmarshal(raw, &value) != nil || value == "" || len(value) > 16000 {
				return errors.New("invalid question history parameters")
			}
		}
		if len(p["threadId"]) == 0 || len(p["turnId"]) == 0 {
			return errors.New("thread and turn required")
		}
	}
	var repositoryAction string
	json.Unmarshal(p["action"], &repositoryAction)
	codeComment := strings.HasPrefix(r.Method, "bridge/repo/") && repositoryAction == "review-comment"
	if strings.HasPrefix(r.Method, "bridge/repo/") || strings.HasPrefix(r.Method, "bridge/workspace/") {
		allowed := map[string]bool{"cwd": true, "provider": true, "owner": true, "repo": true, "action": true, "number": true, "sha": true, "branch": true, "base": true, "title": true, "body": true, "issue": true, "marker": true, "runId": true, "role": true, "operationId": r.Method == "bridge/workspace/status", "path": codeComment, "line": codeComment}
		for key, raw := range p {
			if !allowed[key] {
				return errors.New("unsupported repository parameter")
			}
			if key == "number" || key == "line" {
				var number int
				if json.Unmarshal(raw, &number) != nil || number < 1 {
					return errors.New("invalid resource number")
				}
			} else {
				var value string
				if json.Unmarshal(raw, &value) != nil || len(value) > 50000 || strings.ContainsRune(value, '\x00') {
					return errors.New("invalid repository value")
				}
			}
		}
		if len(p["cwd"]) == 0 {
			return errors.New("project directory required")
		}
	}
	// Never accept browser-controlled configuration or permission overrides.
	for _, k := range []string{"config", "baseInstructions", "developerInstructions", "approvalPolicy", "approvalsReviewer", "sandbox", "sandboxPolicy", "permissions", "dynamicTools", "path", "toolOutput"} {
		if _, ok := p[k]; ok {
			if k == "path" && codeComment {
				continue
			}
			return errors.New("configuration changes are local-only")
		}
	}
	if strings.HasPrefix(r.Method, "turn/") && len(p["threadId"]) == 0 {
		return errors.New("thread required")
	}
	if r.Method == "turn/start" || r.Method == "turn/steer" || r.Method == "bridge/queue/add" {
		var inputs []map[string]any
		if json.Unmarshal(p["input"], &inputs) != nil || len(inputs) == 0 || len(inputs) > 8 {
			return errors.New("invalid input")
		}
		for _, in := range inputs {
			switch in["type"] {
			case "text":
				if t, ok := in["text"].(string); !ok || len(t) > 100000 {
					return errors.New("invalid text")
				}
			case "image":
				if t, ok := in["url"].(string); !ok || !strings.HasPrefix(t, "data:image/") || len(t) > 4<<20 {
					return errors.New("only inline images allowed")
				}
			default:
				return errors.New("unsupported input")
			}
		}
	}
	return nil
}
