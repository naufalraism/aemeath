package session

import (
	"context"
	"fmt"
	"runtime"
	"testing"
	"time"
)

func liveHeap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// churn keeps about 2*perMinute sessions alive while perMinute new ones
// arrive and as many expire every minute, like a site of one-time
// visitors, and returns the live heap after each block of minutes.
func churn(t *testing.T, s *MemoryStore, now *time.Time, perMinute, minutes, every int) []uint64 {
	t.Helper()
	ctx := context.Background()
	var out []uint64
	for m := range minutes {
		// Visitors arrive all the time, so the clock moves on between them
		// and the minute's sweep falls in the middle of the stream.
		step := time.Minute / time.Duration(perMinute)
		for range perMinute {
			if err := s.Save(ctx, newID(), map[string]any{"v": 1}, 2*time.Minute); err != nil {
				t.Fatal(err)
			}
			*now = now.Add(step)
		}
		if (m+1)%every == 0 {
			out = append(out, liveHeap())
		}
	}
	return out
}

func TestMemoryStoreMapDoesNotCreepUnderChurn(t *testing.T) {
	if testing.Short() {
		t.Skip("saves 2.4 million sessions")
	}
	now := time.Unix(1_000_000, 0)
	s := NewMemoryStore().WithClock(func() time.Time { return now })
	h := churn(t, s, &now, 15_000, 160, 20)
	first, last := h[1], h[len(h)-1] // h[0] is still warming up
	t.Logf("live heap every 20 minutes (MiB): %v", mib(h))
	if float64(last) > float64(first)*1.10 {
		t.Fatalf("live heap rose from %.1f to %.1f MiB with a steady %d sessions", float64(first)/(1<<20), float64(last)/(1<<20), s.Len())
	}
}

func mib(h []uint64) []string {
	out := make([]string, len(h))
	for i, v := range h {
		out[i] = fmt.Sprintf("%.1f", float64(v)/(1<<20))
	}
	return out
}

// The rebuild keeps every live session and its data, and drops the rest.
func TestMemoryStoreRebuildKeepsLiveSessions(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_000_000, 0)
	s := NewMemoryStore().WithClock(func() time.Time { return now })
	for i := range 20 {
		if err := s.Save(ctx, fmt.Sprintf("old%d", i), map[string]any{"i": i}, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(30 * time.Second)
	for i := range 10 {
		if err := s.Save(ctx, fmt.Sprintf("new%d", i), map[string]any{"i": i}, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(2 * time.Minute) // the old ones expire; the next Save sweeps
	if err := s.Save(ctx, "trigger", map[string]any{}, time.Hour); err != nil {
		t.Fatal(err)
	}
	if len(s.m) != 11 || s.deleted != 0 {
		t.Fatalf("after the sweep: %d entries, %d deletions not yet rebuilt; want 11 and 0", len(s.m), s.deleted)
	}
	for i := range 10 {
		d, ok, err := s.Load(ctx, fmt.Sprintf("new%d", i))
		if err != nil || !ok || d["i"] != float64(i) {
			t.Fatalf("new%d after the rebuild: %v %v %v", i, d, ok, err)
		}
	}
	// A few deletions next to many live sessions do not rebuild the map.
	if err := s.Delete(ctx, "new0"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "missing"); err != nil {
		t.Fatal(err)
	}
	if s.deleted != 1 {
		t.Fatalf("deletions counted %d, want 1 (a missing id is not one)", s.deleted)
	}
	// Load deletes an expired session it finds, and that counts too.
	if err := s.Save(ctx, "short", map[string]any{}, time.Second); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	if _, ok, _ := s.Load(ctx, "short"); ok {
		t.Fatal("an expired session loaded")
	}
	if _, ok, _ := s.Load(ctx, "missing"); ok {
		t.Fatal("a missing session loaded")
	}
	if s.deleted != 2 {
		t.Fatalf("deletions counted %d, want 2 (Load of an expired session is one, of a missing id none)", s.deleted)
	}
}
