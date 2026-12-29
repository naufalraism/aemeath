package tlsonly_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath/internal/tlsonly"
)

func TestRedirects(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://a.example": true, "http://a.example": false, "http://localhost": true, "http://localhost:8080/x": true, "http://127.0.0.1": true, "http://[::1]:1": true,
		"http://localhost.evil.example": false, "http://10.0.0.1": false, "ftp://localhost": false, "https://": false, "a": false, "%zz": false, "": false,
	} {
		if err := tlsonly.CheckURL(raw); (err == nil) != ok {
			t.Errorf("%q: %v", raw, err)
		}
	}
	hops := 0
	mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if left, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/")); left > 0 {
			hops++
			http.Redirect(w, r, "/"+strconv.Itoa(left-1), http.StatusFound)
		}
	})
	plain, secure := httptest.NewServer(mux), httptest.NewTLSServer(mux)
	defer plain.Close()
	defer secure.Close()
	to := func(u string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, u, http.StatusTemporaryRedirect) }
	}
	down, up := httptest.NewTLSServer(to(plain.URL)), httptest.NewServer(to(secure.URL))
	defer down.Close()
	defer up.Close()
	c := tlsonly.Client(secure.Client()) // the certificates of all test servers are the same
	get := func(what, u string, ok bool) {
		t.Helper()
		hops = 0
		res, err := c.Get(u)
		if err == nil {
			_ = res.Body.Close()
		}
		if (err == nil) != ok {
			t.Errorf("%s: %v (%d hops)", what, err, hops)
		}
	}
	get("https to http", down.URL, false)
	get("http to https", up.URL, true)
	get("http to http", plain.URL+"/1", true)
	get("9 redirects", secure.URL+"/9", true)
	get("10 redirects", secure.URL+"/10", false)
	own := *secure.Client()
	own.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c = tlsonly.Client(&own)
	get("the client's own rule", secure.URL+"/1", true)
	if hops != 1 {
		t.Errorf("%d hops", hops)
	}
}
