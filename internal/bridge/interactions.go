package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// The native settings schema also includes permissions and developer
// instructions. Expose only these three presentation/model controls.
func validateInteractiveParams(method string, p map[string]json.RawMessage) error {
	allowed := map[string]bool{"threadId": true}
	settings := method != "thread/compact/start"
	if settings {
		allowed["model"], allowed["effort"], allowed["serviceTier"] = true, true, true
	}
	if method == "turn/settings/update" {
		allowed["turnId"] = true
	}
	changes := 0
	for key, value := range p {
		if !allowed[key] {
			return errors.New("unsupported settings field")
		}
		if key == "serviceTier" && string(value) == "null" {
			changes++
			continue
		}
		var v string
		if json.Unmarshal(value, &v) != nil || strings.TrimSpace(v) == "" || len(v) > 200 || strings.ContainsAny(v, "\r\n\x00") {
			return errors.New("invalid settings value")
		}
		if key != "threadId" && key != "turnId" {
			changes++
		}
	}
	if len(p["threadId"]) == 0 || (method == "turn/settings/update" && len(p["turnId"]) == 0) {
		return errors.New("thread and turn identifiers required")
	}
	if settings && changes == 0 {
		return errors.New("no settings supplied")
	}
	return nil
}

func validateQuestionAnswers(params, result map[string]any) error {
	questions, ok := params["questions"].([]any)
	answers, valid := result["answers"].(map[string]any)
	if !ok || !valid || len(questions) == 0 || len(answers) != len(questions) {
		return errors.New("请回答全部问题")
	}
	for _, raw := range questions {
		q, ok := raw.(map[string]any)
		if !ok {
			return errors.New("invalid question")
		}
		id, _ := q["id"].(string)
		a, ok := answers[id].(map[string]any)
		if !ok || len(a) != 1 {
			return errors.New("回答格式错误")
		}
		values, ok := a["answers"].([]any)
		if !ok || len(values) == 0 || len(values) > 32 {
			return errors.New("回答不能为空")
		}
		for _, value := range values {
			text, ok := value.(string)
			if !ok || strings.TrimSpace(text) == "" || len(text) > 20000 {
				return errors.New("回答为空或过长")
			}
		}
	}
	return nil
}

// Native thread/read omits the service tier. Preserve only confirmed tiers from
// this connection; never infer that Fast is off from an absent field. No config
// files or credentials are read, and the cache is cleared on reconnect.
func (a *Agent) rememberSpeed(id string, fields map[string]json.RawMessage) {
	tier, ok := fields["serviceTier"]
	if id == "" || !ok {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.speeds == nil || len(a.speeds) >= 512 {
		a.speeds = map[string]json.RawMessage{}
	}
	a.speeds[id] = append(json.RawMessage(nil), tier...)
}
func (a *Agent) captureSettings(method string, params map[string]any, out *RPC) {
	var result map[string]json.RawMessage
	if json.Unmarshal(out.Result, &result) != nil {
		return
	}
	id, _ := params["threadId"].(string)
	var thread map[string]json.RawMessage
	if raw, ok := result["thread"]; ok {
		json.Unmarshal(raw, &thread)
		json.Unmarshal(thread["id"], &id)
	}
	if method == "thread/settings/update" {
		if tier, ok := params["serviceTier"]; ok {
			a.rememberSpeed(id, map[string]json.RawMessage{"serviceTier": Raw(tier)})
		}
	}
	if method == "thread/resume" || method == "thread/start" || method == "thread/fork" {
		a.rememberSpeed(id, result)
		var fields map[string]any
		json.Unmarshal(out.Result, &fields)
		a.rememberPermissions(id, fields)
	}
	if thread != nil {
		a.mu.Lock()
		tier, ok := a.speeds[id]
		a.mu.Unlock()
		if ok {
			thread["serviceTier"] = tier
			result["thread"] = Raw(thread)
			out.Result = Raw(result)
		}
	}
}

// Fetch a bounded page with large tool outputs deferred, and return only question
// and answer messages. Native summary history intentionally omits these messages.
func (a *Agent) questionHistory(ctx context.Context, c *Client, params map[string]any) RPC {
	request := map[string]any{"threadId": params["threadId"], "turnId": params["turnId"], "limit": 30, "sortDirection": "desc", "deferOutput": map[string]bool{"commandExecution": true, "mcpToolCall": true}}
	if cursor, ok := params["cursor"].(string); ok {
		request["cursor"] = cursor
	}
	result, err := c.Call(ctx, "thread/items/list", request)
	if err != nil {
		return *Err("提问记录读取失败，请重试")
	}
	if result.Error != nil {
		return result
	}
	var page struct {
		Data []struct {
			TurnID string         `json:"turnId"`
			Item   map[string]any `json:"item"`
		} `json:"data"`
		NextCursor any `json:"nextCursor"`
	}
	if json.Unmarshal(result.Result, &page) != nil {
		return *Err("提问记录格式错误")
	}
	items := []any{}
	for _, row := range page.Data {
		item := row.Item
		if item["type"] == "agentMessage" {
			if qs, ok := item["questions"].([]any); ok && len(qs) > 0 {
				items = append(items, item)
			}
		}
		if item["type"] == "userMessage" {
			if content, ok := item["content"].([]any); ok {
				for _, c := range content {
					if block, ok := c.(map[string]any); ok {
						if text, ok := block["text"].(string); ok && strings.HasPrefix(strings.TrimSpace(text), "<send_user_message_question_reply>") {
							items = append(items, item)
							break
						}
					}
				}
			}
		}
	}
	return RPC{Result: Raw(map[string]any{"items": items, "nextCursor": page.NextCursor})}
}

// Walk persisted items forwards, including steering input from other clients.
// Tool output stays on the host and is never returned to the conversation UI.
// An item anchor lets subsequent polls read only newly appended items; opaque
// pagination cursors are used only while catching up with an existing turn.
func (a *Agent) conversationHistory(ctx context.Context, c *Client, params map[string]any) RPC {
	request := map[string]any{"threadId": params["threadId"], "turnId": params["turnId"], "limit": 30, "sortDirection": "asc", "deferOutput": map[string]bool{"commandExecution": true, "mcpToolCall": true}}
	if cursor, ok := params["cursor"].(string); ok && cursor != "" {
		request["cursor"] = cursor
	} else if after, ok := params["after"].(string); ok && after != "" {
		request["cursor"] = map[string]string{"type": "item", "itemId": after}
	}
	result, err := c.Call(ctx, "thread/items/list", request)
	if err != nil {
		return *Err("会话补充消息读取失败，请重试")
	}
	if result.Error != nil {
		return result
	}
	var page struct {
		Data []struct {
			TurnID string         `json:"turnId"`
			Item   map[string]any `json:"item"`
		} `json:"data"`
		NextCursor any `json:"nextCursor"`
	}
	if json.Unmarshal(result.Result, &page) != nil {
		return *Err("会话补充消息格式错误")
	}
	items := []any{}
	after, _ := params["after"].(string)
	previous := after
	for _, row := range page.Data {
		if row.TurnID != params["turnId"] {
			continue
		}
		item := row.Item
		if id, ok := item["id"].(string); ok {
			previous, after = after, id
		}
		if item["type"] == "userMessage" {
			items = append(items, item)
		} else if item["type"] == "agentMessage" {
			if qs, ok := item["questions"].([]any); ok && len(qs) > 0 {
				items = append(items, item)
			}
		}
	}
	// Re-read the last item on the next poll: it may still be streaming and
	// acquire its questions field without a new item ID.
	if page.NextCursor == nil && len(page.Data) > 0 {
		after = previous
	}
	return RPC{Result: Raw(map[string]any{"items": items, "nextCursor": page.NextCursor, "after": after})}
}
