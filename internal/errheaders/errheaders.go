// Package errheaders is about an error that takes the place of an answer whose
// headers are set already.
package errheaders

import (
	"net/http"
	"strings"
)

// Drop removes the headers a handler set for the body it did not
// get to send. With its Content-Length the error was cut off, with its
// Content-Encoding it could not be read, and with its Cache-Control a CDN kept
// a 500 for as long as the picture that was meant. On a 4xx Cache-Control
// stays: a 404 may be cached on purpose.
func Drop(h http.Header, status int) {
	if status < 400 {
		return // a 304 has the ETag of the answer it stands for
	}
	for _, name := range []string{"Content-Length", "Content-Encoding", "Content-Range", "ETag", "Last-Modified"} {
		h.Del(name)
	}
	if status >= 500 && !strings.Contains(strings.ToLower(h.Get("Cache-Control")), "no-store") {
		h.Del("Cache-Control")
	}
}
