package ws_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/ws"
)

// IdleTimeout: 1 is one nanosecond, from someone who forgot time.Second. Half
// of it is 0, which a ticker refuses with a panic: the whole server ended.
func TestATinyIdleTimeoutDoesNotEndTheServer(t *testing.T) {
	for _, idle := range []time.Duration{1, 2, 3} {
		app := aemeath.New()
		app.Handle("GET", "/", func(c *aemeath.Ctx) error {
			conn, err := ws.Upgrade(c, ws.Config{IdleTimeout: idle})
			if err != nil {
				return nil
			}
			_, _, _ = conn.Read(c.Context())
			return nil
		})
		srv := httptest.NewServer(app)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := conn.Read(ctx); err == nil || ctx.Err() != nil {
			t.Errorf("%v: the connection stays open", idle)
		}
		_ = conn.CloseNow()
		cancel()
		srv.Close()
	}
}
