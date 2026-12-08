package bridge

import (
	"encoding/json"
	"errors"
	"os"
)

// This private receipt contains only IDs of sessions created by this agent.
// Native credentials, transcript content and global settings never enter it.
func (a *acpAdapter) readSessionPolicy() error {
	a.unrestricted = map[string]bool{}
	if a.policyFile == "" {
		return nil
	}
	b, err := ReadPrivate(a.policyFile)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(b) > 8<<20 || json.Unmarshal(b, &a.unrestricted) != nil || a.unrestricted == nil {
		return errors.New("invalid agy session policy")
	}
	for id, enabled := range a.unrestricted {
		if !agyPresenceID.MatchString(id) || !enabled {
			return errors.New("invalid agy session policy")
		}
	}
	return nil
}

// Caller holds a.mu. Persist before exposing the new session to the caller.
func (a *acpAdapter) rememberUnrestricted(id string) error {
	if !agyPresenceID.MatchString(id) {
		return errors.New("invalid agy session ID")
	}
	if a.unrestricted == nil {
		a.unrestricted = map[string]bool{}
	}
	if len(a.unrestricted) >= 100000 {
		return errors.New("agy session policy full")
	}
	a.unrestricted[id] = true
	if a.policyFile != "" {
		if err := WritePrivate(a.policyFile, Raw(a.unrestricted)); err != nil {
			delete(a.unrestricted, id)
			return err
		}
	}
	return nil
}
