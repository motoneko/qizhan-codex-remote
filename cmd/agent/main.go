package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/motoneko/qizhan-codex-remote/internal/bridge"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func main() {
	home, _ := os.UserHomeDir()
	fs := flag.NewFlagSet("agent", flag.ExitOnError)
	path := fs.String("config", filepath.Join(home, ".qizhan-codex", "agent.json"), "private agent configuration")
	relay := fs.String("relay", "https://sg.996cjz.com", "portal origin")
	name := fs.String("name", "我的电脑", "device name")
	endpoint := fs.String("endpoint", "unix://"+filepath.Join(home, ".codex", "app-server-control", "app-server-control.sock"), "existing app-server endpoint")
	endpointFile := fs.String("endpoint-file", "", "desktop bridge private endpoint file")
	provider := fs.String("provider", "codex", "backend: codex or agy")
	agyBinary := fs.String("agy-binary", "agy", "local agy executable")
	projects := fs.String("projects", "", "allowed project roots, separated by ;")
	bundlePath := fs.String("bundle", "", "downloaded pairing.json; contains a short-lived one-time code")
	command := "run"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	if len(os.Args) > 1 {
		fs.Parse(os.Args[2:])
	} else {
		fs.Parse(nil)
	}
	if command == "check-package" {
		if _, err := bridge.ReadPairingBundle(*bundlePath, time.Now()); err != nil {
			log.Fatal(err)
		}
		fmt.Println("Package metadata verified for this operating system and processor.")
		return
	}
	if command != "pair" && command != "run" {
		log.Fatal("usage: qizhan-agent [run|pair|check-package] [options]")
	}
	var cfg bridge.AgentConfig
	if command == "pair" {
		if *projects == "" {
			log.Fatal("--projects is required")
		}
		pairCode := ""
		if *bundlePath != "" {
			if _, err := os.Stat(*path); !os.IsNotExist(err) {
				log.Fatal("This computer is already configured; existing pairing was not changed.")
			}
			b, err := bridge.ReadPairingBundle(*bundlePath, time.Now())
			if err != nil {
				log.Fatal(err)
			}
			*relay, *name, pairCode = b.Relay, b.Name, b.Code
		}
		for _, root := range strings.Split(*projects, ";") {
			if info, err := os.Stat(root); err != nil || !info.IsDir() {
				log.Fatal("Project folder does not exist; pairing was not submitted.")
			}
		}
		if *provider != "codex" && *provider != "agy" {
			log.Fatal("invalid provider")
		}
		cfg = bridge.AgentConfig{Provider: *provider, AgyBinary: *agyBinary, Relay: *relay, Name: *name, Endpoint: *endpoint, EndpointFile: *endpointFile, Projects: strings.Split(*projects, ";"), Journal: filepath.Join(filepath.Dir(*path), "commands.json")}
		if pairCode == "" {
			fmt.Fprint(os.Stderr, "Paste the one-time pairing code: ")
			pairCode, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if e := bridge.Enroll(ctx, *relay, strings.TrimSpace(pairCode), &cfg); e != nil {
			log.Fatal("pairing failed: ", e)
		}
		b, _ := json.MarshalIndent(cfg, "", "  ")
		if e := bridge.WritePrivate(*path, b); e != nil {
			log.Fatal(e)
		}
		fmt.Println("Device paired. Configuration stored privately.")
		return
	}
	b, e := bridge.ReadPrivate(*path)
	if e != nil {
		log.Fatal("cannot read private configuration")
	}
	if e = json.Unmarshal(b, &cfg); e != nil {
		log.Fatal("invalid configuration")
	}
	a, e := bridge.NewAgent(cfg)
	if e != nil {
		log.Fatal(e)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Print("agent started; transcripts and credentials are not logged")
	a.Run(ctx)
}
