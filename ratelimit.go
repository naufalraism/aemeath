package aemeath

import (
	"math"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

type visitor struct {
	windowStart time.Time
	count       int
}

type rateLimiter struct {
	mu         sync.Mutex
	visitors   map[string]*visitor
	limit      int
	window     time.Duration
	lastSweep  time.Time
	maxClients int
	overflow   visitor // shared by new clients while visitors is full
	warned     bool    // the "full" warning was logged
}

// DefaultRateLimitMaxClients is how many clients a RateLimiter tracks one by
// one unless RateLimitMaxClients says otherwise: about 10 MB of memory.
const DefaultRateLimitMaxClients = 100_000

// RateLimitOption configures RateLimiter.
type RateLimitOption func(*rateLimiter)

// RateLimitMaxClients caps how many clients RateLimiter tracks one by one in
// a window (default DefaultRateLimitMaxClients). Without a cap, a flood from
// many addresses (an IPv4 botnet, or IPv6 clients spread over many /64s)
// grows memory without bound and slows the periodic sweep. While the cap is
// reached, new clients share one bucket that allows limit × 100 requests per
// window in all; clients already tracked keep their own limit. Raise it when
// more distinct clients than that legitimately visit within one window.
func RateLimitMaxClients(n int) RateLimitOption {
	if n <= 0 {
		panic("aemeath: RateLimitMaxClients requires n > 0")
	}
	return func(rl *rateLimiter) { rl.maxClients = n }
}

func newRateLimiter(limit int, window time.Duration, opts []RateLimitOption) *rateLimiter {
	rl := &rateLimiter{
		visitors:   make(map[string]*visitor),
		limit:      limit,
		window:     window,
		maxClients: DefaultRateLimitMaxClients,
	}
	for _, o := range opts {
		o(rl)
	}
	return rl
}

// allow records a request for key and reports whether it is within the limit.
// When it is not, the returned duration says how long until the window resets.
func (rl *rateLimiter) allow(key string, now time.Time) (ok bool, retry time.Duration) {
	ok, retry, _ = rl.allowFull(key, now)
	return ok, retry
}

// allowFull is allow that also reports, once, that the limiter is full and
// key went to the shared overflow bucket, so the caller can log it.
func (rl *rateLimiter) allowFull(key string, now time.Time) (ok bool, retry time.Duration, firstFull bool) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	// Drop expired entries at most once per window; no background goroutine needed.
	if now.Sub(rl.lastSweep) >= rl.window {
		for k, v := range rl.visitors {
			if now.Sub(v.windowStart) >= rl.window {
				delete(rl.visitors, k)
			}
		}
		rl.lastSweep = now
	}

	if _, tracked := rl.visitors[key]; !tracked && len(rl.visitors) >= rl.maxClients {
		firstFull = !rl.warned
		rl.warned = true
		ok, retry = rl.count(&rl.overflow, hundredfold(rl.limit), now)
		return ok, retry, firstFull
	}
	ok, retry = rl.count(rl.visitor(key), rl.limit, now)
	return ok, retry, false
}

// visitor returns the count of key, a new one if needed. The caller holds rl.mu.
func (rl *rateLimiter) visitor(key string) *visitor {
	v, ok := rl.visitors[key]
	if !ok {
		v = &visitor{}
		rl.visitors[key] = v
	}
	return v
}

// networkOpen reports whether the clients of a network may send another
// request together, without counting one.
func (rl *rateLimiter) networkOpen(key string, now time.Time) (ok bool, retry time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	v, tracked := rl.visitors[key]
	if !tracked || v.count < hundredfold(rl.limit) {
		return true, 0
	}
	retry = rl.window - now.Sub(v.windowStart)
	return retry <= 0, retry
}

// countNetwork counts a request that was let through for the network the
// client is in. While the limiter is full, new networks are not counted:
// their clients share the overflow bucket already.
func (rl *rateLimiter) countNetwork(key string, now time.Time) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if _, tracked := rl.visitors[key]; tracked || len(rl.visitors) < rl.maxClients {
		rl.count(rl.visitor(key), hundredfold(rl.limit), now)
	}
}

// hundredfold is what an IPv6 /48, or all the clients in the overflow bucket,
// may send together. A limit of math.MaxInt ("no limit") stays one: times 100
// it was negative, and refused the second request of every IPv6 client.
func hundredfold(limit int) int { return min(limit, math.MaxInt/networkClients) * networkClients }

// networkClients is how many clients' worth of requests an IPv6 /48 may send.
const networkClients = 100

// count adds a request to v, starting a new window when the last one ended.
func (rl *rateLimiter) count(v *visitor, limit int, now time.Time) (bool, time.Duration) {
	if now.Sub(v.windowStart) >= rl.window { // a new visitor has the zero time
		v.windowStart, v.count = now, 1
		return true, 0
	}
	if v.count >= limit {
		return false, rl.window - now.Sub(v.windowStart)
	}
	v.count++
	return true, 0
}

// RateLimiter limits each client IP to `limit` requests per `window`
// (fixed window, anchored at the client's first request in the window).
// IPv6 clients are grouped by /64, the block one subscriber or machine gets,
// because a single client can use any of its 2^64 addresses. All clients of
// one /48 together may send limit × 100 requests: companies and tunnel
// providers' customers get a whole /48, which is 65,536 clients otherwise.
//
// The client IP is taken from the connection (RemoteAddr). Behind a reverse
// proxy every request shares the proxy's address: install RealIP before this
// middleware so the limit applies to each client.
//
// At most DefaultRateLimitMaxClients clients are tracked one by one (see
// RateLimitMaxClients); the first time that cap is reached, a warning is
// logged. The counts live in this process: each instance of a scaled-out app
// limits on its own.
func RateLimiter(limit int, window time.Duration, opts ...RateLimitOption) Middleware {
	if limit <= 0 || window <= 0 {
		panic("aemeath: RateLimiter requires limit > 0 and window > 0")
	}
	rl := newRateLimiter(limit, window, opts)

	return func(next HandlerFunc) HandlerFunc {
		return func(c *Ctx) error {
			now := time.Now()
			key, network := clientKeys(c.R.RemoteAddr)
			ok, retry, firstFull := true, time.Duration(0), false
			if network != "" {
				// Asked first, so that a network over its limit cannot fill the
				// limiter with new clients.
				ok, retry = rl.networkOpen(network, now)
			}
			if ok {
				ok, retry, firstFull = rl.allowFull(key, now)
			}
			if ok && network != "" {
				rl.countNetwork(network, now)
			}
			if firstFull {
				c.Logger().Warn("aemeath: RateLimiter is tracking its maximum number of clients; new clients now share one bucket (raise RateLimitMaxClients if this is normal traffic)", "max_clients", rl.maxClients)
			}
			if !ok {
				c.W.Header().Set("Retry-After", strconv.FormatInt(wholeSeconds(retry), 10))
				return TooManyRequests("too many requests, please try again later")
			}
			return next(c)
		}
	}
}

// wholeSeconds is d, which is not 0, in seconds, rounded up without a sum that
// can overflow.
func wholeSeconds(d time.Duration) int64 { return int64((d-1)/time.Second) + 1 }

// clientKeys turns a RemoteAddr into the rate-limit keys of the client: the
// IPv4 address, or the /64 prefix of an IPv6 address (the port changes on
// every connection), and for IPv6 the /48 it is in.
func clientKeys(remoteAddr string) (client, network string) {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return host, ""
	}
	a = a.Unmap()
	if a.Is6() {
		p, _ := a.Prefix(64)
		n, _ := a.Prefix(48)
		return p.String(), n.String()
	}
	return a.String(), ""
}
