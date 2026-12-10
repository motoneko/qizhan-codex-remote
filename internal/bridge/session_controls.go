package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// The browser chooses a bounded preset; it cannot submit arbitrary native
// configuration, sandbox roots, instructions or tool permission rules.
func validApprovalMode(mode string) bool {
	switch mode {
	case "default", "readonly", "yolo", "dangerous", "accept-edits", "auto", "plan":
		return true
	}
	return false
}
func validateSessionControls(method string, p map[string]json.RawMessage) error {
	for key, raw := range p {
		if key != "threadId" && !(method == "bridge/session/settings/update" && (key == "approvalMode" || key == "model" || key == "effort")) {
			return errors.New("unsupported session setting")
		}
		var value string
		if json.Unmarshal(raw, &value) != nil || value == "" || len(value) > 200 {
			return errors.New("invalid session setting")
		}
		if key == "approvalMode" && !validApprovalMode(value) {
			return errors.New("invalid approval mode")
		}
	}
	if len(p["threadId"]) == 0 || (method == "bridge/session/settings/update" && len(p) < 2) {
		return errors.New("session setting required")
	}
	return nil
}
func codexPreset(mode string) (string, map[string]any, bool) {
	switch mode {
	case "yolo":
		return "never", map[string]any{"type": "dangerFullAccess"}, true
	case "readonly":
		return "on-request", map[string]any{"type": "readOnly", "networkAccess": false}, true
	case "default":
		return "on-request", map[string]any{"type": "workspaceWrite", "writableRoots": []string{}, "networkAccess": false, "excludeTmpdirEnvVar": false, "excludeSlashTmp": false}, true
	}
	return "", nil, false
}
func permissionSnapshot(fields map[string]any) map[string]any {
	sandbox := obj(fields["sandboxPolicy"])
	if len(sandbox) == 0 {
		sandbox = obj(fields["sandbox"])
	}
	approval, ok := fields["approvalPolicy"]
	if !ok || len(sandbox) == 0 {
		return nil
	}
	mode := "custom"
	if approval == "never" && sandbox["type"] == "dangerFullAccess" {
		mode = "yolo"
	}
	if approval == "on-request" && sandbox["networkAccess"] == false {
		if sandbox["type"] == "readOnly" {
			mode = "readonly"
		}
		if sandbox["type"] == "workspaceWrite" && len(Raw(sandbox["writableRoots"])) == 2 {
			mode = "default"
		}
	}
	return map[string]any{"approvalMode": mode, "approvalPolicy": approval, "sandbox": sandbox["type"]}
}
func (a *Agent) rememberPermissions(id string, fields map[string]any) {
	state := permissionSnapshot(fields)
	if id == "" || state == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.permissions == nil || len(a.permissions) > 512 {
		a.permissions = map[string]map[string]any{}
	}
	a.permissions[id] = state
	if a.permissionEpoch == nil {
		a.permissionEpoch = map[string]uint64{}
	}
	a.permissionEpoch[id]++
}
func (a *Agent) sessionControls(ctx context.Context, c *Client, method string, p map[string]any) RPC {
	if c.acp != nil {
		r, e := c.acp.sessionControls(ctx, method, p)
		if e != nil {
			return *Err("agy 设置响应中断，请同步设置确认结果")
		}
		return r
	}
	id := str(p["threadId"])
	if method == "bridge/session/settings/read" {
		a.mu.Lock()
		state := a.permissions[id]
		a.mu.Unlock()
		if state == nil {
			state = map[string]any{"approvalMode": "unknown"}
		}
		return RPC{Result: Raw(state)}
	}
	if len(p) != 2 || p["approvalMode"] == nil {
		return *Err("Codex 模型与推理请使用模型设置")
	}
	approval, sandbox, ok := codexPreset(str(p["approvalMode"]))
	if !ok {
		return *Err("此审批模式不适用于 Codex")
	}
	r, e := c.Call(ctx, "thread/read", map[string]any{"threadId": id, "includeTurns": false})
	if e != nil {
		return *Err("无法读取当前会话")
	}
	if r.Error != nil {
		return r
	}
	if str(obj(obj(acpResult(r)["thread"])["status"])["type"]) == "active" {
		return *Err("请等待当前任务结束后切换审批模式")
	}
	if str(obj(obj(acpResult(r)["thread"])["status"])["type"]) == "notLoaded" {
		r, e = c.Call(ctx, "thread/resume", map[string]any{"threadId": id, "excludeTurns": true})
		if e != nil {
			return *Err("无法连接当前会话")
		}
		if r.Error != nil {
			return r
		}
	}
	a.mu.Lock()
	epoch := a.permissionEpoch[id]
	a.mu.Unlock()
	r, e = c.Call(ctx, "thread/settings/update", map[string]any{"threadId": id, "approvalPolicy": approval, "sandboxPolicy": sandbox})
	if e != nil {
		return *Err("设置响应中断，请同步会话确认结果")
	}
	if r.Error != nil {
		return r
	}
	// The native settings notification confirms changes even for new empty
	// threads whose rollout cannot yet be resumed.
	for i := 0; i < 40; i++ {
		a.mu.Lock()
		state, changed := a.permissions[id], a.permissionEpoch[id] > epoch
		a.mu.Unlock()
		if changed {
			return RPC{Result: Raw(state)}
		}
		select {
		case <-ctx.Done():
			return *Err("设置确认超时，请同步会话")
		case <-time.After(25 * time.Millisecond):
		}
	}
	r, e = c.Call(ctx, "thread/resume", map[string]any{"threadId": id, "excludeTurns": true})
	if e != nil {
		return *Err("设置已提交，但确认失败，请同步会话")
	}
	if r.Error != nil {
		return r
	}
	a.rememberPermissions(id, acpResult(r))
	state := permissionSnapshot(acpResult(r))
	if state == nil {
		return *Err("原生端未返回实际审批策略，请更新连接端")
	}
	return RPC{Result: Raw(state)}
}
