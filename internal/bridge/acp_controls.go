package bridge

import (
	"context"
	"encoding/json"
	"errors"
)

func agyOption(settings acpObj, category string) acpObj {
	for _, o := range objs(settings["configOptions"]) {
		if o["category"] == category && o["type"] == "select" {
			return o
		}
	}
	return nil
}
func optionValues(o acpObj) []acpObj {
	var result []acpObj
	for _, v := range objs(o["options"]) {
		if v["value"] != nil {
			result = append(result, v)
		} else {
			result = append(result, objs(v["options"])...)
		}
	}
	return result
}
func optionAccepts(o acpObj, value string) bool {
	for _, v := range optionValues(o) {
		if v["value"] == value {
			return true
		}
	}
	return false
}

// Caller holds a.mu. Return a detached, bounded UI schema, not native metadata.
func (a *acpAdapter) controlSnapshot(id string, s *acpSession) acpObj {
	mode := str(agyOption(s.settings, "mode")["currentValue"])
	if mode == "" {
		mode = str(obj(s.settings["modes"])["currentModeId"])
	}
	if a.unrestricted[id] {
		mode = "dangerous"
	}
	if mode == "" {
		mode = "unknown"
	}
	out := acpObj{"approvalMode": mode, "scope": "remote-session", "configOptions": []acpObj{}}
	options := []acpObj{}
	for _, cat := range []string{"model", "thought_level", "mode"} {
		o := agyOption(s.settings, cat)
		if o == nil {
			continue
		}
		values := []acpObj{}
		for _, v := range optionValues(o) {
			values = append(values, acpObj{"value": v["value"], "name": v["name"]})
		}
		options = append(options, acpObj{"id": o["id"], "category": cat, "currentValue": o["currentValue"], "options": values})
	}
	out["configOptions"] = options
	return out
}
func (a *acpAdapter) setNativeOption(ctx context.Context, wire *acpWire, id, category, value string) (RPC, error) {
	a.mu.Lock()
	s := a.sessions[id]
	o := agyOption(s.settings, category)
	if !optionAccepts(o, value) {
		a.mu.Unlock()
		return *Err("此会话未提供所选模型、推理强度或审批模式"), nil
	}
	configID := o["id"]
	a.mu.Unlock()
	r, e := wire.call(ctx, "session/set_config_option", acpObj{"sessionId": id, "configId": configID, "value": value})
	if e != nil || r.Error != nil {
		return r, e
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if opts := acpResult(r)["configOptions"]; opts != nil {
		s.settings["configOptions"] = opts
	}
	if str(agyOption(s.settings, category)["currentValue"]) != value {
		return *Err("agy 未确认设置生效，请同步设置"), nil
	}
	return r, nil
}
func (a *acpAdapter) sessionControls(ctx context.Context, method string, p acpObj) (RPC, error) {
	id := str(p["threadId"])
	a.mu.Lock()
	s := a.sessions[id]
	if s == nil {
		a.mu.Unlock()
		return *Err("请先打开此 agy 会话"), nil
	}
	if method == "bridge/session/settings/read" {
		out := a.controlSnapshot(id, s)
		a.mu.Unlock()
		return RPC{Result: Raw(out)}, nil
	}
	if s.busy || s.loading || s.changing {
		a.mu.Unlock()
		return *Err("请等待当前任务结束后修改会话设置"), nil
	}
	if agySessionOpen(a.presenceDir, id) && agyRuntimeState(a.presenceDir, id) != "idle" {
		a.mu.Unlock()
		return *Err("原生终端仍在执行或状态未知，请等待空闲后修改设置"), nil
	}
	mode := str(p["approvalMode"])
	if mode != "" && mode != "dangerous" && mode != "default" && mode != "accept-edits" && mode != "auto" && mode != "plan" {
		a.mu.Unlock()
		return *Err("此审批模式不适用于 agy"), nil
	}
	oldBypass := a.unrestricted[id]
	targetBypass := oldBypass
	if mode != "" {
		targetBypass = mode == "dangerous"
	}
	// Native startup flag applies to the remote execution process only. The
	// user's separate terminal process and its startup flags are never changed.
	oldSettings := acpObj{}
	json.Unmarshal(Raw(s.settings), &oldSettings)
	wire := a.sessionWire(id)
	if targetBypass {
		wire = a.bypassWire
	} else {
		wire = a.wire
	}
	if wire == nil {
		a.mu.Unlock()
		return *Err("agy 执行器未连接"), nil
	}
	s.changing = true
	loaded, cwd := s.loaded, s.meta["cwd"]
	a.mu.Unlock()
	defer func() { a.mu.Lock(); s.changing = false; a.mu.Unlock() }()
	if !loaded {
		r, e := a.load(ctx, id)
		if e != nil || r.Error != nil {
			return r, e
		}
	}
	a.mu.Lock()
	oldSettings = acpObj{}
	json.Unmarshal(Raw(s.settings), &oldSettings)
	oldTurns := s.turns
	a.mu.Unlock()
	committed := false
	defer func() {
		if !committed && targetBypass != oldBypass {
			a.mu.Lock()
			s.settings = oldSettings
			s.turns = oldTurns
			a.mu.Unlock()
		}
	}()
	if targetBypass != oldBypass {
		a.mu.Lock()
		s.loading = true
		s.turns = nil
		a.mu.Unlock()
		r, e := wire.call(ctx, "session/load", acpObj{"sessionId": id, "cwd": cwd, "mcpServers": []any{}})
		a.mu.Lock()
		s.loading = false
		if e == nil && r.Error == nil {
			s.settings = acpResult(r)
			a.finish(s, "completed")
		}
		a.mu.Unlock()
		if e != nil || r.Error != nil {
			return r, e
		}
		// Preserve model/thinking selections when changing the native process.
		for _, cat := range []string{"model", "thought_level"} {
			value := str(agyOption(oldSettings, cat)["currentValue"])
			if value == "" {
				continue
			}
			r, e = a.setNativeOption(ctx, wire, id, cat, value)
			if e != nil || r.Error != nil {
				a.mu.Lock()
				s.settings = oldSettings
				a.mu.Unlock()
				return r, e
			}
		}
	}
	for _, field := range []struct{ key, category string }{{"model", "model"}, {"effort", "thought_level"}, {"approvalMode", "mode"}} {
		value := str(p[field.key])
		if value == "" || value == "dangerous" {
			continue
		}
		r, e := a.setNativeOption(ctx, wire, id, field.category, value)
		if e != nil || r.Error != nil {
			if targetBypass != oldBypass {
				a.mu.Lock()
				s.settings = oldSettings
				a.mu.Unlock()
			}
			return r, e
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if targetBypass != oldBypass {
		if err := a.saveApprovalMode(id, targetBypass); err != nil {
			s.settings = oldSettings
			return *Err("审批模式保存失败，未切换执行器"), nil
		}
	}
	committed = true
	out := a.controlSnapshot(id, s)
	a.emit("bridge/session/settings/updated", acpObj{"threadId": id, "settings": out})
	return RPC{Result: Raw(out)}, nil
}
func (a *acpAdapter) saveApprovalMode(id string, enabled bool) error {
	if !agyPresenceID.MatchString(id) {
		return errors.New("invalid agy session ID")
	}
	if a.unrestricted == nil {
		a.unrestricted = map[string]bool{}
	}
	previous := a.unrestricted[id]
	if enabled {
		a.unrestricted[id] = true
	} else {
		delete(a.unrestricted, id)
	}
	if a.policyFile != "" {
		if e := WritePrivate(a.policyFile, Raw(a.unrestricted)); e != nil {
			if previous {
				a.unrestricted[id] = true
			} else {
				delete(a.unrestricted, id)
			}
			return e
		}
	}
	return nil
}
