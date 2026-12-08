package bridge

// ACP runs as an unprivileged child over private stdio. No TCP listener,
// credentials or transcript logging are introduced. New sessions use a separate
// process with the native permission bypass flag; existing sessions do not.
import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
)

type acpWire struct {
	cmd     *exec.Cmd
	input   io.WriteCloser
	mu      sync.Mutex
	pending map[string]chan RPC
	next    atomic.Uint64
	done    chan struct{}
	notify  func(*acpWire, RPC)
	writeMu sync.Mutex
	once    sync.Once
}

func startACP(binary string, notify func(*acpWire, RPC), flags ...string) (*acpWire, error) {
	cmd := exec.Command(binary, append([]string{"acp", "--stdio"}, flags...)...)
	in, e := cmd.StdinPipe()
	if e != nil {
		return nil, e
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		return nil, e
	}
	cmd.Stderr = io.Discard
	w := &acpWire{cmd: cmd, input: in, pending: map[string]chan RPC{}, done: make(chan struct{}), notify: notify}
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	go func() {
		defer close(w.done)
		defer cmd.Wait()
		scanner := bufio.NewScanner(out)
		scanner.Buffer(make([]byte, 65536), MaxMessage)
		for scanner.Scan() {
			var r RPC
			if json.Unmarshal(scanner.Bytes(), &r) != nil {
				w.close()
				return
			}
			if r.Method != "" {
				w.notify(w, r)
				continue
			}
			w.mu.Lock()
			ch := w.pending[string(r.ID)]
			w.mu.Unlock()
			if ch != nil {
				select {
				case ch <- r:
				default:
				}
			}
		}
		w.close()
	}()
	return w, nil
}
func (w *acpWire) close() {
	w.once.Do(func() {
		w.input.Close()
		if w.cmd.Process != nil {
			w.cmd.Process.Kill()
		}
	})
}
func (w *acpWire) send(r RPC) error {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	return json.NewEncoder(w.input).Encode(struct {
		Version string `json:"jsonrpc"`
		RPC
	}{"2.0", r})
}
func (w *acpWire) call(ctx context.Context, method string, params any) (RPC, error) {
	id := Raw(w.next.Add(1))
	ch := make(chan RPC, 1)
	w.mu.Lock()
	w.pending[string(id)] = ch
	w.mu.Unlock()
	defer func() { w.mu.Lock(); delete(w.pending, string(id)); w.mu.Unlock() }()
	if e := w.send(RPC{ID: id, Method: method, Params: Raw(params)}); e != nil {
		return RPC{}, e
	}
	select {
	case r := <-ch:
		return r, nil
	case <-ctx.Done():
		return RPC{}, ctx.Err()
	case <-w.done:
		return RPC{}, errors.New("agy ACP disconnected")
	}
}
