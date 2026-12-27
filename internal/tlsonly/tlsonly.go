// Package tlsonly keeps the requests to a login provider encrypted: they
// carry the client secret, codes and tokens, and bring the keys that tokens
// are checked with.
package tlsonly

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
)

// CheckURL returns an error unless raw is an https URL, or an http one of
// this computer (tests and development).
func CheckURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("invalid URL %q", raw)
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !loopback(u.Hostname())) {
		return fmt.Errorf("URL must use https: %q", raw)
	}
	return nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

// Client returns a copy of c that does not follow a redirect from https to
// http. net/http does, and sends the body of a POST along (307, 308).
func Client(c *http.Client) *http.Client {
	out := *c
	next := c.CheckRedirect
	out.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if via[len(via)-1].URL.Scheme == "https" && r.URL.Scheme != "https" {
			return fmt.Errorf("refused a redirect from https to %s://%s", r.URL.Scheme, r.URL.Host)
		}
		if next != nil {
			return next(r, via)
		}
		if len(via) >= 10 { // what net/http does without a CheckRedirect
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	return &out
}
