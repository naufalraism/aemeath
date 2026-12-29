package redistest

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/naufalraism/aemeath/cache"
)

func modifyStore(t *testing.T, mr *miniredis.Miniredis) *cache.SessionStore {
	p := cache.New(cache.Config{Addr: mr.Addr()})
	t.Cleanup(func() { _ = p.Close() })
	return cache.NewSessionStore(p, "")
}

// Many requests of one session on two servers: every change is there.
func TestSessionModifyByManyServers(t *testing.T) {
	mr := miniredis.RunT(t)
	a, b := modifyStore(t, mr), modifyStore(t, mr)
	ctx := t.Context()
	if err := a.Save(ctx, "s", map[string]any{}, time.Minute); err != nil {
		t.Fatal(err)
	}
	const n = 150
	var wg sync.WaitGroup
	for i := range n {
		for name, store := range map[string]*cache.SessionStore{"a": a, "b": b} {
			wg.Go(func() {
				ok, err := store.Modify(ctx, "s", func(d map[string]any) { d[name+strconv.Itoa(i)] = true }, time.Minute)
				if !ok || err != nil {
					t.Errorf("%v %v", ok, err)
				}
			})
		}
	}
	wg.Wait()
	if d, _, _ := a.Load(ctx, "s"); len(d) != 2*n {
		t.Errorf("%d changes of %d are there", len(d), 2*n)
	}
}

func TestSessionModifyThatCannotWin(t *testing.T) {
	mr := miniredis.RunT(t)
	s := modifyStore(t, mr)
	ctx := t.Context()
	n := 0
	other := func(map[string]any) { // another server is always first
		n++
		_ = s.Save(ctx, "s", map[string]any{"n": n}, time.Minute)
	}
	if err := s.Save(ctx, "s", nil, time.Minute); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Modify(ctx, "s", func(d map[string]any) { d["x"] = 1 }, time.Minute); !ok || err != nil {
		t.Errorf("a session saved without data: %v %v", ok, err)
	}
	if ok, err := s.Modify(ctx, "s", other, time.Minute); ok || err == nil {
		t.Errorf("not an error: %v after %d tries", ok, n)
	}
	// It waits for its turn only as long as ctx allows.
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	n = 0
	_, err := s.Modify(ctx, "s", func(map[string]any) {
		if _, err := s.Modify(short, "s", other, time.Minute); !errors.Is(err, context.DeadlineExceeded) || n != 0 {
			t.Errorf("while another one has the turn: %v, %d tries", err, n)
		}
	}, time.Minute)
	if err != nil {
		t.Error(err)
	}
	if ok, err := s.Modify(ctx, "gone", other, time.Minute); ok || err != nil {
		t.Errorf("no such session: %v %v", ok, err)
	}
}

// A change that cannot be stored says so, and leaves the session as it was.
func TestSessionModifyThatFails(t *testing.T) {
	mr := miniredis.RunT(t)
	s := modifyStore(t, mr)
	ctx := t.Context()
	if err := s.Save(ctx, "s", map[string]any{"user": "ann"}, time.Minute); err != nil {
		t.Fatal(err)
	}
	key := mr.Keys()[0]
	saved, _ := mr.Get(key)
	set := func(d map[string]any) { d["x"] = 1 }
	fails := func(when string, change func(map[string]any)) {
		t.Helper()
		if ok, err := s.Modify(ctx, "s", change, time.Minute); ok || err == nil {
			t.Errorf("%s: %v %v", when, ok, err)
		}
		if now, _ := mr.Get(key); now != saved {
			t.Errorf("%s: the session is now %q", when, now)
		}
	}
	fails("a value that has no JSON", func(d map[string]any) { d["f"] = func() {} })
	mr.SetError("LOADING")
	if ok, err := s.Modify(ctx, "s", set, time.Minute); ok || err == nil {
		t.Errorf("a server that cannot read: %v %v", ok, err)
	}
	mr.SetError("")
	_ = mr.Set(key, "{broken")
	if ok, err := s.Modify(ctx, "s", set, time.Minute); ok || err != nil {
		t.Errorf("a corrupt entry is no session: %v %v", ok, err)
	}
	if now, _ := mr.Get(key); now != "{broken" {
		t.Errorf("a corrupt entry became %q", now)
	}
	_ = mr.Set(key, saved)
	fails("a server that goes away after the read", func(map[string]any) { mr.Close() })
}
