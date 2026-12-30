package cache

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// Requests of one session take turns, but not for ever: with a Redis that does
// not answer, each would add its time to that of the next.
func TestTurnsEndWhenNobodyPassesOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var turns turns
		ctx := context.Background()
		pass, _ := turns.take(ctx, "s")
		start := time.Now()
		for range 5 {
			go func() {
				pass, err := turns.take(ctx, "s")
				if err != nil {
					t.Error(err)
					return
				}
				defer pass()
				if d := time.Since(start); d != turnWait {
					t.Errorf("waited %v", d)
				}
				time.Sleep(time.Hour)
			}()
		}
		if other, _ := turns.take(ctx, "other"); time.Since(start) != 0 {
			t.Error("another session waited")
		} else {
			other()
		}
		time.Sleep(2 * turnWait)
		pass()
		pass, _ = turns.take(ctx, "s") // the turn is there again
		if d := time.Since(start); d != 2*turnWait {
			t.Errorf("after the first passed on: %v", d)
		}
		pass()
		if time.Sleep(2 * time.Hour); len(turns.m) != 0 {
			t.Errorf("%d turns are kept", len(turns.m))
		}
	})
}

// The one who leaves takes the turn away from nobody.
func TestTurnsAreKeptForThoseWhoWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var turns turns
		first, _ := turns.take(t.Context(), "s")
		at := 0
		for i := range 2 {
			go func() {
				time.Sleep(time.Duration(i) * time.Millisecond)
				pass, _ := turns.take(t.Context(), "s")
				at++
				if at != 1 {
					t.Error("two have the turn")
				}
				time.Sleep(time.Second / 2)
				at--
				pass()
			}()
		}
		time.Sleep(500 * time.Microsecond) // the second waits, the third is not there yet
		first()
		time.Sleep(time.Minute)
	})
}

func TestTurnsForgetWhoLeft(t *testing.T) {
	var turns turns
	pass, _ := turns.take(context.Background(), "s")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := turns.take(ctx, "s"); err == nil {
		t.Error("got the turn of another request")
	}
	pass()
	if len(turns.m) != 0 {
		t.Errorf("%d turns are kept", len(turns.m))
	}
}
