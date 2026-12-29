# Authentication

Aemeath does not choose for you. Pick what fits the client:

| Client | Use |
| :--- | :--- |
| Browser app on your own domain | **Sessions** + **CSRF** |
| Mobile app, other servers, third-party API users | **JWT** (shared secret or public key); see [Mobile apps](./mobile.md) |
| "Log in with Google/Microsoft/Okta/Keycloak" | **OpenID Connect**, which ends in a session |

## Sessions

A session is data kept on the server. The browser only holds a random 43-character id in an `HttpOnly`, `Secure`, `SameSite=Lax` cookie.

```go
import "github.com/naufalraism/aemeath/session"

app.Use(session.Middleware(session.Config{
	Store: session.NewMemoryStore(), // development; use Redis in production (below)
	TTL:   24 * time.Hour,
}))

aemeath.POST(app, "/login", func(c *aemeath.Ctx, in LoginIn) (Me, error) {
	// ... check the password ...
	// Login gives the session a new id, then sets the user: never Set alone at login.
	if err := session.From(c).Login(c.Context(), "user", in.Name); err != nil {
		return Me{}, err
	}
	return Me{Name: in.Name}, nil
})

aemeath.POST(app, "/logout", func(c *aemeath.Ctx, _ struct{}) (struct{}, error) {
	session.From(c).Destroy()
	return struct{}{}, nil
})
```

What a handler can do with `s := session.From(c)`:

| Method | What it does |
| :--- | :--- |
| `s.Set(key, v)`, `s.Get(key)`, `s.Delete(key)` | change and read values |
| `s.String(key)`, `s.Int(key)` | read a value of that type (`""` or `0` when missing) |
| `s.Login(ctx, key, v)` | new id, then set the user: use it where a login succeeds |
| `s.Renew(ctx)` | new id, same data: after a privilege change |
| `s.LogoutOthers(ctx)` | log the user out on every other device: after a password change |
| `s.Destroy()` | end this session (logout) |
| `s.ExpireIn(d)` | save this time with lifetime `d` instead of `Config.TTL` |
| `s.IsNew()` | whether the visitor came without a stored session |
| `s.ID()` | the session id (do not log or show it) |

`MemoryStore` sweeps expired sessions by itself and keeps at most 100,000 live sessions (`WithMaxSessions(n)` changes it). When it is full, a new session takes the place of one that holds only a CSRF token or a login in progress, so a flood of requests for tokens does not stop others from logging in. Without such a session, new visitors get none until older ones expire: they receive the handler's response without a session cookie (not an error, so clients do not repeat work that was already done), and one line a minute is logged. Existing sessions keep working; a `Renew` in that time loses its session. It lives in one process and is lost on restart, so use the Redis store when you run more than one instance.

Every store keeps values as JSON, `MemoryStore` included, so what works on your laptop works on Redis: on the next request a number comes back as `float64` (a whole number over 2^53, such as a Snowflake id, as an `int64`, so that no digit changes), a struct as `map[string]any`, a slice as `[]any`. Read numbers with `s.Int("user_id")` (it takes any integer type and a whole `float64`) rather than `s.Get("user_id").(int)`, which only works in the request that set the value. A value JSON cannot encode (a channel, a function) is refused when the session is saved, with every store.

The session is saved when the response starts, because its cookie goes out with the headers. In a streamed response (server-sent events, a large download written in pieces) set what you need **before** the first write: a value set afterwards is not saved, and nothing reports it.

If saving fails for another reason (Redis is down), the request is answered `500`, because a "logged in" response without a stored session would be a lie. The handler has run by then: write handlers whose work may be repeated safely, or check the store before work that must not.

**Requests of one session that run at the same time** (two tabs, polling, an upload in progress) save only the keys they changed, on top of what the store holds when they finish. A slow request that sets `cart` keeps the `theme` a faster one saved meanwhile, and a slow request that ends after a logout does not bring the session back. When two requests change **the same key**, the last one to finish wins: two tabs adding to a counter at the same moment can still lose an increment. Keep values that many parallel requests update (counters, carts with heavy traffic) in your database, where an update can be atomic. `MemoryStore` and the Redis store take the changes in one step, and only while the session is still stored, so requests that finish in the same moment do not undo each other's changes, nor a logout or `Renew`. Redis does this with a small Lua script (`EVAL`); a server or user that may not run scripts keeps the guarantee for logout and `Renew` only. A store of your own gets both by implementing `session.Modifier`, or the one for logout and `Renew` by implementing `session.Updater`.


Safety properties, each covered by a test:

- An id the server did not issue is **never adopted**.
- A session belongs to the cookie it was made for: when two apps share one store, give each its own `CookieName`, and a session of the shop is no session in the back office.
- Over HTTPS the cookie is named **`__Host-aemeath_session`**. A browser accepts a `__Host-` cookie only from the site itself, over HTTPS, with `Path=/` and no `Domain`, so a sibling subdomain or a plain-http page cannot plant a real session id in a visitor's browser (session fixation). With `Insecure`, a `Domain` or another `Path` the cookie is named `aemeath_session`; a `CookieName` you set is kept, and one with a `__Host-` or `__Secure-` prefix that browsers would refuse panics at startup.
- **`s.Login(ctx, key, value)`** issues a new id, deletes the old one and sets the value: use it where a login succeeds, never `Set` alone, so an id planted before the login does not share the logged-in session. A cart from before the login is kept; when the session was logged in as **another** user, everything of that user is dropped, so the next person at that browser does not inherit a role. `oidc` and `oauth2` `Complete` renew the id themselves; when the session of the login in progress ended while the provider was asked, the login starts a new one. Call `Renew` whenever the user's privilege changes otherwise (becoming admin), and `LogoutOthers` when the password changes.
- A cookie is only sent when the session was touched, so anonymous visitors get none.
- A session ended by `Destroy`, `Renew`, `LogoutOthers` or `LogoutUser` stays ended: a request of the same visitor that was still running does not store it again. If that request calls `Renew` or `LogoutOthers` itself, it gets `session.ErrEnded` (a `401`).
- `Config.Insecure` is for development over plain `http://` only. The default is `Secure`, and a browser that refuses such a cookie shows a login that seems to work and is forgotten at the next request. Chrome and Firefox make an exception for `http://localhost`; Safari does not, and no browser does for `http://192.168.1.10:3000` (your computer, opened from a phone). Turn it on from the environment, so that production stays safe when nobody thinks of it:

```go
session.Config{Store: store, Insecure: os.Getenv("DEV") == "1"}
```

### Passwords

`aemeath/password` hashes them with PBKDF2-SHA256 from Go's standard library (600,000 iterations, a random salt). Store the hash, never the password:

```go
import "github.com/naufalraism/aemeath/password"

hash, err := password.Hash(in.Password) // when the account is made, or the password changes

login := app.Group("/login", aemeath.RateLimiter(5, time.Minute)) // each check costs CPU, and guessing needs many
aemeath.POST(login, "/", func(c *aemeath.Ctx, in LoginIn) (Me, error) {
	var user User // stays empty when no account has this email
	if err := db.From(c).Where("email = ?", in.Email).Limit(1).Find(&user).Error; err != nil {
		return Me{}, err
	}
	ok, err := password.Check(user.PasswordHash, in.Password)
	if err != nil {
		return Me{}, err
	}
	if !ok {
		return Me{}, aemeath.Unauthorized("wrong email or password")
	}
	return Me{Name: user.Name}, session.From(c).Login(c.Context(), "user_id", user.ID)
})
```

- **Call `Check` also when there is no such account**: for an empty hash it does the same work and answers `false`. A quick answer would tell an attacker which emails have an account.
- **One message for both mistakes**, for the same reason.
- `validate:"min=8,max=72"` on the password field is a good start: the length matters more than special characters.
- A check takes about a tenth of a second on purpose. Several on one server at the same moment wait for the CPU, so keep the limit on the login route.

### Log out on every device

People change their password because someone else may have it. That person may be logged in already, and a new password alone does not end that session. End it:

```go
// ... check the old password, store the new hash ...
if err := session.From(c).LogoutOthers(c.Context()); err != nil {
	return struct{}{}, err
}
```

This device stays logged in with a new id; every other one is logged out at its next request. When there is no session to keep (a reset by email, an account you block), name the user with the key and value your login passes to `Login`:

```go
err := session.LogoutUser(ctx, store, "user_id", user.ID) // store: the one in session.Config
```

- Both know a session's user from **`Login`**. A session whose user was stored with `Set`, or that started before you upgraded to v0.27.0, is not ended this way; `LogoutOthers` in such a session returns `session.ErrNoLogin`.
- They work with every store, also your own: the store keeps one small note per user who was logged out this way. For that, each request of a logged-in visitor does one more `Load`. If the store cannot answer it, the request gets a `500` instead of being let in.
- A server that keeps connections open (server-sent events, WebSockets) has to close them itself: the check runs when a request starts. [An example](./realtime.md#tell-every-open-page-that-something-changed).

### Redis store (several servers, survives restarts)

```go
cachePlugin := cache.New(cache.Config{Addr: "localhost:6379"})
if err := app.RegisterPlugin(cachePlugin); err != nil {
	log.Fatal(err)
}
app.Use(session.Middleware(session.Config{Store: cache.NewSessionStore(cachePlugin, "")}))
```

A managed Redis (Upstash, Redis Cloud and the like) gives you a URL; `rediss://` means TLS, which these services require: `cache.New(cache.Config{URL: os.Getenv("REDIS_URL")})`. A malformed URL stops the server at startup.

Values are stored as JSON. Numbers come back as `float64` or, over 2^53, `int64`; `s.Int("n")` handles that. A Redis outage returns an error (HTTP 500) instead of silently logging everyone out.

Set Redis's `maxmemory-policy` to `noeviction` (the default) for sessions. With a policy that throws keys away when the memory is full, visitors are logged out at random, and the note that keeps a user logged out everywhere can be thrown away before a session it ended, which then works again.

## CSRF

Cookies are sent by the browser even when a hostile page triggers the request. `csrf.Middleware` blocks that.

```go
import "github.com/naufalraism/aemeath/csrf"

app.Use(session.Middleware(session.Config{Store: store}), csrf.Middleware(csrf.Config{}))

aemeath.GET(app, "/api/csrf", func(c *aemeath.Ctx, _ struct{}) (map[string]string, error) {
	return map[string]string{"token": csrf.Token(c)}, nil
})
```

The front end fetches the token once and sends it as `X-CSRF-Token` on every `POST`, `PUT`, `PATCH` and `DELETE`. Requests with a missing or wrong token get 403. If the request has an `Origin` header, it must be same-origin or listed in `TrustedOrigins`. Fetch a new token after login, because the session id (and token) change.

Fetch one **right before login** too. The token belongs to the session, and `MemoryStore` forgets every session when the server restarts, so a login page that was already open would send an old token and get `csrf: missing or invalid token` for a correct password:

```ts
async function login(name: string, password: string) {
  await refreshCsrf() // GET /api/csrf, keep the token for X-CSRF-Token
  await client.postLogin({ body: { name, password } })
  await refreshCsrf() // the login changed it
}
```

Same-origin means that the `Origin` matches the `Host` the server receives, so **a proxy in front must pass the browser's `Host` on**. If it does not, every login is refused with `csrf: cross-origin request rejected`. For Vite's development proxy that is `changeOrigin: false` (projects from CLI v0.9.1 have it):

```ts
server: { proxy: { "/api": { target: "http://localhost:3000", changeOrigin: false } } }
```

For nginx it is `proxy_set_header Host $http_host;`.

For a plain HTML form, which cannot send headers, put the token in a hidden field named `csrf_token` (change it with `FormField`). Both `application/x-www-form-urlencoded` and `multipart/form-data` bodies work, and the route still binds the rest of the form:

```html
<form method="post" action="/notes">
  <input type="hidden" name="csrf_token" value="{{ .CSRFToken }}">
  <input name="title">
</form>
```

The token is only created when something asks for it (`csrf.Token`), so visitors who never do, such as crawlers, get no session.

Every call to `csrf.Token` returns a different string: fresh random bytes and the session's secret masked with them. All of them stay valid until the secret changes at login. A page that holds the token and also shows back what a visitor typed can therefore be compressed safely ([BREACH](#compression-and-secrets-breach)). Do not compare two tokens with each other; a token issued before v0.11.0 (the secret itself) is still accepted.

Set `Cookie: "XSRF-TOKEN"` to also publish the token in a readable cookie for front-end libraries that read it automatically. That creates a session for every visitor who loads a page, so use a store that can hold them (Redis) rather than `MemoryStore`.

`session.Middleware` already refuses cross-origin writes on its own, without a token: a `POST`, `PUT`, `PATCH` or `DELETE` that the browser marks as coming from another site (`Sec-Fetch-Site`, or `Origin` on browsers that do not send it) gets 403. Your own pages, reads, and clients that are not browsers (curl, mobile apps, webhooks) are not affected. A front end on another origin, such as `https://app.example.com` calling `https://api.example.com` with cookies, must be listed:

```go
session.Config{Store: store, TrustedOrigins: []string{"https://app.example.com"}}
```

When you also use `csrf.Middleware` with `TrustedOrigins`, list the same origins in both. `csrf.Middleware` adds the token check on top, which also covers older browsers that send neither header. `AllowCrossOrigin: true` turns the session check off; use it only when every write is protected in another way.

CSRF only matters for cookie authentication. Pure Bearer-token APIs do not need it.

## JWT

```go
import "github.com/naufalraism/aemeath/jwt"

// 1. A shared secret (HS256/384/512). Fine when one server issues and verifies.
//    At least 32 random bytes, e.g. `openssl rand -base64 32`; shorter panics at startup.
app.Use(jwt.Middleware(jwt.Config{SecretKey: os.Getenv("JWT_SECRET")}))

// 2. A public key (RS256, ES256, EdDSA...). The verifier cannot mint tokens.
app.Use(jwt.Middleware(jwt.Config{PublicKey: rsaPublicKey, Issuer: "https://auth.example.com", Audience: "my-api"}))

// 3. A provider's published keys (Auth0, Keycloak, Cognito, Okta...).
app.Use(jwt.Middleware(jwt.Config{JWKSURL: "https://example.auth0.com/.well-known/jwks.json", Audience: "my-api"}))
```

Exactly one key source must be set; a missing or empty secret makes the server refuse to start, because it would otherwise accept forged tokens.

What it enforces:

- Only algorithms that fit the key are accepted. A token cannot be "signed" with an RSA public key used as an HMAC secret (algorithm confusion), and `alg: none` is rejected.
- `exp` is required unless you set `AllowNoExpiry`. `Issuer`, `Audience` and `Leeway` are checked when set.
- JWKS keys are cached, refreshed after a key rotation, and refreshes are rate limited, so a flood of tokens with random `kid` values cannot make your server hammer the provider. If the provider is down or does not answer, cached keys keep working. The URL must be `https`.
- RSA keys under 2048 bits are rejected.

**Set `Audience` when the keys sign for more than your API.** Some providers use one set of keys for every customer: without `Audience` (or an `Issuer` of your own), a token that somebody got for their own project is a login in your app.

Read the verified claims with `jwt.Claims(c)` and `jwt.UserID(c)`. Create tokens with `jwt.Issue("RS256", privateKey, jwt.IssueOptions{Subject: "42", TTL: 15 * time.Minute, KeyID: "2026-01"})`; `kid` lets verifiers pick the right key after a rotation.

To check a token outside the middleware (the first message of a WebSocket, a token in a query string for a download link, a worker), build a verifier from the same configuration:

```go
verifier := jwt.NewVerifier(jwt.Config{JWKSURL: "https://example.auth0.com/.well-known/jwks.json", Audience: "my-api"})

claims, err := verifier.VerifyContext(c.Context(), token)
if err != nil {
	return aemeath.Unauthorized("invalid token")
}
```

It enforces the same rules as the middleware. A secret shorter than `jwt.MinSecretBytes` (32) panics when the verifier is built.

## OpenID Connect

`aemeath/oidc` implements the authorization code flow with PKCE and nonce.

```go
provider, err := oidc.Discover(ctx, oidc.Config{
	Issuer:       "https://accounts.google.com",
	ClientID:     os.Getenv("OIDC_CLIENT_ID"),
	ClientSecret: os.Getenv("OIDC_CLIENT_SECRET"),
	RedirectURL:  "https://app.example.com/auth/callback",
})
if err != nil {
	log.Fatal(err)
}

app.Handle("GET", "/auth/login", func(c *aemeath.Ctx) error { return provider.Begin(c) })
app.Handle("GET", "/auth/callback", func(c *aemeath.Ctx) error {
	id, err := provider.Complete(c)
	if err != nil {
		return err // always a 401
	}
	if err := session.From(c).Login(c.Context(), "user", id.Issuer+"|"+id.Subject); err != nil {
		return err
	}
	return c.Redirect(http.StatusFound, "/")
})
```

`Begin` and `Complete` need `session.Middleware`: the state, nonce and PKCE verifier live in the server-side session, never in a cookie the browser can edit. For a visitor who has no session yet, `Begin` creates one that lasts `MaxLoginAge` (10 minutes) instead of the session TTL, so crawlers following the login link cannot keep the session store full; after the login it is saved with the usual TTL. `Complete` checks:

- the `state` (constant time), and that a login attempt can only be completed **once**, even after a failure;
- the PKCE verifier (the token endpoint rejects a stolen code);
- the ID token's signature through the provider's JWKS, plus issuer, audience, expiry, and the nonce;
- several audiences require `azp` to be your client id.

`Discover` fails closed: the issuer in the discovery document must equal yours exactly (mix-up attacks), every endpoint must be `https`, and a provider that advertises PKCE methods must include `S256`.

Identify users by **issuer + subject**. An e-mail address can be reassigned and is only as trustworthy as the provider's `email_verified`.

## Plain OAuth2

For providers without OpenID Connect (GitHub, for example), use `aemeath/oauth2`. Prefer OpenID Connect whenever the provider offers it: it also verifies an ID token.

```go
github := oauth2.New(oauth2.Config{
	Name: "github",
	OAuth2: &xoauth2.Config{
		ClientID:     os.Getenv("GITHUB_CLIENT_ID"),
		ClientSecret: os.Getenv("GITHUB_CLIENT_SECRET"),
		RedirectURL:  "https://app.example.com/auth/github/callback",
		Scopes:       []string{"read:user"},
		Endpoint:     githuboauth.Endpoint, // golang.org/x/oauth2/github
	},
	UserInfoURL: "https://api.github.com/user",
})

app.Handle("GET", "/auth/github/login", func(c *aemeath.Ctx) error { return github.Begin(c) })
app.Handle("GET", "/auth/github/callback", func(c *aemeath.Ctx) error {
	login, err := github.Complete(c) // 401 if the state is wrong, reused or too old
	if err != nil {
		return err
	}
	if err := session.From(c).Login(c.Context(), "github_id", login.User["id"]); err != nil {
		return err
	}
	return c.Redirect(302, "/")
})
```

Like `oidc`, it needs `session.Middleware`: `Begin` keeps the state in the server-side session and `Complete` checks it once, within `MaxLoginAge` (10 minutes). Like `oidc` it uses PKCE, which makes a stolen code useless; a provider that does not know PKCE ignores it, and `DisablePKCE: true` is for one that refuses it. Identify users by the provider's stable id (`id` on GitHub), not by login name or e-mail, which can change hands. The provider's URLs must be `https` (`http://localhost` works for tests), or `New` panics, and a redirect from `https` to `http` is refused: the client secret would travel in the clear. `AuthURL`, `Exchange` and `UserInfo` remain for apps that keep the state themselves.

## Who may see which row

`aemeath.RequireAuth()` answers one question: is somebody logged in? It does not know whose data a route returns. With only that check, every user can open every other user's rows by changing the number in the URL (`/notes/7` to `/notes/8`). This hole is so common that it has a name, IDOR (insecure direct object reference), and hiding the button in the frontend does not close it.

Put the owner in the query, in every route that takes an id:

```go
aemeath.GET(app, "/notes/{id}", func(c *aemeath.Ctx, in NoteID) (Note, error) {
	var note Note
	err := db.From(c).Where("id = ? AND owner_id = ?", in.ID, session.From(c).Int("user_id")).First(&note).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return note, aemeath.NotFound("note not found") // the same answer as for an id that does not exist
	}
	return note, err
}, aemeath.RequireAuth())
```

- **The owner comes from the session**, never from the request: no `owner_id` in the input type, or a visitor picks who they are.
- **Change and delete need it too**: `Where("id = ? AND owner_id = ?", ...)` before `Updates` and `Delete`, then a `404` when `RowsAffected` is 0. A list needs `Where("owner_id = ?", ...)`.
- **Something only admins may do** needs a check of the role in the route or its group, on the server.
- **Test it with two users**: log in as the second one and ask for the first one's row. The [tutorial's](./tutorial.md) tests do.

`aemeath routes` lists every route with whether it needs a login, which finds the routes where even `RequireAuth` is missing.

## API docs in production

`app.EnableDocs` and `app.EnableClient` are public: anyone can read your routes and their input and output types at `/docs`, `/openapi.json` and `/client.ts`. FastAPI and springdoc do the same by default. This is not a hole by itself, since hiding the docs does not protect a route: the check in the route does (`aemeath.RequireAuth()`, a session check). But a map of the API makes it quicker to find the one route you forgot to protect, so decide what fits:

**Public.** Fine for an API other people are meant to use. Nothing to change.

**Behind a login.** Register them on a group: they sit under its prefix and run its middlewares. The document and the client still cover every route of the app.

```go
func requireAdmin(next aemeath.HandlerFunc) aemeath.HandlerFunc {
	return func(c *aemeath.Ctx) error {
		if session.From(c).String("role") != "admin" {
			return aemeath.Forbidden("admins only")
		}
		return next(c)
	}
}

admin := app.Group("/admin", requireAdmin)
admin.EnableDocs(aemeath.Info{Title: "My API", Version: "1.0.0"}) // /admin/docs, /admin/openapi.json
admin.EnableClient()                                              // /admin/client.ts, /admin/schemas.ts, /admin/hooks.ts
```

**Off in production.** Register them only outside production, and let your frontend build write the TypeScript files with `app.WriteTypeScript("web/src/api")` instead of fetching `/client.ts`:

```go
if os.Getenv("APP_ENV") != "production" {
	app.EnableDocs(aemeath.Info{Title: "My API", Version: "1.0.0"})
	app.EnableClient()
}
```

The docs page loads `openapi.json` by a relative URL, so it also works behind a reverse proxy that serves the app under a prefix (`/api/docs`).

## Compression and secrets (BREACH)

`aemeath.Gzip()` makes responses smaller, and the size of a compressed response depends on what is in it. When one response holds a **secret** and also **shows back something the attacker chose** (a search term from the URL, a name from a form), an attacker who can make a victim's browser send many requests and can watch the size of the encrypted responses can recover the secret byte by byte, even over HTTPS. That attack is called BREACH.

- **CSRF tokens are safe:** `csrf.Token` returns a different string in every response (see [CSRF](#csrf)).
- **Other secrets are not**, for example an API key shown on a settings page, or personal data on a page that also shows back the search term. Do not compress those pages: register `Gzip()` on a group that serves only what may be compressed, instead of on the whole app.

```go
api := app.Group("/api", aemeath.Gzip()) // JSON that holds no secret next to the visitor's own input
```

Responses smaller than 1024 bytes are not compressed (`Gzip(min)` changes the limit), so an endpoint that returns only a short value, such as `{"token": "..."}`, does not leak through its size.
