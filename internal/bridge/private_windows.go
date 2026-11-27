//go:build windows

package bridge

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// DPAPI CurrentUser encrypts pairing and endpoint credentials. PowerShell receives
// plaintext only over stdin, never argv, and doesn't log it.
func protect(data []byte, unprotect bool) ([]byte, error) {
	op := "Protect"
	if unprotect {
		op = "Unprotect"
	}
	script := `Add-Type -AssemblyName System.Security; $b=[Convert]::FromBase64String([Console]::In.ReadToEnd()); $r=[Security.Cryptography.ProtectedData]::` + op + `($b,$null,[Security.Cryptography.DataProtectionScope]::CurrentUser); [Console]::Out.Write([Convert]::ToBase64String($r))`
	c := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	c.Stdin = strings.NewReader(base64.StdEncoding.EncodeToString(data))
	out, e := c.Output()
	if e != nil {
		return nil, fmt.Errorf("Windows credential protection failed")
	}
	return base64.StdEncoding.DecodeString(string(out))
}
func WritePrivate(path string, data []byte) error {
	b, e := protect(data, false)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	if e = os.WriteFile(path+".tmp", b, 0600); e != nil {
		return e
	}
	return os.Rename(path+".tmp", path)
}
func ReadPrivate(path string) ([]byte, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	return protect(b, true)
}
