package bridge

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var agyPresenceID = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)

// Native agy keeps an exclusive OS lock while a terminal has a conversation
// open. Files remain after exit: existence/mtime alone must never imply online.
// Probe read-only, never create/remove lock files or parse terminal transcripts.
func agyOpenSessions(dir string) map[string]bool {
	opened := map[string]bool{}
	if dir == "" {
		return opened
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return opened
	}
	for _, entry := range entries {
		id := strings.TrimSuffix(entry.Name(), ".lock")
		if entry.Name() == id+".lock" && agySessionOpen(dir, id) {
			opened[id] = true
		}
	}

	return opened
}

func agySessionOpen(dir, id string) bool {
	if dir == "" || !agyPresenceID.MatchString(id) {
		return false
	}
	path := filepath.Join(dir, id+".lock")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return false
	}
	held, release, err := agyProbeLock(f)
	if release != nil {
		defer release()
	}
	return err == nil && held
}

func (a *acpAdapter) sessionState(s *acpSession, external bool) {
	state := "notLoaded"
	if s.loaded {
		state = "idle"
	}
	// Only trust persisted execution state while a native terminal holds its
	// presence lock. Missing/incompatible metadata must not fabricate idle.
	if external {
		state = agyRuntimeState(a.presenceDir, str(s.meta["id"]))
	}
	if s.busy {
		state = "active"
	}
	s.meta["status"] = acpObj{"type": state}
	s.meta["opened"] = s.loaded || external
	source := ""
	if s.loaded {
		source = "bridge"
	}
	if external {
		source = "terminal"
	}
	s.meta["openSource"] = source
}

// Shared probes coexist; only a native exclusive owner reports open.
func agyProbeLock(f *os.File) (bool, func(), error) { return agyTryPresenceLock(f, false) }
