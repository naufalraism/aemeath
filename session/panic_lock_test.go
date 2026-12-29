package session_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// panickingStore panics from its nth call on.
type panickingStore struct {
	session.Store
	calls int
}

func (b *panickingStore) count() {
	if b.calls--; b.calls < 0 {
		panic("the store panics")
	}
}

func (b *panickingStore) Load(ctx context.Context, id string) (map[string]any, bool, error) {
	b.count()
	return b.Store.Load(ctx, id)
}

func (b *panickingStore) Save(ctx context.Context, id string, data map[string]any, ttl time.Duration) error {
	b.count()
	return b.Store.Save(ctx, id, data, ttl)
}

// A Store that panics in the middle of LogoutOthers left the session locked:
// writing the 500 waited for it, and the request never ended.
func TestAStoreThatPanicsDoesNotHoldTheRequest(t *testing.T) {
	for calls := range 12 {
		store := &panickingStore{Store: session.NewMemoryStore(), calls: 1 << 30}
		app := aemeath.New()
		app.Use(aemeath.Recover(), session.Middleware(session.Config{Store: store, Insecure: true}))
		app.Handle("GET", "/login", func(c *aemeath.Ctx) error {
			if err := session.From(c).Login(c.Context(), "user", 1); err != nil {
				return err
			}
			return c.Text(200, "ok")
		})
		app.Handle("GET", "/others", func(c *aemeath.Ctx) error {
			if err := session.From(c).LogoutOthers(c.Context()); err != nil {
				return err
			}
			return c.Text(200, "ok")
		})
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/login", nil))
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		store.calls = calls
		done := make(chan int, 1)
		go func() {
			r := httptest.NewRequest("GET", "/others", nil)
			for _, c := range w.Result().Cookies() {
				r.AddCookie(c)
			}
			w := httptest.NewRecorder()
			defer func() { _ = recover(); done <- w.Code }()
			app.ServeHTTP(w, r)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Errorf("the request hangs when call %d of the store panics", calls+1)
		}
	}
}
