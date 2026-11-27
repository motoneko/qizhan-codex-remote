package main

import (
	"encoding/json"
	"github.com/motoneko/qizhan-codex-remote/internal/bridge"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAgentPairHelper(t *testing.T) {
	if os.Getenv("QIZHAN_AGENT_TEST_HELPER") != "1" {
		return
	}
	for i, v := range os.Args {
		if v == "--" {
			os.Args = append([]string{"qizhan-agent"}, os.Args[i+1:]...)
			main()
			os.Exit(0)
		}
	}
	os.Exit(2)
}
func TestPairDownloadedBundleAndPreserveExistingConfiguration(t *testing.T) {
	var calls atomic.Int32
	code := bridge.Token()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var in struct {
			Code string `json:"code"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		if in.Code != code || r.Header.Get("Origin") != "" {
			t.Error("incorrect enrollment request")
		}
		bridge.JSON(w, 200, map[string]string{"id": "test-device", "token": strings.Repeat("t", 64)})
	}))
	defer server.Close()
	dir := t.TempDir()
	bundle := filepath.Join(dir, "pairing.json")
	cfg := filepath.Join(dir, "agent.json")
	b := bridge.PairingBundle{Version: 1, Relay: server.URL, Code: code, Name: "新电脑", Platform: runtime.GOOS + "-" + runtime.GOARCH, Expires: time.Now().Add(time.Minute).Unix()}
	os.WriteFile(bundle, bridge.Raw(b), 0600)
	executable, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	run := func(config, projects string) error {
		c := exec.Command(executable, "-test.run=TestAgentPairHelper", "--", "pair", "--bundle", bundle, "--config", config, "--projects", projects)
		c.Env = append(os.Environ(), "QIZHAN_AGENT_TEST_HELPER=1")
		return c.Run()
	}
	if run(cfg, dir) != nil {
		t.Fatal("downloaded bundle pairing failed")
	}
	saved, e := bridge.ReadPrivate(cfg)
	if e != nil {
		t.Fatal(e)
	}
	var config bridge.AgentConfig
	if json.Unmarshal(saved, &config) != nil || config.Relay != server.URL || config.Name != "新电脑" || config.ID != "test-device" {
		t.Fatal("incorrect private agent config")
	}
	if run(cfg, dir) == nil {
		t.Fatal("existing config overwritten")
	}
	after, _ := bridge.ReadPrivate(cfg)
	if string(saved) != string(after) {
		t.Fatal("existing config changed")
	}
	if run(filepath.Join(dir, "invalid.json"), filepath.Join(dir, "missing")) == nil {
		t.Fatal("invalid project accepted")
	}
	b.Expires = time.Now().Add(-time.Second).Unix()
	os.WriteFile(bundle, bridge.Raw(b), 0600)
	if run(filepath.Join(dir, "expired.json"), dir) == nil {
		t.Fatal("expired bundle accepted")
	}
	if calls.Load() != 1 {
		t.Fatal("invalid attempts reached enrollment", calls.Load())
	}
}
