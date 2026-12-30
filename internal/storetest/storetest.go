// Package storetest is one set of tests that every session.Store must pass:
// session.MemoryStore and cache.SessionStore (Redis) both run it, so the two
// behave the same for the session middleware.
package storetest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// Store is a store under test and a way to move its clock forward.
type Store struct {
	session.Store
	Advance func(time.Duration)
}

// Run runs the contract against fresh stores made by newStore.
func Run(t *testing.T, newStore func(t *testing.T) Store) {
	ctx := context.Background()
	data := func() map[string]any {
		return map[string]any{
			"user": "ann", "admin": true, "n": 7, "ratio": 0.5,
			"tags": []any{"a", "b"}, "prefs": map[string]any{"theme": "dark", "sizes": []any{1, 2}},
		}
	}

	// Update saves only a session that is still stored: the middleware uses
	// it so a save cannot bring back a session ended meanwhile.
	t.Run("update", func(t *testing.T) {
		s := newStore(t)
		u, ok := s.Store.(session.Updater)
		if !ok {
			t.Fatalf("%T does not implement session.Updater", s.Store)
		}
		if stored, err := u.Update(ctx, "gone", data(), time.Hour); err != nil || stored {
			t.Fatalf("Update(missing) = %v, %v; want false, nil", stored, err)
		}
		if _, ok, _ := s.Load(ctx, "gone"); ok {
			t.Fatal("Update(missing) stored the session")
		}
		if err := s.Save(ctx, "a", map[string]any{"user": "old"}, time.Hour); err != nil {
			t.Fatal(err)
		}
		if stored, err := u.Update(ctx, "a", data(), 2*time.Hour); err != nil || !stored {
			t.Fatalf("Update(existing) = %v, %v; want true, nil", stored, err)
		}
		got, ok, err := s.Load(ctx, "a")
		if err != nil || !ok {
			t.Fatalf("Load after Update = %v, %v", ok, err)
		}
		sameJSON(t, got, data())
		s.Advance(90 * time.Minute) // past the old TTL, within the new one
		if _, ok, _ := s.Load(ctx, "a"); !ok {
			t.Fatal("Update did not apply its TTL")
		}
		s.Advance(time.Hour) // now past the new TTL too
		if stored, err := u.Update(ctx, "a", data(), time.Hour); err != nil || stored {
			t.Fatalf("Update(expired) = %v, %v; want false, nil", stored, err)
		}
		if _, err := u.Update(ctx, "a", map[string]any{"ch": make(chan int)}, time.Hour); err == nil {
			t.Fatal("Update stored a value JSON cannot encode")
		}
	})

	// Modify is what the middleware saves with when the store has it: like
	// Update it must not bring back a session that has ended.
	t.Run("modify", func(t *testing.T) {
		s := newStore(t)
		m, ok := s.Store.(session.Modifier)
		if !ok {
			t.Fatalf("%T does not implement session.Modifier", s.Store)
		}
		set := func(d map[string]any) { d["x"] = "new"; delete(d, "user") }
		if stored, err := m.Modify(ctx, "gone", set, time.Hour); err != nil || stored {
			t.Fatalf("Modify(missing) = %v, %v; want false, nil", stored, err)
		}
		if _, ok, _ := s.Load(ctx, "gone"); ok {
			t.Fatal("Modify(missing) stored the session")
		}
		if err := s.Save(ctx, "a", map[string]any{"user": "ann", "k": "v"}, time.Hour); err != nil {
			t.Fatal(err)
		}
		if stored, err := m.Modify(ctx, "a", set, 2*time.Hour); err != nil || !stored {
			t.Fatalf("Modify(existing) = %v, %v; want true, nil", stored, err)
		}
		want := map[string]any{"k": "v", "x": "new"}
		if stored, err := m.Modify(ctx, "a", func(d map[string]any) { d["ch"] = make(chan int) }, time.Hour); err == nil || stored {
			t.Fatalf("Modify stored a value JSON cannot encode: %v, %v", stored, err)
		}
		s.Advance(90 * time.Minute) // past the old TTL, within the new one
		got, ok, err := s.Load(ctx, "a")
		if err != nil || !ok {
			t.Fatalf("Load after Modify = %v, %v", ok, err)
		}
		sameJSON(t, got, want)
		s.Advance(time.Hour) // now past the new TTL too
		if stored, err := m.Modify(ctx, "a", set, time.Hour); err != nil || stored {
			t.Fatalf("Modify(expired) = %v, %v; want false, nil", stored, err)
		}
		if _, ok, _ := s.Load(ctx, "a"); ok {
			t.Fatal("Modify brought an expired session back")
		}
	})

	// A float64 holds whole numbers up to 2^53. The id of a user over that came
	// back as the id of another user.
	t.Run("large whole numbers", func(t *testing.T) {
		if strconv.IntSize == 32 {
			t.Skip("no int holds them")
		}
		s := newStore(t)
		app := aemeath.New()
		app.Use(session.Middleware(session.Config{Store: s.Store, Insecure: true}))
		const id = 1234567890123456789
		app.Handle("POST", "/login", func(c *aemeath.Ctx) error {
			return session.From(c).Login(c.Context(), "user_id", int64(id))
		})
		// A second save, on top of what was read, keeps it too.
		app.Handle("POST", "/set", func(c *aemeath.Ctx) error { session.From(c).Set("x", 1); return nil })
		app.Handle("GET", "/me", func(c *aemeath.Ctx) error {
			return c.JSON(200, []int{session.From(c).Int("user_id"), session.From(c).Int("x")})
		})
		cookie := ""
		for _, step := range []struct{ method, path, want string }{
			{"POST", "/login", ""}, {"GET", "/me", "[1234567890123456789,0]\n"}, {"POST", "/set", ""}, {"GET", "/me", "[1234567890123456789,1]\n"},
		} {
			r := httptest.NewRequest(step.method, step.path, nil)
			r.Header.Set("Cookie", cookie)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if c := w.Header().Get("Set-Cookie"); c != "" {
				cookie, _, _ = strings.Cut(c, ";")
			}
			if w.Code != 200 || w.Body.String() != step.want {
				t.Fatalf("%s %s: %d %q, want %q", step.method, step.path, w.Code, w.Body, step.want)
			}
		}
		// LogoutUser knows the user by the same id.
		if err := session.LogoutUser(ctx, s.Store, "user_id", int64(id)); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "/me", nil)
		r.Header.Set("Cookie", cookie)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Body.String() != "[0,0]\n" {
			t.Errorf("after LogoutUser: %q", w.Body)
		}
	})

	t.Run("missing id", func(t *testing.T) {
		s := newStore(t)
		got, ok, err := s.Load(ctx, "nope")
		if err != nil || ok || got != nil {
			t.Fatalf("Load(missing) = %v, %v, %v; want nil, false, nil", got, ok, err)
		}
	})

	t.Run("save then load", func(t *testing.T) {
		s := newStore(t)
		if err := s.Save(ctx, "a", data(), time.Hour); err != nil {
			t.Fatal(err)
		}
		got, ok, err := s.Load(ctx, "a")
		if err != nil || !ok {
			t.Fatalf("Load = %v, %v", ok, err)
		}
		sameJSON(t, got, data())
	})

	// Values come back as encoding/json decodes them, whatever the store:
	// numbers as float64, objects as map[string]any, arrays as []any. A store
	// that kept Go types (MemoryStore did) let s.Get("n").(int) work on a
	// laptop and fail in production on Redis.
	t.Run("values come back as JSON values", func(t *testing.T) {
		s := newStore(t)
		type point struct{ X, Y int }
		in := map[string]any{"int": 3, "uint": uint(42), "int64": int64(-7), "float": 0.5,
			"bool": true, "nil": nil, "str": "x", "slice": []int{1, 2}, "struct": point{1, 2}}
		if err := s.Save(ctx, "a", in, time.Hour); err != nil {
			t.Fatal(err)
		}
		got, ok, err := s.Load(ctx, "a")
		if err != nil || !ok {
			t.Fatalf("Load = %v, %v", ok, err)
		}
		want := map[string]string{"int": "float64", "uint": "float64", "int64": "float64", "float": "float64",
			"bool": "bool", "nil": "<nil>", "str": "string", "slice": "[]interface {}", "struct": "map[string]interface {}"}
		for k, typ := range want {
			if g := fmt.Sprintf("%T", got[k]); g != typ {
				t.Errorf("%s: loaded as %s (%v), want %s", k, g, got[k], typ)
			}
		}
		sameJSON(t, got, in)
	})

	// A value JSON cannot encode is refused when saving, by every store, so
	// it fails on a laptop as it would in production.
	t.Run("a value JSON cannot encode is refused", func(t *testing.T) {
		s := newStore(t)
		if err := s.Save(ctx, "a", map[string]any{"ch": make(chan int)}, time.Hour); err == nil {
			t.Fatal("Save accepted a channel")
		}
		if _, ok, _ := s.Load(ctx, "a"); ok {
			t.Fatal("a refused save left a session behind")
		}
	})

	// What Load returns is the caller's: changing it changes nothing stored.
	t.Run("loaded values are independent of the store", func(t *testing.T) {
		s := newStore(t)
		_ = s.Save(ctx, "a", data(), time.Hour)
		got, _, _ := s.Load(ctx, "a")
		got["prefs"].(map[string]any)["theme"] = "light"
		got["tags"].([]any)[0] = "z"
		again, _, _ := s.Load(ctx, "a")
		sameJSON(t, again, data())
	})

	t.Run("save replaces the whole session", func(t *testing.T) {
		s := newStore(t)
		_ = s.Save(ctx, "a", data(), time.Hour)
		if err := s.Save(ctx, "a", map[string]any{"user": "bob"}, time.Hour); err != nil {
			t.Fatal(err)
		}
		got, _, _ := s.Load(ctx, "a")
		sameJSON(t, got, map[string]any{"user": "bob"})
	})

	t.Run("empty session", func(t *testing.T) {
		s := newStore(t)
		if err := s.Save(ctx, "a", map[string]any{}, time.Hour); err != nil {
			t.Fatal(err)
		}
		got, ok, err := s.Load(ctx, "a")
		if err != nil || !ok || len(got) != 0 {
			t.Fatalf("Load(empty) = %v, %v, %v; want an empty map, true, nil", got, ok, err)
		}
	})

	t.Run("delete", func(t *testing.T) {
		s := newStore(t)
		_ = s.Save(ctx, "a", data(), time.Hour)
		if err := s.Delete(ctx, "a"); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := s.Load(ctx, "a"); ok || err != nil {
			t.Fatalf("Load after Delete = %v, %v; want false, nil", ok, err)
		}
		if err := s.Delete(ctx, "never-saved"); err != nil {
			t.Fatalf("Delete(missing) = %v, want nil", err)
		}
	})

	t.Run("expiry", func(t *testing.T) {
		s := newStore(t)
		_ = s.Save(ctx, "a", data(), time.Minute)
		s.Advance(59 * time.Second)
		if _, ok, _ := s.Load(ctx, "a"); !ok {
			t.Fatal("the session expired before its TTL")
		}
		s.Advance(2 * time.Second)
		if got, ok, err := s.Load(ctx, "a"); ok || err != nil {
			t.Fatalf("Load after the TTL = %v, %v, %v; want gone", got, ok, err)
		}
	})

	t.Run("saving again restarts the TTL", func(t *testing.T) {
		s := newStore(t)
		_ = s.Save(ctx, "a", data(), time.Minute)
		s.Advance(50 * time.Second)
		_ = s.Save(ctx, "a", data(), time.Minute)
		s.Advance(50 * time.Second)
		if _, ok, _ := s.Load(ctx, "a"); !ok {
			t.Fatal("the session expired although it was saved again 50 s ago with a 1 min TTL")
		}
	})

	t.Run("callers cannot change what is stored", func(t *testing.T) {
		s := newStore(t)
		d := data()
		_ = s.Save(ctx, "a", d, time.Hour)
		d["user"] = "mallory"
		d["prefs"].(map[string]any)["theme"] = "changed after Save"
		got, _, _ := s.Load(ctx, "a")
		got["user"] = "changed after Load"
		got["prefs"].(map[string]any)["theme"] = "changed after Load"
		again, _, _ := s.Load(ctx, "a")
		sameJSON(t, again, data())
	})

	t.Run("concurrent use", func(t *testing.T) {
		s := newStore(t)
		var wg sync.WaitGroup
		errs := make(chan error, 200)
		for i := 0; i < 50; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				id := fmt.Sprintf("id-%d", i%10)
				if err := s.Save(ctx, id, map[string]any{"i": i, "nested": map[string]any{"i": i}}, time.Hour); err != nil {
					errs <- err
				}
				if _, _, err := s.Load(ctx, id); err != nil {
					errs <- err
				}
				if i%7 == 0 {
					if err := s.Delete(ctx, id); err != nil {
						errs <- err
					}
				}
			}(i)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
	})
}

// sameJSON compares two sessions the way they reach the application: as
// JSON values (a store may return numbers as float64, see session.Int).
func sameJSON(t *testing.T, got, want map[string]any) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Fatalf("loaded %s, want %s", g, w)
	}
}
