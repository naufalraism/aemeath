package session_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/internal/storetest"
	"github.com/naufalraism/aemeath/session"
)

// plain is a store of the app's own, with the three methods it must have.
type plain struct{ session.Store }

// updater has Update as well, but not Modify.
type updater struct{ plain }

func (u updater) Update(ctx context.Context, id string, d map[string]any, ttl time.Duration) (bool, error) {
	return u.Store.(session.Updater).Update(ctx, id, d, ttl)
}

func TestStoresWithoutModify(t *testing.T) {
	for name, newStore := range map[string]func(*testing.T) session.Store{
		"plain":   func(*testing.T) session.Store { return plain{session.NewMemoryStore()} },
		"updater": func(*testing.T) session.Store { return updater{plain{session.NewMemoryStore()}} },
	} {
		t.Run(name, func(t *testing.T) {
			storetest.RunValueTypes(t, newStore)
			storetest.RunRenewTakesNewestData(t, newStore)
			app := aemeath.New()
			app.Use(session.Middleware(session.Config{Store: newStore(t), Insecure: true}))
			app.Handle("POST", "/set/{key}", func(c *aemeath.Ctx) error { session.From(c).Set(c.Param("key"), "x"); return nil })
			app.Handle("POST", "/delete/{key}", func(c *aemeath.Ctx) error { session.From(c).Delete(c.Param("key")); return nil })
			app.Handle("GET", "/", func(c *aemeath.Ctx) error {
				s := session.From(c)
				return c.Text(200, s.String("a")+","+s.String("b")+","+s.String("c"))
			})
			var ck *http.Cookie
			do := func(method, path string) string {
				r := httptest.NewRequest(method, path, nil)
				if ck != nil {
					r.AddCookie(ck)
				}
				w := httptest.NewRecorder()
				app.ServeHTTP(w, r)
				if cks := w.Result().Cookies(); len(cks) == 1 {
					ck = cks[0]
				}
				return w.Body.String()
			}
			app.Handle("POST", "/while/{key}", func(c *aemeath.Ctx) error {
				session.From(c).Set("a", "y")
				do("POST", "/set/"+c.Param("key")) // another request changes another key and is done first
				return nil
			})
			do("POST", "/set/a")
			do("POST", "/set/b") // on a session that is loaded
			do("POST", "/set/c")
			do("POST", "/delete/b")
			if got := do("GET", "/"); got != "x,,x" {
				t.Errorf("%q", got)
			}
			do("POST", "/while/b")
			if got := do("GET", "/"); got != "y,x,x" {
				t.Errorf("a change of another request: %q", got)
			}
		})
	}
}

// noModify is a store whose server does not answer when a session is changed.
type noModify struct{ *session.MemoryStore }

func (noModify) Modify(context.Context, string, func(map[string]any), time.Duration) (bool, error) {
	return false, errors.New("down")
}

func TestAChangeThatCannotBeSavedIsA500(t *testing.T) {
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Use(session.Middleware(session.Config{Store: noModify{session.NewMemoryStore()}, Insecure: true}))
	app.Handle("POST", "/", func(c *aemeath.Ctx) error { session.From(c).Set("a", 1); return c.Text(200, "saved") })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
	if w.Code != 200 {
		t.Fatalf("a new session: %d", w.Code)
	}
	r := httptest.NewRequest("POST", "/", nil)
	r.AddCookie(w.Result().Cookies()[0])
	w = httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if w.Code != 500 || w.Body.String() == "saved" {
		t.Errorf("the change is lost and the client got %d %q", w.Code, w.Body)
	}
}

// After the response has begun, a stream reads the session as it is stored
// now, with what other requests changed.
func TestAStreamReadsTheSavedSession(t *testing.T) {
	store := session.NewMemoryStore()
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: store, Insecure: true}))
	app.Handle("POST", "/", func(c *aemeath.Ctx) error { session.From(c).Set("a", "old"); return nil })
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		s := session.From(c)
		s.Set("b", "x")
		if _, err := store.Modify(c.Context(), s.ID(), func(d map[string]any) { d["a"] = "new" }, time.Minute); err != nil {
			return err
		}
		c.W.WriteHeader(200)
		_, err := c.W.Write([]byte(s.String("a") + s.String("b")))
		return err
	})
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(w.Result().Cookies()[0])
	w = httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if w.Body.String() != "newx" {
		t.Errorf("%q", w.Body)
	}
}
