package redistest

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/cache"
	"github.com/naufalraism/aemeath/session"
)

// A Redis that does not answer is an error of every call. One that was lost
// would be a login or a logout that did not happen, answered with 200.
func TestEveryCallTellsThatRedisIsDown(t *testing.T) {
	mr := miniredis.RunT(t)
	p := cache.New(cache.Config{Addr: mr.Addr()})
	store := cache.NewSessionStore(p, "")
	ctx := context.Background()
	if err := store.Save(ctx, "a", map[string]any{"x": 1}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if !mr.Exists("sess:a") || !cacheHas(mr, cache.NewSessionStore(p, "own:"), "own:b") {
		t.Errorf("keys %v", mr.Keys())
	}
	mr.SetError("LOADING the server is not ready")
	data := map[string]any{"x": 2}
	for name, call := range map[string]func() error{
		"Load":   func() error { _, ok, err := store.Load(ctx, "a"); return errUnless(ok, err) },
		"Save":   func() error { return store.Save(ctx, "a", data, time.Minute) },
		"Update": func() error { ok, err := store.Update(ctx, "a", data, time.Minute); return errUnless(ok, err) },
		"Modify": func() error {
			ok, err := store.Modify(ctx, "a", func(map[string]any) {}, time.Minute)
			return errUnless(ok, err)
		},
		"Delete": func() error { return store.Delete(ctx, "a") },
	} {
		if call() == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func cacheHas(mr *miniredis.Miniredis, s *cache.SessionStore, key string) bool {
	_ = s.Save(context.Background(), "b", map[string]any{}, time.Minute)
	return mr.Exists(key)
}

// errUnless is err, and a failure of its own when ok comes with an error.
func errUnless(ok bool, err error) error {
	if ok {
		return nil
	}
	return err
}

// A logout that Redis did not take is a 500, and an entry that is no JSON
// counts as no session.
func TestSessionsWithRedisInTrouble(t *testing.T) {
	mr := miniredis.RunT(t)
	p := cache.New(cache.Config{Addr: mr.Addr()})
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	if err := app.RegisterPlugin(p); err != nil {
		t.Fatal(err)
	}
	app.EnableHealth()
	app.Use(session.Middleware(session.Config{Store: cache.NewSessionStore(p, "")}))
	app.Handle("GET", "/in", func(c *aemeath.Ctx) error { session.From(c).Set("user", "ann"); return nil })
	app.Handle("GET", "/me", func(c *aemeath.Ctx) error { return c.Text(200, "["+session.From(c).String("user")+"]") })
	app.Handle("GET", "/out", func(c *aemeath.Ctx) error { mr.SetError("DOWN"); session.From(c).Destroy(); return nil })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/in", nil))
	ck := w.Result().Cookies()[0]
	ask := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(ck)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	if w := ask("/out"); w.Code != 500 || len(w.Result().Cookies()) != 0 {
		t.Errorf("logout: %d %v", w.Code, w.Result().Cookies())
	}
	w = httptest.NewRecorder()
	if app.ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil)); w.Code != 503 {
		t.Errorf("/readyz: %d", w.Code)
	}
	mr.SetError("")
	if w := ask("/me"); w.Code != 200 || w.Body.String() != "[ann]" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if err := mr.Set("sess:"+ck.Value, "no json"); err != nil {
		t.Fatal(err)
	}
	if w := ask("/me"); w.Code != 200 || w.Body.String() != "[]" {
		t.Errorf("a broken entry: %d %s", w.Code, w.Body)
	}
}
