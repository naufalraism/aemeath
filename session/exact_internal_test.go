package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

var errDown = errors.New("the store is down")

// noted is a store that writes down its calls and can fail one kind of them.
type noted struct {
	*MemoryStore
	calls []string
	fail  string
}

func (n *noted) did(what string) error {
	n.calls = append(n.calls, what)
	if n.fail == what {
		return errDown
	}
	return nil
}

func (n *noted) Load(ctx context.Context, id string) (map[string]any, bool, error) {
	if err := n.did("Load"); err != nil {
		return map[string]any{}, true, err // the error counts, whatever comes with it
	}
	return n.MemoryStore.Load(ctx, id)
}

func (n *noted) Save(ctx context.Context, id string, d map[string]any, ttl time.Duration) error {
	if err := n.did("Save"); err != nil {
		return err
	}
	return n.MemoryStore.Save(ctx, id, d, ttl)
}

func (n *noted) Delete(ctx context.Context, id string) error {
	if err := n.did("Delete"); err != nil {
		return err
	}
	return n.MemoryStore.Delete(ctx, id)
}

// visitor sends requests with the cookie it got last.
type visitor struct {
	app    *aemeath.App
	cookie *http.Cookie
	sent   int
}

func (v *visitor) do(h aemeath.HandlerFunc) *httptest.ResponseRecorder {
	v.sent++ // not the time: two requests can have the same one on Windows
	path := fmt.Sprintf("/%p/%d", v, v.sent)
	v.app.Handle("POST", path, h)
	r := httptest.NewRequest("POST", path, nil)
	if v.cookie != nil {
		r.AddCookie(v.cookie)
	}
	w := httptest.NewRecorder()
	v.app.ServeHTTP(w, r)
	if cks := w.Result().Cookies(); len(cks) > 0 {
		v.cookie = cks[0]
	}
	return w
}

func newVisitor(store Store, outer ...aemeath.Middleware) *visitor {
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Use(outer...)
	app.Use(Middleware(Config{Store: store}))
	return &visitor{app: app}
}

func TestEveryChangeOfARequestIsKept(t *testing.T) {
	v := newVisitor(NewMemoryStore())
	v.do(func(c *aemeath.Ctx) error { From(c).Set("a", "1"); return nil })
	v.do(func(c *aemeath.Ctx) error {
		s := From(c)
		s.Set("b", "2")
		s.Set("c", "3")
		s.Delete("a")
		s.Set("d", "4")
		return nil
	})
	got := ""
	v.do(func(c *aemeath.Ctx) error {
		s := From(c)
		got = s.String("a") + s.String("b") + s.String("c") + s.String("d")
		return nil
	})
	if got != "234" {
		t.Errorf("%q", got)
	}
}

func TestRenewingTwice(t *testing.T) {
	v := newVisitor(NewMemoryStore())
	v.do(func(c *aemeath.Ctx) error { From(c).Set("a", "1"); return nil })
	w := v.do(func(c *aemeath.Ctx) error {
		s := From(c)
		if err := s.Renew(c.Context()); err != nil {
			return err
		}
		return s.Renew(c.Context())
	})
	if w.Code != 200 {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	v.do(func(c *aemeath.Ctx) error {
		if From(c).String("a") != "1" {
			t.Error("the session lost its data")
		}
		return nil
	})
}

// A visitor without a session costs the store nothing.
func TestTheStoreIsNotAskedForNothing(t *testing.T) {
	store := &noted{MemoryStore: NewMemoryStore()}
	v := newVisitor(store)
	v.do(func(c *aemeath.Ctx) error { From(c).Destroy(); return nil })
	v.cookie = nil
	v.do(func(c *aemeath.Ctx) error { return From(c).Renew(c.Context()) })
	if !slices.Equal(store.calls, []string{"Save"}) {
		t.Errorf("%v", store.calls)
	}
}

func TestErrorsOfTheStoreAndOfTheHandler(t *testing.T) {
	store := &noted{MemoryStore: NewMemoryStore()}
	var got error
	v := newVisitor(store, func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error { got = next(c); return got }
	})
	v.do(func(c *aemeath.Ctx) error { From(c).Set("a", "1"); return nil })

	store.fail = "Load"
	v.do(func(*aemeath.Ctx) error { return nil })
	if !errors.Is(got, errDown) {
		t.Errorf("loading: %v", got)
	}
	store.fail = ""
	v.do(func(c *aemeath.Ctx) error { store.fail = "Load"; return From(c).Renew(c.Context()) })
	if !errors.Is(got, errDown) {
		t.Errorf("Renew: %v", got)
	}

	store.fail = "Save"
	v.cookie = nil
	w := v.do(func(c *aemeath.Ctx) error { From(c).Set("a", "1"); return aemeath.NewError(418, "teapot") })
	if he := (*aemeath.HTTPError)(nil); !errors.As(got, &he) || he.Code != 418 {
		t.Errorf("an error of the handler comes first: %v %d", got, w.Code)
	}
	w = v.do(func(c *aemeath.Ctx) error { From(c).Set("a", "1"); _, err := c.W.Write([]byte("welcome")); return err })
	if got != nil || w.Code != 500 || strings.Contains(w.Body.String(), "welcome") {
		t.Errorf("a session that is not saved, after the answer: %v %d %s", got, w.Code, w.Body)
	}
	w = v.do(func(c *aemeath.Ctx) error { From(c).Set("a", "1"); return nil })
	if got == nil || w.Code != 500 {
		t.Errorf("a session that is not saved, without an answer: %v %d", got, w.Code)
	}
}

type countingWriter struct {
	*httptest.ResponseRecorder
	codes []int
	fail  error
}

func (w *countingWriter) WriteHeader(code int) {
	w.codes = append(w.codes, code)
	w.ResponseRecorder.WriteHeader(code)
}
func (w *countingWriter) FlushError() error { return w.fail }

func TestTheStatusGoesOutOnce(t *testing.T) {
	commits := 0
	out := &countingWriter{ResponseRecorder: httptest.NewRecorder()}
	w := &commitWriter{ResponseWriter: out, commit: func() error { commits++; return nil }}
	w.WriteHeader(999) // the last one net/http takes: the session goes along
	if commits != 1 {
		t.Error("the session is not saved before the status")
	}
	w.WriteHeader(500)
	_, _ = w.Write([]byte("a"))
	out.fail = errDown
	if err := w.FlushError(); !errors.Is(err, errDown) {
		t.Errorf("a flush that failed: %v", err)
	}
	if !slices.Equal(out.codes, []int{999}) || commits != 1 {
		t.Errorf("%v, saved %d times", out.codes, commits)
	}
}

// What the store keeps for how long, to the second.
func TestTheMemoryStoreAtItsLimits(t *testing.T) {
	ctx := t.Context()
	now := time.Now()
	user, spare := map[string]any{"user_id": 1}, map[string]any{internalPrefix + "csrf": "x"}
	fresh := func(maxSessions int) *MemoryStore {
		s := NewMemoryStore().WithClock(func() time.Time { return now }).WithMaxSessions(maxSessions)
		s.lastSweep = now
		return s
	}
	save := func(s *MemoryStore, id string, d map[string]any, ttl time.Duration) error {
		t.Helper()
		return s.Save(ctx, id, d, ttl)
	}

	s := fresh(2)
	_, _ = save(s, "a", user, time.Millisecond), save(s, "b", user, time.Millisecond)
	now = now.Add(fullSweepEvery - 1)
	if err := save(s, "c", user, time.Hour); !errors.Is(err, ErrStoreFull) {
		t.Errorf("a full store is swept more than once a second: %v", err)
	}
	now = now.Add(1)
	if err := save(s, "c", user, time.Hour); err != nil {
		t.Errorf("expired sessions keep others out: %v", err)
	}

	s = fresh(10)
	_ = save(s, "a", user, time.Millisecond)
	now = now.Add(sweepEvery - 1)
	_ = save(s, "b", user, time.Hour)
	if len(s.m) != 2 {
		t.Errorf("swept before its minute: %d", len(s.m))
	}
	now = now.Add(1)
	_ = save(s, "b", user, time.Hour)
	if len(s.m) != 1 {
		t.Errorf("not swept after a minute: %d", len(s.m))
	}

	// A session with a token only gives way when there is no room, and is
	// still known as one after the map was made anew.
	s = fresh(3)
	_ = save(s, "token", spare, time.Hour)
	_ = save(s, "a", user, time.Hour)
	if s.Len() != 2 {
		t.Error("a token gave way while there was room")
	}
	_ = save(s, "b", user, time.Millisecond)
	now = now.Add(sweepEvery)
	s.deleted = 5
	_ = save(s, "c", user, time.Hour)
	if s.deleted != 0 || len(s.spare) != 1 {
		t.Fatalf("not made anew: %d deleted, %d spare", s.deleted, len(s.spare))
	}
	if err := save(s, "d", user, time.Hour); err != nil || s.Len() != 3 {
		t.Errorf("a login while a token holds a place: %v, %d", err, s.Len())
	}
	if _, ok, _ := s.Load(ctx, "token"); ok {
		t.Error("the token is still there")
	}

	if stored, err := s.Update(ctx, "a", map[string]any{"f": func() {}}, time.Hour); stored || err == nil {
		t.Errorf("a value JSON cannot hold: %v %v", stored, err)
	}
	if stored, _ := s.Update(ctx, "nobody", user, time.Hour); stored {
		t.Error("Update made a session")
	}
	if stored, _ := s.Modify(ctx, "nobody", func(map[string]any) {}, time.Hour); stored {
		t.Error("Modify made a session")
	}
}

func TestAFullStoreIsLoggedOnceAMinute(t *testing.T) {
	var log bytes.Buffer
	l := slog.New(slog.NewTextHandler(&log, nil))
	f := &fullLog{}
	f.note(l)
	f.note(l)
	f.note(l)
	f.last = f.last.Add(-2 * time.Minute)
	f.note(l)
	if s := log.String(); strings.Count(s, "\n") != 2 || !strings.Contains(s, "dropped_since_last_message=1\n") || !strings.Contains(s, "dropped_since_last_message=3\n") {
		t.Errorf("%s", s)
	}

	// The visitor has no session, and no id that says otherwise.
	store := NewMemoryStore().WithMaxSessions(1)
	_ = store.Save(t.Context(), "a", map[string]any{"user_id": 1}, time.Hour)
	var id string
	var isNew bool
	v := newVisitor(store)
	v.do(func(c *aemeath.Ctx) error {
		s := From(c)
		s.Set("a", 1)
		c.W.WriteHeader(204)
		id, isNew = s.ID(), s.IsNew()
		return nil
	})
	if id != "" || !isNew || v.cookie != nil {
		t.Errorf("id %q, new %v, cookie %v", id, isNew, v.cookie)
	}
}
