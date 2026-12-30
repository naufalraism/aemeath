package aemeath_test

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// slowly hands out a body in pieces, with a wait before each.
type slowly struct {
	io.Reader
	wait time.Duration
}

func (s slowly) Read(p []byte) (int, error) {
	time.Sleep(s.wait)
	return s.Reader.Read(p[:min(len(p), 1000)])
}

const testWriteTimeout = 300 * time.Millisecond

// slowServer serves app with a short write timeout, over HTTP/1.1 and over
// HTTP/2, and returns a client for each.
func slowServer(t *testing.T, app *aemeath.App) map[string]func(*http.Request) (*http.Response, error) {
	t.Helper()
	out := map[string]func(*http.Request) (*http.Response, error){}
	for _, h2 := range []bool{false, true} {
		srv := httptest.NewUnstartedServer(app)
		srv.Config = app.NewServer("")
		srv.Config.WriteTimeout = testWriteTimeout
		srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, 0)
		srv.EnableHTTP2 = h2
		srv.StartTLS()
		t.Cleanup(srv.Close)
		name, c := map[bool]string{false: "HTTP/1.1", true: "HTTP/2.0"}[h2], srv.Client()
		out[name] = func(r *http.Request) (*http.Response, error) {
			r = r.Clone(r.Context())
			r.URL.Scheme, r.URL.Host = "https", srv.Listener.Addr().String()
			res, err := c.Do(r)
			if err == nil && res.Proto != name {
				t.Errorf("%s instead of %s", res.Proto, name)
			}
			return res, err
		}
	}
	return out
}

// The write timeout is for a client that does not read. It ran from the
// moment the request had arrived: an upload over a slow connection, or a
// handler with a lot to do, that took longer than the 15 seconds was carried
// out, logged as 200, and the client got no answer at all. People tried again,
// and had everything twice.
func TestWorkMayTakeLongerThanTheWriteTimeout(t *testing.T) {
	const long = 2 * testWriteTimeout
	big := strings.Repeat("0123456789abcdef", 3<<16) // 3 MiB: more than the buffers of a connection
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Use(aemeath.Timeout(long))
	aemeath.POST(app, "/upload", func(c *aemeath.Ctx, in struct {
		F *multipart.FileHeader `form:"f" validate:"required"`
	}) (int64, error) {
		return in.F.Size, nil
	})
	app.Handle("GET", "/work", func(c *aemeath.Ctx) error { time.Sleep(long); return c.Text(200, "done") })
	app.Handle("GET", "/nothing", func(c *aemeath.Ctx) error { time.Sleep(long); return nil })
	app.Handle("GET", "/fails", func(c *aemeath.Ctx) error { time.Sleep(long); return aemeath.Conflict("taken") })
	app.Handle("GET", "/timeout", func(c *aemeath.Ctx) error { <-c.Context().Done(); return c.Context().Err() })
	app.Handle("GET", "/file", func(c *aemeath.Ctx) error { time.Sleep(long); return c.File(filepath.Join(dir, "big.txt")) })
	app.Handle("GET", "/export", func(c *aemeath.Ctx) error { // in pieces, each in good time
		for range 6 {
			if _, err := io.WriteString(c.W, strings.Repeat("row\n", 5000)); err != nil {
				return err
			}
			time.Sleep(testWriteTimeout / 2)
		}
		return nil
	})
	app.Handle("GET", "/pause", func(c *aemeath.Ctx) error { // works again after a first part
		for _, part := range []string{"first ", "second"} {
			if _, err := io.WriteString(c.W, part); err != nil {
				return err
			}
			if err := http.NewResponseController(c.W).Flush(); err != nil {
				return err
			}
			time.Sleep(long)
		}
		return nil
	})
	app.Static("/static", dir)
	for name, send := range slowServer(t, app) {
		for _, c := range []struct {
			path string
			code int
			body string
		}{
			{"/work", 200, "done"}, {"/nothing", 200, ""}, {"/fails", 409, `{"error":"taken"}` + "\n"},
			{"/timeout", 504, `{"error":"request timed out"}` + "\n"}, {"/file", 200, big}, {"/static/big.txt", 200, big},
			{"/export", 200, strings.Repeat("row\n", 30000)}, {"/pause", 200, "first second"},
		} {
			r, _ := http.NewRequest("GET", "http://x"+c.path, nil)
			res, err := send(r)
			if err != nil {
				t.Errorf("%s %s: %v", name, c.path, err)
				continue
			}
			b, err := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if err != nil || res.StatusCode != c.code || string(b) != c.body {
				t.Errorf("%s %s: %d, %d bytes, %v; want %d, %d bytes", name, c.path, res.StatusCode, len(b), err, c.code, len(c.body))
			}
		}
		body, ct := upload(nil, map[string]string{"f": strings.Repeat("x", 9000)})
		r, _ := http.NewRequest("POST", "http://x/upload", slowly{body, long / 10})
		r.Header.Set("Content-Type", ct)
		res, err := send(r)
		if err != nil {
			t.Errorf("%s: the slow upload: %v", name, err)
			continue
		}
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != 200 || strings.TrimSpace(string(b)) != "9000" {
			t.Errorf("%s: the slow upload: %d %s", name, res.StatusCode, b)
		}
	}
}

// always is a reader that never ends.
type always byte

func (a always) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = byte(a)
	}
	return len(b), nil
}

// A client that stops reading is still given up after the write timeout,
// however the answer is sent, and one that reads slowly gets all of it.
func TestAClientThatDoesNotReadIsGivenUp(t *testing.T) {
	big := bytes.Repeat([]byte("x"), 64<<20)
	name := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(name, big, 0o644); err != nil {
		t.Fatal(err)
	}
	// Windows takes one write of any size, and only the next one waits for the
	// client: so these write until they are stopped.
	part := big[:1<<20]
	endless := func(w io.Writer) error {
		for {
			if _, err := w.Write(part); err != nil {
				return err
			}
		}
	}
	type end struct {
		took time.Duration
		err  error
	}
	ended := make(chan end, 1)
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Use(func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error {
			start := time.Now()
			err := next(c)
			ended <- end{time.Since(start), err}
			return err
		}
	})
	app.Handle("GET", "/write", func(c *aemeath.Ctx) error { return endless(c.W) })
	app.Handle("GET", "/file", func(c *aemeath.Ctx) error { return c.File(name) })
	app.Handle("GET", "/copy", func(c *aemeath.Ctx) error { _, err := io.Copy(c.W, always('x')); return err })
	app.Handle("GET", "/own", func(c *aemeath.Ctx) error { // a limit of its own stays
		if err := http.NewResponseController(c.W).SetWriteDeadline(time.Now().Add(3 * testWriteTimeout)); err != nil {
			return err
		}
		return endless(c.W)
	})
	srv := httptest.NewUnstartedServer(app)
	srv.Config = app.NewServer("")
	srv.Config.WriteTimeout = testWriteTimeout
	srv.Start()
	defer srv.Close()
	for path, want := range map[string]time.Duration{"/write": testWriteTimeout, "/file": testWriteTimeout, "/copy": testWriteTimeout, "/own": 3 * testWriteTimeout} {
		conn, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.(*net.TCPConn).SetReadBuffer(4096)
		_, _ = fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: x\r\n\r\n", path)
		select {
		case e := <-ended:
			if e.took < want-50*time.Millisecond || e.took > want+3*time.Second {
				t.Errorf("%s: given up after %v, want about %v (%v)", path, e.took, want, e.err)
			}
			if path != "/file" && !errors.Is(e.err, os.ErrDeadlineExceeded) { // http.ServeContent keeps its error
				t.Errorf("%s: given up with %v", path, e.err)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("%s: the handler still waits for a client that does not read", path)
		}
		_ = conn.Close()
	}
}

// A stream is not cut by the write timeout, and the next request on the
// connection has it again.
func TestStreamsAndTheNextRequest(t *testing.T) {
	app := aemeath.New()
	app.Handle("GET", "/events", func(c *aemeath.Ctx) error {
		sse, err := c.SSE()
		if err != nil {
			return err
		}
		for i := range 3 {
			time.Sleep(testWriteTimeout * 2 / 3)
			if err := sse.Send("n", i); err != nil {
				return err
			}
		}
		return nil
	})
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { return c.Text(200, "ok") })
	for name, send := range slowServer(t, app) {
		for range 2 {
			r, _ := http.NewRequest("GET", "http://x/events", nil)
			res, err := send(r)
			if err != nil {
				t.Fatal(name, err)
			}
			n := 0
			for sc := bufio.NewScanner(res.Body); sc.Scan(); {
				if strings.HasPrefix(sc.Text(), "data:") {
					n++
				}
			}
			_ = res.Body.Close()
			if n != 3 {
				t.Errorf("%s: %d events", name, n)
			}
			r, _ = http.NewRequest("GET", "http://x/", nil)
			if res, err := send(r); err != nil || res.StatusCode != 200 {
				t.Errorf("%s: after the stream: %v", name, err)
			} else {
				_ = res.Body.Close()
			}
		}
	}
}

// A connection the handler took over is its own, also after it returned: a
// chat that hands its connections to a hub writes to them for hours.
func TestATakenOverConnectionHasNoWriteTimeout(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.Logger(), aemeath.Gzip())
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		conn, _, err := http.NewResponseController(c.W).Hijack()
		if err != nil {
			return err
		}
		go func() {
			time.Sleep(3 * testWriteTimeout)
			_, _ = io.WriteString(conn, "later")
			_ = conn.Close()
		}()
		return nil
	})
	srv := httptest.NewUnstartedServer(app)
	srv.Config = app.NewServer("")
	srv.Config.WriteTimeout = testWriteTimeout
	srv.Start()
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(conn, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	if b, err := io.ReadAll(conn); string(b) != "later" {
		t.Errorf("%q %v", b, err)
	}
}

// A deadline the handler sets is kept, also when it is shorter.
func TestADeadlineOfTheHandlersOwn(t *testing.T) {
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		rc := http.NewResponseController(c.W)
		if err := rc.SetWriteDeadline(time.Now().Add(testWriteTimeout / 3)); err != nil {
			return err
		}
		_, _ = io.WriteString(c.W, "x")
		_ = rc.Flush()
		time.Sleep(2 * testWriteTimeout / 3)
		_, _ = c.W.Write(make([]byte, 1<<20))
		return rc.Flush()
	})
	for name, send := range slowServer(t, app) {
		r, _ := http.NewRequest("GET", "http://x/", nil)
		res, err := send(r)
		if err != nil {
			t.Fatal(name, err)
		}
		if b, err := io.ReadAll(res.Body); err == nil {
			t.Errorf("%s: %d bytes came through after the deadline", name, len(b))
		}
		_ = res.Body.Close()
	}
}

// Files go out in pieces, each with its own time. What arrives is what was
// asked for, to the byte, and the counts and errors are those of one copy.
func TestAFileInPiecesIsTheFile(t *testing.T) {
	const size = 3<<20 + 12345
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i*7 + i>>9)
	}
	name := filepath.Join(t.TempDir(), "f.bin")
	if err := os.WriteFile(name, data, 0o644); err != nil {
		t.Fatal(err)
	}
	type result struct {
		n, left int64
		err     error
	}
	got := make(chan result, 1)
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Handle("GET", "/file", func(c *aemeath.Ctx) error { return c.File(name) })
	app.Handle("GET", "/copy", func(c *aemeath.Ctx) error { // only a part, of a source that has more
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		l := &io.LimitedReader{R: f, N: 2<<20 + 1}
		n, err := io.Copy(c.W, l)
		got <- result{n, l.N, err}
		return err
	})
	app.Handle("GET", "/all", func(c *aemeath.Ctx) error {
		n, err := io.Copy(c.W, struct{ io.Reader }{bytes.NewReader(data)})
		got <- result{n, 0, err}
		return err
	})
	for proto, send := range slowServer(t, app) {
		for _, c := range []struct {
			path, rng string
			want      []byte
		}{
			{"/file", "", data}, {"/file", "bytes=5-2097160", data[5:2097161]}, {"/file", "bytes=-1048576", data[size-1<<20:]},
			{"/file", "bytes=0-1048575", data[:1<<20]}, {"/copy", "", data[:2<<20+1]}, {"/all", "", data},
		} {
			r, _ := http.NewRequest("GET", "http://x"+c.path, nil)
			if c.rng != "" {
				r.Header.Set("Range", c.rng)
			}
			res, err := send(r)
			if err != nil {
				t.Fatal(proto, c.path, err)
			}
			b, err := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if err != nil || !bytes.Equal(b, c.want) {
				t.Errorf("%s %s %s: %d bytes, %v; want %d", proto, c.path, c.rng, len(b), err, len(c.want))
			}
			if c.path != "/file" {
				if g := <-got; g.n != int64(len(c.want)) || g.left != 0 || g.err != nil {
					t.Errorf("%s %s: io.Copy says %+v", proto, c.path, g)
				}
			}
		}
	}
}

// A stream made by hand to a client that stopped reading ends as well, over
// HTTP/2 too, where many streams share the connection.
func TestAStreamByHandToAClientThatDoesNotRead(t *testing.T) {
	ended := make(chan error, 1)
	app := aemeath.New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		rc := http.NewResponseController(c.W)
		part := make([]byte, 3000) // stays in the buffer until the flush
		for {
			_, err := c.W.Write(part)
			if err == nil {
				err = rc.Flush()
			}
			if err != nil {
				ended <- err
				return nil
			}
		}
	})
	for proto, send := range slowServer(t, app) {
		r, _ := http.NewRequest("GET", "http://x/", nil)
		res, err := send(r)
		if err != nil {
			t.Fatal(proto, err)
		}
		select {
		case <-ended:
		case <-time.After(20 * time.Second):
			t.Errorf("%s: the handler still waits", proto)
		}
		_ = res.Body.Close()
	}
}
