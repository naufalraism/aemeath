package session_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/internal/storetest"
	"github.com/naufalraism/aemeath/session"
)

func TestMemoryStoreLogoutEverywhere(t *testing.T) {
	storetest.RunLogoutEverywhere(t, func(*testing.T) session.Store { return session.NewMemoryStore() })
}

// plainStore has only the three methods of Store, like a store of your own.
type plainStore struct{ session.Store }

func TestPlainStoreLogoutEverywhere(t *testing.T) {
	storetest.RunLogoutEverywhere(t, func(*testing.T) session.Store { return plainStore{session.NewMemoryStore()} })
}

// loginApp logs in as ?as= on /login and says who is logged in on /me.
func loginApp(store session.Store) *aemeath.App {
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: store, Sliding: true}))
	app.Handle("GET", "/login", func(c *aemeath.Ctx) error {
		if err := session.From(c).Login(c.Context(), "user", c.Query("as")); err != nil {
			return err
		}
		return c.Text(200, "ok")
	})
	app.Handle("GET", "/me", func(c *aemeath.Ctx) error { return c.Text(200, session.From(c).String("user")) })
	app.Handle("GET", "/others", func(c *aemeath.Ctx) error {
		if err := session.From(c).LogoutOthers(c.Context()); err != nil {
			return err
		}
		return c.Text(200, "ok")
	})
	return app
}

func call(app http.Handler, path string, ck *http.Cookie) (*httptest.ResponseRecorder, *http.Cookie) {
	r := httptest.NewRequest("GET", path, nil)
	if ck != nil {
		r.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		if c.MaxAge >= 0 {
			ck = c
		}
	}
	return w, ck
}

// A flood of visitors that fills the store must not keep a user from
// throwing out a thief.
func TestLogoutOthersWorksWhenTheStoreIsFull(t *testing.T) {
	store := session.NewMemoryStore().WithMaxSessions(2)
	app := loginApp(store)
	_, mine := call(app, "/login?as=ann", nil)
	_, thief := call(app, "/login?as=ann", nil)
	if store.Len() != 2 {
		t.Fatalf("Len = %d, want a full store", store.Len())
	}
	if err := session.LogoutUser(context.Background(), store, "user", "ann"); err != nil {
		t.Fatalf("LogoutUser on a full store: %v", err)
	}
	for name, ck := range map[string]*http.Cookie{"mine": mine, "thief": thief} {
		if w, _ := call(app, "/me", ck); w.Body.String() != "" {
			t.Errorf("%s is still logged in as %q", name, w.Body)
		}
	}
	if n := store.Len(); n != 0 {
		t.Errorf("Len = %d: the refused sessions must be deleted, and the note about the user is not a session", n)
	}
}

// The note outlives every session it ends: one that nobody used for weeks
// does not come back to life.
func TestLogoutEverywhereOutlivesLongSessions(t *testing.T) {
	now := time.Now()
	store := session.NewMemoryStore().WithClock(func() time.Time { return now })
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: store, TTL: 390 * 24 * time.Hour}))
	app.Handle("GET", "/login", func(c *aemeath.Ctx) error {
		return session.From(c).Login(c.Context(), "user", "ann")
	})
	app.Handle("GET", "/me", func(c *aemeath.Ctx) error { return c.Text(200, session.From(c).String("user")) })
	_, ck := call(app, "/login", nil)
	if err := session.LogoutUser(context.Background(), store, "user", "ann"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(389 * 24 * time.Hour)
	if w, _ := call(app, "/me", ck); w.Body.String() != "" {
		t.Errorf("logged in again as %q after 389 days", w.Body)
	}
}

func TestLogoutOthersNeedsALogin(t *testing.T) {
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore()}))
	var got error
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		session.From(c).Set("user", "ann") // not Login: whose session it is stays unknown
		got = session.From(c).LogoutOthers(c.Context())
		return nil
	})
	call(app, "/", nil)
	if !errors.Is(got, session.ErrNoLogin) {
		t.Errorf("err = %v, want ErrNoLogin", got)
	}
}

// failing refuses to read or write the note about a user.
type failing struct {
	session.Store
	load, save bool
}

func (f *failing) Load(ctx context.Context, id string) (map[string]any, bool, error) {
	if f.load && strings.HasPrefix(id, "user:") {
		return nil, false, errors.New("store is down")
	}
	return f.Store.Load(ctx, id)
}

func (f *failing) Save(ctx context.Context, id string, d map[string]any, ttl time.Duration) error {
	if f.save && strings.HasPrefix(id, "user:") {
		return errors.New("store is down")
	}
	return f.Store.Save(ctx, id, d, ttl)
}

// When the store cannot say whether a session was ended, nobody is let in,
// and a logout that did not happen is reported.
func TestLogoutEverywhereFailsClosed(t *testing.T) {
	store := &failing{Store: session.NewMemoryStore()}
	app := loginApp(store)
	_, ck := call(app, "/login?as=ann", nil)
	store.save = true
	if w, _ := call(app, "/others", ck); w.Code != 500 {
		t.Errorf("LogoutOthers without a store: status %d, want 500", w.Code)
	}
	store.save, store.load = false, true
	if w, _ := call(app, "/me", ck); w.Code != 500 || strings.Contains(w.Body.String(), "ann") {
		t.Errorf("unknown whether the session ended: status %d %s, want 500", w.Code, w.Body)
	}
	if w, _ := call(app, "/login?as=ann", nil); w.Code != 500 {
		t.Errorf("login without a store: status %d, want 500", w.Code)
	}
}

func TestLogoutOthersWhileOthersAreBusy(t *testing.T) {
	app := loginApp(session.NewMemoryStore())
	_, mine := call(app, "/login?as=ann", nil)
	cookies := make([]*http.Cookie, 8)
	for i := range cookies {
		_, cookies[i] = call(app, "/login?as=ann", nil)
	}
	var wg sync.WaitGroup
	for _, ck := range cookies {
		wg.Go(func() {
			for range 50 {
				call(app, "/me", ck)
			}
		})
	}
	w, mine := call(app, "/others", mine)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	wg.Wait()
	for i, ck := range cookies {
		if w, _ := call(app, "/me", ck); w.Body.String() != "" {
			t.Errorf("device %d is still logged in", i)
		}
	}
	if w, _ := call(app, "/me", mine); w.Body.String() != "ann" {
		t.Errorf("this device was logged out too (%q)", w.Body)
	}
}
