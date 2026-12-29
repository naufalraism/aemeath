package session

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// The store against a plain model of it, over years: what is live is there,
// with its data, what expired is not, and the sweeps neither lose nor keep.
func TestTheMemoryStoreAgainstAModel(t *testing.T) {
	type item struct {
		n   int
		end time.Time
	}
	for seed := range uint64(8) {
		r := rand.New(rand.NewPCG(seed, 9))
		now := time.Unix(1e9, 0)
		s := NewMemoryStore().WithClock(func() time.Time { return now }).WithMaxSessions(1 << 20)
		ctx := context.Background()
		model := map[string]item{}
		live := func(id string) bool { return model[id].end.After(now) }
		for step := range 6000 {
			id := fmt.Sprint("s", r.IntN(80))
			if r.IntN(4) == 0 {
				id = userPrefix + fmt.Sprint(r.IntN(20))
			}
			note := strings.HasPrefix(id, userPrefix)
			ttl := time.Duration(1+r.IntN(1000)) * time.Minute
			data := map[string]any{"n": step}
			if !note && r.IntN(5) == 0 {
				data = map[string]any{"aemeath_csrf": "x", "n": step}
			}
			switch r.IntN(6) {
			case 0, 1:
				if err := s.Save(ctx, id, data, ttl); err != nil {
					t.Fatal(err)
				}
				model[id] = item{step, now.Add(ttl)}
			case 2:
				if note {
					continue
				}
				ok, err := s.Update(ctx, id, data, ttl)
				if err != nil || ok != live(id) {
					t.Fatalf("seed %d step %d: Update %v %v, live %v", seed, step, ok, err, live(id))
				}
				if ok {
					model[id] = item{step, now.Add(ttl)}
				}
			case 3:
				if note {
					continue
				}
				ok, err := s.Modify(ctx, id, func(d map[string]any) { d["n"] = step }, ttl)
				if err != nil || ok != live(id) {
					t.Fatalf("seed %d step %d: Modify %v %v, live %v", seed, step, ok, err, live(id))
				}
				if ok {
					model[id] = item{step, now.Add(ttl)}
				}
			case 4:
				if note {
					continue
				}
				if err := s.Delete(ctx, id); err != nil {
					t.Fatal(err)
				}
				delete(model, id)
			case 5:
				now = now.Add(time.Duration(r.IntN(120)) * time.Minute)
			}
			for _, id := range []string{id, fmt.Sprint("s", r.IntN(80)), userPrefix + fmt.Sprint(r.IntN(20))} {
				d, ok, err := s.Load(ctx, id)
				if err != nil || ok != live(id) || ok && fmt.Sprint(d["n"]) != fmt.Sprint(model[id].n) {
					t.Fatalf("seed %d step %d: Load(%s) = %v %v %v, want %v %+v", seed, step, id, d, ok, err, live(id), model[id])
				}
			}
			n := 0
			for id := range model {
				if live(id) && !strings.HasPrefix(id, userPrefix) {
					n++
				}
			}
			if s.Len() != n {
				t.Fatalf("seed %d step %d: Len %d, want %d", seed, step, s.Len(), n)
			}
		}
		now = now.Add(1e6 * time.Minute)
		if err := s.Save(ctx, "last", nil, time.Minute); err != nil { // sweeps
			t.Fatal(err)
		}
		s.mu.Lock()
		if len(s.m) != 1 || len(s.notes) != 0 || len(s.spare) > 1 {
			t.Errorf("seed %d: %d sessions, %d notes and %d spare ids are left", seed, len(s.m), len(s.notes), len(s.spare))
		}
		s.mu.Unlock()
	}
}
