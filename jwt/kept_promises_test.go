package jwt_test

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/jwt"
)

const kept = "s3cret-0123456789-abcdefghijklmnop"

// Things the package does that no test looked at.

func TestWhatIssueRefuses(t *testing.T) {
	_, ed, _ := ed25519.GenerateKey(rand.Reader)
	for _, c := range []struct {
		alg  string
		key  any
		want string
	}{
		{"", []byte(kept), "unsigned"},
		{"none", gojwt.UnsafeAllowNoneSignatureType, "unsigned"},
		{"HS256", []byte(kept[:31]), "31 bytes"},
		{"XX", []byte(kept), "unsupported"},
		{"EdDSA", ed, ""}, // an Ed25519 key is a list of bytes too, but no secret
		{"HS256", []byte(kept[:32]), ""},
	} {
		tok, err := jwt.Issue(c.alg, c.key, jwt.IssueOptions{Subject: "1", TTL: time.Minute})
		if (err == nil) != (c.want == "") || err != nil && (!strings.Contains(err.Error(), c.want) || tok != "") {
			t.Errorf("Issue(%q): %q, %v; want %q", c.alg, tok, err, c.want)
		}
	}
}

// A handler behind the middleware answers with its own error.
func TestTheErrorOfTheHandlerIsHandedOn(t *testing.T) {
	app := aemeath.New()
	app.Use(jwt.Middleware(jwt.Config{SecretKey: kept}))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { return aemeath.Conflict("taken") })
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer "+issue(t, "HS256", []byte(kept), ""))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "taken") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	for _, h := range []string{"Bearer", "Bearer ", "", "Basic abc", "Bearer  "} {
		if got := call(build(jwt.Config{SecretKey: kept}), h); got.Code != 401 || strings.Contains(got.Body.String(), "taken") {
			t.Errorf("Authorization %q: %d", h, got.Code)
		}
	}
}

// A leeway below zero would refuse tokens that are still good.
func TestALeewayBelowZeroIsNone(t *testing.T) {
	tok := sign(t, kept, gojwt.MapClaims{"sub": "1", "exp": time.Now().Add(20 * time.Second).Unix()}, gojwt.SigningMethodHS256)
	if n := status(build(jwt.Config{SecretKey: kept, Leeway: -time.Hour}), tok); n != 200 {
		t.Errorf("status %d", n)
	}
	old := sign(t, kept, gojwt.MapClaims{"sub": "1", "exp": time.Now().Add(-20 * time.Second).Unix()}, gojwt.SigningMethodHS256)
	for leeway, want := range map[time.Duration]int{0: 401, time.Minute: 200} {
		if n := status(build(jwt.Config{SecretKey: kept, Leeway: leeway}), old); n != want {
			t.Errorf("20 s too old with a leeway of %v: %d, want %d", leeway, n, want)
		}
	}
}

func TestIssuerIsOnlyCheckedWhenSet(t *testing.T) {
	other := sign(t, kept, gojwt.MapClaims{"sub": "1", "iss": "b", "exp": time.Now().Add(time.Minute).Unix()}, gojwt.SigningMethodHS256)
	for iss, want := range map[string]int{"": 200, "a": 401, "b": 200} {
		if n := status(build(jwt.Config{SecretKey: kept, Issuer: iss}), other); n != want {
			t.Errorf("Issuer %q: %d, want %d", iss, n, want)
		}
	}
}

// Broken keys in the set are left out and end nothing: a coordinate longer
// than the curve has room for would panic in a goroutine, so in the server.
func TestBrokenKeysInASetDoNotEndTheServer(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rk, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	with := func(kid, field, value string) map[string]any {
		k := ecJWK(kid, &key.PublicKey)
		k[field] = value
		return k
	}
	long := strings.Repeat("A", 200)
	p := newProvider(t, with("x", "x", long), with("y", "y", long), with("xx", "x", "!"), with("yy", "y", "!"),
		rsaJWK("n", &rk.PublicKey, map[string]any{"n": "!"}), rsaJWK("e", &rk.PublicKey, map[string]any{"e": "!"}), ecJWK("good", &key.PublicKey))
	app := build(jwt.Config{JWKSURL: p.srv.URL})
	for kid, want := range map[string]int{"good": 200, "x": 401, "y": 401, "xx": 401, "yy": 401} {
		if n := status(app, issue(t, "ES256", key, kid)); n != want {
			t.Errorf("kid %s: %d, want %d", kid, n, want)
		}
	}
	for _, kid := range []string{"n", "e"} {
		if n := status(app, issue(t, "RS256", rk, kid)); n != 401 {
			t.Errorf("kid %s: %d", kid, n)
		}
	}
}

// Two keys under one kid, for two algorithms: a token without a kid fits
// neither for sure.
func TestATokenWithoutAKidAndTwoKeys(t *testing.T) {
	a, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	b, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	other := ecJWK("k", &b.PublicKey)
	other["crv"] = "P-384"
	app := build(jwt.Config{JWKSURL: newProvider(t, ecJWK("k", &a.PublicKey), other).srv.URL})
	for kid, want := range map[string]int{"k": 200, "": 401} {
		if n := status(app, issue(t, "ES256", a, kid)); n != want {
			t.Errorf("kid %q: %d, want %d", kid, n, want)
		}
	}
}

// Each fetch gives its connection back; with a leak the provider would see a
// new one each time.
func TestTheKeyFetchesShareAConnection(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	p := newProvider(t, ecJWK("k", &key.PublicKey))
	var conns atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { p.srv.Config.Handler.ServeHTTP(w, r) }))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			conns.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()
	hc := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
	for range 5 {
		set, err := jwt.NewJWKS(srv.URL, jwt.WithJWKSHTTPClient(hc))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := set.Key(t.Context(), "k"); err != nil {
			t.Fatal(err)
		}
	}
	if n := conns.Load(); n != 1 {
		t.Errorf("%d connections for 5 fetches", n)
	}
}
