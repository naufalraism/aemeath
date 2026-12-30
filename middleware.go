package aemeath

import (
	"bufio"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"

	"github.com/naufalraism/aemeath/internal/flush"
)

type statusWriter struct {
	http.ResponseWriter
	status  int
	written bool
}

func (w *statusWriter) WriteHeader(code int) {
	if w.written {
		return
	}
	// An informational status (103 Early Hints) comes before the real one;
	// only that one ends the header. 101 Switching Protocols is final.
	if finalStatus(code) || code == http.StatusSwitchingProtocols {
		w.written = true
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	w.WriteHeader(http.StatusOK) // the first one counts
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// Flush implements http.Flusher so streaming responses (e.g. SSE) keep working.
func (w *statusWriter) Flush() { _ = w.FlushError() }

// FlushError is Flush that says when it failed. ResponseController follows
// Unwrap: a wrapper below this one that has no Flush of its own used to keep
// every event of a stream back, without an error.
func (w *statusWriter) FlushError() error {
	if !flush.Supported(w.ResponseWriter) {
		return http.ErrNotSupported
	}
	w.WriteHeader(http.StatusOK) // the first one counts
	return http.NewResponseController(w.ResponseWriter).Flush()
}

// Hijack implements http.Hijacker so WebSocket upgrades can take over the connection.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	// ResponseController follows Unwrap, so a wrapper below this one that
	// does not implement Hijack itself does not break WebSocket upgrades.
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

// Logger logs every request as one record of the app's logger (see
// App.SetLogger): method, path, status, duration_ms, remote,
// request_id and, when Ctx.MarkAuthenticatedAs was called, user.
// 5xx are logged at Error level, 4xx at Warn, everything else at Info.
func Logger() Middleware {
	return accessLog(func(c *Ctx) *slog.Logger { return c.app.Logger() })
}

// Recover turns panics into a 500 response and logs the stack trace, except
// panic(http.ErrAbortHandler), which net/http handles: it cuts the connection
// without logging, so the client sees the response is incomplete.
func Recover() Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(c *Ctx) (err error) {
			defer func() {
				if r := recover(); r != nil {
					if r == http.ErrAbortHandler {
						// Not a bug: the handler asks net/http to cut the
						// connection, so the client sees a broken response.
						panic(r)
					}
					c.Logger().Error("aemeath: panic", "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
					err = NewError(http.StatusInternalServerError, "internal server error")
				}
			}()
			return next(c)
		}
	}
}
