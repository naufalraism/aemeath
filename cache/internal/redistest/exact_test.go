package redistest

import (
	"context"
	"crypto/tls"
	"errors"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/alicebob/miniredis/v2/server"
	"github.com/redis/go-redis/v9"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/cache"
)

func TestWhatTheStoreAnswers(t *testing.T) {
	mr := miniredis.RunT(t)
	s := modifyStore(t, mr)
	ctx := t.Context()
	bad := map[string]any{"f": func() {}}
	if err := s.Save(ctx, "s", map[string]any{"a": 1}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Update(ctx, "s", bad, time.Minute); ok || err == nil {
		t.Errorf("a value that has no JSON: %v %v", ok, err)
	}
	key := mr.Keys()[0]
	good, _ := mr.Get(key)
	_ = mr.Set(key, "{broken")
	if d, ok, err := s.Load(ctx, "s"); ok || err != nil || d != nil {
		t.Errorf("a corrupt entry: %v %v %v", d, ok, err)
	}
	_ = mr.Set(key, good)

	// Another server that is always first ends it when the time is up.
	short, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	n := 0
	ok, err := s.Modify(short, "s", func(map[string]any) {
		n++
		_ = s.Save(ctx, "s", map[string]any{"n": n}, time.Minute)
	}, time.Minute)
	if ok || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("after %d tries: %v %v", n, ok, err)
	}

	// A server that allows no scripts gets the plain command.
	mr.Server().SetPreHook(func(c *server.Peer, cmd string, _ ...string) bool {
		if cmd == "EVAL" {
			c.WriteError("NOPERM this user has no permissions to run the 'eval' command")
		}
		return cmd == "EVAL"
	})
	if ok, err := s.Modify(ctx, "s", func(d map[string]any) { d["b"] = 2 }, time.Minute); !ok || err != nil {
		t.Errorf("without scripts: %v %v", ok, err)
	}
	if d, _, _ := s.Load(ctx, "s"); d["b"] != 2.0 {
		t.Errorf("without scripts: %v", d)
	}
	mr.Server().SetPreHook(nil)
	if _, err := s.Modify(ctx, "s", func(map[string]any) { mr.Close() }, time.Minute); err == nil || strings.Contains(err.Error(), "changed by others") {
		t.Errorf("a server that went away: %v", err)
	}
}

func TestTheSettingsOfAPlugin(t *testing.T) {
	func() {
		defer func() {
			if s, _ := recover().(string); !strings.Contains(s, "scheme") {
				t.Errorf("a URL of something else: %s", s)
			}
		}()
		cache.New(cache.Config{URL: "http://not-redis"})
	}()
	p := cache.New(cache.Config{Addr: "10.0.0.1:6379", TLS: &tls.Config{MinVersion: tls.VersionTLS12, ServerName: "redis.example"}})
	if name := p.Client.Options().TLSConfig.ServerName; name != "redis.example" {
		t.Errorf("the name of the certificate became %s", name)
	}
	if err := p.Close(); err != nil {
		t.Error(err)
	}
	if err := p.Close(); !errors.Is(err, redis.ErrClosed) {
		t.Errorf("closed twice: %v", err)
	}
}

func TestTheConnectionEndsWithTheServer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no signals to oneself")
	}
	p := cache.New(cache.Config{Addr: miniredis.RunT(t).Addr()})
	app := aemeath.New()
	if err := p.Apply(app); err != nil {
		t.Fatal(err)
	}
	me, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for { // until the server listens for it
			time.Sleep(20 * time.Millisecond)
			select {
			case <-app.Stopping():
				return
			default:
			}
			_ = me.Signal(os.Interrupt)
		}
	}()
	keep := make(chan os.Signal, 100)
	signal.Notify(keep, os.Interrupt) // so that an early one does not end the test
	defer signal.Stop(keep)
	if err := app.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	if err := p.Client.Ping(t.Context()).Err(); !errors.Is(err, redis.ErrClosed) {
		t.Errorf("%v", err)
	}
}
