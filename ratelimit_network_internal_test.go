package aemeath

import (
	"fmt"
	"testing"
	"time"
)

// A network over its limit opens again with the next window, and does not
// fill the limiter with clients in the meantime.
func TestNetworkLimitWindowAndMemory(t *testing.T) {
	rl := newRateLimiter(1, time.Minute, nil)
	now := time.Unix(1000, 0)
	for i := range networkClients {
		if ok, _ := rl.networkOpen("n", now); !ok {
			t.Fatalf("closed after %d requests", i)
		}
		rl.countNetwork("n", now)
	}
	if ok, retry := rl.networkOpen("n", now.Add(20*time.Second)); ok || retry != 40*time.Second {
		t.Errorf("over the limit: open %v, retry %v", ok, retry)
	}
	if ok, _ := rl.networkOpen("n", now.Add(time.Minute)); !ok {
		t.Error("still closed in the next window")
	}
	rl.countNetwork("n", now.Add(time.Minute))
	if ok, _ := rl.networkOpen("n", now.Add(time.Minute)); !ok {
		t.Error("the new window did not start at one")
	}

	rl = newRateLimiter(1, time.Hour, nil)
	mw := func(addr string) bool {
		key, network := clientKeys(addr)
		if ok, _ := rl.networkOpen(network, now); !ok {
			return false
		}
		ok, _, _ := rl.allowFull(key, now)
		if ok {
			rl.countNetwork(network, now)
		}
		return ok
	}
	for i := range 5000 {
		mw(fmt.Sprintf("[2001:db8:1:%x::1]:1", i))
	}
	if n := len(rl.visitors); n != networkClients+1 {
		t.Errorf("one network takes %d entries, want %d", n, networkClients+1)
	}
}
