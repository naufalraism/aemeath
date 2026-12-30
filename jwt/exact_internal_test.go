package jwt

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"

	"github.com/naufalraism/aemeath"
)

// provider is a JWKS endpoint without a network.
type provider struct {
	asked, closed atomic.Int32
	left          atomic.Int64 // what the context of the last request allowed
	broken        atomic.Bool
	hold          chan struct{} // when set, an answer waits for it
}

func (p *provider) Close() error { p.closed.Add(1); return nil }

func (p *provider) RoundTrip(r *http.Request) (*http.Response, error) {
	p.asked.Add(1)
	if at, ok := r.Context().Deadline(); ok {
		p.left.Store(int64(time.Until(at)))
	}
	if p.hold != nil {
		<-p.hold
	}
	if p.broken.Load() {
		return nil, errors.New("down")
	}
	n := base64.RawURLEncoding.EncodeToString(append([]byte{0x80}, make([]byte, 255)...))
	return &http.Response{StatusCode: 200, Body: struct {
		io.Reader
		io.Closer
	}{strings.NewReader(`{"keys":[{"kty":"RSA","kid":"a","n":"` + n + `","e":"AQAB","alg":"RS256"}]}`), p}}, nil
}

func provided(t *testing.T, opts ...JWKSOption) (*JWKS, *provider) {
	t.Helper()
	p := &provider{}
	j, err := NewJWKS("https://provider.example/keys", append([]JWKSOption{WithJWKSHTTPClient(&http.Client{Transport: p, Timeout: 30 * time.Second})}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return j, p
}

func TestWhenTheKeysAreFetched(t *testing.T) {
	now := time.Now()
	j, p := provided(t, WithJWKSTTL(time.Hour), WithJWKSMinRefresh(time.Minute))
	j.now = func() time.Time { return now }
	ask := func(kid string, wantErr error, asked int32) {
		t.Helper()
		if _, _, err := j.Key(t.Context(), kid); !errors.Is(err, wantErr) || p.asked.Load() != asked {
			t.Errorf("%v, %d fetches, want %v and %d", err, p.asked.Load(), wantErr, asked)
		}
	}
	ask("a", nil, 1)
	if j.slow || p.closed.Load() != 1 || time.Duration(p.left.Load()) < 20*time.Second {
		t.Errorf("slow %v, closed %d, %v left", j.slow, p.closed.Load(), time.Duration(p.left.Load()))
	}
	ask("a", nil, 1)
	ask("b", ErrKeyNotFound, 1) // not again so soon
	now = now.Add(time.Minute - 1)
	ask("b", ErrKeyNotFound, 1)
	now = now.Add(1)
	ask("b", ErrKeyNotFound, 2)
	now = now.Add(time.Hour - 1)
	ask("a", nil, 2)
	now = now.Add(1)
	ask("a", nil, 3)

	// Keys that are there stay when the provider is down, and an unknown one
	// is unknown, not a failure.
	p.broken.Store(true)
	now = now.Add(time.Minute)
	ask("b", ErrKeyNotFound, 4)
	now = now.Add(time.Hour)
	if _, _, err := j.Key(t.Context(), "a"); err != nil {
		t.Errorf("a known key: %v", err)
	}
}

func TestOneFetchForAllWhoWait(t *testing.T) {
	j, p := provided(t, WithJWKSMinRefresh(0))
	p.hold = make(chan struct{})
	const n = 5
	got := make(chan error, n)
	for range n {
		go func() { _, _, err := j.Key(context.WithoutCancel(t.Context()), "a"); got <- err }()
	}
	for p.asked.Load() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if p.asked.Load() != 1 {
		t.Errorf("%d fetches at once", p.asked.Load())
	}
	close(p.hold)
	for range n {
		if err := <-got; err != nil {
			t.Error(err)
		}
	}
}

// A provider that does not answer costs one login a second, not each.
func TestOnlyTheFirstWaitsForASlowProvider(t *testing.T) {
	now := time.Now()
	j, p := provided(t, WithJWKSTTL(time.Hour))
	j.now = func() time.Time { return now }
	if _, _, err := j.Key(t.Context(), "a"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	p.hold = make(chan struct{})
	defer close(p.hold)
	for i := range 3 {
		start := time.Now()
		if _, _, err := j.Key(t.Context(), "a"); err != nil {
			t.Error(err)
		}
		if took := time.Since(start); (took > stalePatience/2) != (i == 0) {
			t.Errorf("request %d waited %v", i, took)
		}
	}
}

// An answer that was cut off is no key set, whatever is left of it.
func TestAKeySetThatWasCutOff(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := base64.RawURLEncoding.EncodeToString(append([]byte{0x80}, make([]byte, 255)...))
		w.Header().Set("Content-Length", "5000")
		_, _ = io.WriteString(w, `{"keys":[{"kty":"RSA","kid":"a","n":"`+n+`","e":"AQAB"}]}`)
	}))
	defer srv.Close()
	j, err := NewJWKS(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if keys, err := j.download(t.Context()); err == nil {
		t.Errorf("%d keys", len(keys))
	}
}

func TestWhatATokenIsRefusedFor(t *testing.T) {
	secret := strings.Repeat("s", 32)
	sign := func(header, claims map[string]any) string {
		tok := gojwt.NewWithClaims(gojwt.SigningMethodHS256, gojwt.MapClaims(claims))
		for k, v := range header {
			tok.Header[k] = v
		}
		s, err := tok.SignedString([]byte(secret))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	exp := time.Now().Add(time.Hour).Unix()
	v := NewVerifier(Config{SecretKey: secret})
	if _, err := v.Verify(sign(nil, map[string]any{"exp": exp, "iss": "anyone", "aud": "any"})); err != nil {
		t.Errorf("an issuer nobody asked about: %v", err)
	}
	if _, err := v.Verify(sign(map[string]any{"crit": []string{"b64"}}, map[string]any{"exp": exp})); err == nil || !strings.Contains(err.Error(), "critical") {
		t.Errorf("crit: %v", err)
	}
	if c, err := v.Verify(sign(nil, map[string]any{"exp": exp, "big": rawNumber("1e999")})); err == nil {
		t.Errorf("a number that is none: %v", c)
	}
	late := Config{SecretKey: secret, Leeway: -time.Hour} // as none
	if _, err := NewVerifier(late).Verify(sign(nil, map[string]any{"exp": time.Now().Add(time.Minute).Unix()})); err != nil {
		t.Errorf("a negative leeway: %v", err)
	}

	j, _ := provided(t)
	jv := NewVerifier(Config{JWKS: j})
	rs := func(alg, kid string) string {
		head := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"` + alg + `","kid":"` + kid + `"}`))
		return head + "." + base64.RawURLEncoding.EncodeToString([]byte(`{"exp":99999999999}`)) + ".AAAA"
	}
	if _, err := jv.Verify(rs("RS256", "nobody")); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("an unknown key: %v", err)
	}
	if _, err := jv.Verify(rs("RS512", "a")); err == nil || !strings.Contains(err.Error(), "restricted to RS256") {
		t.Errorf("another algorithm: %v", err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("two sources of keys")
			}
		}()
		NewVerifier(Config{SecretKey: secret, JWKS: j})
	}()
}

type rawNumber string

func (n rawNumber) MarshalJSON() ([]byte, error) { return []byte(n), nil }

func TestWhatTheMiddlewareSays(t *testing.T) {
	var log bytes.Buffer
	j, p := provided(t, WithJWKSMinRefresh(0))
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
	app.Use(Middleware(Config{JWKS: j}))
	app.Handle("GET", "/", func(*aemeath.Ctx) error { return nil })
	ask := func(auth, want string) {
		t.Helper()
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		if app.ServeHTTP(w, r); w.Code != 401 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%q: %d %s", auth, w.Code, w.Body)
		}
	}
	ask("Bearer", "missing token")
	ask("Bearer ", "missing token")
	head := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"b"}`))
	ask("Bearer "+head+".e30.AAAA", "invalid or expired")
	if log.Len() > 0 {
		t.Errorf("logged %s", log.String())
	}
	p.broken.Store(true)
	ask("Bearer "+head+".e30.AAAA", "invalid or expired")
	if !strings.Contains(log.String(), "could not be fetched") {
		t.Errorf("a provider that is down: %q", log.String())
	}
}
