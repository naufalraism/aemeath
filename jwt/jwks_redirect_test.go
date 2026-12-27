package jwt_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath/jwt"
)

// Keys that arrive over http can be anybody's, and with them every token.
func TestJWKSIsNotRedirectedToHTTP(t *testing.T) {
	asked := false
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer plain.Close()
	tls := httptest.NewTLSServer(http.RedirectHandler(plain.URL, http.StatusFound))
	defer tls.Close()
	set, err := jwt.NewJWKS(tls.URL, jwt.WithJWKSHTTPClient(tls.Client()))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := set.Key(t.Context(), "k"); err == nil || !strings.Contains(err.Error(), "https to http") || asked {
		t.Errorf("Key: %v, the http server was asked: %v", err, asked)
	}
}
