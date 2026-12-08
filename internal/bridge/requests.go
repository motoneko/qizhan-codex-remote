package bridge

import "encoding/json"

// Resolution can arrive without threadId. Recover its scope before deleting the
// pending request, so the browser still receives the authorized resolution.
// Completed turns cannot retain actionable approvals, even if the native client
// omits individual resolution notifications (notably ACP cancellation).
func (a *Agent) reconcileRequests(ev RPC) (RPC, []RPC) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(ev.ID) > 0 && ApprovalMethods[ev.Method] {
		if a.pending == nil {
			a.pending = map[string]RPC{}
		}
		a.pending[string(ev.ID)] = ev
	}
	if ev.Method == "serverRequest/resolved" {
		var p map[string]json.RawMessage
		if json.Unmarshal(ev.Params, &p) == nil {
			key := string(p["requestId"])
			if old, ok := a.pending[key]; ok && (len(p["threadId"]) == 0 || string(p["threadId"]) == `""`) {
				var scope map[string]json.RawMessage
				if json.Unmarshal(old.Params, &scope) == nil {
					p["threadId"] = scope["threadId"]
					ev.Params = Raw(p)
				}
			}
			delete(a.pending, key)
			delete(a.answeredRequests, key)
		}
	}
	var resolved []RPC
	if ev.Method == "turn/completed" {
		var p struct {
			ThreadID string `json:"threadId"`
			Turn     struct {
				ID string `json:"id"`
			} `json:"turn"`
		}
		if json.Unmarshal(ev.Params, &p) == nil && p.ThreadID != "" && p.Turn.ID != "" {
			for key, request := range a.pending {
				var scope struct {
					ThreadID string `json:"threadId"`
					TurnID   string `json:"turnId"`
				}
				if json.Unmarshal(request.Params, &scope) == nil && scope.ThreadID == p.ThreadID && scope.TurnID == p.Turn.ID {
					delete(a.pending, key)
					delete(a.answeredRequests, key)
					resolved = append(resolved, RPC{Method: "serverRequest/resolved", Params: Raw(map[string]any{"threadId": p.ThreadID, "requestId": request.ID})})
				}
			}
		}
	}
	return ev, resolved
}
