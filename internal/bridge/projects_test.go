package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestProjectCatalogScopeCutoffAndLazyPages(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	a, err := NewAgent(AgentConfig{Relay: "http://localhost", ID: "catalog", Token: strings.Repeat("t", 64), Projects: []string{root}, Journal: filepath.Join(root, "journal")})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1800000000, 0)
	row := func(id, cwd string, updated int64) map[string]any {
		return map[string]any{"id": id, "cwd": cwd, "name": "private title " + id, "updatedAt": updated, "status": map[string]string{"type": "idle"}, "turns": []any{"must not cache"}}
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, e := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer conn.Close()
		for {
			var req RPC
			if conn.ReadJSON(&req) != nil {
				return
			}
			if req.Method == "initialized" {
				continue
			}
			var p map[string]any
			json.Unmarshal(req.Params, &p)
			var result any = map[string]any{}
			switch req.Method {
			case "thread/list":
				if p["sortKey"] != "updated_at" || p["sortDirection"] != "desc" || p["useStateDbOnly"] != true || len(p["modelProviders"].([]any)) != 0 {
					t.Error("incorrect recency/provider query")
				}
				if p["cursor"] == nil {
					result = map[string]any{"data": []any{row("outside", outside, now.Unix())}, "nextCursor": "second"}
				} else {
					rows := []any{}
					for i := 0; i < 12; i++ {
						rows = append(rows, row(fmt.Sprintf("t%02d", i), root, now.Unix()-int64(i)))
					}
					rows = append(rows, row("boundary", root, now.Add(-recentWindow).Unix()), row("old", root, now.Add(-recentWindow-time.Second).Unix()), row("unknown", root, 0))
					if p["archived"] == true {
						rows = []any{row("archived", root, now.Unix())}
					}
					result = map[string]any{"data": rows}
				}
			case "thread/loaded/list":
				result = map[string]any{"data": []string{"loaded", "old", "outside"}}
			case "thread/read":
				id := p["threadId"].(string)
				cwd := root
				updated := now.Unix()
				if id == "outside" {
					cwd = outside
				}
				if id == "old" {
					updated = now.Add(-recentWindow - time.Second).Unix()
				}
				result = map[string]any{"thread": row(id, cwd, updated)}
			}
			conn.WriteJSON(RPC{ID: req.ID, Result: Raw(result)})
		}
	}))
	defer s.Close()
	c, e := Connect(context.Background(), "ws"+strings.TrimPrefix(s.URL, "http"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	for _, mode := range []string{"active", "archived", "loaded"} {
		result := a.projectDirectories(context.Background(), c, map[string]any{"mode": mode}, now)
		if result.Error != nil {
			t.Fatal(result.Error)
		}
		if strings.Contains(string(result.Result), "private title") || strings.Contains(string(result.Result), "outside") {
			t.Fatal("catalog disclosed thread metadata")
		}
		var catalog struct {
			Snapshot    string
			Directories []projectDirectory
		}
		json.Unmarshal(result.Result, &catalog)
		expected := 13
		if mode != "active" {
			expected = 1
		}
		if len(catalog.Directories) != 1 || catalog.Directories[0].Count != expected {
			t.Fatalf("unexpected directories %s", result.Result)
		}
		ids := []string{}
		cursor := ""
		for {
			result = a.projectThreads(map[string]any{"snapshot": catalog.Snapshot, "cwd": root, "cursor": cursor}, now)
			if result.Error != nil {
				t.Fatal(result.Error)
			}
			var page struct {
				Data       []projectThread
				NextCursor string
			}
			json.Unmarshal(result.Result, &page)
			if len(page.Data) > 5 || len(page.Data) == 0 || strings.Contains(string(result.Result), "must not cache") {
				t.Fatal("bad lazy page")
			}
			for _, item := range page.Data {
				ids = append(ids, item.ID)
			}
			if page.NextCursor == "" {
				break
			}
			cursor = page.NextCursor
		}
		if len(ids) != expected {
			t.Fatal("missing rows", ids)
		}
		for _, p := range []map[string]any{
			{"snapshot": catalog.Snapshot, "cwd": outside},
			{"snapshot": "unknown", "cwd": root},
			{"snapshot": catalog.Snapshot, "cwd": root, "cursor": "-5"},
			{"snapshot": catalog.Snapshot, "cwd": root, "cursor": "1"},
			{"snapshot": catalog.Snapshot, "cwd": root, "cursor": "5000"},
		} {
			if a.projectThreads(p, now).Error == nil {
				t.Fatal("invalid scope/snapshot/cursor accepted")
			}
		}
		if a.projectThreads(map[string]any{"snapshot": catalog.Snapshot, "cwd": root}, now.Add(catalogTTL)).Error == nil {
			t.Fatal("expired snapshot accepted")
		}
		if mode == "active" {
			var page struct{ Total int }
			result = a.projectThreads(map[string]any{"snapshot": catalog.Snapshot, "cwd": root}, now.Add(time.Second))
			json.Unmarshal(result.Result, &page)
			if page.Total != 12 {
				t.Fatal("cutoff not reapplied", page.Total)
			}
		}
	}
}
