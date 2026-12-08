package bridge

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runtimeFixture(t *testing.T) (string, *sql.DB) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "presence")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(root, "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec("CREATE TABLE conversation_summaries (conversation_id TEXT PRIMARY KEY,status TEXT,not_fully_idle INTEGER,killed INTEGER,raw_summary BLOB)")
	if err != nil {
		t.Fatal(err)
	}
	return dir, db
}
func writeRuntime(t *testing.T, db *sql.DB, status string, notIdle, killed int) {
	t.Helper()
	_, err := db.Exec("INSERT OR REPLACE INTO conversation_summaries (conversation_id,status,not_fully_idle,killed) VALUES (?,?,?,?)", presenceSession, status, notIdle, killed)
	if err != nil {
		t.Fatal(err)
	}
}
func TestAGYNativeRuntimeReadOnly(t *testing.T) {
	dir, db := runtimeFixture(t)
	for _, test := range []struct {
		status          string
		notIdle, killed int
		want            string
	}{
		{"CASCADE_RUN_STATUS_IDLE", 0, 0, "idle"},
		{"CASCADE_RUN_STATUS_RUNNING", 1, 0, "active"},
		{"CASCADE_RUN_STATUS_BUSY", 0, 0, "active"},
		{"CASCADE_RUN_STATUS_CANCELING", 1, 0, "active"},
		{"CASCADE_RUN_STATUS_IDLE", 1, 0, "active"},
		{"", 0, 0, "unknown"},
		{"CASCADE_RUN_STATUS_UNSPECIFIED", 0, 0, "unknown"},
		{"FUTURE_STATE", 1, 0, "unknown"},
		{"CASCADE_RUN_STATUS_RUNNING", 1, 1, "unknown"},
	} {
		writeRuntime(t, db, test.status, test.notIdle, test.killed)
		path := filepath.Join(filepath.Dir(dir), "conversation_summaries.db")
		before, _ := os.ReadFile(path)
		if got := agyRuntimeState(dir, presenceSession); got != test.want {
			t.Fatalf("%s: got %s want %s", test.status, got, test.want)
		}
		after, _ := os.ReadFile(path)
		if string(before) != string(after) {
			t.Fatal("native database was changed")
		}
	}
	if agyRuntimeState(dir, stalePresenceSession) != "unknown" || agyRuntimeState(dir, "../bad") != "unknown" {
		t.Fatal("missing/invalid session is not unknown")
	}
	absent := filepath.Join(t.TempDir(), "presence")
	if agyRuntimeState(absent, presenceSession) != "unknown" {
		t.Fatal("missing database is not unknown")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(absent), "conversation_summaries.db")); !os.IsNotExist(err) {
		t.Fatal("created missing database")
	}
}
func TestAGYRuntimeTransitionsAndStalePresence(t *testing.T) {
	dir, db := runtimeFixture(t)
	stop := holdPresence(t, filepath.Join(dir, presenceSession+".lock"))
	s := &acpSession{meta: acpObj{"id": presenceSession, "status": acpObj{"type": "unknown"}}}
	a := &acpAdapter{presenceDir: dir, sessions: map[string]*acpSession{presenceSession: s}, client: &Client{Events: make(chan RPC, 10)}}
	for _, status := range []string{"CASCADE_RUN_STATUS_IDLE", "CASCADE_RUN_STATUS_RUNNING", "CASCADE_RUN_STATUS_IDLE"} {
		writeRuntime(t, db, status, 0, 0)
		a.refreshRuntime()
		select {
		case ev := <-a.client.Events:
			if ev.Method != "thread/status/changed" {
				t.Fatal(ev.Method)
			}
			want := "idle"
			if status == "CASCADE_RUN_STATUS_RUNNING" {
				want = "active"
			}
			if obj(s.meta["status"])["type"] != want || s.meta["openSource"] != "terminal" {
				t.Fatal(s.meta)
			}
		default:
			t.Fatal("missing transition event")
		}
		a.refreshRuntime()
		if len(a.client.Events) != 0 {
			t.Fatal("unchanged status emitted repeatedly")
		}
	}
	// An old persisted RUNNING cannot keep a terminated terminal online.
	writeRuntime(t, db, "CASCADE_RUN_STATUS_RUNNING", 1, 0)
	stop()
	a.refreshRuntime()
	if obj(s.meta["status"])["type"] != "notLoaded" || s.meta["opened"] != false {
		t.Fatal(s.meta)
	}
	// A native IDLE snapshot must not overwrite an ACP task currently executing.
	s.loaded = true
	s.busy = true
	writeRuntime(t, db, "CASCADE_RUN_STATUS_IDLE", 0, 0)
	a.sessionState(s, true)
	if obj(s.meta["status"])["type"] != "active" {
		t.Fatal("overwrote own active task")
	}
}
func TestAGYRuntimeInvalidDatabase(t *testing.T) {
	dir, db := runtimeFixture(t)
	db.Exec("DROP TABLE conversation_summaries")
	if agyRuntimeState(dir, presenceSession) != "unknown" {
		t.Fatal("incompatible schema")
	}
	path := filepath.Join(t.TempDir(), "conversation_summaries.db")
	os.WriteFile(path, []byte("not sqlite"), 0600)
	if agyRuntimeState(filepath.Join(filepath.Dir(path), "presence"), presenceSession) != "unknown" {
		t.Fatal("corrupt database")
	}
}

func nativeRuntimeSummary(id string, state byte) []byte {
	// Minimal native protobuf including ignored title bytes (field 1).
	b := append([]byte{10, 3}, []byte("tmp")...)
	b = append(b, 34, byte(len(id)))
	b = append(b, []byte(id)...)
	return append(b, 40, state)
}
func TestAGYNativeRawSummarySurvivesACPEnumeration(t *testing.T) {
	dir, db := runtimeFixture(t)
	for _, state := range []byte{1, 2, 3, 4, 1} {
		writeRuntime(t, db, "", 0, 0) // ACP list overwrites denormalized columns.
		db.Exec("UPDATE conversation_summaries SET raw_summary=?", nativeRuntimeSummary(presenceSession, state))
		want := "active"
		if state == 1 {
			want = "idle"
		}
		if got := agyRuntimeState(dir, presenceSession); got != want {
			t.Fatalf("raw %d: %s", state, got)
		}
	}
	for _, b := range [][]byte{
		nativeRuntimeSummary("invalid-trajectory", 1),
		nativeRuntimeSummary(presenceSession, 99),
		{0}, {34, 255}, {40, 255}, {9, 1}, {13, 1}, {11},
		append(nativeRuntimeSummary(presenceSession, 1), 184, 1, 1), // killed
		[]byte(strings.Repeat("x", (1<<20)+1)),
	} {
		if agySummaryRuntime(b) != "unknown" {
			t.Fatal("invalid summary accepted")
		}
	}
	if agySummaryRuntime(nativeRuntimeSummary(stalePresenceSession, 1)) != "idle" {
		t.Fatal("trajectory ID is distinct from conversation ID")
	}
	b := append(nativeRuntimeSummary(presenceSession, 1), 168, 1, 1) // background work
	if agySummaryRuntime(b) != "active" {
		t.Fatal("background execution ignored")
	}
}
func TestAGYLazyPageRefreshesNativeRuntime(t *testing.T) {
	dir, db := runtimeFixture(t)
	holdPresence(t, filepath.Join(dir, presenceSession+".lock"))
	writeRuntime(t, db, "CASCADE_RUN_STATUS_IDLE", 0, 0)
	adapter := testACPAdapter()
	adapter.presenceDir = dir
	adapter.client.acp = adapter
	fakePresenceACP(t, adapter, []acpObj{{"sessionId": presenceSession, "cwd": dir, "title": "fixture", "updatedAt": time.Now().UTC().Format(time.RFC3339)}})
	a := &Agent{cfg: AgentConfig{Projects: []string{dir}}, client: adapter.client}
	ctx := context.Background()
	catalog := a.projectDirectories(ctx, adapter.client, acpObj{"mode": "loaded"}, time.Now())
	if catalog.Error != nil {
		t.Fatal(catalog.Error)
	}
	writeRuntime(t, db, "CASCADE_RUN_STATUS_RUNNING", 1, 0)
	r := a.Handle(ctx, "runtime-page", RPC{Method: "bridge/project/threads", Params: Raw(acpObj{"snapshot": acpResult(catalog)["snapshot"], "cwd": dir})})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	rows := objs(acpResult(r)["data"])
	if len(rows) != 1 || obj(rows[0]["status"])["type"] != "active" {
		t.Fatal("stale directory state", rows)
	}
}

func TestAGYRefusesPromptWhileExternalTerminalBusyOrUnknown(t *testing.T) {
	dir, db := runtimeFixture(t)
	holdPresence(t, filepath.Join(dir, presenceSession+".lock"))
	a := testACPAdapter()
	a.presenceDir = dir
	a.sessions[presenceSession] = &acpSession{meta: acpObj{"id": presenceSession, "cwd": dir}, loaded: true}
	for _, status := range []string{"CASCADE_RUN_STATUS_RUNNING", "CASCADE_RUN_STATUS_BUSY", "CASCADE_RUN_STATUS_CANCELING", "", "FUTURE_STATE"} {
		writeRuntime(t, db, status, 0, 0)
		r, err := a.call(context.Background(), "turn/start", acpObj{"threadId": presenceSession, "input": []acpObj{{"type": "text", "text": "must not reach native prompt"}}})
		if err != nil || r.Error == nil {
			t.Fatal("external task collision was not refused", status)
		}
		if len(a.client.Events) != 0 || a.sessions[presenceSession].busy || len(a.sessions[presenceSession].turns) != 0 {
			t.Fatal("rejected prompt changed conversation")
		}
	}
}
