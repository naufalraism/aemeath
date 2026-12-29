package aemeath

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/naufalraism/aemeath/internal/flush"
)

// ---------------------------------------------------------------- request id

// HeaderRequestID is the header RequestID reads and writes.
const HeaderRequestID = "X-Request-Id"

var requestIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func newRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// RequestID gives every request an id: the incoming X-Request-Id header when
// it is a safe value (1-64 characters of letters, digits, '.', '_' and '-'),
// otherwise a new random one. The id is echoed in the response header, stored
// for Ctx.RequestID, and printed by Logger and SlogLogger.
func RequestID() Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(c *Ctx) error {
			id := c.R.Header.Get(HeaderRequestID)
			if !requestIDRe.MatchString(id) {
				id = newRequestID()
			}
			c.requestID = id
			c.W.Header().Set(HeaderRequestID, id)
			return next(c)
		}
	}
}

// RequestID returns the id set by the RequestID middleware, or "".
func (c *Ctx) RequestID() string {
	return c.requestID
}

// ---------------------------------------------------------------- slog

// SlogLogger logs every request like Logger, to l instead of the app's
// logger: for example an access log in a file of its own, apart from the
// app's other messages. A nil logger uses slog.Default().
func SlogLogger(l *slog.Logger) Middleware {
	return accessLog(func(*Ctx) *slog.Logger {
		if l == nil {
			return slog.Default()
		}
		return l
	})
}

// accessLog writes one record per request to the logger that logger returns.
func accessLog(logger func(*Ctx) *slog.Logger) Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(c *Ctx) (err error) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: c.W, status: http.StatusOK}
			c.W = sw
			defer func() {
				l := logger(c)
				attrs := []any{
					"method", c.R.Method,
					"path", c.R.URL.Path,
					"duration_ms", float64(time.Since(start).Microseconds()) / 1000,
					"remote", c.R.RemoteAddr,
				}
				if id := c.RequestID(); id != "" {
					attrs = append(attrs, "request_id", id)
				}
				if c.user != "" {
					attrs = append(attrs, "user", c.user)
				}
				if r := recover(); r != nil {
					l.Error("request panicked", append(attrs, "status", http.StatusInternalServerError, "panic", fmt.Sprint(r))...)
					panic(r)
				}
				status := sw.status
				if err != nil && !sw.written {
					status = statusOf(err)
				}
				attrs = append(attrs, "status", status)
				switch {
				case status >= 500:
					l.Error("request", attrs...)
				case status >= 400:
					l.Warn("request", attrs...)
				default:
					l.Info("request", attrs...)
				}
			}()
			return next(c)
		}
	}
}

// ---------------------------------------------------------------- timeout

// Timeout gives each request a deadline through its context. Handlers and
// database calls that honor c.Context() stop when it expires, and the client
// receives 504. A handler that ignores the context cannot be interrupted, and
// a response that has already been started cannot be replaced.
func Timeout(d time.Duration) Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(c *Ctx) error {
			orig := c.R
			ctx, cancel := context.WithTimeout(orig.Context(), d)
			defer cancel()
			c.R = orig.WithContext(ctx)
			defer func() {
				c.removeUploads(orig) // orig does not know a form parsed on the copy
				c.R = orig
			}()

			err := next(c)
			if err != nil && (errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded)) {
				if _, known := asHTTP(err); !known {
					return NewError(http.StatusGatewayTimeout, "request timed out")
				}
			}
			return err
		}
	}
}

// ---------------------------------------------------------------- health

// HealthCheck reports whether a dependency is ready (nil error) or not.
type HealthCheck func(ctx context.Context) error

type namedCheck struct {
	name string
	fn   HealthCheck
}

// errCheckLeft is the result of a check that never returned.
var errCheckLeft = errors.New("the check ended its goroutine without a result")

// run runs the check, with a limit of 5 seconds. A panic counts as a failure.
func (ch namedCheck) run(ctx context.Context) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v\n%s", r, debug.Stack())
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return ch.fn(ctx)
}

// AddReadyCheck registers a dependency check reported by GET /readyz
// (see EnableHealth), for example a database ping.
func (a *App) AddReadyCheck(name string, fn HealthCheck) {
	a.readyMu.Lock()
	defer a.readyMu.Unlock()
	// Two checks with one name (two databases) would share one entry in the
	// /readyz output, which could read "ok" next to a failure: number them.
	unique := name
	for n := 2; ; n++ {
		taken := false
		for _, ch := range a.readyChecks {
			if ch.name == unique {
				taken = true
				break
			}
		}
		if !taken {
			break
		}
		unique = fmt.Sprintf("%s (%d)", name, n)
	}
	a.readyChecks = append(a.readyChecks, namedCheck{unique, fn})
}

// EnableHealth registers two endpoints for load balancers and Kubernetes:
//
//	GET /healthz   liveness: 200 as long as the process can answer
//	GET /readyz    readiness: 200 when every check from AddReadyCheck passes
//	               (they run at the same time, each with a 5 second limit),
//	               otherwise 503; also 503
//	               once a stop signal arrived (see SetShutdownDelay)
//
// The checks' error details are logged, not sent to the client.
func (a *App) EnableHealth() {
	a.Handle("GET", "/healthz", func(c *Ctx) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})
	a.Handle("GET", "/readyz", func(c *Ctx) error {
		if a.ShuttingDown() {
			return c.JSON(http.StatusServiceUnavailable, map[string]any{"status": "shutting down"})
		}
		a.readyMu.Lock()
		checks := append([]namedCheck(nil), a.readyChecks...)
		a.readyMu.Unlock()

		// At the same time, each with its own 5 seconds: a slow dependency
		// must not make the others look broken, nor add up with them.
		errs := make([]error, len(checks))
		var wg sync.WaitGroup
		for i, ch := range checks {
			errs[i] = errCheckLeft // until it returns: runtime.Goexit ends it without
			wg.Go(func() { errs[i] = ch.run(c.Context()) })
		}
		wg.Wait()
		results := make(map[string]string, len(checks))
		status, code := "ok", http.StatusOK
		for i, ch := range checks {
			if err := errs[i]; err != nil {
				c.Logger().Error("aemeath: readiness check failed", "check", ch.name, "error", err)
				results[ch.name] = "failed"
				status, code = "unavailable", http.StatusServiceUnavailable
				continue
			}
			results[ch.name] = "ok"
		}
		return c.JSON(code, map[string]any{"status": status, "checks": results})
	})
}

// ---------------------------------------------------------------- gzip

var gzipPool = sync.Pool{New: func() any { return gzip.NewWriter(nil) }}

func compressible(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	switch {
	case mt == "text/event-stream":
		return false
	case strings.HasPrefix(mt, "text/"),
		strings.HasSuffix(mt, "+json"), strings.HasSuffix(mt, "+xml"):
		return true
	}
	switch mt {
	case "application/json", "application/javascript", "application/xml", "application/x-ndjson":
		return true
	}
	return false
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(name), "gzip") {
			return !zeroQuality(params)
		}
	}
	return false
}

// zeroQuality reports whether the parameters of an Accept-Encoding entry
// refuse it: q=0, q=0.0, q=0.00 or q=0.000. Any other q (0.8, 0.001) accepts.
func zeroQuality(params string) bool {
	for _, p := range strings.Split(params, ";") {
		k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		if strings.EqualFold(strings.TrimSpace(k), "q") {
			v = strings.TrimSpace(v)
			return v == "0" || (strings.HasPrefix(v, "0.") && strings.Trim(v[2:], "0") == "")
		}
	}
	return false
}

type gzipWriter struct {
	http.ResponseWriter
	min      int
	status   int
	buf      []byte
	decided  bool
	compress bool
	gz       *gzip.Writer
}

func (w *gzipWriter) WriteHeader(code int) {
	if code < 200 && code != http.StatusSwitchingProtocols || code > 999 { // above 999 net/http panics
		// An informational status (103 Early Hints) goes out at once; the
		// final one comes later and decides the compression.
		w.ResponseWriter.WriteHeader(code)
		return
	}
	if w.status == 0 {
		w.status = code
	}
}

func (w *gzipWriter) Write(b []byte) (int, error) {
	if w.decided {
		return w.out(b)
	}
	w.buf = append(w.buf, b...)
	if len(w.buf) >= w.min {
		if err := w.decide(true); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}

// decide fixes the response headers, sends the status line and drains the buffer.
func (w *gzipWriter) decide(allowCompress bool) error {
	w.decided = true
	status := w.status
	if status == 0 {
		status = http.StatusOK
	}
	h := w.Header()
	if allowCompress && bodyAllowed(status) && status != http.StatusPartialContent && h.Get("Content-Encoding") == "" {
		if h.Get("Content-Type") == "" {
			h.Set("Content-Type", http.DetectContentType(w.buf))
		}
		w.compress = compressible(h.Get("Content-Type"))
	}
	if w.compress {
		h.Set("Content-Encoding", "gzip")
		h.Del("Content-Length")
		// A range of the compressed bytes cannot be served (a Range request
		// gets the uncompressed ones), so do not offer ranges; and a strong
		// ETag names the uncompressed bytes, so it becomes weak.
		h.Del("Accept-Ranges")
		if et := h.Get("ETag"); et != "" && !strings.HasPrefix(et, "W/") {
			h.Set("ETag", "W/"+et)
		}
		w.gz = gzipPool.Get().(*gzip.Writer)
		w.gz.Reset(w.ResponseWriter)
	}
	w.ResponseWriter.WriteHeader(status)
	if len(w.buf) > 0 {
		_, err := w.out(w.buf)
		w.buf = nil
		return err
	}
	return nil
}

func (w *gzipWriter) out(b []byte) (int, error) {
	if w.compress {
		return w.gz.Write(b)
	}
	return w.ResponseWriter.Write(b)
}

// Flush implements http.Flusher; a streaming response is never held back.
func (w *gzipWriter) Flush() { _ = w.FlushError() }

// FlushError is Flush that says when it failed (see statusWriter.FlushError).
func (w *gzipWriter) FlushError() error {
	if !flush.Supported(w.ResponseWriter) {
		return http.ErrNotSupported
	}
	if !w.decided {
		if err := w.decide(true); err != nil {
			return err
		}
	}
	if w.compress {
		if err := w.gz.Flush(); err != nil {
			return err
		}
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the underlying writer (deadlines).
func (w *gzipWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *gzipWriter) finish() error {
	if !w.decided {
		if w.status == 0 && len(w.buf) == 0 {
			return nil // the handler wrote nothing: net/http sends its default
		}
		if err := w.decide(false); err != nil { // too small to be worth compressing
			return err
		}
	}
	if w.gz != nil {
		err := w.gz.Close()
		gzipPool.Put(w.gz)
		w.gz = nil
		return err
	}
	return nil
}

// Gzip compresses text and JSON responses for clients that send
// "Accept-Encoding: gzip". Responses smaller than minSize bytes (default
// 1024), streams (text/event-stream), WebSocket upgrades, partial content
// and already-encoded responses are left alone.
//
// Do not compress a response that holds a secret next to something a visitor
// chose (BREACH): the compressed size gives the secret away. Register Gzip on
// a group whose responses may be compressed. CSRF tokens are safe: each
// response carries a different one.
func Gzip(minSize ...int) Middleware {
	if len(minSize) > 1 {
		panic("aemeath: Gzip takes one minimum size in bytes, not several")
	}
	min := 1024
	if len(minSize) > 0 && minSize[0] > 0 {
		min = minSize[0]
	}
	return func(next HandlerFunc) HandlerFunc {
		return func(c *Ctx) error {
			if !acceptsGzip(c.R) || c.R.Header.Get("Upgrade") != "" || c.R.Method == http.MethodHead {
				return next(c)
			}
			c.W.Header().Add("Vary", "Accept-Encoding")
			gw := &gzipWriter{ResponseWriter: c.W, min: min}
			orig := c.W
			c.W = gw
			returned := false
			// Deferred for a handler that panics: a Recover placed before Gzip
			// then answers through orig. Written to gw, which nobody finishes
			// any more, its 500 was lost and the client got an empty 200.
			defer func() {
				if !returned {
					c.W = orig
				}
			}()
			err := next(c)
			returned = true
			if err != nil {
				// Let the error responder write plain, uncompressed JSON.
				c.W = orig
				if !gw.decided {
					return err
				}
				_ = gw.finish()
				return err
			}
			c.W = orig
			return gw.finish()
		}
	}
}
