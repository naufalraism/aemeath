package aemeath

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTheStatusOfAnEmptyAnswerInTheLog(t *testing.T) {
	app, log := loggedApp()
	app.Use(Logger())
	app.Handle("GET", "/", func(*Ctx) error { return nil })
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(log.String(), "level=INFO msg=request") || !strings.Contains(log.String(), "status=200") {
		t.Errorf("%s", log)
	}
}

func TestRequestIDsDiffer(t *testing.T) {
	if a, b := newRequestID(), newRequestID(); a == b || len(a) != 32 {
		t.Errorf("%s %s", a, b)
	}
}

func TestWhatCountsAsOutOfTime(t *testing.T) {
	app, _ := loggedApp()
	app.Use(Timeout(30 * time.Millisecond))
	app.Handle("GET", "/late", func(c *Ctx) error { <-c.Context().Done(); return nil }) // done all the same
	app.Handle("GET", "/inner", func(c *Ctx) error {
		ctx, cancel := context.WithTimeout(c.Context(), time.Nanosecond)
		defer cancel()
		<-ctx.Done()
		return ctx.Err()
	})
	for path, want := range map[string]int{"/late": 200, "/inner": 504} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Errorf("%s: %d, want %d", path, w.Code, want)
		}
	}
}

func gzipped(l *ledger, method string, h HandlerFunc) (*Ctx, error) {
	r := httptest.NewRequest(method, "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	c := newCtx(l, r, New())
	return c, Gzip(4)(h)(c)
}

func TestCompressingStepByStep(t *testing.T) {
	big := []byte("0123456789")
	text := func(c *Ctx) { c.W.Header().Set("Content-Type", "text/plain") }

	// Nothing written: nothing sent, so a connection taken over stays alone.
	l := newLedger()
	if _, err := gzipped(l, "GET", func(*Ctx) error { return nil }); err != nil || l.did != "" || l.Flushed || l.Result().Header.Get("Content-Encoding") != "" {
		t.Errorf("no answer: %v %q", err, l.did)
	}
	l = newLedger()
	l.Code = 0
	_, _ = gzipped(l, "GET", func(*Ctx) error { return nil })
	if l.Code != 0 {
		t.Errorf("no answer: status %d was sent", l.Code)
	}

	// A status that has no body has no compressed one either.
	l = newLedger()
	_, err := gzipped(l, "GET", func(c *Ctx) error {
		text(c)
		c.W.WriteHeader(http.StatusNoContent)
		return http.NewResponseController(c.W).Flush()
	})
	if err != nil || l.did != "f" || l.Code != 204 || l.Header().Get("Content-Encoding") != "" {
		t.Errorf("204: %v %q %d %v", err, l.did, l.Code, l.Header())
	}

	// HEAD: the answer has no body, whatever the handler writes.
	l = newLedger()
	if _, err := gzipped(l, "HEAD", func(c *Ctx) error { text(c); _, err := c.W.Write(big); return err }); err != nil || l.Header().Get("Content-Encoding") != "" {
		t.Errorf("HEAD: %v %v", err, l.Header())
	}

	// An informational status goes out at once, before the final one.
	l = newLedger()
	_, _ = gzipped(l, "GET", func(c *Ctx) error {
		c.W.WriteHeader(http.StatusEarlyHints)
		text(c)
		_, err := c.W.Write(big)
		return err
	})
	zr, zerr := gzip.NewReader(bytes.NewReader(l.Body.Bytes()))
	if zerr != nil {
		t.Fatal(zerr)
	}
	if got, err := io.ReadAll(zr); err != nil || !bytes.Equal(got, big) {
		t.Errorf("after an early hint: %q %v %d", got, err, l.Code)
	}

	// A client that left is an error wherever it shows.
	for name, h := range map[string]HandlerFunc{
		"at the end":     func(c *Ctx) error { text(c); _, _ = c.W.Write(big); return nil },
		"a small answer": func(c *Ctx) error { text(c); _, _ = c.W.Write(big[:2]); return nil },
		"the first flush": func(c *Ctx) error {
			text(c)
			_, _ = c.W.Write(big[:2])
			c.W.Header().Set("Content-Encoding", "br")
			return http.NewResponseController(c.W).Flush()
		},
		"a flush of the text": func(c *Ctx) error { text(c); _, _ = c.W.Write(big); return http.NewResponseController(c.W).Flush() },
		"a flush after a flush": func(c *Ctx) error {
			text(c)
			_ = http.NewResponseController(c.W).Flush()
			return http.NewResponseController(c.W).Flush()
		},
	} {
		l = newLedger()
		l.sendFail = io.ErrClosedPipe
		c, err := gzipped(l, "GET", h)
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("%s: %v", name, err)
		}
		if _, still := c.W.(*gzipWriter); still {
			t.Errorf("%s: the answer to the error would be compressed", name)
		}
	}

	l = newLedger()
	l.sendFail, l.flushes = io.ErrClosedPipe, true
	_, _ = gzipped(l, "GET", func(c *Ctx) error {
		text(c)
		_, _ = c.W.Write(big)
		if err := http.NewResponseController(c.W).Flush(); !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("text that could not be sent: %v", err)
		}
		return nil
	})

	// A status net/http refuses fails where it is given, others wait.
	l = newLedger()
	_, _ = gzipped(l, "GET", func(c *Ctx) error {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("status 1000 waits")
				}
			}()
			c.W.WriteHeader(1000)
		}()
		text(c)
		c.W.WriteHeader(999)
		_, err := c.W.Write(big)
		return err
	})
	if res := l.Result(); res.StatusCode != 999 || res.Header.Get("Content-Encoding") != "gzip" {
		t.Errorf("status 999: %d %v", res.StatusCode, res.Header)
	}

	// An error after some text: a short one is dropped, a sent one is ended.
	refuse := NewError(418, "teapot")
	l = newLedger()
	if _, err := gzipped(l, "GET", func(c *Ctx) error { _, _ = c.W.Write(big[:2]); return refuse }); !errors.Is(err, refuse) || l.did != "" {
		t.Errorf("a short text and an error: %v %q", err, l.did)
	}
	l = newLedger()
	_, err = gzipped(l, "GET", func(c *Ctx) error { text(c); _, _ = c.W.Write(big); return refuse })
	zr, zerr = gzip.NewReader(bytes.NewReader(l.Body.Bytes()))
	if !errors.Is(err, refuse) || zerr != nil {
		t.Fatalf("%v %v", err, zerr)
	}
	if got, err := io.ReadAll(zr); err != nil || !bytes.Equal(got, big) {
		t.Errorf("a long text and an error: %q %v", got, err)
	}

	// The compressor goes back to the pool and is not used after that.
	gw := &gzipWriter{ResponseWriter: newLedger(), min: 1}
	gw.Header().Set("Content-Type", "text/plain")
	_, _ = gw.Write(big)
	if err := gw.finish(); err != nil || gw.gz != nil {
		t.Errorf("%v %v", err, gw.gz)
	}
}

func TestWhatIsNotHeldBack(t *testing.T) {
	big := []byte("0123456789")
	l := newLedger()
	l.sendFail, l.flushes = io.ErrClosedPipe, true
	_, _ = gzipped(l, "GET", func(c *Ctx) error {
		c.W.Header().Set("Content-Type", "image/png")
		_, _ = c.W.Write(big[:1])
		if err := http.NewResponseController(c.W).Flush(); !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("a flush of what cannot be sent: %v", err)
		}
		return nil
	})

	// A request for another protocol gets the writer of the server itself.
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	r.Header.Set("Upgrade", "websocket")
	c := newCtx(httptest.NewRecorder(), r, New())
	_ = Gzip()(func(c *Ctx) error {
		if _, ok := c.W.(*gzipWriter); ok {
			t.Error("the answer to an Upgrade would be compressed")
		}
		return nil
	})(c)
}
