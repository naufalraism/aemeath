package ws_test

import (
	"io"
	"net"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/ws"
)

// A client that never answers a ping, as one whose computer went to sleep, is
// let go: the handler's Read returns.
func TestAClientThatDoesNotAnswerPingsIsClosed(t *testing.T) {
	ended := make(chan struct{})
	app := aemeath.New()
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		conn, err := ws.Upgrade(c, ws.Config{IdleTimeout: 100 * time.Millisecond})
		if err != nil {
			return nil
		}
		defer func() { _ = conn.CloseNow() }()
		_, _, _ = conn.Read(c.Context())
		close(ended)
		return nil
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = io.WriteString(conn, "GET / HTTP/1.1\r\nHost: "+srv.Listener.Addr().String()+"\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n")
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("the handler still waits for a client that is gone")
	}
}
