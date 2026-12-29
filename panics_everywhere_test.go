package aemeath_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/csrf"
	"github.com/naufalraism/aemeath/metrics"
	"github.com/naufalraism/aemeath/session"
	"github.com/naufalraism/aemeath/tracing"
)

type boomJSON struct{ N int }

func (*boomJSON) UnmarshalJSON([]byte) error  { panic("boom") }
func (boomJSON) MarshalJSON() ([]byte, error) { panic("boom") }

type boomText struct{ N int }

func (*boomText) UnmarshalText([]byte) error  { panic("boom") }
func (boomText) MarshalText() ([]byte, error) { panic("boom") }

type boomError struct{}

func (boomError) Error() string { panic("boom") }

type boomStore struct {
	session.Store
	in   *atomic.Value // the method that panics
	left *atomic.Int32 // after this many calls
}

func (b boomStore) check(m string) {
	if b.in.Load() == m && b.left.Add(-1) < 0 {
		panic("boom")
	}
}
func (b boomStore) Load(ctx context.Context, id string) (map[string]any, bool, error) {
	b.check("Load")
	return b.Store.Load(ctx, id)
}
func (b boomStore) Save(ctx context.Context, id string, d map[string]any, ttl time.Duration) error {
	b.check("Save")
	return b.Store.Save(ctx, id, d, ttl)
}
func (b boomStore) Delete(ctx context.Context, id string) error {
	b.check("Delete")
	return b.Store.Delete(ctx, id)
}

type boomUpdater struct{ boomStore }

func (b boomUpdater) Update(ctx context.Context, id string, d map[string]any, ttl time.Duration) (bool, error) {
	b.check("Update")
	return b.Store.(session.Updater).Update(ctx, id, d, ttl)
}

type boomModifier struct{ boomUpdater }

func (b boomModifier) Modify(ctx context.Context, id string, change func(map[string]any), ttl time.Duration) (bool, error) {
	b.check("Modify")
	return b.Store.(session.Modifier).Modify(ctx, id, func(d map[string]any) { change(d); b.check("change") }, ttl)
}

// Whatever of the app's own code panics or ends its goroutine during a
// request: that request ends, and the ones after it are served as before.
// Nothing is left locked, taken or running.
func TestThePanicOfOneRequestStaysInIt(t *testing.T) {
	for _, store := range []string{"plain", "updater", "modifier"} {
		var in atomic.Value
		var left atomic.Int32
		in.Store("")
		base := boomStore{session.NewMemoryStore(), &in, &left}
		var st session.Store = base
		switch store {
		case "updater":
			st = boomUpdater{base}
		case "modifier":
			st = boomModifier{boomUpdater{base}}
		}
		zip := aemeath.Gzip()
		if store == "plain" { // Gzip takes the wrappers inside it off when one panics
			zip = func(next aemeath.HandlerFunc) aemeath.HandlerFunc { return next }
		}
		reg := metrics.New()
		tr := tracing.New(tracing.Config{ServiceName: "x"})
		app := aemeath.New()
		app.SetLogger(slog.New(slog.DiscardHandler))
		app.Use(aemeath.Recover(), reg.Middleware(), tr.Middleware(), aemeath.Logger(), zip, aemeath.RateLimiter(1<<30, time.Minute), aemeath.Timeout(5*time.Second),
			session.Middleware(session.Config{Store: st, Insecure: true, Sliding: true}), csrf.Middleware(csrf.Config{Insecure: true}))
		app.EnableHealth()
		app.AddReadyCheck("boom", func(context.Context) error {
			if in.Load() == "check" {
				panic("boom")
			}
			return nil
		})
		app.OnError(func(c *aemeath.Ctx, err error) {
			if in.Load() == "OnError" {
				panic("boom")
			}
			_ = c.JSON(aemeath.AsHTTPError(err).Code, map[string]string{"error": "x"})
		})
		app.Handle("GET", "/metrics", reg.Handler())
		app.Handle("GET", "/token", func(c *aemeath.Ctx) error {
			s := session.From(c)
			if in.Load() == "" {
				if err := s.Login(c.Context(), "user", 1); err != nil {
					return err
				}
			}
			s.Set("n", 1)
			return c.Text(200, csrf.Token(c))
		})
		// The rows below: what panics, and the request that gets there.
		type list struct {
			L []struct{ A [40]int } `json:"l"`
			B *boomJSON             `json:"b"`
		}
		aemeath.POST(app, "/json", func(_ *aemeath.Ctx, _ list) (string, error) { return "ok", nil })
		aemeath.GET(app, "/text", func(_ *aemeath.Ctx, _ struct {
			B boomText `query:"b"`
		}) (string, error) {
			return "ok", nil
		})
		aemeath.POST(app, "/form", func(_ *aemeath.Ctx, _ struct {
			B boomText `form:"b"`
		}) (string, error) {
			return "ok", nil
		})
		aemeath.GET(app, "/out", func(_ *aemeath.Ctx, _ struct{}) (boomJSON, error) { return boomJSON{}, nil })
		handle := func(path string, h aemeath.HandlerFunc) { app.Handle("GET", path, h) }
		handle("/panic", func(*aemeath.Ctx) error { panic("boom") })
		handle("/nilpanic", func(*aemeath.Ctx) error { panic(boomError{}) })
		handle("/exit", func(*aemeath.Ctx) error { runtime.Goexit(); return nil })
		handle("/abort", func(*aemeath.Ctx) error { panic(http.ErrAbortHandler) })
		handle("/written", func(c *aemeath.Ctx) error { _ = c.Text(200, strings.Repeat("x", 5000)); panic("boom") })
		handle("/sse", func(c *aemeath.Ctx) error {
			s, err := c.SSE()
			if err != nil {
				return err
			}
			_ = s.Send("a", 1)
			return s.Send("a", boomJSON{})
		})
		handle("/error", func(*aemeath.Ctx) error { return errors.New("x") })
		handle("/errboom", func(*aemeath.Ctx) error { return fmt.Errorf("x: %w", boomError{}) })
		handle("/set", func(c *aemeath.Ctx) error { session.From(c).Set("n", 2); return c.Text(200, "ok") })
		handle("/value", func(c *aemeath.Ctx) error { session.From(c).Set("b", boomJSON{}); return c.Text(200, "ok") })
		handle("/destroy", func(c *aemeath.Ctx) error { session.From(c).Destroy(); return c.Text(200, "ok") })
		handle("/renew", func(c *aemeath.Ctx) error {
			if err := session.From(c).Renew(c.Context()); err != nil {
				return err
			}
			return c.Text(200, "ok")
		})
		handle("/others", func(c *aemeath.Ctx) error {
			if err := session.From(c).LogoutOthers(c.Context()); err != nil {
				return err
			}
			return c.Text(200, "ok")
		})

		srv := httptest.NewUnstartedServer(app)
		srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
		srv.Start()
		client := &http.Client{Timeout: 3 * time.Second}
		do := func(method, path, typ, body string, cookies []*http.Cookie, token string) (*http.Response, string, error) {
			r, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
			if typ != "" {
				r.Header.Set("Content-Type", typ)
			}
			r.Header.Set("X-CSRF-Token", token)
			for _, c := range cookies {
				r.AddCookie(c)
			}
			res, err := client.Do(r)
			if err != nil {
				return nil, "", err
			}
			defer func() { _ = res.Body.Close() }()
			b, err := io.ReadAll(res.Body)
			return res, string(b), err
		}
		login := func() ([]*http.Cookie, string) {
			in.Store("")
			res, token, err := do("GET", "/token", "", "", nil, "")
			if err != nil || res.StatusCode != 200 {
				t.Fatalf("%s: login: %v %v %s", store, res, err, token)
			}
			return res.Cookies(), token
		}
		big, _ := json.Marshal(map[string]any{"l": make([]struct{}, 20000), "b": 1})
		runtime.GC()
		_, _ = login()
		before := runtime.NumGoroutine()
		for after := range 4 {
			for _, row := range []struct{ in, method, path, typ, body string }{
				{"", "POST", "/json", "application/json", `{"b":1}`}, {"", "POST", "/json", "application/json", string(big)},
				{"", "GET", "/text?b=x", "", ""}, {"", "POST", "/form", "multipart/form-data; boundary=x", "--x\r\nContent-Disposition: form-data; name=\"b\"\r\n\r\n1\r\n--x--\r\n"},
				{"", "GET", "/out", "", ""}, {"", "GET", "/panic", "", ""}, {"", "GET", "/nilpanic", "", ""}, {"", "GET", "/exit", "", ""}, {"", "GET", "/abort", "", ""},
				{"", "GET", "/written", "", ""}, {"", "GET", "/sse", "", ""}, {"OnError", "GET", "/error", "", ""}, {"", "GET", "/errboom", "", ""}, {"", "GET", "/value", "", ""},
				{"check", "GET", "/readyz", "", ""},
				{"Load", "GET", "/set", "", ""}, {"Save", "GET", "/set", "", ""}, {"Update", "GET", "/set", "", ""}, {"Modify", "GET", "/set", "", ""}, {"change", "GET", "/set", "", ""},
				{"Save", "GET", "/token", "", ""}, {"Delete", "GET", "/destroy", "", ""}, {"Load", "GET", "/renew", "", ""}, {"Save", "GET", "/renew", "", ""}, {"Delete", "GET", "/renew", "", ""},
				{"Load", "GET", "/others", "", ""}, {"Save", "GET", "/others", "", ""}, {"Delete", "GET", "/others", "", ""}, {"Update", "GET", "/others", "", ""}, {"Modify", "GET", "/others", "", ""},
			} {
				cookies, token := login()
				left.Store(int32(after))
				in.Store(row.in)
				_, _, err := do(row.method, row.path, row.typ, row.body, cookies, token)
				if err != nil && strings.Contains(err.Error(), "Client.Timeout") {
					t.Fatalf("%s: %+v hangs (after %d calls)", store, row, after)
				}
				in.Store("")
				// The same session, the pools and the metrics go on.
				for _, path := range []string{"/set", "/metrics", "/readyz"} {
					if res, body, err := do("GET", path, "", "", cookies, token); err != nil || res.StatusCode != 200 {
						t.Fatalf("%s: %s after %.90v: %v %v %s", store, path, row, res, err, body)
					}
				}
			}
		}
		if _, page, _ := do("GET", "/metrics", "", "", nil, ""); !strings.Contains(page, "http_requests_in_flight 1\n") {
			t.Errorf("%s: requests are left in flight:\n%.600s", store, page)
		}
		client.CloseIdleConnections()
		srv.Close()
		for i := 0; runtime.NumGoroutine() > before; i++ {
			if i > 50 {
				b := make([]byte, 1<<16)
				t.Fatalf("%s: %d goroutines, %d before\n%s", store, runtime.NumGoroutine(), before, b[:runtime.Stack(b, true)])
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}
