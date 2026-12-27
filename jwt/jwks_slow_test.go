package jwt_test

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/naufalraism/aemeath/jwt"
)

// While the provider hangs, a token whose key is in the cache is checked with
// it. Every request waited for the provider, up to 10 seconds in each 30.
func TestASlowProviderDoesNotHoldUpKnownKeys(t *testing.T) {
	var fetches atomic.Int32
	var hang atomic.Bool
	release := make(chan struct{})
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"keys": []any{rsaJWK("k", &key.PublicKey, nil)}})
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetches.Add(1)
		if hang.Load() {
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		_, _ = w.Write(body)
	}))
	defer idp.Close()
	set, err := jwt.NewJWKS(idp.URL, jwt.WithJWKSTTL(50*time.Millisecond), jwt.WithJWKSMinRefresh(time.Millisecond), jwt.WithJWKSHTTPClient(&http.Client{Timeout: 3 * time.Second}))
	if err != nil {
		t.Fatal(err)
	}
	get := func(kid string) (time.Duration, error) {
		start := time.Now()
		_, _, err := set.Key(t.Context(), kid)
		return time.Since(start), err
	}
	if _, err := get("k"); err != nil {
		t.Fatal(err)
	}
	hang.Store(true)
	time.Sleep(60 * time.Millisecond)

	// The first request after the cache went stale gives the provider a
	// moment: a key it took back must not live on for nothing.
	if took, err := get("k"); err != nil || took > 2*time.Second || took < 500*time.Millisecond {
		t.Errorf("the first request: %v, %v", took, err)
	}
	time.Sleep(3 * time.Second) // that fetch fails
	for range 3 {
		if took, err := get("k"); err != nil || took > 100*time.Millisecond {
			t.Errorf("after a failed fetch: %v, %v", took, err)
		}
	}
	// A key that is not known has to wait for the answer.
	close(release)
	if _, err := get("other"); err != jwt.ErrKeyNotFound {
		t.Errorf("unknown key: %v", err)
	}
	if n := fetches.Load(); n < 3 {
		t.Errorf("%d fetches: the keys are no longer refreshed", n)
	}
	// Back to normal: a key the provider took back is refused at once.
	hang.Store(false)
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	body, _ = json.Marshal(map[string]any{"keys": []any{rsaJWK("new", &other.PublicKey, nil)}})
	time.Sleep(60 * time.Millisecond)
	if _, err := get("k"); err != jwt.ErrKeyNotFound {
		t.Errorf("a key taken back: %v", err)
	}
}
