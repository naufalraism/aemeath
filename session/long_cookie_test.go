package session_test

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// The id is a part of the Cookie header. A store that kept that part kept the
// whole header, up to 64 KiB for every session, and nobody had to log in.
func TestSessionsDoNotHoldTheCookieHeader(t *testing.T) {
	store := session.NewMemoryStore()
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: store, Insecure: true}))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { session.From(c).Set("seen", 1); return nil })
	app.Handle("GET", "/id", func(c *aemeath.Ctx) error { return c.Text(200, session.From(c).ID()) })
	heap := func() int64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc) >> 20
	}
	send := func(path, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Cookie", cookie)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	const n = 500
	before := heap()
	var last *http.Cookie
	for range n {
		last = send("/", "").Result().Cookies()[0]
		send("/", "p="+strings.Repeat("x", 60_000)+"; "+last.Name+"="+last.Value)
	}
	if grew := heap() - before; grew > 8 {
		t.Errorf("%d sessions hold %d MiB after one request each with a long Cookie header", n, grew)
	}
	if got := send("/id", last.Name+"="+last.Value).Body.String(); got != last.Value || store.Len() != n {
		t.Errorf("session %q, want %q; %d sessions, want %d", got, last.Value, store.Len(), n)
	}
	runtime.KeepAlive(store)
}
