package bridge

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestAgentInfoUsesCurrentStateWhenTransportBlocked(t *testing.T) {
	for _, ready := range []bool{true, false} {
		t.Run(map[bool]string{true: "becomes_ready", false: "disconnects"}[ready], func(t *testing.T) {
			received := make(chan Envelope, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				c, e := (&websocket.Upgrader{}).Upgrade(w, r, nil)
				if e != nil {
					return
				}
				defer c.Close()
				var message Envelope
				if c.ReadJSON(&message) == nil {
					received <- message
				}
			}))
			defer server.Close()
			c, _, e := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
			if e != nil {
				t.Fatal(e)
			}
			defer c.Close()
			socket := &Socket{C: c}
			a := &Agent{relay: socket, ready: !ready}
			// Another writer/transport backpressure holds the connection while a
			// readiness notification is being prepared. Publish the current state,
			// not a snapshot taken before waiting for that writer.
			socket.mu.Lock()
			started, done := make(chan struct{}), make(chan struct{})
			go func() { close(started); a.sendInfo(); close(done) }()
			<-started
			time.Sleep(20 * time.Millisecond)
			a.mu.Lock()
			a.ready = ready
			a.mu.Unlock()
			socket.mu.Unlock()
			select {
			case message := <-received:
				if message.Kind != "hello" || message.Info == nil || message.Info.Ready != ready {
					t.Fatalf("published stale readiness: got %+v, want ready=%v", message.Info, ready)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("readiness notification was not delivered")
			}
			<-done
		})
	}
}
