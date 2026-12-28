package jwt

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/naufalraism/aemeath/internal/tlsonly"
)

// minRSABits is the smallest RSA key accepted: shorter keys can be factored.
const minRSABits = 2048

// ErrKeyNotFound means no key with the requested id is published by the JWKS endpoint.
var ErrKeyNotFound = errors.New("jwt: no matching key in the JWKS")

// JWKS fetches and caches the public keys a provider publishes (a "JSON Web Key
// Set"), so tokens signed by it can be verified. Keys are cached for a while, a
// key id that is not known triggers a refresh (providers rotate keys), and
// refreshes are rate limited so a stream of bogus tokens cannot make the server
// hammer the provider. If a refresh fails or takes long, the cached keys keep working.
type JWKS struct {
	url        string
	client     *http.Client
	ttl        time.Duration
	minRefresh time.Duration
	now        func() time.Time

	mu          sync.Mutex
	keys        map[string][]jwk // by kid; "" holds the keys without one
	fetched     time.Time
	lastAttempt time.Time
	lastErr     error         // result of the last fetch, returned while no key was ever loaded
	inflight    chan struct{} // non-nil while a fetch runs; closed when it ends
	unreported  error         // a failed fetch Middleware has not logged yet
	slow        bool          // the last fetch failed or takes long: known keys do not wait for it
}

type jwk struct {
	key crypto.PublicKey
	alg string
}

// JWKSOption configures NewJWKS.
type JWKSOption func(*JWKS)

// WithJWKSTTL sets how long keys are cached (default 15 minutes).
func WithJWKSTTL(d time.Duration) JWKSOption { return func(j *JWKS) { j.ttl = d } }

// WithJWKSMinRefresh sets the shortest time between two fetches (default 30 seconds).
func WithJWKSMinRefresh(d time.Duration) JWKSOption { return func(j *JWKS) { j.minRefresh = d } }

// WithJWKSHTTPClient replaces the HTTP client (default: a 10 second timeout).
func WithJWKSHTTPClient(c *http.Client) JWKSOption { return func(j *JWKS) { j.client = c } }

// NewJWKS prepares a key set for the given URL. It must be https, except for
// localhost (tests and local development), and a redirect from https to http
// is refused. Keys are fetched on first use.
func NewJWKS(rawURL string, opts ...JWKSOption) (*JWKS, error) {
	if err := tlsonly.CheckURL(rawURL); err != nil {
		return nil, fmt.Errorf("jwt: the JWKS: %w", err)
	}
	j := &JWKS{
		url:        rawURL,
		client:     &http.Client{Timeout: 10 * time.Second},
		ttl:        15 * time.Minute,
		minRefresh: 30 * time.Second,
		now:        time.Now,
	}
	for _, o := range opts {
		o(j)
	}
	j.client = tlsonly.Client(j.client)
	return j, nil
}

// Key returns the public key with the given id, and the algorithm the key is
// restricted to ("" when the provider does not say). An empty kid is accepted
// only when the provider publishes one key, or one without an id. Of several keys with the
// same id it returns the first; Middleware and Verifier try them all.
//
// At most one fetch runs at a time and the lock is not held during it, so a
// slow provider never makes other requests wait in line. Fetches happen at
// most once per minRefresh, also while no key could ever be loaded (a
// provider that is down then costs one request per minRefresh, not one per
// incoming token).
func (j *JWKS) Key(ctx context.Context, kid string) (crypto.PublicKey, string, error) {
	keys, err := j.candidates(ctx, kid)
	if err != nil {
		return nil, "", err
	}
	if kid == "" && len(keys) > 1 {
		return nil, "", ErrKeyNotFound
	}
	return keys[0].key, keys[0].alg, nil
}

// candidates returns the keys a token with this kid may be signed with, at
// least one.
func (j *JWKS) candidates(ctx context.Context, kid string) ([]jwk, error) {
	j.mu.Lock()
	if j.fresh() {
		if keys := j.lookup(kid); keys != nil {
			j.mu.Unlock()
			return keys, nil
		}
	}
	// Unknown key or stale cache: refresh, but not more often than minRefresh,
	// and with one fetch for all the requests that wait.
	if j.inflight == nil && (j.lastAttempt.IsZero() || j.now().Sub(j.lastAttempt) >= j.minRefresh) {
		j.refresh(ctx)
	}
	if done := j.inflight; done != nil {
		var enough <-chan time.Time // nil: until the fetch ends
		if j.lookup(kid) != nil {
			// The key is there, only old. The provider gets a moment, so that
			// a key it took back is not used again; one that does not answer
			// must not stop the logins it has nothing to do with.
			patience := stalePatience
			if j.slow {
				patience = 0
			}
			timer := time.NewTimer(patience)
			defer timer.Stop()
			enough = timer.C
		}
		j.mu.Unlock()
		late := false
		select {
		case <-done:
		case <-enough:
			late = true
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		j.mu.Lock()
		if late && j.inflight == done {
			j.slow = true
		}
	}
	defer j.mu.Unlock()
	if keys := j.lookup(kid); keys != nil {
		return keys, nil
	}
	if j.keys == nil && j.lastErr != nil {
		return nil, j.lastErr
	}
	return nil, ErrKeyNotFound
}

// stalePatience is how long a request with a known key waits for the provider
// to confirm it, once the cache is older than its ttl.
const stalePatience = time.Second

// refresh starts a fetch. The caller holds j.mu.
//
// The fetch is shared with every request that arrives while it runs, so it
// must not end when the request that started it goes away: it runs detached
// from that request's cancellation, bounded by the HTTP client's timeout (10
// seconds when the client has none).
func (j *JWKS) refresh(ctx context.Context) {
	j.lastAttempt = j.now()
	done := make(chan struct{})
	j.inflight = done
	limit := j.client.Timeout
	if limit <= 0 {
		limit = 10 * time.Second
	}
	go func() {
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
		defer cancel()
		keys, err := j.download(fctx) // network: without the lock

		j.mu.Lock()
		if err == nil {
			j.keys, j.fetched = keys, j.now()
		}
		j.lastErr, j.unreported = err, err
		j.slow = err != nil
		j.inflight = nil
		j.mu.Unlock()
		close(done)
	}()
}

// takeFailure returns the error of a failed fetch once. Fetches happen at most
// once per minRefresh, so a provider that is down makes that many log lines,
// not one per request.
func (j *JWKS) takeFailure() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	err := j.unreported
	j.unreported = nil
	return err
}

func (j *JWKS) fresh() bool { return j.keys != nil && j.now().Sub(j.fetched) < j.ttl }

// lookup returns the keys for kid, or nil. A token without a kid may be signed
// with the only key there is, or with one published without a kid.
func (j *JWKS) lookup(kid string) []jwk {
	if kid == "" && len(j.keys) == 1 {
		for _, keys := range j.keys {
			if len(keys) == 1 {
				return keys
			}
		}
	}
	return j.keys[kid]
}

type jwkJSON struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

// download fetches and parses the key set. It does not touch j.
func (j *JWKS) download(ctx context.Context) (_ map[string][]jwk, err error) {
	// It runs on a goroutine of its own, where a panic, such as one in the
	// app's http.RoundTripper, ends the whole server.
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("jwt: fetching the JWKS panicked: %v", p)
		}
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, j.url, nil)
	if err != nil {
		return nil, err
	}
	res, err := j.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("jwt: fetching the JWKS: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jwt: the JWKS endpoint answered %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var set struct {
		Keys []jwkJSON `json:"keys"`
	}
	if err := json.Unmarshal(body, &set); err != nil {
		return nil, fmt.Errorf("jwt: the JWKS is not valid JSON: %w", err)
	}
	keys := make(map[string][]jwk, len(set.Keys))
	for _, raw := range set.Keys {
		if raw.Use != "" && raw.Use != "sig" {
			continue // an encryption key
		}
		key, err := raw.publicKey()
		if err != nil {
			continue // unsupported or unsafe keys are skipped, never trusted
		}
		keys[raw.Kid] = append(keys[raw.Kid], jwk{key: key, alg: raw.Alg})
	}
	if len(keys) == 0 {
		return nil, errors.New("jwt: the JWKS has no usable signing key")
	}
	return keys, nil
}

func b64(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }

func (k jwkJSON) publicKey() (crypto.PublicKey, error) {
	switch k.Kty {
	case "RSA":
		n, err := b64(k.N)
		if err != nil {
			return nil, err
		}
		e, err := b64(k.E)
		if err != nil {
			return nil, err
		}
		pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		if pub.N.BitLen() < minRSABits || pub.E < 3 {
			return nil, errors.New("weak RSA key")
		}
		return pub, nil
	case "EC":
		var curve elliptic.Curve
		switch k.Crv {
		case "P-256":
			curve = elliptic.P256()
		case "P-384":
			curve = elliptic.P384()
		case "P-521":
			curve = elliptic.P521()
		default:
			return nil, errors.New("unsupported curve")
		}
		x, err := b64(k.X)
		if err != nil {
			return nil, err
		}
		y, err := b64(k.Y)
		if err != nil {
			return nil, err
		}
		size := (curve.Params().BitSize + 7) / 8
		if len(x) > size || len(y) > size {
			return nil, errors.New("bad coordinate length")
		}
		point := make([]byte, 1+2*size)
		point[0] = 4
		copy(point[1+size-len(x):1+size], x)
		copy(point[1+2*size-len(y):], y)
		return ecdsa.ParseUncompressedPublicKey(curve, point) // also checks that the point is on the curve
	case "OKP":
		if k.Crv != "Ed25519" {
			return nil, errors.New("unsupported curve")
		}
		x, err := b64(k.X)
		if err != nil || len(x) != ed25519.PublicKeySize {
			return nil, errors.New("bad Ed25519 key")
		}
		return ed25519.PublicKey(x), nil
	}
	return nil, errors.New("unsupported key type")
}
