// Package flush tells whether the connection below a response writer can send
// what was written so far.
package flush

import "net/http"

// Supported reports whether a flush of w reaches the connection. A wrapper
// asks before it flushes: one that sent the status first and then found out
// that nothing can be flushed left the client with an empty 200, because the
// error of the handler came too late.
func Supported(w http.ResponseWriter) bool {
	for {
		u, wraps := w.(interface{ Unwrap() http.ResponseWriter })
		if _, ok := w.(interface{ FlushError() error }); ok && !wraps {
			return true
		} else if _, plain := w.(http.Flusher); plain && !ok {
			return true // flushes on its own
		}
		if !wraps {
			return false
		}
		w = u.Unwrap()
	}
}
