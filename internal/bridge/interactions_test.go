package bridge

import (
	"testing"
)

func TestInteractiveSettingsRejectPermissionsAndMissingScope(t *testing.T) {
	for _, method := range []string{"thread/settings/update", "turn/settings/update", "thread/compact/start"} {
		base := map[string]any{"threadId": "t"}
		if method != "thread/compact/start" {
			base["effort"] = "high"
		}
		if method == "turn/settings/update" {
			base["turnId"] = "turn"
		}
		if !WriteMethods[method] {
			t.Fatal("settings must require control unlock")
		}
		if err := ValidateRPC(RPC{Method: method, Params: Raw(base)}); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"collaborationMode", "cwd", "environments", "developerInstructions", "approvalPolicy", "permissions", "summary", "config", "unknown"} {
			p := map[string]any{}
			for k, v := range base {
				p[k] = v
			}
			p[key] = "override"
			if ValidateRPC(RPC{Method: method, Params: Raw(p)}) == nil {
				t.Fatalf("allowed %s on %s", key, method)
			}
		}
		for _, value := range []any{nil, "", 5, []string{"t"}, "\n"} {
			base["threadId"] = value
			if ValidateRPC(RPC{Method: method, Params: Raw(base)}) == nil {
				t.Fatal("missing scope accepted")
			}
		}
	}
	if err := ValidateRPC(RPC{Method: "thread/settings/update", Params: Raw(map[string]any{"threadId": "t", "serviceTier": nil})}); err != nil {
		t.Fatal("explicit standard speed rejected", err)
	}
}

func TestQuestionAnswersMustMatchPendingQuestions(t *testing.T) {
	params := map[string]any{"questions": []any{map[string]any{"id": "env"}, map[string]any{"id": "color"}}}
	answer := func(text string) any { return map[string]any{"answers": []any{text}} }
	good := map[string]any{"answers": map[string]any{"env": answer("preview"), "color": answer("green")}}
	if err := validateQuestionAnswers(params, good); err != nil {
		t.Fatal(err)
	}
	for _, answers := range []any{nil, map[string]any{"env": answer("preview")}, map[string]any{"env": answer(""), "color": answer("green")}, map[string]any{"env": answer("preview"), "wrong": answer("green")}, map[string]any{"env": map[string]any{"answers": "wrong"}, "color": answer("green")}} {
		if validateQuestionAnswers(params, map[string]any{"answers": answers}) == nil {
			t.Fatal("malformed answers accepted")
		}
	}
}
