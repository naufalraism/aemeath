package aemeath_test

import (
	"bufio"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// stream said keep-alive over that.
func TestAStreamClosesAChunkedConnection(t *testing.T) {
	app := aemeath.New()
	app.Handle("GET", "/events", func(c *aemeath.Ctx) error {
		s, err := c.SSE()
		if err != nil {
			return err
		}
		return s.Send("", 1)
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	for _, chunked := range []bool{true, false} {
		conn, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		first := "GET /events HTTP/1.1\r\nHost: a\r\n\r\n"
		if chunked {
			first = "GET /events HTTP/1.1\r\nHost: a\r\nTransfer-Encoding: chunked\r\nContent-Length: 4\r\n\r\n0\r\n\r\n"
		}
		_, _ = fmt.Fprint(conn, first+"GET /events HTTP/1.1\r\nHost: a\r\n\r\n")
		_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		answers := 0
		for sc := bufio.NewScanner(conn); sc.Scan(); {
			answers += strings.Count(sc.Text(), "HTTP/1.1 200")
		}
		_ = conn.Close()
		want := 2
		if chunked {
			want = 1
		}
		if answers != want {
			t.Errorf("chunked %v: %d answers on one connection, want %d", chunked, answers, want)
		}
	}
}
