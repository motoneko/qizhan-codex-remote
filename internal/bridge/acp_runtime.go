package bridge

import (
	"context"
	"database/sql"
	"encoding/binary"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Native CLI writes these summary fields on execution transitions. Read only
// metadata, never credentials/transcripts, and never create a missing database.
// Presence is checked separately: persisted RUNNING can survive a killed CLI.
func agyRuntimeState(presenceDir, id string) string {
	if presenceDir == "" || !agyPresenceID.MatchString(id) {
		return "unknown"
	}
	path := filepath.Join(filepath.Dir(presenceDir), "conversation_summaries.db")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "unknown"
	}
	uriPath := filepath.ToSlash(path)
	if filepath.VolumeName(path) != "" {
		uriPath = "/" + uriPath
	}
	u := url.URL{Scheme: "file", Path: uriPath}
	q := u.Query()
	q.Set("mode", "ro")
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "busy_timeout(100)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return "unknown"
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	var status string
	var notIdle, killed bool
	var summary []byte
	err = db.QueryRowContext(ctx, "SELECT status,not_fully_idle,killed,CASE WHEN length(raw_summary) > 1048576 THEN X'00' ELSE raw_summary END FROM conversation_summaries WHERE conversation_id = ?", id).Scan(&status, &notIdle, &killed, &summary)
	// Native ACP session/list clears the denormalized status columns in 1.5.26,
	// but preserves the original CascadeTrajectorySummary protobuf. Its status
	// remains authoritative across terminal -> ACP enumeration -> terminal.
	if err == nil && len(summary) > 0 {
		return agySummaryRuntime(summary)
	}
	if err != nil || killed {
		return "unknown"
	}
	switch status {
	case "CASCADE_RUN_STATUS_RUNNING", "CASCADE_RUN_STATUS_BUSY", "CASCADE_RUN_STATUS_CANCELING":
		return "active"
	case "CASCADE_RUN_STATUS_IDLE":
		if notIdle { // Native background work has not finished yet.
			return "active"
		}
		return "idle"
	default:
		return "unknown"
	}
}

// Read only scalar execution fields. The SQL row key is the conversation ID;
// trajectory_id is a distinct native UUID, not the ACP session ID.
// CascadeTrajectorySummary wire fields: trajectory_id=4, status=5,
// not_fully_idle=21, killed=23. CascadeRunStatus: idle=1, running=2,
// canceling=3, busy=4. Unknown fields are skipped without decoding contents.
// This is a local CLI storage format, not an ACP guarantee; fail to unknown
// for malformed or future states instead of guessing idle.
func agySummaryRuntime(b []byte) string {
	if len(b) > 1<<20 {
		return "unknown"
	}
	var identity string
	var status, notIdle, killed uint64
	for len(b) > 0 {
		tag, n := binary.Uvarint(b)
		if n <= 0 || tag>>3 == 0 {
			return "unknown"
		}
		b = b[n:]
		field, kind := tag>>3, tag&7
		switch kind {
		case 0:
			v, n := binary.Uvarint(b)
			if n <= 0 {
				return "unknown"
			}
			b = b[n:]
			switch field {
			case 5:
				status = v
			case 21:
				notIdle = v
			case 23:
				killed = v
			}
		case 1:
			if len(b) < 8 {
				return "unknown"
			}
			b = b[8:]
		case 2:
			size, n := binary.Uvarint(b)
			if n <= 0 || size > uint64(len(b)-n) {
				return "unknown"
			}
			b = b[n:]
			if field == 4 {
				identity = string(b[:size])
			}
			b = b[size:]
		case 5:
			if len(b) < 4 {
				return "unknown"
			}
			b = b[4:]
		default:
			return "unknown"
		}
	}
	if !agyPresenceID.MatchString(identity) || killed != 0 || notIdle > 1 {
		return "unknown"
	}
	switch status {
	case 1:
		if notIdle == 1 {
			return "active"
		}
		return "idle"
	case 2, 3, 4:
		return "active"
	default:
		return "unknown"
	}
}

// Keep already discovered sessions live without session/load, history replay,
// or touching their native terminal. Events pass through the agent's existing
// project authorization filter before being sent to the relay.
func (a *acpAdapter) watchRuntime() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-a.client.Done:
			return
		case <-ticker.C:
			a.refreshRuntime()
		}
	}
}

func (a *acpAdapter) refreshRuntime() {
	openedSessions := agyOpenSessions(a.presenceDir)
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, s := range a.sessions {
		before := str(obj(s.meta["status"])["type"])
		opened, source := s.meta["opened"], s.meta["openSource"]
		a.sessionState(s, openedSessions[id])
		if before != str(obj(s.meta["status"])["type"]) || opened != s.meta["opened"] || source != s.meta["openSource"] {
			a.emit("thread/status/changed", acpObj{"threadId": id, "status": s.meta["status"], "opened": s.meta["opened"], "openSource": s.meta["openSource"]})
		}
	}
}
