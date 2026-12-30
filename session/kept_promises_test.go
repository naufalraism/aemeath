package session_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// Things the session does that no test looked at: each could have been taken
// out without one failing.

func visit(app http.Handler, path string, ck *http.Cookie) (*httptest.ResponseRecorder, []*http.Cookie) {
	r := httptest.NewRequest("GET", path, nil)
	if ck != nil {
		r.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	return w, w.Result().Cookies()
}

func TestThePathSlashKeepsTheHostPrefix(t *testing.T) {
	for path, want := range map[string]string{"": "__Host-aemeath_session", "/": "__Host-aemeath_session", "/app": "aemeath_session"} {
		app := aemeath.New()
		app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Path: path}))
		app.Handle("GET", "/", func(c *aemeath.Ctx) error { session.From(c).Set("a", 1); return nil })
		if _, cks := visit(app, "/", nil); len(cks) != 1 || cks[0].Name != want {
			t.Errorf("Path %q: %v, want %s", path, cks, want)
		}
	}
}

// The store decides what happens to a session that ends while a request of
// it still runs: none may bring it back, and none may send its cookie.
func TestASessionThatEndedMeanwhileStaysEnded(t *testing.T) {
	for name, wrap := range map[string]func(*session.MemoryStore) session.Store{
		"memory":  func(m *session.MemoryStore) session.Store { return m },
		"plain":   func(m *session.MemoryStore) session.Store { return plain{m} },
		"updater": func(m *session.MemoryStore) session.Store { return updater{plain{m}} },
		"raced":   func(m *session.MemoryStore) session.Store { return endsLate{plain{m}} },
	} {
		mem := session.NewMemoryStore()
		app := aemeath.New()
		app.Use(session.Middleware(session.Config{Store: wrap(mem)}))
		app.Handle("GET", "/start", func(c *aemeath.Ctx) error { session.From(c).Set("role", "admin"); return nil })
		app.Handle("GET", "/late", func(c *aemeath.Ctx) error {
			s := session.From(c)
			s.Set("seen", true)
			if name == "raced" {
				return nil // ends between the last Load and Update, see endsLate
			}
			return mem.Delete(c.Context(), s.ID()) // a logout in another tab
		})
		_, cks := visit(app, "/start", nil)
		if len(cks) != 1 {
			t.Fatal(name, cks)
		}
		w, late := visit(app, "/late", cks[0])
		if w.Code != 200 || len(late) != 0 || mem.Len() != 0 {
			t.Errorf("%s: %d, cookies %v, %d sessions stored; want none", name, w.Code, late, mem.Len())
		}
	}
}

// endsLate is an updater whose session ends right before Update.
type endsLate struct{ plain }

func (e endsLate) Update(ctx context.Context, id string, d map[string]any, ttl time.Duration) (bool, error) {
	if err := e.Delete(ctx, id); err != nil {
		return false, err
	}
	return e.Store.(session.Updater).Update(ctx, id, d, ttl)
}

// Delete holds for a key another request sets while this one runs.
func TestDeleteOfAKeySetMeanwhile(t *testing.T) {
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore()}))
	var ck *http.Cookie
	app.Handle("GET", "/start", func(c *aemeath.Ctx) error { session.From(c).Set("a", 1); return nil })
	app.Handle("GET", "/grant", func(c *aemeath.Ctx) error { session.From(c).Set("role", "admin"); return nil })
	app.Handle("GET", "/revoke", func(c *aemeath.Ctx) error {
		visit(app, "/grant", ck)
		session.From(c).Delete("role")
		return nil
	})
	app.Handle("GET", "/role", func(c *aemeath.Ctx) error { return c.Text(200, "["+session.From(c).String("role")+"]") })
	_, cks := visit(app, "/start", nil)
	ck = cks[0]
	visit(app, "/revoke", ck)
	if w, _ := visit(app, "/role", ck); w.Body.String() != "[]" {
		t.Errorf("role = %s after Delete", w.Body)
	}
}

// Renew keeps a login that was made after a LogoutUser.
func TestRenewKeepsALoginMadeAfterLogoutUser(t *testing.T) {
	store := session.NewMemoryStore()
	app := loginApp(store)
	app.Handle("GET", "/renew", func(c *aemeath.Ctx) error { return session.From(c).Renew(c.Context()) })
	_, old := call(app, "/login?as=ann", nil)
	if err := session.LogoutUser(context.Background(), store, "user", "ann"); err != nil {
		t.Fatal(err)
	}
	if w, _ := call(app, "/me", old); w.Body.String() != "" {
		t.Errorf("still logged in as %q after LogoutUser", w.Body)
	}
	_, ck := call(app, "/login?as=ann", nil)
	_, ck = call(app, "/renew", ck)
	if w, _ := call(app, "/me", ck); w.Body.String() != "ann" {
		t.Errorf("Renew ended the login: %q", w.Body)
	}
}

// A key that was set and deleted before Login is not there after it, not
// even as nil.
func TestLoginAsSomebodyElseAfterSetAndDelete(t *testing.T) {
	app := loginApp(session.NewMemoryStore())
	app.Handle("GET", "/switch", func(c *aemeath.Ctx) error {
		s := session.From(c)
		s.Set("coupon", "x")
		s.Delete("coupon")
		s.Set("lang", "id")
		if err := s.Login(c.Context(), "user", "bob"); err != nil {
			return err
		}
		_, there := s.Get("coupon")
		return c.JSON(200, []any{there, s.String("lang"), s.String("user"), s.IsNew()})
	})
	_, ck := call(app, "/login?as=ann", nil)
	if w, _ := call(app, "/switch", ck); strings.TrimSpace(w.Body.String()) != `[false,"id","bob",false]` {
		t.Errorf("%s", w.Body)
	}
	// A visitor who logs in without a session has an id then, so is not new.
	if w, _ := call(app, "/switch", nil); strings.TrimSpace(w.Body.String()) != `[false,"id","bob",false]` {
		t.Errorf("%s", w.Body)
	}
}

func TestLoginWithAValueThatCannotBeStored(t *testing.T) {
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore()}))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		if err := session.From(c).Login(c.Context(), "user", make(chan int)); err == nil {
			t.Error("no error")
		}
		return nil
	})
	visit(app, "/", nil)
}

// A store that fails says so in the log, with what was being done, and the
// answer is a 500 when nothing was sent yet.
func TestEveryStoreFailureIsLogged(t *testing.T) {
	for _, c := range []struct {
		path, fails string // fails: the call that fails
		want        string
	}{
		{"/set", "Modify", "saving the session failed"},
		{"/set", "Update", "saving the session failed"},
		{"/set", "Load", "reloading the session before saving failed"},
		{"/set", "Save", "saving the session failed"},
		{"/end", "Delete", "deleting the session failed"},
	} {
		mem := session.NewMemoryStore()
		f := &failsAt{Store: mem}
		var store session.Store = f
		if c.fails == "Update" {
			store = failsAtUpdate{f}
		}
		if c.fails == "Modify" {
			store = failsAtModify{f}
		}
		var log bytes.Buffer
		app := aemeath.New()
		app.SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
		app.Use(session.Middleware(session.Config{Store: store}))
		app.Handle("GET", "/start", func(c *aemeath.Ctx) error { session.From(c).Set("a", 1); return nil })
		app.Handle("GET", "/set", func(x *aemeath.Ctx) error { f.fail = c.fails; session.From(x).Set("a", 2); return nil })
		app.Handle("GET", "/end", func(x *aemeath.Ctx) error { f.fail = c.fails; session.From(x).Destroy(); return nil })
		var ck *http.Cookie
		if c.fails != "Save" {
			_, cks := visit(app, "/start", nil)
			ck = cks[0]
		}
		w, cks := visit(app, c.path, ck)
		if w.Code != 500 || len(cks) != 0 || !strings.Contains(log.String(), c.want) || !strings.Contains(log.String(), "store is down") {
			t.Errorf("%s with a failing %s: %d %v, log %q", c.path, c.fails, w.Code, cks, log.String())
		}
	}
}

type failsAt struct {
	session.Store
	fail string
}

func (f *failsAt) err(call string) error {
	if f.fail == call {
		return errDown
	}
	return nil
}

func (f *failsAt) Load(ctx context.Context, id string) (map[string]any, bool, error) {
	if err := f.err("Load"); err != nil {
		return nil, false, err
	}
	return f.Store.Load(ctx, id)
}

func (f *failsAt) Save(ctx context.Context, id string, d map[string]any, ttl time.Duration) error {
	if err := f.err("Save"); err != nil {
		return err
	}
	return f.Store.Save(ctx, id, d, ttl)
}

func (f *failsAt) Delete(ctx context.Context, id string) error {
	if err := f.err("Delete"); err != nil {
		return err
	}
	return f.Store.Delete(ctx, id)
}

type failsAtUpdate struct{ *failsAt }

func (failsAtUpdate) Update(context.Context, string, map[string]any, time.Duration) (bool, error) {
	return false, errDown
}

type failsAtModify struct{ *failsAt }

func (failsAtModify) Modify(context.Context, string, func(map[string]any), time.Duration) (bool, error) {
	return false, errDown
}

type down struct{}

func (down) Error() string { return "the store is down" }

var errDown error = down{}

// A session that was ended from another device is taken out of the store;
// when that fails, so does the request.
func TestAnEndedSessionIsDeleted(t *testing.T) {
	mem := session.NewMemoryStore()
	f := &failsAt{Store: mem}
	app := loginApp(f)
	app.SetLogger(slog.New(slog.DiscardHandler))
	_, ck := call(app, "/login?as=ann", nil)
	if err := session.LogoutUser(context.Background(), mem, "user", "ann"); err != nil {
		t.Fatal(err)
	}
	f.fail = "Delete"
	if w, _ := call(app, "/me", ck); w.Code != 500 {
		t.Errorf("with a failing Delete: %d", w.Code)
	}
	f.fail = ""
	if w, _ := call(app, "/me", ck); w.Code != 200 || w.Body.String() != "" || mem.Len() != 0 {
		t.Errorf("%d %q, %d sessions left", w.Code, w.Body, mem.Len())
	}
}

// The handler's own answer wins over a save that fails after it was sent.
func TestASaveThatFailsAfterTheAnswer(t *testing.T) {
	f := &failsAt{Store: session.NewMemoryStore()}
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Use(session.Middleware(session.Config{Store: f}))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		f.fail = "Save"
		session.From(c).Set("a", 1)
		return aemeath.NotFound("no such page")
	})
	if w, _ := visit(app, "/", nil); w.Code != 500 || strings.Contains(w.Body.String(), "no such page") {
		t.Errorf("%d %s", w.Code, w.Body) // the commit comes first: an unsaved session is a 500
	}
}

// How many visitors got no session is in the log, once a minute.
func TestAFullStoreCountsWhomItTurnsAway(t *testing.T) {
	var log bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore().WithMaxSessions(1)}))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { session.From(c).Set("a", 1); return nil })
	for range 5 {
		visit(app, "/", nil)
	}
	if n := strings.Count(log.String(), "the memory store is full"); n != 1 || !strings.Contains(log.String(), "dropped_since_last_message=1") {
		t.Errorf("%d warnings: %s", n, log.String())
	}
}
