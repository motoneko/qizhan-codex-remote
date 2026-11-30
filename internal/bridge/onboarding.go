package bridge

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// This file contains only a short-lived enrollment capability, never device tokens.
type PairingBundle struct {
	Version  int    `json:"version"`
	Relay    string `json:"relay"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Expires  int64  `json:"expires"`
}

func ReadPairingBundle(path string, now time.Time) (PairingBundle, error) {
	var b PairingBundle
	f, e := os.Open(path)
	if e != nil {
		return b, errors.New("cannot open pairing.json; extract the complete download first")
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || info.Size() > 4096 {
		return b, errors.New("invalid pairing file")
	}
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if d.Decode(&b) != nil || b.Version != 1 || !ValidOrigin(b.Relay) || len(b.Code) != 64 || len(b.Name) == 0 || len(b.Name) > 80 {
		return b, errors.New("invalid pairing file; download a new package from your site")
	}
	if _, e = hex.DecodeString(b.Code); e != nil {
		return b, errors.New("invalid pairing code")
	}
	if b.Platform != runtime.GOOS+"-"+runtime.GOARCH {
		return b, errors.New("this package is for a different operating system or processor")
	}
	if b.Expires <= now.Unix() {
		return b, errors.New("pairing package expired; download a new one from your site")
	}
	return b, nil
}

type installation struct {
	Session, PairHash, Device string
	Expires                   int64
}
type clientPlatform struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Available bool   `json:"available"`
	Size      int64  `json:"size"`
}

var clientPlatforms = []clientPlatform{{ID: "windows-amd64", Label: "Windows 10/11 · x64"}, {ID: "linux-amd64", Label: "WSL / Linux · x64"}, {ID: "linux-arm64", Label: "Linux · ARM64"}, {ID: "darwin-arm64", Label: "macOS · Apple Silicon（M 系列）"}, {ID: "darwin-amd64", Label: "macOS · Intel"}}

func (r *Relay) clientPath(id string) string {
	for _, p := range clientPlatforms {
		if p.ID == id && r.DownloadDir != "" {
			return filepath.Join(r.DownloadDir, id+".zip")
		}
	}
	return ""
}
func (r *Relay) onboarding(w http.ResponseWriter, req *http.Request, p, session string, control bool) bool {
	switch p {
	case "/api/installers":
		if req.Method != "GET" {
			Fail(w, 405, "不支持的请求")
			return true
		}
		list := append([]clientPlatform(nil), clientPlatforms...)
		for i := range list {
			if s, e := os.Stat(r.clientPath(list[i].ID)); e == nil && s.Mode().IsRegular() {
				list[i].Available = true
				list[i].Size = s.Size()
			}
		}
		JSON(w, 200, list)
		return true
	case "/api/install/status":
		if req.Method != "GET" {
			Fail(w, 405, "不支持的请求")
			return true
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		in, ok := r.installations[req.URL.Query().Get("id")]
		if !ok || in.Session != session {
			Fail(w, 404, "绑定记录已失效，请查看设备列表或重新下载")
			return true
		}
		out := map[string]any{"status": "waiting", "expires": in.Expires}
		if in.Device != "" {
			if d := r.State.Devices[in.Device]; d != nil && !d.Revoked {
				out["status"] = "paired"
				out["device"] = d.ID
				out["online"] = r.links[d.ID] != nil
				out["ready"] = d.Info.Ready
				out["diagnostic"] = d.Info.Diagnostic
			} else {
				out["status"] = "revoked"
			}
		} else if in.Expires <= r.now().Unix() {
			out["status"] = "expired"
		}
		JSON(w, 200, out)
		return true
	case "/api/install/cancel":
		if req.Method != "POST" || !control {
			Fail(w, 403, "请先解锁远程控制")
			return true
		}
		var in struct {
			ID string `json:"id"`
		}
		if Decode(req, &in) != nil {
			Fail(w, 400, "请求无效")
			return true
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		v, ok := r.installations[in.ID]
		if !ok || v.Session != session {
			// Idempotent cancellation also permits downloading again after a relay restart.
			JSON(w, 200, map[string]bool{"ok": true})
			return true
		}
		if v.Device != "" {
			Fail(w, 409, "设备已经绑定，请在设备列表中撤销配对")
			return true
		}
		delete(r.pairs, v.PairHash)
		v.Expires = 0
		r.installations[in.ID] = v
		JSON(w, 200, map[string]bool{"ok": true})
		return true
	case "/api/install/download":
		if req.Method != "POST" || !control {
			Fail(w, 403, "请先解锁远程控制")
			return true
		}
		r.downloadInstaller(w, req, session)
		return true
	}
	return false
}
func (r *Relay) downloadInstaller(w http.ResponseWriter, req *http.Request, session string) {
	if !r.downloadMu.TryLock() {
		Fail(w, 429, "正在准备安装包，请稍后重试")
		return
	}
	defer r.downloadMu.Unlock()
	var in struct {
		Name     string `json:"name"`
		Platform string `json:"platform"`
	}
	if Decode(req, &in) != nil || strings.TrimSpace(in.Name) == "" || len(in.Name) > 80 {
		Fail(w, 400, "设备名称为空或过长，请缩短后重试")
		return
	}
	path := r.clientPath(in.Platform)
	if path == "" {
		Fail(w, 400, "请选择支持的系统")
		return
	}
	if r.limited("installer:"+session, 6, 60) {
		Fail(w, 429, "下载次数过多，请一分钟后再试")
		return
	}
	bundle := PairingBundle{Version: 1, Relay: r.origin, Code: Token(), Name: strings.TrimSpace(in.Name), Platform: in.Platform, Expires: r.now().Add(10 * time.Minute).Unix()}
	data, e := personalizeInstaller(path, bundle)
	if e != nil {
		Fail(w, 503, "安装包暂不可用，请稍后重试")
		return
	}
	id := Token()[:32]
	hash := Hash(bundle.Code)
	r.mu.Lock()
	for k, v := range r.pairs {
		if v.Expires <= r.now().Unix() {
			delete(r.pairs, k)
		}
	}
	if r.installations == nil {
		r.installations = map[string]installation{}
	}
	for k, v := range r.installations {
		if v.Expires < r.now().Add(-15*time.Minute).Unix() {
			delete(r.installations, k)
		}
	}
	if len(r.pairs) >= 8 || len(r.installations) >= 100 {
		r.mu.Unlock()
		Fail(w, 429, "待配对设备过多，请取消旧安装包或稍后重试")
		return
	}
	r.pairs[hash] = pairing{Hash: hash, Name: bundle.Name, Expires: bundle.Expires, Installation: id}
	r.installations[id] = installation{Session: session, PairHash: hash, Expires: bundle.Expires}
	r.mu.Unlock()
	sum := sha256.Sum256(data)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="qizhan-%s-setup.zip"`, in.Platform))
	w.Header().Set("Content-Length", fmt.Sprint(len(data)))
	w.Header().Set("X-Qizhan-Pairing-ID", id)
	w.Header().Set("X-Qizhan-Expires", fmt.Sprint(bundle.Expires))
	w.Header().Set("X-Qizhan-SHA256", hex.EncodeToString(sum[:]))
	w.Write(data)
}
func personalizeInstaller(path string, bundle PairingBundle) ([]byte, error) {
	z, e := zip.OpenReader(path)
	if e != nil {
		return nil, e
	}
	defer z.Close()
	var total uint64
	for _, f := range z.File {
		total += f.UncompressedSize64
		if total > 64<<20 || len(z.File) > 40 || f.Mode()&os.ModeSymlink != 0 || strings.Contains(f.Name, "..") || strings.ContainsAny(f.Name, "/\\") || f.Name == "pairing.json" {
			return nil, errors.New("invalid installer archive")
		}
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, f := range z.File {
		if e = w.Copy(f); e != nil {
			return nil, e
		}
	}
	header := &zip.FileHeader{Name: "pairing.json", Method: zip.Deflate}
	header.SetMode(0600)
	file, e := w.CreateHeader(header)
	if e != nil {
		return nil, e
	}
	if e = json.NewEncoder(file).Encode(bundle); e != nil {
		return nil, e
	}
	if e = w.Close(); e != nil {
		return nil, e
	}
	return out.Bytes(), nil
}
