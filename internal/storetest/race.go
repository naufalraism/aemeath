package storetest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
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

// RunLogoutEverywhere checks Session.LogoutOthers and session.LogoutUser on a
// store: the sessions of that user end, everyone else's stay.
func RunLogoutEverywhere(t *testing.T, newStore func(t *testing.T) session.Store) {
	store := newStore(t)
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: store, Insecure: true}))
	app.Handle("POST", "/login/{id}", func(c *aemeath.Ctx) error {
		id := map[string]uint{"1": 1, "2": 2}[c.Param("id")] // uint, as in a GORM model
		if err := session.From(c).Login(c.Context(), "user_id", id); err != nil {
			return err
		}
		return c.Text(200, "ok")
	})
	app.Handle("POST", "/renew", func(c *aemeath.Ctx) error { return session.From(c).Renew(c.Context()) })
	app.Handle("POST", "/password", func(c *aemeath.Ctx) error { return session.From(c).LogoutOthers(c.Context()) })
	app.Handle("GET", "/me", func(c *aemeath.Ctx) error {
		return c.Text(200, strconv.Itoa(session.From(c).Int("user_id")))
	})
	do := func(method, path string, ck *http.Cookie) (string, *http.Cookie) {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		if ck != nil {
			r.AddCookie(ck)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s %s: status %d: %s", method, path, w.Code, w.Body)
		}
		if cks := w.Result().Cookies(); len(cks) == 1 {
			ck = cks[0]
		}
		return w.Body.String(), ck
	}
	want := func(when, device string, ck *http.Cookie, id string) {
		t.Helper()
		if got, _ := do("GET", "/me", ck); got != id {
			t.Errorf("%s: %s is logged in as %s, want %s", when, device, got, id)
		}
	}

	_, laptop := do("POST", "/login/1", nil)
	_, phone := do("POST", "/login/1", nil)
	_, renewed := do("POST", "/login/1", nil)
	_, renewed = do("POST", "/renew", renewed) // a new id must not lose track of the user
	_, other := do("POST", "/login/2", nil)

	old := laptop
	_, laptop = do("POST", "/password", laptop)
	want("after LogoutOthers", "this device", laptop, "1")
	want("after LogoutOthers", "this device's old id", old, "0")
	want("after LogoutOthers", "the phone", phone, "0")
	want("after LogoutOthers", "a renewed session", renewed, "0")
	want("after LogoutOthers", "another user", other, "2")

	_, phone = do("POST", "/login/1", nil)
	want("after a new login", "the phone", phone, "1")
	want("after a new login", "the laptop", laptop, "1")

	// The value may have another integer type than at login (an int64 from a
	// database, the uint of a model).
	if err := session.LogoutUser(context.Background(), store, "user_id", int64(1)); err != nil {
		t.Fatal(err)
	}
	want("after LogoutUser", "the laptop", laptop, "0")
	want("after LogoutUser", "the phone", phone, "0")
	want("after LogoutUser", "another user", other, "2")
}

// RunChangesStay checks requests of one session that finish together: none
// may undo what another one changed. A key that one of them deleted, such as
// a role, came back with the save of another that did not touch it.
func RunChangesStay(t *testing.T, newStore func(t *testing.T) session.Store) {
	store := newStore(t)
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: store, Insecure: true, Sliding: true}))
	app.Handle("POST", "/login", func(c *aemeath.Ctx) error {
		session.From(c).Set("role", "admin")
		return session.From(c).Login(c.Context(), "user_id", 7)
	})
	app.Handle("GET", "/poll", func(c *aemeath.Ctx) error { return c.Text(200, session.From(c).String("role")) })
	app.Handle("POST", "/set/{key}", func(c *aemeath.Ctx) error { session.From(c).Set(c.Param("key"), "x"); return nil })
	app.Handle("POST", "/demote", func(c *aemeath.Ctx) error { session.From(c).Delete("role"); return nil })
	do := func(method, path string, ck *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if ck != nil {
			r.AddCookie(ck)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Errorf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		return w
	}
	const rounds, sets = 25, 8
	for range rounds {
		ck := do("POST", "/login", nil).Result().Cookies()[0]
		var wg sync.WaitGroup
		for i := range sets {
			wg.Go(func() { do("GET", "/poll", ck); do("GET", "/poll", ck) })
			wg.Go(func() { do("POST", "/set/k"+strconv.Itoa(i), ck) })
		}
		wg.Go(func() { do("POST", "/demote", ck) })
		wg.Wait()
		data, ok, err := store.Load(context.Background(), ck.Value)
		if err != nil || !ok {
			t.Fatalf("the session is gone: %v %v", ok, err)
		}
		if _, there := data["role"]; there {
			t.Fatal("the role that a request took away is back")
		}
		for i := range sets {
			if key := "k" + strconv.Itoa(i); data[key] != "x" {
				t.Fatalf("the change of %s is lost: %v", key, data)
			}
		}
	}
}

// RunRenewTakesNewestData checks a Renew in a request that loaded the session
// before another one changed it: the new session has the change.
func RunRenewTakesNewestData(t *testing.T, newStore func(t *testing.T) session.Store) {
	store := newStore(t)
	loaded, demoted := make(chan struct{}), make(chan struct{})
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: store, Insecure: true}))
	app.Handle("POST", "/login", func(c *aemeath.Ctx) error {
		session.From(c).Set("role", "admin")
		session.From(c).Set("user", "ann")
		return nil
	})
	app.Handle("POST", "/renew", func(c *aemeath.Ctx) error {
		close(loaded)
		<-demoted
		session.From(c).Set("own", "x")
		return session.From(c).Renew(c.Context())
	})
	app.Handle("POST", "/demote", func(c *aemeath.Ctx) error { session.From(c).Delete("role"); return nil })
	do := func(path string, ck *http.Cookie) *http.Cookie {
		r := httptest.NewRequest("POST", path, nil)
		if ck != nil {
			r.AddCookie(ck)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w.Result().Cookies()[0]
	}
	ck := do("/login", nil)
	got := make(chan *http.Cookie, 1)
	go func() { got <- do("/renew", ck) }()
	<-loaded
	do("/demote", ck)
	close(demoted)
	data, _, _ := store.Load(context.Background(), (<-got).Value)
	if data["role"] != nil || data["user"] != "ann" || data["own"] != "x" {
		t.Errorf("after Renew: %v", data)
	}
}
