// Package oauth2 handles login through OAuth2 providers that do not speak
// OpenID Connect, such as GitHub. For providers that do (Google, Microsoft,
// Auth0, Keycloak, Okta, ...) use package oidc, which also verifies an ID
// token.
//
//	gh := oauth2.New(oauth2.Config{
//		Name: "github",
//		OAuth2: &xoauth2.Config{
//			ClientID: "...", ClientSecret: "...",
//			RedirectURL: "https://app.example.com/auth/github/callback",
//			Scopes: []string{"read:user", "user:email"},
//			Endpoint: github.Endpoint, // golang.org/x/oauth2/github
//		},
//		UserInfoURL: "https://api.github.com/user",
//	})
//	app.Handle("GET", "/auth/github", func(c *aemeath.Ctx) error { return gh.Begin(c) })
//	app.Handle("GET", "/auth/github/callback", func(c *aemeath.Ctx) error {
//		login, err := gh.Complete(c)
//		if err != nil { return err }
//		if err := session.From(c).Login(c.Context(), "github_id", login.User["id"]); err != nil { return err }
//		return c.Redirect(302, "/")
//	})
//
// Begin and Complete need session.Middleware: the state lives in the
// server-side session, and Complete checks it, so a forged callback cannot
// log a victim into the attacker's account.
package oauth2

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	xoauth2 "golang.org/x/oauth2"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/internal/exactjson"
	"github.com/naufalraism/aemeath/internal/freshlogin"
	"github.com/naufalraism/aemeath/internal/tlsonly"
	"github.com/naufalraism/aemeath/session"
)

// Plugin is one OAuth2 provider.
type Plugin struct {
	cfg Config
}

// Config describes one OAuth2 provider.
type Config struct {
	// Name identifies the provider ("github"): From(c, Name) finds the
	// plugin, and it keys the login state in the session.
	Name string
	// OAuth2 holds the client id and secret, the redirect URL, the scopes
	// and the provider's endpoints.
	OAuth2 *xoauth2.Config
	// UserInfoURL returns the signed-in user as JSON
	// ("https://api.github.com/user").
	UserInfoURL string

	// DisablePKCE leaves out PKCE (RFC 7636): the code challenge Begin sends
	// and the verifier Complete proves it with, which make a stolen code
	// useless. RFC 9700 recommends it for every client, and a provider that
	// does not know it ignores it. Set this only for one that refuses it.
	DisablePKCE bool
	// MaxLoginAge limits how long a login may take between Begin and
	// Complete (default 10 minutes).
	MaxLoginAge time.Duration
	// HTTPClient is used for the code exchange and the user info request
	// (default: a client with a 10-second timeout). A redirect from https to
	// http is refused, whatever the client's CheckRedirect says.
	HTTPClient *http.Client
}

// New creates a Plugin for a provider. It panics when Name, OAuth2 or
// UserInfoURL is missing, so a provider nobody can log in with stops the
// server at startup, and when a URL of the provider is not https: the client
// secret and the tokens would travel in the clear. Only http://localhost is
// accepted, for tests and development.
func New(cfg Config) *Plugin {
	for field, missing := range map[string]bool{"Name": cfg.Name == "", "OAuth2": cfg.OAuth2 == nil, "UserInfoURL": cfg.UserInfoURL == ""} {
		if missing {
			panic("aemeath/oauth2: Config." + field + " is required")
		}
	}
	for _, u := range []struct{ field, url string }{
		{"OAuth2.Endpoint.AuthURL", cfg.OAuth2.Endpoint.AuthURL}, {"OAuth2.Endpoint.TokenURL", cfg.OAuth2.Endpoint.TokenURL},
		{"OAuth2.Endpoint.DeviceAuthURL", cfg.OAuth2.Endpoint.DeviceAuthURL}, {"UserInfoURL", cfg.UserInfoURL},
	} {
		if u.url != "" {
			if err := tlsonly.CheckURL(u.url); err != nil {
				panic("aemeath/oauth2: Config." + u.field + ": " + err.Error())
			}
		}
	}
	return &Plugin{cfg: cfg}
}

// Name returns the provider's name (Config.Name), the one From looks up.
func (p *Plugin) Name() string { return p.cfg.Name }

// registry holds every provider registered on one application.
type registry struct{ providers map[string]*Plugin }

// Apply registers the provider; look it up in a handler with From(c, name).
func (p *Plugin) Apply(app *aemeath.App) error {
	reg, ok := aemeath.Lookup[*registry](app)
	if !ok {
		reg = &registry{providers: map[string]*Plugin{}}
		aemeath.Provide(app, reg)
	}
	if _, dup := reg.providers[p.cfg.Name]; dup {
		return fmt.Errorf("aemeath/oauth2: provider %q is already registered", p.cfg.Name)
	}
	reg.providers[p.cfg.Name] = p
	return nil
}

// From returns the provider registered under name.
func From(c *aemeath.Ctx, name string) (*Plugin, bool) {
	reg, ok := aemeath.Get[*registry](c)
	if !ok {
		return nil, false
	}
	p, ok := reg.providers[name]
	return p, ok
}

func newState() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("aemeath/oauth2: failed to generate state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// AuthURL returns the URL that sends the user to the provider's login page.
// Begin uses it and also stores and later checks the state; call AuthURL
// directly only if you keep the state yourself.
func (p *Plugin) AuthURL(state string) string { return p.cfg.OAuth2.AuthCodeURL(state) }

// Exchange trades the authorization code (from the callback) for an access token.
// It uses Config.HTTPClient and stops at its timeout (10 seconds by default).
func (p *Plugin) Exchange(ctx context.Context, code string) (*xoauth2.Token, error) {
	return p.cfg.OAuth2.Exchange(p.withClient(ctx), code)
}

// UserInfo fetches the user's profile from the provider using the access
// token. It uses Config.HTTPClient and stops at its timeout (10 seconds by
// default).
func (p *Plugin) UserInfo(ctx context.Context, token *xoauth2.Token) (map[string]any, error) {
	resp, err := p.cfg.OAuth2.Client(p.withClient(ctx), token).Get(p.cfg.UserInfoURL)
	if err != nil {
		return nil, fmt.Errorf("aemeath/oauth2: failed to request user info: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("aemeath/oauth2: provider returned status %d", resp.StatusCode)
	}
	info, err := exactjson.Read(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("aemeath/oauth2: failed to decode user info: %w", err)
	}
	if len(info) == 0 { // null or {}: a login of nobody
		return nil, errors.New("aemeath/oauth2: the provider returned an empty user info")
	}
	return info, nil
}

const defaultMaxLoginAge = 10 * time.Minute

func (p *Plugin) sessionKey() string { return "aemeath.oauth2." + p.cfg.Name }

func (p *Plugin) maxLoginAge() time.Duration {
	if p.cfg.MaxLoginAge > 0 {
		return p.cfg.MaxLoginAge
	}
	return defaultMaxLoginAge
}

func (p *Plugin) httpClient() *http.Client {
	if p.cfg.HTTPClient != nil {
		return tlsonly.Client(p.cfg.HTTPClient)
	}
	return tlsonly.Client(&http.Client{Timeout: 10 * time.Second})
}

// withClient makes x/oauth2 send through the configured client, timeout
// included. Without it, x/oauth2 uses http.DefaultClient, which has none.
func (p *Plugin) withClient(ctx context.Context) context.Context {
	return context.WithValue(ctx, xoauth2.HTTPClient, p.httpClient())
}

// errNoSession explains a missing session.Middleware instead of the panic
// session.From raises.
var errNoSession = errors.New("aemeath/oauth2: Begin and Complete need session.Middleware installed before the route")

func sessionOf(c *aemeath.Ctx) (s *session.Session, err error) {
	defer func() {
		if recover() != nil {
			s, err = nil, errNoSession
		}
	}()
	return session.From(c), nil
}

// Begin starts a login: it stores a new random state and a PKCE code
// verifier in the session and redirects to the provider's login page.
func (p *Plugin) Begin(c *aemeath.Ctx) error {
	s, err := sessionOf(c)
	if err != nil {
		return err
	}
	state, err := newState()
	if err != nil {
		return err
	}
	pending := map[string]any{"s": state, "t": time.Now().Unix()}
	var opts []xoauth2.AuthCodeOption
	if !p.cfg.DisablePKCE {
		v := xoauth2.GenerateVerifier()
		pending["v"] = v
		opts = append(opts, xoauth2.S256ChallengeOption(v))
	}
	if s.IsNew() {
		// A visitor without a session gets one that lasts as long as the
		// login may take, not the session TTL: a crawler requesting the login
		// page must not fill the store.
		s.ExpireIn(p.maxLoginAge())
	}
	s.Set(p.sessionKey(), pending)
	return c.Redirect(http.StatusFound, p.cfg.OAuth2.AuthCodeURL(state, opts...))
}

// Login is the result of a completed login.
type Login struct {
	Token *xoauth2.Token
	// User is the provider's answer at UserInfoURL. Identify a user by the
	// provider's stable id (GitHub: "id"), not by e-mail address or login
	// name, which can change hands. Numbers are float64, whole ones over
	// 2^53 int64.
	User map[string]any
}

// ErrLogin is what every Complete failure wraps that means "this login attempt
// is not valid" (always a 401), so an app can send the visitor back to its
// login page: errors.Is(err, oauth2.ErrLogin).
var ErrLogin = errors.New("login failed")

// loginError is a 401 that errors.Is recognizes as ErrLogin.
type loginError struct{ *aemeath.HTTPError }

func (e loginError) Unwrap() []error { return []error{e.HTTPError, ErrLogin} }

func fail(format string, a ...any) error {
	return loginError{aemeath.NewError(http.StatusUnauthorized, "aemeath/oauth2: "+fmt.Sprintf(format, a...)+": "+ErrLogin.Error())}
}

// failed is fail for a failure on our side or the provider's, such as a wrong
// client secret. The visitor sees the reason only; the log gets the cause too.
func (p *Plugin) failed(c *aemeath.Ctx, reason string, cause error) error {
	c.Logger().Warn("aemeath/oauth2: login failed", "provider", p.cfg.Name, "reason", reason, "error", cause)
	return fail("%s", reason)
}

// Complete finishes the login on the callback request: it checks the state
// (constant time) against the one Begin stored, exchanges the code (with the
// PKCE verifier) and fetches UserInfoURL. A login can be
// completed once: the stored state is removed whatever happens. On success it
// renews the session id (see session.Session.Renew). Store who logged in with
// session.Session.Login, not Set: LogoutOthers and LogoutUser know the user
// from it, and what another user left in the session goes.
func (p *Plugin) Complete(c *aemeath.Ctx) (*Login, error) {
	s, err := sessionOf(c)
	if err != nil {
		return nil, err
	}
	raw, _ := s.Get(p.sessionKey())
	s.Delete(p.sessionKey())
	m, _ := raw.(map[string]any)
	state, _ := m["s"].(string)
	verifier, _ := m["v"].(string)
	started, _ := m["t"].(float64)
	if t, ok := m["t"].(int64); ok {
		started = float64(t)
	}
	if state == "" {
		return nil, fail("no login in progress")
	}
	if time.Since(time.Unix(int64(started), 0)) > p.maxLoginAge() {
		return nil, fail("the login took too long")
	}
	q := c.R.URL.Query()
	if e := q.Get("error"); e != "" {
		return nil, fail("the provider returned an error (%s)", sanitize(e))
	}
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
		return nil, fail("state mismatch")
	}
	code := q.Get("code")
	if code == "" {
		return nil, fail("missing code")
	}
	hc := p.httpClient()
	limit := hc.Timeout
	if limit <= 0 {
		limit = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.WithValue(c.Context(), xoauth2.HTTPClient, hc), limit)
	defer cancel()
	var opts []xoauth2.AuthCodeOption
	if verifier != "" {
		opts = append(opts, xoauth2.VerifierOption(verifier))
	}
	tok, err := p.cfg.OAuth2.Exchange(ctx, code, opts...)
	if err != nil {
		return nil, p.failed(c, "code exchange failed", err)
	}
	login := &Login{Token: tok}
	if login.User, err = p.UserInfo(ctx, tok); err != nil { // New requires UserInfoURL
		return nil, err
	}
	// A successful login gets a new session id, so an id planted in the
	// browser before the login cannot share it (session fixation).
	if err := s.Renew(freshlogin.With(c.Context())); err != nil {
		return nil, err
	}
	return login, nil
}

// sanitize keeps a provider's error code printable and short.
func sanitize(s string) string {
	if len(s) > 64 {
		s = s[:64]
	}
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e {
			return '?'
		}
		return r
	}, s)
}
