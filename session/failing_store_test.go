package session_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// failsOnce fails its nth call, once. The kinds differ in what else they
// have: nothing, Update, or Update and Modify.
type failsOnce struct {
	session.Store
	left int
	made []string
}

func (f *failsOnce) next(name string) error {
	f.made = append(f.made, name)
	if f.left--; f.left == 0 {
		return errors.New("the store is down")
	}
	return nil
}

func (f *failsOnce) Load(ctx context.Context, id string) (map[string]any, bool, error) {
	if err := f.next("Load"); err != nil {
		return nil, false, err
	}
	return f.Store.Load(ctx, id)
}

func (f *failsOnce) Save(ctx context.Context, id string, d map[string]any, ttl time.Duration) error {
	if err := f.next("Save"); err != nil {
		return err
	}
	return f.Store.Save(ctx, id, d, ttl)
}

func (f *failsOnce) Delete(ctx context.Context, id string) error {
	if err := f.next("Delete"); err != nil {
		return err
	}
	return f.Store.Delete(ctx, id)
}

type failsOnceUpdater struct{ *failsOnce }

func (f failsOnceUpdater) Update(ctx context.Context, id string, d map[string]any, ttl time.Duration) (bool, error) {
	if err := f.next("Update"); err != nil {
		return false, err
	}
	return f.Store.(session.Updater).Update(ctx, id, d, ttl)
}

type failsOnceModifier struct{ failsOnceUpdater }

func (f failsOnceModifier) Modify(ctx context.Context, id string, change func(map[string]any), ttl time.Duration) (bool, error) {
	if err := f.next("Modify"); err != nil {
		return false, err
	}
	return f.Store.(session.Modifier).Modify(ctx, id, change, ttl)
}

// Whichever call of the store fails, in whatever a request does with its
// session: the client gets a 500 and no cookie, never the "ok" of something
// that did not happen, and once the store works again the user can go on.
func TestEveryCallOfTheStoreCanFail(t *testing.T) {
	seen := map[string]bool{}
	for _, kind := range []string{"plain", "Updater", "Modifier"} {
		f := &failsOnce{Store: session.NewMemoryStore()}
		store := session.Store(f)
		switch kind {
		case "Updater":
			store = failsOnceUpdater{f}
		case "Modifier":
			store = failsOnceModifier{failsOnceUpdater{f}}
		}
		app := aemeath.New()
		app.SetLogger(slog.New(slog.DiscardHandler))
		app.Use(aemeath.Recover(), session.Middleware(session.Config{Store: store, Insecure: true}))
		steps := map[string]func(c *aemeath.Ctx, s *session.Session) error{
			"login":   func(c *aemeath.Ctx, s *session.Session) error { return s.Login(c.Context(), "user", "ann") },
			"set":     func(_ *aemeath.Ctx, s *session.Session) error { s.Set("n", s.Int("n")+1); return nil },
			"renew":   func(c *aemeath.Ctx, s *session.Session) error { return s.Renew(c.Context()) },
			"others":  func(c *aemeath.Ctx, s *session.Session) error { return s.LogoutOthers(c.Context()) },
			"destroy": func(_ *aemeath.Ctx, s *session.Session) error { s.Destroy(); return nil },
			"user": func(c *aemeath.Ctx, _ *session.Session) error {
				return session.LogoutUser(c.Context(), store, "user", "ann")
			},
			"who": func(_ *aemeath.Ctx, _ *session.Session) error { return nil },
		}
		for name, step := range steps {
			app.Handle("GET", "/"+name, func(c *aemeath.Ctx) error {
				s := session.From(c)
				if err := step(c, s); err != nil {
					return err
				}
				return c.Text(200, "ok "+s.String("user"))
			})
		}
		do := func(path, cookie string) *httptest.ResponseRecorder {
			r := httptest.NewRequest("GET", path, nil)
			r.Header.Set("Cookie", cookie)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			return w
		}
		cookieOf := func(w *httptest.ResponseRecorder, old string) string {
			if c := w.Result().Cookies(); len(c) == 1 {
				return c[0].Name + "=" + c[0].Value
			}
			return old
		}
		login := func() string {
			w := do("/login", "")
			if w.Code != 200 {
				t.Fatalf("%s: login: %d %s", kind, w.Code, w.Body)
			}
			return cookieOf(w, "")
		}
		for name := range steps {
			for nth := 1; ; nth++ {
				if nth > 20 {
					t.Fatalf("%s /%s: more than 20 calls", kind, name)
				}
				cookie := login()
				f.made, f.left = nil, nth
				w := do("/"+name, cookie)
				failed := f.left <= 0
				f.left = 0
				if !failed {
					if w.Code != 200 {
						t.Errorf("%s /%s: %d %s", kind, name, w.Code, w.Body)
					}
					break // it makes no more calls than that
				}
				call := f.made[nth-1]
				seen[call] = true
				what := fmt.Sprintf("%s /%s, %s (call %d) fails", kind, name, call, nth)
				if w.Code != 500 || strings.Contains(w.Body.String(), "ok") || strings.Contains(w.Body.String(), "down") || w.Header().Get("Set-Cookie") != "" {
					t.Errorf("%s: %d %s %v", what, w.Code, w.Body, w.Header())
				}
				// Nobody is locked out or becomes somebody else.
				if got := strings.TrimSpace(do("/who", cookie).Body.String()); got != "ok ann" && got != "ok" {
					t.Errorf("%s: then the user is %q", what, got)
				}
				if again := do("/login", cookie); again.Code != 200 || do("/who", cookieOf(again, cookie)).Body.String() != "ok ann" {
					t.Errorf("%s: cannot log in again: %d %s", what, again.Code, again.Body)
				}
			}
		}
	}
	for _, call := range []string{"Load", "Save", "Delete", "Update", "Modify"} {
		if !seen[call] {
			t.Errorf("no request made %s fail", call)
		}
	}
	// A value JSON cannot hold.
	if err := session.LogoutUser(t.Context(), session.NewMemoryStore(), "user", make(chan int)); err == nil {
		t.Error("LogoutUser of a channel")
	}
}
