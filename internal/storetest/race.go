package storetest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

type pauseKey struct{}

// pausing wraps a store and holds the request marked with pauseKey right
// after its second Load: the reload the middleware does just before saving.
type pausing struct {
	session.Store
	reloaded chan struct{}
	release  chan struct{}
	loads    int
}

func (p *pausing) Load(ctx context.Context, id string) (map[string]any, bool, error) {
	d, ok, err := p.Store.Load(ctx, id)
	if ctx.Value(pauseKey{}) != nil {
		if p.loads++; p.loads == 2 {
			close(p.reloaded)
			<-p.release
		}
	}
	return d, ok, err
}

// pausingUpdater keeps the store's Update visible through the wrapper.
type pausingUpdater struct{ *pausing }

func (p pausingUpdater) Update(ctx context.Context, id string, d map[string]any, ttl time.Duration) (bool, error) {
	return p.Store.(session.Updater).Update(ctx, id, d, ttl)
}

// RunEndedSessionStaysEnded checks the narrowest overlap: a logout that
// lands between another request's reload and its save. The save must not
// store the session again, or the old cookie (perhaps a stolen one) keeps
// working after the logout.
func RunEndedSessionStaysEnded(t *testing.T, newStore func(t *testing.T) session.Store) {
	p := &pausing{Store: newStore(t), reloaded: make(chan struct{}), release: make(chan struct{})}
	var store session.Store = p
	if _, ok := p.Store.(session.Updater); ok {
		store = pausingUpdater{p}
	}
	app := aemeath.New()
	app.Use(func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error {
			if c.Query("pause") != "" {
				c.R = c.R.WithContext(context.WithValue(c.R.Context(), pauseKey{}, true))
			}
			return next(c)
		}
	})
	app.Use(session.Middleware(session.Config{Store: store, Insecure: true}))
	app.Handle("POST", "/login", func(c *aemeath.Ctx) error { session.From(c).Set("user", "ann"); return c.Text(200, "ok") })
	app.Handle("POST", "/touch", func(c *aemeath.Ctx) error { session.From(c).Set("seen", "yes"); return c.Text(200, "ok") })
	app.Handle("POST", "/logout", func(c *aemeath.Ctx) error { session.From(c).Destroy(); return c.Text(200, "bye") })
	app.Handle("GET", "/me", func(c *aemeath.Ctx) error { return c.Text(200, session.From(c).String("user")) })
	do := func(method, path string, ck *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if ck != nil {
			r.AddCookie(ck)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	cks := do("POST", "/login", nil).Result().Cookies()
	if len(cks) != 1 {
		t.Fatalf("login set %d cookies", len(cks))
	}
	done := make(chan struct{})
	go func() { do("POST", "/touch?pause=1", cks[0]); close(done) }()
	<-p.reloaded // /touch has reloaded the session and is about to save it
	do("POST", "/logout", cks[0])
	close(p.release)
	<-done
	if got := do("GET", "/me", cks[0]).Body.String(); got != "" {
		t.Errorf("after the logout the old cookie still reads user %q: the save brought the session back", got)
	}
}
