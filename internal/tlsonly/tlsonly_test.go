package tlsonly

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckURL(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://id.example.com/t": true, "http://localhost:8080/t": true, "http://127.0.0.1/t": true, "http://[::1]:1/t": true,
		"http://id.example.com/t": false, "http://localhost.evil.com": false, "http://127.0.0.1.evil.com": false, "http://10.0.0.1": false,
		"": false, "/t": false, "ftp://localhost": false, "https://": false, "://": false,
	} {
		if err := CheckURL(raw); (err == nil) != ok {
			t.Errorf("%q: %v, want ok %v", raw, err, ok)
		}
	}
}

func TestClientStaysOnHTTPS(t *testing.T) {
	reached := 0
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ }))
	defer plain.Close()
	var tls *httptest.Server
	tls = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/down":
			http.Redirect(w, r, plain.URL, http.StatusTemporaryRedirect)
		case "/same":
			http.Redirect(w, r, tls.URL+"/end", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		}
	}))
	defer tls.Close()

	c := Client(tls.Client())
	if _, err := c.Post(tls.URL+"/down", "text/plain", strings.NewReader("secret")); err == nil || !strings.Contains(err.Error(), "https to http") || reached != 0 {
		t.Errorf("https to http: %v, the http server was reached %d times", err, reached)
	}
	if res, err := c.Get(tls.URL + "/same"); err != nil {
		t.Errorf("https to https: %v", err)
	} else {
		_ = res.Body.Close()
	}
	if _, err := c.Get(tls.URL + "/loop"); err == nil || !strings.Contains(err.Error(), "10 redirects") {
		t.Errorf("a loop: %v", err)
	}
	// The caller's own rule still applies, and its client is not changed.
	own := tls.Client()
	mine := errors.New("mine")
	own.CheckRedirect = func(*http.Request, []*http.Request) error { return mine }
	if _, err := Client(own).Get(tls.URL + "/same"); !errors.Is(err, mine) {
		t.Errorf("own rule: %v", err)
	}
}
