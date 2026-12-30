package aemeath

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// ledger is a ResponseWriter that writes down what is asked of it: + for a
// deadline, - for none, w, r and f for a write, a ReadFrom and a Flush.
type ledger struct {
	*httptest.ResponseRecorder
	did      string
	fail     error // of the next SetWriteDeadline or Hijack
	sendFail error
	flushes  bool // even so
	readers  []io.Reader
}

func newLedger() *ledger { return &ledger{ResponseRecorder: httptest.NewRecorder()} }

// WriteHeader leaves out 103 and its like, which the recorder takes for final.
func (l *ledger) WriteHeader(code int) {
	if code >= 200 {
		l.ResponseRecorder.WriteHeader(code)
	}
}

func (l *ledger) SetWriteDeadline(at time.Time) error {
	switch {
	case at.IsZero():
		l.did += "-"
	default:
		l.did += "+"
	}
	return l.fail
}

func (l *ledger) Write(b []byte) (int, error) {
	l.did += "w"
	if l.sendFail != nil {
		return 0, l.sendFail
	}
	return l.ResponseRecorder.Write(b)
}

func (l *ledger) ReadFrom(r io.Reader) (int64, error) {
	l.did += "r"
	l.readers = append(l.readers, r)
	n, err := io.Copy(l.Body, r)
	return n, errors.Join(err, l.sendFail)
}

func (l *ledger) FlushError() error {
	l.did += "f"
	if l.flushes {
		return nil
	}
	return l.sendFail
}

func (l *ledger) Hijack() (net.Conn, *bufio.ReadWriter, error) { return nil, nil, l.fail }

func (l *ledger) took() string {
	s := l.did
	l.did = ""
	return s
}

// tracked is a responseTracker on a ledger, with the write timeout of a server.
func tracked(timeout time.Duration) (*responseTracker, *ledger) {
	l := newLedger()
	return &responseTracker{ResponseWriter: l, timeout: timeout}, l
}

func TestWhenTheWriteTimeoutRuns(t *testing.T) {
	step := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	rt, l := tracked(time.Minute)
	_, _ = rt.Write(nil)
	step("a write", l.took(), "+w")
	_ = rt.FlushError()
	step("a flush", l.took(), "+f")
	rt.http2 = true
	_, _ = rt.Write(nil)
	step("a write in HTTP/2", l.took(), "+w-")
	_ = rt.FlushError()
	step("a flush in HTTP/2", l.took(), "+f-")

	rt, l = tracked(0)
	rt.http2 = true
	_, _ = rt.Write(nil)
	_ = rt.FlushError()
	rt.disarm()
	step("a server without a write timeout", l.took(), "wf")

	// A deadline of the handler's own stays, also after a call that failed.
	rt, l = tracked(time.Minute)
	l.fail = http.ErrNotSupported
	if err := rt.SetWriteDeadline(time.Time{}); !errors.Is(err, http.ErrNotSupported) {
		t.Errorf("a deadline that cannot be set: %v", err)
	}
	_ = l.took()
	_, _ = rt.Write(nil)
	step("a write after a deadline that was refused", l.took(), "+w")
	l.fail = nil
	_ = rt.SetWriteDeadline(time.Time{})
	l.fail = http.ErrNotSupported
	_ = rt.SetWriteDeadline(time.Time{})
	_, _, _ = rt.Hijack()
	_ = l.took()
	_, _ = rt.Write(nil)
	step("a write with a deadline of the handler's own", l.took(), "w")
}

// Whether an error may still be answered: not once anything was sent.
func TestWhenAnAnswerHasStarted(t *testing.T) {
	for name, do := range map[string]func(*responseTracker, *ledger){
		"switching protocols": func(rt *responseTracker, _ *ledger) { rt.WriteHeader(101) },
		"a status":            func(rt *responseTracker, _ *ledger) { rt.WriteHeader(404) },
		"a write, then no conn": func(rt *responseTracker, l *ledger) {
			_, _ = rt.Write(nil)
			l.fail = http.ErrNotSupported
			_, _, _ = rt.Hijack()
		},
		"a taken connection": func(rt *responseTracker, _ *ledger) { _, _, _ = rt.Hijack() },
		"half taken":         func(rt *responseTracker, l *ledger) { l.fail = io.EOF; _, _, _ = rt.Hijack() },
	} {
		rt, l := tracked(0)
		if do(rt, l); !rt.started {
			t.Errorf("%s: not started", name)
		}
	}
	for name, do := range map[string]func(*responseTracker, *ledger){
		"early hints": func(rt *responseTracker, _ *ledger) { rt.WriteHeader(103) },
		"no conn":     func(rt *responseTracker, l *ledger) { l.fail = http.ErrNotSupported; _, _, _ = rt.Hijack() },
	} {
		rt, l := tracked(0)
		if do(rt, l); rt.started {
			t.Errorf("%s: started", name)
		}
	}
}

func TestAFileIsHandedOverInPieces(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789"), sendChunk/4) // two pieces and a half
	size := int64(len(data))

	rt, l := tracked(time.Minute)
	src := bytes.NewReader(data)
	limited := &io.LimitedReader{R: src, N: size}
	n, err := rt.ReadFrom(limited)
	if n != size || err != nil || limited.N != 0 || !bytes.Equal(l.Body.Bytes(), data) || l.did != "+r+r+r" {
		t.Errorf("a limited file: %d, %v, left %d, %s", n, err, limited.N, l.did)
	}
	for _, r := range l.readers { // sendfile looks one LimitedReader deep
		if lr, ok := r.(*io.LimitedReader); !ok || lr.R != src {
			t.Errorf("handed over as %T", r)
		}
	}

	rt, l = tracked(time.Minute)
	limited = &io.LimitedReader{R: bytes.NewReader(data), N: size + 7}
	if n, err := rt.ReadFrom(limited); n != size || err != nil || limited.N != 7 || l.did != "+r+r+r" {
		t.Errorf("a file that ends early: %d, %v, left %d, %s", n, err, limited.N, l.did)
	}

	rt, l = tracked(time.Minute)
	if n, err := rt.ReadFrom(bytes.NewReader(data)); n != size || err != nil || l.did != "+r+r+r" {
		t.Errorf("a plain reader: %d, %v, %s", n, err, l.did)
	}

	rt, l = tracked(time.Minute)
	l.sendFail = io.ErrClosedPipe
	if _, err := rt.ReadFrom(bytes.NewReader(data)); !errors.Is(err, io.ErrClosedPipe) || l.did != "+r" {
		t.Errorf("a client that left: %v, %s", err, l.did)
	}

	for name, own := range map[string]bool{"no timeout": false, "a deadline of its own": true} {
		rt, l = tracked(0)
		if own {
			rt.timeout, rt.own = time.Minute, true
		}
		r := bytes.NewReader(data)
		if n, err := rt.ReadFrom(r); n != size || err != nil || l.did != "r" || !slices.Equal(l.readers, []io.Reader{r}) {
			t.Errorf("%s: %d, %v, %s", name, n, err, l.did)
		}
	}

	plain := &responseTracker{ResponseWriter: struct{ http.ResponseWriter }{newLedger()}, timeout: time.Minute}
	if n, err := plain.ReadFrom(bytes.NewReader(data)); n != size || err != nil {
		t.Errorf("a writer without ReadFrom: %d, %v", n, err)
	}
}

func TestSetKeepsTheOtherValues(t *testing.T) {
	c := &Ctx{}
	c.Set("a", 1)
	c.Set("b", 2)
	if a := c.Value("a"); a != 1 {
		t.Errorf("%v", a)
	}
}

func TestAnAnswerThatIsNoJSON(t *testing.T) {
	app := New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	w := httptest.NewRecorder()
	c := newCtx(w, httptest.NewRequest("GET", "/", nil), app)
	w.Header().Set("Content-Type", "text/csv")
	_ = c.JSON(200, math.NaN())
	if w.Code != 500 || w.Header().Get("Content-Type") != "application/json" || w.Body.String() != "{\"error\":\"internal server error\"}\n" {
		t.Errorf("%d %v %s", w.Code, w.Header(), w.Body)
	}
}

// One large answer does not keep its memory for good.
func TestLargeBuffersAreLetGo(t *testing.T) {
	c := newCtx(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), New())
	_ = c.JSON(200, strings.Repeat("x", 1<<20))
	for range 50 {
		if buf := jsonBufPool.Get().(*bytes.Buffer); buf.Cap() > 64<<10 {
			t.Fatalf("a buffer of %d bytes was kept", buf.Cap())
		}
	}
}

func TestFileOfAFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<p>hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	c := newCtx(w, httptest.NewRequest("GET", "/docs/", nil), New())
	if _ = c.File(dir); w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("%d %v", w.Code, w.Header())
	}
}

func TestTheTimeOfEachEvent(t *testing.T) {
	l := newLedger()
	c := newCtx(l, httptest.NewRequest("GET", "/", nil), New())
	c.rw.timeout = time.Minute
	s, err := c.SSE()
	if err != nil || l.took() != "-f" || l.Code != 200 {
		t.Fatalf("%v %s %d", err, l.did, l.Code)
	}
	if err := s.Send("", 1); err != nil || l.took() != "+wf" {
		t.Errorf("an event: %v", err)
	}
	if err := s.Comment("a"); err != nil || l.took() != "+wf" {
		t.Errorf("a comment: %v", err)
	}
	s.SetWriteTimeout(0)
	if err := s.Comment("a"); err != nil || l.took() != "wf" {
		t.Errorf("without a limit: %v", err)
	}
	if err := s.Send("", math.NaN()); err == nil || l.took() != "" {
		t.Errorf("an event that is no JSON: %v", err)
	}
	l.sendFail = io.ErrClosedPipe
	if err := s.Comment("a"); !errors.Is(err, io.ErrClosedPipe) || l.took() != "w" {
		t.Errorf("a client that left: %v", err)
	}
	if err := s.Send("a", 1); !errors.Is(err, io.ErrClosedPipe) || l.took() != "w" {
		t.Errorf("an event with a name to a client that left: %v", err)
	}
	if err := c.Text(200, "a"); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("a text to a client that left: %v", err)
	}
	l.took()
	gone := newLedger()
	gone.sendFail = io.ErrClosedPipe
	if _, err := newCtx(gone, httptest.NewRequest("GET", "/", nil), New()).SSE(); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("a client that left before the first event: %v", err)
	}
	s.c.W = &struct{ http.ResponseWriter }{httptest.NewRecorder()}
	if err := s.Comment("a"); !errors.Is(err, io.ErrClosedPipe) || l.took() != "f" {
		t.Errorf("a client that left before the flush: %v", err)
	}
}
