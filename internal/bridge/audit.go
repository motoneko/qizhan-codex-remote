package bridge

import (
	"encoding/json"
	"os"
	"time"
)

type Audit struct {
	At          string `json:"at"`
	Device      string `json:"device"`
	Action      string `json:"action"`
	CommandHash string `json:"commandHash"`
}

// Metadata only; never prompts, paths, terminal output, request bodies or tokens.
func (r *Relay) audit(device, action, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	path := r.stateFile + ".audit"
	if st, e := os.Stat(path); e == nil && st.Size() > 128<<10 {
		if e = os.Rename(path, path+".1"); e != nil {
			return e
		}
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(Audit{time.Now().UTC().Format(time.RFC3339), device, action, Hash(id)})
}
