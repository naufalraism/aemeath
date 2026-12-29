package aemeath

import (
	"io"
	"net/http"
)

// SecurityHeaders adds HTTP headers that harden the browser-facing surface.
func SecurityHeaders() Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(c *Ctx) error {
			h := c.W.Header()

			// Prevent clickjacking (other sites embedding the API in an iframe).
			h.Set("X-Frame-Options", "DENY")

			// Prevent MIME sniffing.
			h.Set("X-Content-Type-Options", "nosniff")

			// Disable the legacy XSS auditor: modern guidance is "0"
			// because the old "1; mode=block" mode can itself introduce leaks.
			h.Set("X-XSS-Protection", "0")

			// Do not leak URLs to other origins.
			h.Set("Referrer-Policy", "no-referrer")

			// Other sites may not load responses with <img>, <script> and
			// the like (a defence against Spectre-style side channels).
			// Requests made with CORS are not affected. A route that serves
			// files meant for other sites sets "cross-origin" itself.
			h.Set("Cross-Origin-Resource-Policy", "same-origin")

			// Only send HSTS over a real TLS connection.
			if c.R.TLS != nil {
				h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}

			return next(c)
		}
	}
}

// MaxBodySize sets the limit for request bodies (e.g. 2 MiB), in place of the
// default cap (see App.SetMaxRequestBytes); use it on a group or route to
// raise the cap for large uploads. A negative value removes the cap. The one
// nearest to the route counts: that of a group replaces that of the app.
// Reading past the limit fails with *http.MaxBytesError, which becomes 413.
//
// A multipart form on a typed route may be as large as the limit too, when
// that is more than App.SetMaxMultipartBytes; a negative value leaves that
// one as it is. JSON and urlencoded forms keep App.SetMaxBodyBytes.
func MaxBodySize(bytes int64) Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(c *Ctx) error {
			body := c.R.Body
			if l, ok := body.(*bodyLimit); ok {
				body = l.orig
			}
			if bytes >= 0 {
				body = &bodyLimit{ReadCloser: http.MaxBytesReader(c.W, body, bytes), orig: body, bytes: bytes}
			}
			c.R.Body = body
			return next(c)
		}
	}
}

// bodyLimit is a limit on a body, marked so a MaxBodySize nearer to the route
// can replace it instead of nesting inside it.
type bodyLimit struct {
	io.ReadCloser
	orig  io.ReadCloser
	bytes int64 // what MaxBodySize was given; 0 for the default cap
}

func (a *App) limitBody(w http.ResponseWriter, r *http.Request) {
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return
	}
	n := a.requestBytes()
	if n < 0 {
		return
	}
	if n == 0 {
		n = max(a.bodyBytes(), a.multipartBytes())
	}
	r.Body = &bodyLimit{ReadCloser: http.MaxBytesReader(w, r.Body, n), orig: r.Body}
}
