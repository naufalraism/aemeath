package ws

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/naufalraism/aemeath"
)

func TestTheIdleTimeOfAConfig(t *testing.T) {
	for in, want := range map[time.Duration]time.Duration{0: DefaultIdleTimeout, -1: -1, time.Second: time.Second} {
		if got := (Config{IdleTimeout: in}).idle(); got != want {
			t.Errorf("%v: %v, want %v", in, got, want)
		}
	}
	h := &hijackable{ResponseWriter: struct{ http.ResponseWriter }{httptest.NewRecorder()}}
	if _, _, err := h.Hijack(); err == nil {
		t.Error("a connection that cannot be taken over")
	}
}

// A client that never answers is gone after the idle time, not after twice it.
func TestASilentClientIsGoneInTime(t *testing.T) {
	const idle = 2 * time.Second
	took := make(chan time.Duration, 1)
	app := aemeath.New()
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		conn, err := Upgrade(c, Config{IdleTimeout: idle})
		if err != nil {
			t.Error(err)
			return nil
		}
		start := time.Now()
		_, _, _ = conn.Read(c.Context())
		took <- time.Since(start)
		return nil
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	conn, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.CloseNow() }()
	select { // the client reads nothing, so it answers no ping
	case d := <-took:
		if d < idle*8/10 || d > idle*18/10 {
			t.Errorf("given up after %v, with %v to answer", d, idle)
		}
	case <-time.After(10 * time.Second):
		t.Error("still waiting")
	}
}
