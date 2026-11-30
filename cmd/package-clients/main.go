// Builds the exact client binaries and self-contained installer templates served by the relay.
package main

import (
	"archive/zip"
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func main() {
	out := flag.String("out", "bin/installers", "output directory")
	targets := flag.String("platforms", "windows-amd64,linux-amd64,linux-arm64,darwin-arm64,darwin-amd64", "comma-separated supported targets")
	flag.Parse()
	must(os.MkdirAll(*out, 0755))
	for _, target := range strings.Split(*targets, ",") {
		if target != "windows-amd64" && target != "linux-amd64" && target != "linux-arm64" && target != "darwin-arm64" && target != "darwin-amd64" {
			panic("unsupported platform")
		}
		parts := strings.Split(target, "-")
		stage, e := os.MkdirTemp("", "qizhan-package-")
		must(e)
		binaries := map[string]string{"qizhan-agent": "./cmd/agent"}
		if parts[0] == "windows" || parts[0] == "darwin" {
			binaries["qizhan-desktop-bridge"] = "./cmd/desktop-bridge"
		}
		for name, source := range binaries {
			if parts[0] == "windows" {
				name += ".exe"
			}
			cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", filepath.Join(stage, name), source)
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+parts[0], "GOARCH="+parts[1])
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			must(cmd.Run())
		}
		files := map[string]string{"LICENSE": "LICENSE", "THIRD_PARTY_NOTICES": "THIRD_PARTY_NOTICES", "THIRD_PARTY_GO_LICENSES.txt": "THIRD_PARTY_GO_LICENSES.txt", "README.txt": "deploy/installer/README.txt"}
		if parts[0] == "windows" {
			for _, name := range []string{"install.cmd", "install.ps1"} {
				files[name] = "deploy/installer/" + name
			}
			for _, name := range []string{"configure-desktop.ps1", "start-desktop.ps1", "install-windows.ps1"} {
				files[name] = "deploy/" + name
			}
		} else if parts[0] == "darwin" {
			for _, name := range []string{"install-macos.sh", "install.command", "start-macos.sh", "macos-launchagent.sh"} {
				files[name] = "deploy/installer/" + name
			}
		} else {
			files["install.sh"] = "deploy/installer/install.sh"
			files["install-linux.sh"] = "deploy/install-linux.sh"
			files["install-wsl.ps1"] = "deploy/install-wsl.ps1"
		}
		for name, source := range files {
			b, e := os.ReadFile(source)
			must(e)
			mode := os.FileMode(0644)
			if strings.HasSuffix(name, ".sh") || strings.HasSuffix(name, ".command") {
				mode = 0755
			}
			must(os.WriteFile(filepath.Join(stage, name), b, mode))
		}
		entries, e := os.ReadDir(stage)
		must(e)
		var hashes strings.Builder
		for _, f := range entries {
			b, e := os.ReadFile(filepath.Join(stage, f.Name()))
			must(e)
			fmt.Fprintf(&hashes, "%x  %s\n", sha256.Sum256(b), f.Name())
		}
		must(os.WriteFile(filepath.Join(stage, "SHA256SUMS"), []byte(hashes.String()), 0644))
		entries, e = os.ReadDir(stage)
		must(e)
		output, e := os.Create(filepath.Join(*out, target+".zip"))
		must(e)
		w := zip.NewWriter(output)
		for _, entry := range entries {
			info, e := entry.Info()
			must(e)
			h, e := zip.FileInfoHeader(info)
			must(e)
			h.Method = zip.Deflate
			f, e := w.CreateHeader(h)
			must(e)
			source, e := os.Open(filepath.Join(stage, entry.Name()))
			must(e)
			_, e = io.Copy(f, source)
			source.Close()
			must(e)
		}
		must(w.Close())
		must(output.Close())
		must(os.RemoveAll(stage))
		fmt.Println("Packaged", target)
	}
}
