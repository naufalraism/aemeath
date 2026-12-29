// Package session provides server-side sessions with an opaque random id in a cookie.
//
// The cookie carries only the id; data never leaves the server. Unknown ids are
// never adopted (no session fixation), and Renew rotates the id at login.
package session

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/internal/errheaders"
	"github.com/naufalraism/aemeath/internal/exactjson"
	"github.com/naufalraism/aemeath/internal/flush"
	"github.com/naufalraism/aemeath/internal/freshlogin"
)

// Store persists session data by id.
//
// A store that keeps the data as JSON should decode it with
// json.Decoder.UseNumber: a float64 changes whole numbers over 2^53, so a user
// id that large would be read as another user's. The stores of this module
// return an int64 for those.
type Store interface {
	Load(ctx context.Context, id string) (map[string]any, bool, error)
	Save(ctx context.Context, id string, data map[string]any, ttl time.Duration) error
	Delete(ctx context.Context, id string) error
}

// Updater is an optional Store method. When the store has it, the session
// middleware saves the changes of a session it loaded with Update, so that
// a logout or Renew landing between its reload and its save cannot be undone:
// without it the session comes back, and an old cookie works again.
// MemoryStore and cache.SessionStore implement it.
type Updater interface {
	// Update stores data under id like Save, but only if id is still
	// stored (not deleted and not expired), checked and written in one
	// step. It reports whether it stored anything.
	Update(ctx context.Context, id string, data map[string]any, ttl time.Duration) (bool, error)
}

// Modifier is an optional Store method, stronger than Updater: when the store
// has it, the changes of a request go into the stored session in one step, so
// requests of one session that finish together never undo each other's
// changes. Without it a key that one request deletes (a role, a login) can
// come back with the save of another that read the session just before.
// MemoryStore and cache.SessionStore implement it.
type Modifier interface {
	// Modify calls change with the data stored under id and stores the
	// result, only if id is still stored, and with nothing of others in
	// between. It reports whether it stored anything. It may call change
	// more than once, each time with fresh data.
	Modify(ctx context.Context, id string, change func(data map[string]any), ttl time.Duration) (bool, error)
}

// Config configures Middleware.
type Config struct {
	Store Store
	// CookieName defaults to "__Host-aemeath_session" when the cookie can
	// carry that prefix (Secure, Path "/", no Domain) and to
	// "aemeath_session" otherwise (Insecure, a Domain or another Path). A
	// browser refuses a __Host- cookie set by another subdomain or over plain
	// http, so nobody can plant a session id in it (session fixation).
	CookieName string
	TTL        time.Duration // default 24h
	Sliding    bool          // extend the TTL on every request
	Insecure   bool          // allow the cookie over plain HTTP (development only)
	SameSite   http.SameSite // default Lax
	Path       string        // default "/"
	Domain     string

	// TrustedOrigins are other origins allowed to send POST, PUT, PATCH and
	// DELETE requests with the session cookie, such as a front end on
	// another subdomain: "https://app.example.com". The middleware refuses
	// other cross-origin writes with 403 (see Middleware).
	TrustedOrigins []string
	// AllowCrossOrigin turns that check off. Only for an application that
	// protects every write in another way.
	AllowCrossOrigin bool
}

// Session is the per-request session.
type Session struct {
	cfg     Config
	id      string
	data    map[string]any
	loaded  bool // a stored session was found for the request's id
	dirty   bool
	destroy bool
	renewed bool
	ttl     time.Duration // ExpireIn: the lifetime of this save, instead of Config.TTL
	full    *fullLog      // shared by the requests of one Middleware
	// changes are the keys this request set or deleted. A loaded session is
	// saved as these changes applied to what the store holds at the end of
	// the request, so overlapping requests of one visitor do not erase each
	// other's keys.
	changes map[string]change
	mu      sync.Mutex
}

// change is one key set (value) or deleted (deleted) by the request.
type change struct {
	value   any
	deleted bool
}

func (s *Session) record(key string, c change) {
	if s.changes == nil {
		s.changes = map[string]change{}
	}
	s.changes[key] = c
}

const stateKey = "aemeath.session"

// cookieKey is the session key that holds the name of the cookie the session
// was made for. Two apps that share a store, such as a shop and its back
// office, each have their own cookie: without this, a customer's id sent in
// the cookie of the back office was a login there.
const cookieKey = internalPrefix + "cookie"

// internalPrefix marks session keys owned by the framework (csrf, oidc).
const internalPrefix = "aemeath."

func newID() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("session: crypto/rand failed: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b) // 43 chars
}

func validID(s string) bool { return len(s) == 43 }

// Middleware loads the session before the handler and persists it when the
// response starts, so its cookie can go with the headers; changes made after
// that are not saved (see Session.Set).
//
// Cookies are sent with requests that a hostile page triggers, so the
// middleware refuses cross-origin writes (POST, PUT, PATCH, DELETE) with
// 403, using net/http.CrossOriginProtection: the browser's Sec-Fetch-Site
// header, or the Origin header on browsers that do not send it. Pages of the
// same origin, reads, and clients that are not browsers (curl, mobile apps,
// webhooks) are not affected. List a front end on another origin in
// Config.TrustedOrigins. csrf.Middleware adds a token check on top.
func Middleware(cfg Config) aemeath.Middleware {
	if cfg.Store == nil {
		panic("session: Config.Store is required")
	}
	crossOrigin := http.NewCrossOriginProtection()
	for _, o := range cfg.TrustedOrigins {
		if err := crossOrigin.AddTrustedOrigin(o); err != nil {
			panic(fmt.Sprintf("session: Config.TrustedOrigins: %v", err))
		}
	}
	full := &fullLog{}
	hostOK := !cfg.Insecure && cfg.Domain == "" && (cfg.Path == "" || cfg.Path == "/")
	switch {
	case cfg.CookieName == "" && hostOK:
		cfg.CookieName = "__Host-aemeath_session"
	case cfg.CookieName == "":
		cfg.CookieName = "aemeath_session"
	case strings.HasPrefix(cfg.CookieName, "__Host-") && !hostOK:
		panic("session: Config.CookieName " + cfg.CookieName + ": a __Host- cookie must be Secure (no Insecure), with Path \"/\" and no Domain, or browsers drop it")
	case strings.HasPrefix(cfg.CookieName, "__Secure-") && cfg.Insecure:
		panic("session: Config.CookieName " + cfg.CookieName + ": a __Secure- cookie must be Secure (no Insecure), or browsers drop it")
	}
	if err := (&http.Cookie{Name: cfg.CookieName, Value: "x"}).Valid(); err != nil {
		// net/http leaves such a cookie out without a word: nobody could log in.
		panic(fmt.Sprintf("session: Config.CookieName %q is not a name for a cookie: %v", cfg.CookieName, err))
	}
	if cfg.TTL <= 0 {
		cfg.TTL = 24 * time.Hour
	}
	if cfg.SameSite == 0 {
		cfg.SameSite = http.SameSiteLaxMode
	}
	if cfg.Path == "" {
		cfg.Path = "/"
	}
	return func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error {
			if !cfg.AllowCrossOrigin {
				if err := crossOrigin.Check(c.R); err != nil {
					return aemeath.Forbidden("cross-origin request refused; a front end on another origin must be listed in session.Config.TrustedOrigins")
				}
			}
			s := &Session{cfg: cfg, data: map[string]any{}, full: full}
			if ck, err := c.R.Cookie(cfg.CookieName); err == nil && validID(ck.Value) {
				// A copy: the value is a part of the Cookie header, and a store
				// that keeps it would keep all of the header.
				id := strings.Clone(ck.Value)
				data, ok, err := cfg.Store.Load(c.Context(), id)
				if err != nil {
					return err
				}
				if made, _ := data[cookieKey].(string); made != "" && made != cfg.CookieName {
					ok = false // made for another app's cookie; "" is a session from before v0.32.0
				}
				if ok {
					ended, err := loggedOut(c.Context(), cfg.Store, data)
					if err != nil {
						return err
					}
					if ended {
						// Logged out from another device: the visitor starts afresh.
						if err := cfg.Store.Delete(c.Context(), id); err != nil {
							return err
						}
					} else {
						s.id, s.data, s.loaded = id, data, true
					}
				}
			}
			// An id we did not issue is never adopted: s.id stays empty.
			c.Set(stateKey, s)
			cw := &commitWriter{ResponseWriter: c.W, commit: func() error { return s.commit(c) }}
			c.W = cw
			err := next(c)
			if serr := cw.finish(); serr != nil && err == nil && !cw.started {
				// Nothing was sent yet: report the failure instead of answering
				// as if the session had been saved.
				return aemeath.NewError(http.StatusInternalServerError, "internal server error")
			}
			return err
		}
	}
}

// commitWriter persists the session just before headers are sent, so the
// cookie can be set. When saving fails, the response the handler meant to
// send (for example "logged in") is replaced by a 500, because the session it
// relies on does not exist.
type commitWriter struct {
	http.ResponseWriter
	commit  func() error
	done    bool
	err     error
	started bool // the response headers have been sent
	failed  bool // the 500 replaced the handler's response; drop its writes
}

func (w *commitWriter) finish() error {
	if !w.done {
		w.done = true
		w.err = w.commit()
	}
	return w.err
}

func (w *commitWriter) WriteHeader(code int) {
	if w.started {
		return
	}
	if code < 200 && code != http.StatusSwitchingProtocols || code > 999 { // above 999 net/http panics
		// An informational response (103 Early Hints): the real one, and the
		// session it carries, are still to come.
		w.ResponseWriter.WriteHeader(code)
		return
	}
	w.started = true
	if err := w.finish(); err != nil {
		w.failed = true
		h := w.Header()
		errheaders.Drop(h, http.StatusInternalServerError)
		h.Set("Content-Type", "application/json")
		w.ResponseWriter.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w.ResponseWriter).Encode(map[string]string{"error": "internal server error"})
		return
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *commitWriter) Write(b []byte) (int, error) {
	if !w.started {
		w.WriteHeader(http.StatusOK)
	}
	if w.failed {
		return len(b), nil
	}
	return w.ResponseWriter.Write(b)
}

func (w *commitWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *commitWriter) Flush() { _ = w.FlushError() }

func (w *commitWriter) FlushError() error {
	if !flush.Supported(w.ResponseWriter) {
		return http.ErrNotSupported
	}
	if !w.started {
		w.WriteHeader(http.StatusOK)
	}
	if w.failed {
		// The 500 goes out now, and a stream learns that nothing it sends
		// arrives: it went on, and its client waited for the end of it.
		_ = http.NewResponseController(w.ResponseWriter).Flush()
		return fmt.Errorf("session: the response was replaced by a 500: %w", w.err)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (s *Session) cookie(value string, maxAge int) *http.Cookie {
	// #nosec G124 -- Secure is on unless the developer sets Config.Insecure for plain-http localhost.
	return &http.Cookie{
		Name: s.cfg.CookieName, Value: value, Path: s.cfg.Path, Domain: s.cfg.Domain,
		MaxAge: maxAge, HttpOnly: true, Secure: !s.cfg.Insecure, SameSite: s.cfg.SameSite,
	}
}

func (s *Session) commit(c *aemeath.Ctx) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx := context.WithoutCancel(c.Context())
	if s.destroy {
		if s.id != "" {
			if err := s.cfg.Store.Delete(ctx, s.id); err != nil {
				c.Logger().Error("aemeath/session: deleting the session failed", "error", err)
				return err
			}
		}
		http.SetCookie(c.W, s.cookie("", -1))
		return nil
	}
	if !s.dirty && (!s.loaded || !s.cfg.Sliding) {
		return nil
	}
	ttl := s.cfg.TTL
	if s.ttl > 0 {
		ttl = s.ttl
	}
	if m, ok := s.cfg.Store.(Modifier); ok && s.loaded && !s.renewed {
		stored, err := m.Modify(ctx, s.id, func(data map[string]any) {
			s.applyChanges(data)
			s.data = data
		}, ttl)
		if err != nil {
			c.Logger().Error("aemeath/session: saving the session failed", "error", err)
			return err
		}
		if stored {
			http.SetCookie(c.W, s.cookie(s.id, int(ttl.Seconds())))
		}
		return nil // not stored: ended meanwhile (logout, Renew, expiry)
	}
	if s.loaded && !s.renewed {
		// Save on top of what is stored now, not of what this request loaded:
		// another request may have changed other keys meanwhile, or ended the
		// session (logout, Renew, expiry), which must not be undone.
		current, ok, err := s.cfg.Store.Load(ctx, s.id)
		if err != nil {
			c.Logger().Error("aemeath/session: reloading the session before saving failed", "error", err)
			return err
		}
		if !ok {
			return nil
		}
		merged := make(map[string]any, len(current)+len(s.changes))
		for k, v := range current {
			merged[k] = v
		}
		s.applyChanges(merged)
		s.data = merged
	}
	if s.id == "" {
		s.id = newID()
	}
	if u, ok := s.cfg.Store.(Updater); ok && s.loaded && !s.renewed {
		stored, err := u.Update(ctx, s.id, s.data, ttl)
		if err != nil {
			c.Logger().Error("aemeath/session: saving the session failed", "error", err)
			return err
		}
		if stored {
			http.SetCookie(c.W, s.cookie(s.id, int(ttl.Seconds())))
		}
		return nil // not stored: ended meanwhile (logout, Renew, expiry)
	}
	s.data[cookieKey] = s.cfg.CookieName
	if err := s.cfg.Store.Save(ctx, s.id, s.data, ttl); err != nil {
		if errors.Is(err, ErrStoreFull) {
			// A capacity limit, not a failure: the visitor gets no session
			// and the response stays as the handler wrote it. (Answering 500
			// made clients retry requests whose work was already done.)
			s.id = ""
			s.full.note(c.Logger())
			return nil
		}
		c.Logger().Error("aemeath/session: saving the session failed", "error", err)
		return err
	}
	http.SetCookie(c.W, s.cookie(s.id, int(ttl.Seconds())))
	return nil
}

// applyChanges applies what this request set and deleted to data. The caller
// holds s.mu.
func (s *Session) applyChanges(data map[string]any) {
	for k, c := range s.changes {
		if c.deleted {
			delete(data, k)
		} else {
			data[k] = c.value
		}
	}
}

// fullLog counts the visitors refused a session by a full store, so that a
// flood of them logs one line a minute instead of one per request.
type fullLog struct {
	mu      sync.Mutex
	last    time.Time
	dropped int
}

func (f *fullLog) note(logger *slog.Logger) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dropped++
	if !f.last.IsZero() && time.Since(f.last) < time.Minute {
		return
	}
	logger.Warn("aemeath/session: the memory store is full: new visitors get no session (raise WithMaxSessions, or use a shared store such as Redis)", "dropped_since_last_message", f.dropped)
	f.last, f.dropped = time.Now(), 0
}

// From returns the request's session; it panics if Middleware is not installed.
func From(c *aemeath.Ctx) *Session {
	s, ok := c.Value(stateKey).(*Session)
	if !ok {
		panic("session: Middleware is not installed")
	}
	return s
}

// ID returns the current session id ("" if none has been issued yet).
func (s *Session) ID() string { s.mu.Lock(); defer s.mu.Unlock(); return s.id }

// Set stores a value. The session is saved when the response starts (its
// cookie goes with the headers), so a value set after the first Write or
// WriteHeader, in a streamed response or server-sent events, is not saved:
// set everything before writing.
func (s *Session) Set(key string, v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[key] = v
	s.record(key, change{value: v})
	s.dirty = true
}

// Get returns a value.
func (s *Session) Get(key string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.data[key]
	return v, ok
}

// String returns a string value, or "".
func (s *Session) String(key string) string { v, _ := s.Get(key); str, _ := v.(string); return str }

// Int returns an integer value as an int, or 0 when the key is missing or
// does not hold a whole number that fits. Every store gives numbers back as
// float64 on later requests (they are kept as JSON), and those over 2^53 as
// int64, so prefer Int to a type assertion such as s.Get("n").(int), which
// only works in the request that set the value. It accepts every Go integer
// type, a whole float64 and a json.Number.
func (s *Session) Int(key string) int {
	v, _ := s.Get(key)
	switch n := v.(type) {
	case int:
		return n
	case int8, int16, int32, int64:
		i := reflect.ValueOf(n).Int()
		if i < math.MinInt || i > math.MaxInt {
			return 0
		}
		return int(i)
	case uint, uint8, uint16, uint32, uint64, uintptr:
		u := reflect.ValueOf(n).Uint()
		if u > math.MaxInt {
			return 0
		}
		return int(u)
	case json.Number: // over 64 bits, or from a store of your own that decodes with UseNumber
		i, err := strconv.Atoi(n.String())
		if err != nil {
			return 0 // Atoi gives the largest int for a number that does not fit
		}
		return i
	case float64:
		// float64(math.MaxInt) rounds up to 2^63, which does not fit.
		if n != math.Trunc(n) || n < math.MinInt || n >= math.MaxInt {
			return 0
		}
		return int(n)
	}
	return 0
}

// Delete removes a key.
func (s *Session) Delete(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.data[key]; !ok && !s.loaded {
		return // nothing to delete: do not store a session for that
	}
	delete(s.data, key)
	s.record(key, change{deleted: true})
	s.dirty = true
}

// Renew issues a fresh id and deletes the old session, keeping your data.
// Call it at login to defeat session fixation. Entries the framework keeps
// in the session (keys starting with "aemeath.", such as the CSRF token) are
// dropped, so a token an attacker learned before login stops working.
//
// It returns ErrEnded when the session ended while this request ran.
func (s *Session) Renew(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ok, err := s.alive(ctx); err != nil {
		return err
	} else if !ok {
		if !freshlogin.Is(ctx) {
			return ErrEnded
		}
		s.keepOwnChanges() // the login of oidc or oauth2: it starts from nothing
	}
	return s.renew(ctx)
}

// ErrEnded is returned by Renew and LogoutOthers when the session ended while
// the request ran: the visitor logged out, or was logged out from another
// device. It is a 401, so a handler can return it as it is.
//
// Without it a request that was still running when its session ended carried
// the login on under a new id: somebody with a stolen session kept it that
// way, and with LogoutOthers threw the owner out instead.
var ErrEnded error = aemeath.Unauthorized("the session has ended; log in again")

// alive reports whether the session this request loaded still is one, and
// brings s.data up to date with the store. The caller holds s.mu.
func (s *Session) alive(ctx context.Context) (bool, error) {
	if !s.loaded || s.renewed {
		return true, nil // made by this request
	}
	data, ok, err := s.cfg.Store.Load(ctx, s.id)
	if err != nil || !ok {
		return false, err
	}
	ended, err := loggedOut(ctx, s.cfg.Store, data)
	if err == nil && !ended {
		// What another request changed since this one loaded the session goes
		// along to the new id: a role taken away meanwhile must not come back.
		s.applyChanges(data)
		s.data = data
	}
	return !ended, err
}

// renew is Renew without the check. The caller holds s.mu.
func (s *Session) renew(ctx context.Context) error {
	if s.id != "" {
		if err := s.cfg.Store.Delete(ctx, s.id); err != nil {
			return err
		}
	}
	for k := range s.data {
		if strings.HasPrefix(k, internalPrefix) && k != loginUser && k != loginMark {
			delete(s.data, k)
		}
	}
	s.id = newID()
	s.dirty, s.renewed = true, true
	return nil
}

// Login starts a logged-in session: it renews the id (see Renew) and sets
// key to value, for example s.Login(c.Context(), "user_id", user.ID). Use it
// where a login succeeds instead of Set alone: keeping the id lets an
// attacker who planted that id in the victim's browser share the logged-in
// session (session fixation).
//
// It also remembers whose session this is, for LogoutOthers and LogoutUser.
// That costs one more Load per request of a logged-in visitor.
//
// What the visitor stored before logging in, such as a cart, is kept. When
// the session was logged in as another user, it is dropped: that user's role
// must not go to the next one. A key set earlier in the same request stays.
//
// After Destroy in the same request it starts from nothing: the old session
// is deleted with everything in it, and the new one holds this login.
func (s *Session) Login(ctx context.Context, key string, value any) error {
	note, err := noteID(key, value)
	if err != nil {
		return err
	}
	mark, err := currentMark(ctx, s.cfg.Store, note)
	if err != nil {
		return err
	}
	if err := s.startLogin(ctx, key, note); err != nil {
		return err
	}
	s.Set(key, value)
	s.Set(loginUser, note)
	s.Set(loginMark, mark)
	return nil
}

// startLogin gives the session the new id of a login, and drops what it held
// when that is not the visitor's any more.
func (s *Session) startLogin(ctx context.Context, key, note string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	alive, err := s.alive(ctx)
	if err != nil {
		return err
	}
	switch {
	case s.destroy: // without this the login was thrown away with the old session
		s.destroy, s.data, s.changes = false, map[string]any{}, nil
	case !alive, s.isOther(key, note):
		s.keepOwnChanges()
	}
	return s.renew(ctx)
}

// isOther reports whether the session was logged in as somebody else than
// the user of note, whose id Login is about to store under key. The caller
// holds s.mu.
func (s *Session) isOther(key, note string) bool {
	if was, _ := s.data[loginUser].(string); was != "" {
		return was != note
	}
	// Logged in with Set alone.
	if v, ok := s.data[key]; ok {
		was, err := noteID(key, v)
		return err != nil || was != note
	}
	return false
}

// keepOwnChanges drops what the session held before this request. The caller
// holds s.mu.
func (s *Session) keepOwnChanges() {
	s.data = map[string]any{}
	for k, c := range s.changes {
		if !c.deleted {
			s.data[k] = c.value
		}
	}
}

// IsNew reports whether the request came without a stored session: the
// session exists only in this request until something is saved in it.
func (s *Session) IsNew() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.loaded && s.id == "" }

// ExpireIn makes this request save the session with a lifetime of d instead
// of Config.TTL (store entry and cookie). The next request that changes the
// session saves it with Config.TTL again. oidc.Provider.Begin uses it so a
// session that only holds a login in progress lasts as long as the login may
// take, not 24 hours: a crawler hitting /login cannot keep the store full.
func (s *Session) ExpireIn(d time.Duration) { s.mu.Lock(); defer s.mu.Unlock(); s.ttl = d }

// Destroy deletes the session and clears the cookie (logout).
func (s *Session) Destroy() { s.mu.Lock(); defer s.mu.Unlock(); s.destroy = true }

// ErrStoreFull is returned by MemoryStore.Save when the store holds MaxSessions
// live sessions and the id is new. Sessions that hold only a CSRF token or a
// login in progress do not count: one of them, at random, gives way, so that a
// flood of visitors who ask for a token does not keep others from logging in.
// Otherwise the middleware then sends no cookie, so the
// visitor simply gets no session until older ones expire; the response is
// the handler's, and a line is logged at most once a minute. Existing
// sessions keep working (a Renew during that time loses its session).
var ErrStoreFull = errors.New("session: memory store is full")

const (
	// DefaultMaxSessions is the live-session cap of a MemoryStore.
	DefaultMaxSessions = 100_000
	sweepEvery         = time.Minute
	fullSweepEvery     = time.Second
)

// MemoryStore is an in-process Store, suitable for development, tests and a
// single small instance. Expired sessions are swept in the background of Save
// (no goroutine) and the number of live sessions is capped, so a flood of
// one-time visitors cannot grow memory without bound (see ErrStoreFull). Use a shared store such as
// cache.NewSessionStore (Redis) when you run more than one instance.
type MemoryStore struct {
	mu        sync.Mutex
	m         map[string]entry
	notes     map[string]entry // LogoutOthers and LogoutUser; not sessions, so outside the cap
	now       func() time.Time
	max       int
	lastSweep time.Time
	deleted   int // entries deleted since the map was last rebuilt

	// spare are the sessions that hold nothing of the application's: a CSRF
	// token, or a login in progress. They give way when the store is full.
	spare map[string]struct{}
}

// isSpare reports whether a session holds only what the framework keeps in it.
// A login has a key of the application's too, the one given to Login.
func isSpare(data map[string]any) bool {
	for k := range data {
		if !strings.HasPrefix(k, internalPrefix) {
			return false
		}
	}
	return len(data) > 0
}

// put stores a session. The caller holds s.mu.
func (s *MemoryStore) put(id string, e entry, spare bool) {
	s.m[id] = e
	if spare {
		s.spare[id] = struct{}{}
	} else {
		delete(s.spare, id)
	}
}

// drop removes a session. The caller holds s.mu.
func (s *MemoryStore) drop(id string) {
	if _, ok := s.m[id]; ok {
		delete(s.m, id)
		delete(s.spare, id)
		s.deleted++
	}
}

// entry keeps a session encoded as JSON, as a shared store such as Redis
// does: values come back as encoding/json decodes them (numbers as float64,
// whole ones over 2^53 as int64),
// a value JSON cannot encode is refused when saving, and every Load returns
// fresh maps and slices, so two requests of one session never share one.
type entry struct {
	data    []byte
	expires time.Time
}

// NewMemoryStore creates a MemoryStore capped at DefaultMaxSessions live sessions.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{m: map[string]entry{}, notes: map[string]entry{}, spare: map[string]struct{}{}, now: time.Now, max: DefaultMaxSessions}
}

// WithClock replaces the clock the store uses to expire sessions. It is
// meant for tests, yours included: a test can move the clock past the TTL
// to check that an expired session logs the user out, without waiting.
// Call it before the store is used.
//
//	now := time.Now()
//	store := session.NewMemoryStore().WithClock(func() time.Time { return now })
//	// ... log in ...
//	now = now.Add(25 * time.Hour) // past the TTL: the session is gone
func (s *MemoryStore) WithClock(f func() time.Time) *MemoryStore { s.now = f; return s }

// WithMaxSessions sets the cap on live sessions; n <= 0 keeps DefaultMaxSessions.
func (s *MemoryStore) WithMaxSessions(n int) *MemoryStore {
	if n <= 0 {
		n = DefaultMaxSessions
	}
	s.mu.Lock()
	s.max = n
	s.mu.Unlock()
	return s
}

// Len returns the number of live sessions.
func (s *MemoryStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, e := range s.m {
		if e.expires.After(s.now()) {
			n++
		}
	}
	return n
}

// sweep drops every expired entry. The caller holds s.mu.
//
// A Go map never gives back the room of deleted entries, and with
// sessions arriving and expiring all the time its tables keep growing
// for hours though the number of live sessions stays the same (60,000
// sessions: 15.8 MiB to 20.1 MiB in 200 minutes). Once as many entries
// were deleted as are left, the live ones move to a new map of their
// size; the sweep reads every entry anyway, so this at most doubles it.
func (s *MemoryStore) sweep(now time.Time) {
	for id, e := range s.notes {
		if !e.expires.After(now) {
			delete(s.notes, id)
		}
	}
	for id, e := range s.m {
		if !e.expires.After(now) {
			s.drop(id)
		}
	}
	s.lastSweep = now
	if s.deleted > 0 && s.deleted >= len(s.m) {
		fresh := make(map[string]entry, len(s.m))
		for id, e := range s.m {
			fresh[id] = e
		}
		s.m, s.deleted = fresh, 0
		spare := make(map[string]struct{}, len(s.spare))
		for id := range s.spare {
			spare[id] = struct{}{}
		}
		s.spare = spare
	}
}

// Load implements Store: the data of a live session, or false when it
// does not exist or has expired.
func (s *MemoryStore) Load(_ context.Context, id string) (map[string]any, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if note, ok := s.notes[id]; ok {
		return note.load(s.now())
	}
	e, ok := s.m[id]
	if !ok || !e.expires.After(s.now()) {
		if ok {
			s.drop(id)
		}
		return nil, false, nil
	}
	return e.load(s.now())
}

// load decodes an entry that has not expired.
func (e entry) load(now time.Time) (map[string]any, bool, error) {
	if !e.expires.After(now) {
		return nil, false, nil
	}
	data, err := exactjson.Object(e.data)
	if err != nil {
		return nil, false, nil // cannot happen: Save stored what Marshal wrote
	}
	return data, true, nil
}

// Save implements Store. It returns ErrStoreFull when the store holds the
// most sessions it may (see WithMaxSessions) and id is a new one.
func (s *MemoryStore) Save(_ context.Context, id string, d map[string]any, ttl time.Duration) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return fmt.Errorf("session: a value cannot be stored: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if strings.HasPrefix(id, userPrefix) {
		s.notes[id] = entry{data: raw, expires: now.Add(ttl)}
		return nil
	}
	_, exists := s.m[id]
	// Periodic sweep; when full, sweep again (at most once a second) to make room.
	since := now.Sub(s.lastSweep)
	if since >= sweepEvery || (!exists && len(s.m) >= s.max && since >= fullSweepEvery) {
		s.sweep(now)
	}
	if !exists && len(s.m) >= s.max {
		for id := range s.spare { // some session: a map has no order
			s.drop(id)
			break
		}
		if len(s.m) >= s.max {
			return ErrStoreFull
		}
	}
	s.put(id, entry{data: raw, expires: now.Add(ttl)}, isSpare(d))
	return nil
}

// Update implements Updater: it saves only a session that is still stored.
func (s *MemoryStore) Update(_ context.Context, id string, d map[string]any, ttl time.Duration) (bool, error) {
	raw, err := json.Marshal(d)
	if err != nil {
		return false, fmt.Errorf("session: a value cannot be stored: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if e, ok := s.m[id]; !ok || !e.expires.After(now) {
		return false, nil
	}
	s.put(id, entry{data: raw, expires: now.Add(ttl)}, isSpare(d))
	return true, nil
}

// Modify implements Modifier.
func (s *MemoryStore) Modify(_ context.Context, id string, change func(data map[string]any), ttl time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	e, ok := s.m[id]
	if !ok {
		return false, nil
	}
	d, ok, err := e.load(now)
	if err != nil || !ok {
		return false, err
	}
	change(d)
	raw, err := json.Marshal(d)
	if err != nil {
		return false, fmt.Errorf("session: a value cannot be stored: %w", err)
	}
	s.put(id, entry{data: raw, expires: now.Add(ttl)}, isSpare(d))
	return true, nil
}

// Delete implements Store.
func (s *MemoryStore) Delete(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drop(id)
	return nil
}
