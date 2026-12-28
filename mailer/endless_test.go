package mailer_test

import (
	"bytes"
	"net"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath/mailer"
)

// A server that never stops answering, or somebody between it and the app
// before TLS begins: its answer was kept in memory until the timeout, 2 GB in
// four seconds.
func TestEndlessAnswer(t *testing.T) {
	for name, part := range map[string]string{"one line": "x", "many lines": "220-ok\r\n"} {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		sent := make(chan int, 1)
		go func() {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer func() { _ = c.Close() }()
			b, n := bytes.Repeat([]byte(part), 8000), 0
			for n < 200<<20 {
				w, err := c.Write(b)
				n += w
				if err != nil {
					break
				}
			}
			sent <- n
		}()
		err = mailer.New(mailer.Config{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, From: "a@example.com"}).Send("b@example.com", "s", "x")
		if err == nil || !strings.Contains(err.Error(), "too long") {
			t.Errorf("%s: %v", name, err)
		}
		if n := <-sent; n > 50<<20 {
			t.Errorf("%s: %d MB were taken from the server", name, n>>20)
		}
		_ = l.Close()
	}
}
