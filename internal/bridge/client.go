package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/gorilla/websocket"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Client struct {
	acp     *acpAdapter
	socket  *Socket
	mu      sync.Mutex
	pending map[string]chan RPC
	next    atomic.Uint64
	Events  chan RPC
	Done    chan struct{}
}

func Connect(ctx context.Context, endpoint, token string) (*Client, error) {
	d := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	if strings.HasPrefix(endpoint, "unix://") {
		path := strings.TrimPrefix(endpoint, "unix://")
		d.NetDialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", path)
		}
		endpoint = "ws://localhost"
	} else {
		u, e := url.Parse(endpoint)
		if e != nil || u.User != nil || u.RawQuery != "" || (u.Scheme != "ws" && u.Scheme != "wss") {
			return nil, errors.New("invalid endpoint")
		}
		if u.Scheme == "ws" && u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1" {
			return nil, errors.New("plaintext endpoint must be loopback")
		}
	}
	h := http.Header{}
	if token != "" {
		h.Set("Authorization", "Bearer "+token)
	}
	w, _, e := d.DialContext(ctx, endpoint, h)
	if e != nil {
		return nil, e
	}
	w.SetReadLimit(MaxMessage)
	c := &Client{socket: &Socket{C: w}, pending: map[string]chan RPC{}, Events: make(chan RPC, 256), Done: make(chan struct{})}
	go c.read()
	r, e := c.Call(ctx, "initialize", map[string]any{"clientInfo": map[string]string{"name": "qizhan_codex_remote", "version": "0.1.0"}, "capabilities": map[string]any{"experimentalApi": true, "requiredHumanApproval": true}})
	if e != nil || r.Error != nil {
		c.Close()
		return nil, errors.New("Codex handshake failed")
	}
	c.socket.Write(RPC{Method: "initialized"})
	return c, nil
}
func (c *Client) Close() {
	if c.acp != nil {
		c.acp.wire.close()
		return
	}
	c.socket.C.Close()
}
func (c *Client) read() {
	defer close(c.Done)
	defer close(c.Events)
	for {
		var r RPC
		if c.socket.C.ReadJSON(&r) != nil {
			return
		}
		if len(r.ID) > 0 && r.Method == "" {
			c.mu.Lock()
			ch := c.pending[string(r.ID)]
			c.mu.Unlock()
			if ch != nil {
				select {
				case ch <- r:
				default:
				}
			}
		} else {
			select {
			case c.Events <- r:
			default:
				c.Close()
				return
			}
		}
	}
}
func (c *Client) Call(ctx context.Context, method string, params any) (RPC, error) {
	if c.acp != nil {
		return c.acp.call(ctx, method, params)
	}
	id := Raw(c.next.Add(1))
	ch := make(chan RPC, 1)
	c.mu.Lock()
	c.pending[string(id)] = ch
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.pending, string(id)); c.mu.Unlock() }()
	if e := c.socket.Write(RPC{ID: id, Method: method, Params: Raw(params)}); e != nil {
		return RPC{}, e
	}
	select {
	case r := <-ch:
		return r, nil
	case <-ctx.Done():
		return RPC{}, ctx.Err()
	case <-c.Done:
		return RPC{}, errors.New("Codex disconnected")
	}
}
func (c *Client) Respond(id json.RawMessage, result json.RawMessage) error {
	if c.acp != nil {
		return c.acp.respond(id, result)
	}
	return c.socket.Write(RPC{ID: id, Result: result})
}
