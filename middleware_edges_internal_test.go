package aemeath

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRateLimiterAtTheEdges(t *testing.T) {
	now := time.Now()
	at := func(d time.Duration) time.Time { return now.Add(d) }
	rl := newRateLimiter(2, time.Minute, []RateLimitOption{RateLimitMaxClients(2)})
	step := func(what, key string, d time.Duration, want bool, wait time.Duration) {
		t.Helper()
		if ok, retry := rl.allow(key, at(d)); ok != want || retry != wait {
			t.Errorf("%s: %v %v, want %v %v", what, ok, retry, want, wait)
		}
	}
	step("first", "a", 0, true, 0)
	step("second", "a", time.Second, true, 0)
	step("third", "a", 20*time.Second, false, 40*time.Second)
	step("the last moment", "a", time.Minute-1, false, 1)
	step("the next window", "a", time.Minute, true, 0)
	step("another", "b", time.Minute+time.Second, true, 0)
	step("full: the shared bucket", "c", time.Minute+2*time.Second, true, 0)
	if len(rl.visitors) != 2 {
		t.Errorf("%d clients are tracked, 2 at most", len(rl.visitors))
	}
	rl.countNetwork("net", at(time.Minute+2*time.Second))
	if len(rl.visitors) != 2 {
		t.Error("a new network is counted in a full limiter")
	}
	rl.countNetwork("a", at(time.Minute+2*time.Second))
	if rl.visitors["a"].count != 2 {
		t.Errorf("a known one is not: %d", rl.visitors["a"].count)
	}
	step("a sweep keeps who is in its window", "b", 2*time.Minute, true, 0)
	if _, kept := rl.visitors["b"]; !kept || rl.visitors["b"].count != 2 {
		t.Error("b was forgotten early")
	}
	for _, c := range []struct {
		limit  int
		window time.Duration
	}{{0, 1}, {-1, 1}, {1, 0}, {1, -1}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("RateLimiter(%d, %v) is accepted", c.limit, c.window)
				}
			}()
			RateLimiter(c.limit, c.window)
		}()
	}
	RateLimiter(1, 1)
	for addr, want := range map[string][2]string{
		"1.2.3.4:5": {"1.2.3.4", ""}, "1.2.3.4": {"1.2.3.4", ""}, "[::ffff:1.2.3.4]:5": {"1.2.3.4", ""}, "@": {"@", ""}, "": {"", ""},
		"[2001:db8:1:2:3:4:5:6]:7": {"2001:db8:1:2::/64", "2001:db8:1::/48"},
	} {
		if c, n := clientKeys(addr); c != want[0] || n != want[1] {
			t.Errorf("%q: %q %q", addr, c, n)
		}
	}
	if hundredfold(3) != 300 || hundredfold(math.MaxInt) < 1<<40 && math.MaxInt > 1<<40 {
		t.Error(hundredfold(3), hundredfold(math.MaxInt))
	}
	app := New()
	app.Use(RateLimiter(1, 90*time.Second))
	app.Handle("GET", "/", func(c *Ctx) error { return c.Text(200, "") })
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 429 || w.Header().Get("Retry-After") != "90" {
		t.Errorf("%d, Retry-After %q", w.Code, w.Header().Get("Retry-After"))
	}
}

func TestRealIPAtTheEdges(t *testing.T) {
	for _, c := range []struct{ trusted, remote, xff, xreal, want string }{
		{"10.0.0.1", "10.0.0.1:9", "1.1.1.1", "", "1.1.1.1:9"}, {"10.0.0.1", "10.0.0.2:9", "1.1.1.1", "", "10.0.0.2:9"},
		{"::ffff:10.0.0.1", "10.0.0.1:9", "1.1.1.1", "", "1.1.1.1:9"}, {"::ffff:10.0.0.0/104", "10.9.9.9:9", "1.1.1.1", "", "1.1.1.1:9"},
		{"::ffff:0:0/96", "8.8.8.8:9", "1.1.1.1", "", "1.1.1.1:9"}, {"::ffff:0:0/95", "8.8.8.8:9", "1.1.1.1", "", "8.8.8.8:9"},
		{"10.0.0.0/8", "10.0.0.1", "1.1.1.1", "", "1.1.1.1:0"}, {"10.0.0.0/8", "nonsense", "1.1.1.1", "", "nonsense"},
		{"10.0.0.0/8", "10.0.0.1:9", "6.6.6.6, 1.1.1.1, 10.0.0.2", "", "1.1.1.1:9"}, {"10.0.0.0/8", "10.0.0.1:9", "10.0.0.3, 10.0.0.2", "", "10.0.0.3:9"},
		{"10.0.0.0/8", "10.0.0.1:9", "1.1.1.1, junk, 10.0.0.2", "", "10.0.0.2:9"}, {"10.0.0.0/8", "10.0.0.1:9", "junk", "", "10.0.0.1:9"},
		{"10.0.0.0/8", "10.0.0.1:9", "", "1.1.1.1", "1.1.1.1:9"}, {"10.0.0.0/8", "10.0.0.1:9", "", "junk", "10.0.0.1:9"}, {"10.0.0.0/8", "10.0.0.1:9", "junk", "1.1.1.1", "10.0.0.1:9"},
		{"::1", "[::1]:9", "2001:db8::1", "", "[2001:db8::1]:9"}, {"::1", "[::1]:9", "fe80::1%eth0", "", "[::1]:9"},
	} {
		app := New()
		app.Use(RealIP(c.trusted))
		app.Handle("GET", "/", func(x *Ctx) error { return x.Text(200, x.R.RemoteAddr) })
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if c.xreal != "" {
			r.Header.Set("X-Real-IP", c.xreal)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Body.String() != c.want {
			t.Errorf("%+v: %s", c, w.Body)
		}
	}
}

type brokenPipe struct {
	http.ResponseWriter
	left int
}

func (b *brokenPipe) Write(p []byte) (int, error) {
	if b.left -= len(p); b.left < 0 {
		return 0, io.ErrClosedPipe
	}
	return b.ResponseWriter.Write(p)
}
func (b *brokenPipe) Unwrap() http.ResponseWriter { return b.ResponseWriter }

func TestGzipAtTheEdges(t *testing.T) {
	big := strings.Repeat("x", 100)
	for name, c := range map[string]struct {
		h       HandlerFunc
		zipped  bool
		status  int
		body    string
		headers map[string]string
	}{
		"one byte short": {func(c *Ctx) error { return c.Text(200, big[:9]) }, false, 200, big[:9], nil},
		"just enough":    {func(c *Ctx) error { return c.Text(201, big[:10]) }, true, 201, big[:10], nil},
		"in pieces": {func(c *Ctx) error {
			for i := range 10 {
				if n, err := io.WriteString(c.W, big[i*10:i*10+10]); n != 10 || err != nil {
					t.Error(n, err)
				}
			}
			return nil
		}, true, 200, big, map[string]string{"Content-Type": "text/plain; charset=utf-8"}},
		"a weak ETag": {func(c *Ctx) error {
			c.W.Header().Set("ETag", `W/"1"`)
			c.W.Header().Set("Accept-Ranges", "bytes")
			c.W.Header().Set("Content-Length", "100")
			return c.Text(200, big)
		}, true, 200, big, map[string]string{"ETag": `W/"1"`, "Accept-Ranges": "", "Content-Length": ""}},
		"a strong ETag": {func(c *Ctx) error { c.W.Header().Set("ETag", `"1"`); return c.Text(200, big) }, true, 200, big, map[string]string{"ETag": `W/"1"`}},
		"no ETag":       {func(c *Ctx) error { return c.Text(200, big) }, true, 200, big, map[string]string{"ETag": ""}},
		"partial":       {func(c *Ctx) error { return c.Text(206, big) }, false, 206, big, nil},
		"encoded":       {func(c *Ctx) error { c.W.Header().Set("Content-Encoding", "br"); return c.Text(200, big) }, false, 200, big, map[string]string{"Content-Encoding": "br"}},
		"an image": {func(c *Ctx) error {
			c.W.Header().Set("Content-Type", "image/png")
			_, err := io.WriteString(c.W, big)
			return err
		}, false, 200, big, nil},
		"a broken type": {func(c *Ctx) error {
			c.W.Header().Set("Content-Type", "text/plain;=")
			_, err := io.WriteString(c.W, big)
			return err
		}, false, 200, big, nil},
		"no body":        {func(c *Ctx) error { c.W.WriteHeader(204); return nil }, false, 204, "", nil},
		"nothing at all": {func(*Ctx) error { return nil }, false, 200, "", nil},
		"flushed first": {func(c *Ctx) error {
			c.W.Header().Set("Content-Type", "text/plain")
			_ = http.NewResponseController(c.W).Flush()
			_, err := io.WriteString(c.W, big[:5])
			return err
		}, true, 200, big[:5], nil},
		"an error": {func(c *Ctx) error { _, _ = io.WriteString(c.W, big[:5]); return BadRequest("no") }, false, 400, `{"error":"no"}` + "\n", nil},
		"twice a status": {func(c *Ctx) error {
			c.W.WriteHeader(201)
			c.W.WriteHeader(500)
			_, err := io.WriteString(c.W, big)
			return err
		}, true, 201, big, nil},
	} {
		app := New()
		app.SetLogger(slog.New(slog.DiscardHandler))
		app.Use(Gzip(10))
		app.Handle("GET", "/", c.h)
		for _, accept := range []string{"gzip", "br;q=1, GZIP ; q=0.5", "", "gzip;q=0", "gzip; q=0.000", "br", "gzip;q=0.001", "x;q=0, gzip"} {
			accepts := !strings.Contains(accept, "q=0.000") && !strings.HasSuffix(accept, "gzip;q=0") && strings.Contains(strings.ToLower(accept), "gzip")
			r := httptest.NewRequest("GET", "/", nil)
			r.Header.Set("Accept-Encoding", accept)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			zipped := w.Header().Get("Content-Encoding") == "gzip"
			body := w.Body.String()
			if zipped {
				zr, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
				if err != nil {
					t.Fatal(name, err)
				}
				b, err := io.ReadAll(zr)
				if err != nil {
					t.Fatal(name, err)
				}
				body = string(b)
			}
			status, want := c.status, c.body
			if name == "an error" && !accepts {
				status, want = 200, big[:5] // sent already: nothing holds it back
			}
			if zipped != (c.zipped && accepts) || w.Code != status || body != want {
				t.Errorf("%s, %q: gzip %v, %d %q", name, accept, zipped, w.Code, body)
			}
			if zipped || !c.zipped && accepts {
				for k, v := range c.headers {
					if w.Header().Get(k) != v {
						t.Errorf("%s: %s is %q, want %q", name, k, w.Header().Get(k), v)
					}
				}
			}
			if accepts != (w.Header().Get("Vary") == "Accept-Encoding") {
				t.Errorf("%s, %q: Vary %q", name, accept, w.Header().Get("Vary"))
			}
		}
	}
	// A client that went away is an error of the write, not silence.
	random := strings.Repeat("0123456789abcdef", 4<<10)
	for left := range 3 {
		gw := &gzipWriter{ResponseWriter: &brokenPipe{httptest.NewRecorder(), left}, min: 10}
		gw.Header().Set("Content-Type", "text/plain")
		_, err1 := io.WriteString(gw, random)
		err2 := gw.FlushError()
		err3 := gw.finish()
		if err1 == nil && err2 == nil && err3 == nil {
			t.Errorf("%d bytes got through and nothing failed", left)
		}
	}
	small := &gzipWriter{ResponseWriter: &brokenPipe{httptest.NewRecorder(), 1}, min: 10}
	_, _ = io.WriteString(small, "ab")
	if small.finish() == nil {
		t.Error("a small answer that did not arrive is no error")
	}
	for _, min := range [][]int{nil, {0}, {-5}} {
		app := New()
		app.Use(Gzip(min...))
		app.Handle("GET", "/{n}", func(c *Ctx) error { return c.Text(200, strings.Repeat("x", 1000+int(c.Param("n")[0]))) })
		for n, want := range map[string]bool{"\x17": false, "\x18": true} { // 1023 and 1024
			r := httptest.NewRequest("GET", "/x", nil)
			r.URL.Path = "/" + n
			r.Header.Set("Accept-Encoding", "gzip")
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if (w.Header().Get("Content-Encoding") == "gzip") != want {
				t.Errorf("Gzip(%v), %d bytes: %v", min, 1000+int(n[0]), !want)
			}
		}
	}
}

// The writer of the logs, and that of a Ctx, know what was sent.
func TestWritersKnowWhatWasSent(t *testing.T) {
	for name, h := range map[string]HandlerFunc{
		"Write":    func(c *Ctx) error { _, _ = io.WriteString(c.W, "x"); return errors.New("late") },
		"Text":     func(c *Ctx) error { _ = c.Text(200, "x"); return errors.New("late") },
		"ReadFrom": func(c *Ctx) error { _, _ = io.Copy(c.W, strings.NewReader("x")); return errors.New("late") },
		"ReadFrom2": func(c *Ctx) error {
			_, _ = c.W.(io.ReaderFrom).ReadFrom(strings.NewReader("x"))
			return errors.New("late")
		},
	} {
		app := New()
		app.SetLogger(slog.New(slog.DiscardHandler))
		app.Handle("GET", "/", h)
		srv := httptest.NewServer(app)
		res, err := http.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		srv.Close()
		if res.StatusCode != 200 || string(b) != "x" {
			t.Errorf("%s: %d %q", name, res.StatusCode, b)
		}
	}
	early := &statusWriter{ResponseWriter: httptest.NewRecorder()}
	early.WriteHeader(103)
	if early.written {
		t.Error("103 is final")
	}
	w := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: w}
	sw.WriteHeader(201)
	sw.WriteHeader(500)
	_, _ = sw.Write([]byte("x"))
	if sw.status != 201 || w.Code != 201 {
		t.Errorf("%d %d", sw.status, w.Code)
	}
	for _, c := range []struct {
		code int
		want bool
	}{{99, true}, {100, false}, {103, false}, {199, false}, {200, true}, {204, false}, {304, false}, {500, true}} {
		if bodyAllowed(c.code) != c.want {
			t.Errorf("bodyAllowed(%d) = %v", c.code, !c.want)
		}
	}
	for code, want := range map[int]bool{199: false, 200: true, 999: true, 1000: false, 0: false, -1: false} {
		if finalStatus(code) != want {
			t.Errorf("finalStatus(%d) = %v", code, !want)
		}
	}
}

// An SSE client that went away ends the stream.
func TestSSEThatCannotBeWritten(t *testing.T) {
	app := New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	for name, c := range map[string]struct {
		left int
		send func(*SSE) error
	}{
		"the event name": {3, func(s *SSE) error { return s.Send("name", 1) }},
		"the data":       {14, func(s *SSE) error { return s.Send("name", 1) }},
		"a comment":      {3, func(s *SSE) error { return s.Comment("ping") }},
	} {
		w := httptest.NewRecorder()
		ctx := newCtx(&brokenPipe{w, c.left}, httptest.NewRequest("GET", "/", nil), app)
		s, err := ctx.SSE()
		if err != nil {
			t.Fatal(err)
		}
		if c.send(s) == nil {
			t.Errorf("%s: no error", name)
		}
	}
	s, err := newCtx(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), app).SSE()
	if err != nil {
		t.Fatal(err)
	}
	if s.Send("", make(chan int)) == nil || s.Send("a\nb", 1) == nil || s.Send("a\rb", 1) == nil {
		t.Error("an event that cannot be sent is no error")
	}
}
