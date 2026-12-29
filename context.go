package aemeath

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/naufalraism/aemeath/internal/errheaders"
	"github.com/naufalraism/aemeath/internal/flush"
)

// Ctx wraps the request and response together with per-request values that
// middlewares and handlers can share (Set, Value).
type Ctx struct {
	W http.ResponseWriter
	R *http.Request

	values    map[string]any // made by the first Set
	app       *App
	cleanups  []func()
	authed    bool            // set by MarkAuthenticated; checked by routes with RequireAuth
	user      string          // set by MarkAuthenticatedAs; goes into the logs
	requestID string          // set by the RequestID middleware
	body      jsonBody        // set by typed routes; see Sent
	rw        responseTracker // c.W starts as &rw; lives inside Ctx, so it costs no allocation
}

// newCtx creates the Ctx of a request. Its writer records whether the
// response has started, so an error returned afterwards is not appended to it.
func newCtx(w http.ResponseWriter, r *http.Request, a *App) *Ctx {
	c := &Ctx{R: r, app: a}
	c.rw.ResponseWriter = w
	c.W = &c.rw
	if srv, ok := r.Context().Value(http.ServerContextKey).(*http.Server); ok && srv.WriteTimeout > 0 {
		c.rw.timeout, c.rw.http2 = srv.WriteTimeout, r.ProtoMajor > 1
		c.rw.disarm()
	}
	return c
}

// responseTracker records whether the status line has been sent, and applies
// the write timeout of the server to each write.
//
// net/http counts it from the end of the request's headers, so the time an
// upload takes, and the work of the handler, are in it: whatever took longer
// than that was done, and its answer thrown away. Here it is what it is for, a
// limit on a client that does not read, as nginx has it (send_timeout).
type responseTracker struct {
	http.ResponseWriter
	started bool
	timeout time.Duration // the server's WriteTimeout; 0 for none
	http2   bool
	own     bool // the handler set a deadline: leave it alone
}

// arm gives the client the write timeout from now on.
func (t *responseTracker) arm() {
	if t.timeout > 0 && !t.own {
		_ = http.NewResponseController(t.ResponseWriter).SetWriteDeadline(time.Now().Add(t.timeout))
	}
}

// disarm takes the deadline away while nothing is being written.
func (t *responseTracker) disarm() {
	if t.timeout > 0 && !t.own {
		_ = http.NewResponseController(t.ResponseWriter).SetWriteDeadline(time.Time{})
	}
}

// written is called after a write. In HTTP/1 a deadline that passes between
// two writes does nothing; in HTTP/2 it ends the stream.
func (t *responseTracker) written() {
	if t.http2 {
		t.disarm()
	}
}

// SetWriteDeadline is what http.ResponseController calls: a deadline of the
// handler's own replaces the server's write timeout.
func (t *responseTracker) SetWriteDeadline(at time.Time) error {
	err := http.NewResponseController(t.ResponseWriter).SetWriteDeadline(at)
	t.own = t.own || err == nil
	return err
}

func (t *responseTracker) WriteHeader(code int) {
	if finalStatus(code) || code == http.StatusSwitchingProtocols { // above 999 net/http panics: nothing is sent
		t.started = true
	}
	t.ResponseWriter.WriteHeader(code)
}

func (t *responseTracker) Write(b []byte) (int, error) {
	t.started = true
	t.arm()
	defer t.written()
	return t.ResponseWriter.Write(b)
}

// sendChunk is how much of a file goes out under one write timeout.
const sendChunk = 1 << 20

// ReadFrom keeps the sendfile fast path of http.ServeFile and c.File.
func (t *responseTracker) ReadFrom(r io.Reader) (int64, error) {
	t.started = true
	rf, ok := t.ResponseWriter.(io.ReaderFrom)
	if !ok {
		return io.Copy(struct{ io.Writer }{t}, r) // through Write
	}
	if t.timeout <= 0 || t.own {
		return rf.ReadFrom(r)
	}
	// In pieces, each with the time of a write: a file may take as long as
	// it does. sendfile wants the file itself, or one LimitedReader around it.
	left := int64(math.MaxInt64)
	if l, ok := r.(*io.LimitedReader); ok {
		r, left = l.R, l.N
		defer func() { l.N = left }()
	}
	var sent int64
	for left > 0 {
		t.arm()
		part := min(left, sendChunk)
		n, err := rf.ReadFrom(&io.LimitedReader{R: r, N: part})
		sent, left = sent+n, left-n
		if err != nil || n < part {
			return sent, err
		}
	}
	return sent, nil
}

func (t *responseTracker) Flush() { _ = t.FlushError() }

func (t *responseTracker) FlushError() error {
	if !flush.Supported(t.ResponseWriter) {
		return http.ErrNotSupported
	}
	t.started = true
	t.arm()
	defer t.written()
	return http.NewResponseController(t.ResponseWriter).Flush()
}

func (t *responseTracker) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(t.ResponseWriter).Hijack()
	t.started = t.started || !errors.Is(err, http.ErrNotSupported) // HTTP/2: nothing was sent
	t.own = t.own || err == nil                                    // the connection is the handler's now
	return conn, rw, err
}

func (t *responseTracker) Unwrap() http.ResponseWriter { return t.ResponseWriter }

// Stopping returns a channel that is closed when the server starts to shut
// down; see App.Stopping. Long-running handlers should return when it closes.
func (c *Ctx) Stopping() <-chan struct{} { return c.app.stopping }

// MarkAuthenticated records that this request comes from an authenticated
// caller. Authentication middlewares call it once they have verified the
// caller (jwt.Middleware does); call it from your own middleware when you
// authenticate another way, for example with a session:
//
//	if session.From(c).String("user") != "" {
//		c.MarkAuthenticated()
//	}
//
// Routes registered with RequireAuth answer 401 unless it was called.
func (c *Ctx) MarkAuthenticated() { c.authed = true }

// MarkAuthenticatedAs is MarkAuthenticated for a caller whose name you know.
// The access log and everything logged through Ctx.Logger then carry it as
// "user", so the log can tell who deleted something, not only when and from
// which address:
//
//	if id := session.From(c).Int("user_id"); id > 0 {
//		c.MarkAuthenticatedAs(strconv.Itoa(id))
//	}
//
// Logs are copied and kept, so pass an id rather than an email address, and
// never a token or a session id.
//
// An empty user is nobody: the call does nothing, so handing it the name from
// a session that has none does not log the visitor in.
func (c *Ctx) MarkAuthenticatedAs(user string) {
	if user == "" {
		return
	}
	c.authed, c.user = true, user
}

// AuthenticatedUser returns what MarkAuthenticatedAs was given, or "".
func (c *Ctx) AuthenticatedUser() string { return c.user }

// Authenticated reports whether MarkAuthenticated was called for this request.
func (c *Ctx) Authenticated() bool { return c.authed }

// Handled is the output type of a typed route that writes the response itself
// (a redirect, a file, a stream). Aemeath then sends nothing after the handler returns.
//
//	aemeath.GET(app, "/old", func(c *aemeath.Ctx, _ struct{}) (aemeath.Handled, error) {
//		return aemeath.Handled{}, c.Redirect(http.StatusMovedPermanently, "/new")
//	})
type Handled struct{}

// Set stores v under key for the rest of the request: a middleware can pass
// a value to the handlers after it. Prefix keys with your package name
// ("auth.user") so they do not collide with another middleware's. For a
// service the whole app shares, such as a database, use Provide and Get.
func (c *Ctx) Set(key string, v any) {
	if c.values == nil {
		c.values = make(map[string]any)
	}
	c.values[key] = v
}

// Value returns the value Set stored under key, or nil.
func (c *Ctx) Value(key string) any { return c.values[key] }

// Context returns the request's context.
func (c *Ctx) Context() context.Context { return c.R.Context() }

// Param returns a path parameter by name.
func (c *Ctx) Param(name string) string { return c.R.PathValue(name) }

// Query returns a query-string value by name.
func (c *Ctx) Query(name string) string { return c.R.URL.Query().Get(name) }

// JSON sends a JSON response with the given HTTP status code.
func (c *Ctx) JSON(code int, v any) error {
	writeJSON(c, c.W, code, v)
	return nil
}

// bodyAllowed reports whether a response with this status may carry a body.
func bodyAllowed(code int) bool {
	return (code < 100 || code >= 200) && code != http.StatusNoContent && code != http.StatusNotModified
}

// writeJSON is an internal helper that writes a JSON response. The value is
// encoded before anything is sent, so a value that cannot be encoded (NaN, a
// channel, a cycle) becomes a 500 instead of a 200 with an empty body.
func writeJSON(c *Ctx, w http.ResponseWriter, code int, v any) {
	if !bodyAllowed(code) {
		w.WriteHeader(code)
		return
	}
	if v == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		return
	}
	buf := jsonBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		if buf.Cap() <= 64<<10 { // do not keep huge buffers alive
			jsonBufPool.Put(buf)
		}
	}()
	if err := encodeJSON(buf, v); err != nil {
		c.Logger().Error("aemeath: encoding the JSON response failed", "error", err)
		errheaders.Drop(w.Header(), http.StatusInternalServerError)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"internal server error"}`+"\n")
		return
	}
	buf.WriteByte('\n')
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write(buf.Bytes())
}

var jsonBufPool = sync.Pool{New: func() any { return new(bytes.Buffer) }}

// SetCookie adds a Set-Cookie header to the response. It sends the cookie
// exactly as given: set Secure and HttpOnly yourself for anything sensitive,
// such as a session or login cookie.
func (c *Ctx) SetCookie(ck *http.Cookie) { http.SetCookie(c.W, ck) }

// Redirect sends an HTTP redirect. Use it from a route returning Handled.
func (c *Ctx) Redirect(code int, url string) error {
	http.Redirect(c.W, c.R, url, code)
	return nil
}

// File serves a file from disk (with Range and conditional request support).
// Use it from a route returning Handled. Never pass a path built from user input.
// Like Static, it sends X-Content-Type-Options: nosniff and serves a file
// whose extension has no known type as application/octet-stream, never as a
// type guessed from the content, and an XML file with
// Content-Security-Policy: sandbox.
func (c *Ctx) File(path string) error {
	c.W.Header().Set("X-Content-Type-Options", "nosniff")
	sandboxXML(c.W.Header(), filepath.Ext(path))
	if _, set := c.W.Header()["Content-Type"]; !set && !knownType(filepath.Ext(path)) {
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			c.W.Header().Set("Content-Type", "application/octet-stream")
		}
	}
	http.ServeFile(c.W, c.R, path)
	return nil
}

// Text sends a plain text response.
func (c *Ctx) Text(code int, s string) error {
	c.W.Header().Set("Content-Type", "text/plain; charset=utf-8")
	c.W.WriteHeader(code)
	_, err := fmt.Fprint(c.W, s)
	return err
}

// SSE is an open Server-Sent Events stream.
type SSE struct {
	c            *Ctx
	rc           *http.ResponseController
	writeTimeout time.Duration
}

// DefaultSSEWriteTimeout is how long one Send or Comment may take before the
// stream is given up: a client that stops reading (but keeps the connection
// open) would otherwise block the handler in Send forever.
const DefaultSSEWriteTimeout = 10 * time.Second

// SSE starts a Server-Sent Events response. The server's write timeout is
// replaced by a per-event one (DefaultSSEWriteTimeout, see SetWriteTimeout),
// so the stream may stay open for as long as it is read, and the stream ends
// when the handler returns.
// Watch c.Context().Done(): it fires when the client disconnects and when
// the server starts to shut down.
func (c *Ctx) SSE() (*SSE, error) {
	// A stream has no natural end, so its context is also cancelled when the
	// server starts to shut down; otherwise one connected client would make
	// every shutdown wait for the full grace period.
	ctx, cancel := context.WithCancel(c.R.Context())
	c.R = c.R.WithContext(ctx)
	go func() {
		select {
		case <-c.app.stopping:
			cancel()
		case <-ctx.Done(): // the request ended
		}
	}()
	rc := http.NewResponseController(c.W)
	if !flush.Supported(c.W) { // before anything is sent, so the client gets the error
		return nil, fmt.Errorf("aemeath: streaming is not supported by this ResponseWriter: %w", http.ErrNotSupported)
	}
	_ = rc.SetWriteDeadline(time.Time{})
	h := c.W.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	if h.Get("Connection") == "" { // "close" stays: see App.ServeHTTP
		h.Set("Connection", "keep-alive")
	}
	h.Set("X-Accel-Buffering", "no") // keeps nginx from buffering the stream
	c.W.WriteHeader(http.StatusOK)
	if err := rc.Flush(); err != nil {
		return nil, fmt.Errorf("aemeath: streaming is not supported by this ResponseWriter: %w", err)
	}
	return &SSE{c: c, rc: rc, writeTimeout: DefaultSSEWriteTimeout}, nil
}

// SetWriteTimeout sets how long each Send or Comment may take to reach the
// client; when it runs out, the call returns an error and the connection is
// closed. Zero means no limit.
func (s *SSE) SetWriteTimeout(d time.Duration) { s.writeTimeout = d }

// arm starts the clock for one event. ResponseWriters without deadlines (such
// as httptest.ResponseRecorder) simply ignore it.
func (s *SSE) arm() {
	if s.writeTimeout > 0 {
		_ = s.rc.SetWriteDeadline(time.Now().Add(s.writeTimeout))
	}
}

// Send writes one event. data is encoded as JSON; event may be empty.
func (s *SSE) Send(event string, data any) error {
	if strings.ContainsAny(event, "\r\n") {
		return fmt.Errorf("aemeath: SSE event name must not contain line breaks")
	}
	var b bytes.Buffer
	if err := encodeJSON(&b, data); err != nil {
		return err
	}
	s.arm()
	if event != "" {
		if _, err := fmt.Fprintf(s.c.W, "event: %s\n", event); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(s.c.W, "data: %s\n\n", b.Bytes()); err != nil {
		return err
	}
	return s.rc.Flush()
}

// Comment writes a comment line, a handy keep-alive (": ping").
func (s *SSE) Comment(text string) error {
	text = strings.NewReplacer("\r", " ", "\n", " ").Replace(text)
	s.arm()
	if _, err := fmt.Fprintf(s.c.W, ": %s\n\n", text); err != nil {
		return err
	}
	return s.rc.Flush()
}
