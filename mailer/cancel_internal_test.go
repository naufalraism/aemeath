package mailer

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"
)

// A Send that is cancelled while TLS begins: the connection it closes was
// read while it was being replaced. Found by the race detector only.
func TestCancelWhileTLSBegins(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	p := New(Config{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, From: "a@example.com", SSL: true})
	var wg sync.WaitGroup
	for i := range 2000 {
		ctx, cancel := context.WithCancel(context.Background())
		wg.Go(func() {
			time.Sleep(time.Duration(i%200) * time.Microsecond)
			cancel()
		})
		if p.SendContext(ctx, "b@example.com", "s", "x") == nil {
			t.Fatal("sent, by a server that only hangs up")
		}
	}
	wg.Wait()
}
