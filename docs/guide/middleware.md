# Middleware & security

A middleware wraps every handler: it runs code before and after the
request, and can answer on its own. Aemeath's middlewares are plain
functions, `func(next aemeath.HandlerFunc) aemeath.HandlerFunc`, so your
own look exactly like the built-in ones.

## The usual stack

Middlewares run in the order they are registered; the first one is the
outermost.

```go
app.Use(
	aemeath.SecurityHeaders(),
	aemeath.RequestID(),
	aemeath.Logger(),          // outside Recover, so it logs the final status
	aemeath.Recover(),
	aemeath.Gzip(),
)
```

`Use` takes effect when a route first serves a request, so call it while
setting up the app, never while the server is running.

| Middleware | What it does |
| :--- | :--- |
| `SecurityHeaders()` | `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Cross-Origin-Resource-Policy: same-origin` (a route that serves files for other sites sets `cross-origin` itself), and HSTS over TLS |
| `RequestID()` | reads a safe `X-Request-Id` (`aemeath.HeaderRequestID`) or makes one, echoes it in the response and adds it to the logs |
| `Logger()` / `SlogLogger(l)` | one structured log record per request (see [What Aemeath logs](./observability.md#what-aemeath-logs)) |
| `Recover()` | turns a panic into a `500` and logs the stack |
| `Gzip(min...)` | compresses JSON and text for clients that accept it; leaves streams, tiny bodies and WebSockets alone |
| `Timeout(d)` | puts a deadline on `c.Context()`; `504` when a handler that honors it runs out. With one on the app and one on a group, the shorter counts |
| `MaxBodySize(n)` | replaces the default body cap, or that of the app, for a group or route; `-1` removes it |
| `RateLimiter(n, window)` | per-client fixed window, `429` with `Retry-After` |
| `RealIP(trusted...)` | takes the client address from `X-Forwarded-For` / `X-Real-IP`, but only from the proxies you trust |
| `CORS(cfg)` | CORS headers and preflight requests, for a frontend on another origin |

## Groups

A group shares a path prefix, middlewares and route options:

```go
admin := app.Group("/admin", authMiddleware)
admin.Options(aemeath.Tags("admin"), aemeath.RequireAuth())

aemeath.GET(admin, "/dashboard", dashboard) // GET /admin/dashboard
```

Set a group's options before its routes, and its middlewares and options
before its sub-groups. The other way round panics at startup, because
the earlier routes would silently miss them (a login check, for example).

## Writing your own

```go
func timing(next aemeath.HandlerFunc) aemeath.HandlerFunc {
	return func(c *aemeath.Ctx) error {
		start := time.Now()
		err := next(c)
		c.Logger().Info("handled", "path", c.R.URL.Path, "took", time.Since(start))
		return err
	}
}
```

Return the error of `next` unchanged: the framework turns it into the
response (an `*aemeath.HTTPError` keeps its status, anything else is a
`500`). Store a value for later handlers with `c.Set(key, v)` and read it
with `c.Value(key)`.

An authentication middleware of your own calls `c.MarkAuthenticated()`
once it has verified the caller. `jwt.Middleware` does this for you. A
route with `aemeath.RequireAuth()` answers `401` to every request that no
middleware marked, and is documented as protected in the OpenAPI docs;
`c.Authenticated()` reports the mark.
When you know who the caller is, call `c.MarkAuthenticatedAs(id)` instead:
the logs then say [who did it](./observability.md#who-did-it).

```go
func sessionAuth(next aemeath.HandlerFunc) aemeath.HandlerFunc {
	return func(c *aemeath.Ctx) error {
		if session.From(c).String("user") != "" {
			c.MarkAuthenticated()
		}
		return next(c)
	}
}
```

## CORS

You do **not** need CORS when the pages come from the same origin as the
API, or from a dev server that proxies `/api` to it. When a frontend on
another origin calls the API, list exactly that origin:

```go
app.Use(aemeath.CORS(aemeath.CORSConfig{
	AllowOrigins:     []string{"https://app.example.com"},
	AllowCredentials: true, // only when the browser must send cookies
}))
```

`CORS()` without a config allows every origin without credentials. On an
internal network that lets any page a visitor opens read the API, so the
examples never use it. An empty `AllowOrigins`, or credentials together
with the `*` origin, panics at startup instead of opening the API by
accident.

## Behind a reverse proxy

Behind Railway, Fly.io, Render, nginx or a Kubernetes ingress, every
request comes from the proxy's address. Put `RealIP` first, so the rate
limiter and the logs see the real client:

```go
app.Use(
	aemeath.RealIP(aemeath.PrivateNetworks()...),
	aemeath.RateLimiter(100, time.Minute),
)
```

Forwarding headers from any other address are ignored, so clients cannot
spoof them. Only use `PrivateNetworks()` when the app cannot be reached
directly from the internet; otherwise list your proxy's addresses.

Vite's development proxy is such a proxy: everybody who opens
`http://your-computer:5173` arrives as `127.0.0.1` and shares one limit,
so one person's wrong passwords block the others. Let Vite pass the
address on, and trust only your own computer. `PrivateNetworks()` also
trusts the phones on your Wi-Fi, and one of those could then send a made-up
address with each try and never reach the limit:

```ts
server: { proxy: { "/api": { target: "http://localhost:3000", changeOrigin: false, xfwd: true } } }
```

```go
app.Use(aemeath.RealIP("127.0.0.1", "::1"))
```

`RateLimiter` counts in memory, per process, and tracks at most 100,000
clients one by one (`aemeath.RateLimitMaxClients(n)` changes it). See
[Protecting against DDoS](./ddos.md) for what to put in front of it.

## Static files

```go
app.Static("/public", "./public")
```

`Static` never lists a directory, never serves a dotfile (`.env`,
`.git`), and never follows a path or link out of the folder. Every file
is sent with `X-Content-Type-Options: nosniff`, and a file of unknown
type as `application/octet-stream`, so a folder of user uploads cannot
become stored XSS. Global middlewares apply to these files too.

Everything else in the folder is public, without a login. A backup
(`backup.sql`, `env.bak`), a database file or an export with a name that
can be guessed (`report-2026-01.pdf`) is served to anyone who asks for
it. Keep those outside the folder. For files that only some people may
read, store them elsewhere with `storage` and send them from a route that
checks who asks, with `c.File`.

### A React or Vue app

```go
app.SPA("/", "web/dist")
```

`SPA` is `Static` for a single-page app. The app draws `/tasks/7` itself, so there is no such file, and with `Static` reloading that page is a `404`. `SPA` answers it with `index.html`. Register your API as usual; its routes win.

- Only a browser that opens a page gets `index.html` (the request accepts `text/html`). A missing script or picture, or a `fetch` to an API route that does not exist, stays a `404` instead of coming back as HTML.
- `index.html` is sent with `Cache-Control: no-cache`, so after a deploy browsers load the new version.

## Health checks

```go
app.EnableHealth() // GET /healthz and GET /readyz
app.AddReadyCheck("search", func(ctx context.Context) error {
	return pingSearch(ctx)
})
```

`/healthz` answers `200` while the process runs. `/readyz` answers `503`
when a ready check (an `aemeath.HealthCheck`) fails, or once the server
is shutting down. The database and cache plugins add their own checks.

## Errors

A handler returns an error; the framework writes it as JSON
(`{"error": "..."}`). These helpers make one with the right status:

| Helper | Status |
| :--- | :--- |
| `BadRequest(msg)` | 400 |
| `Unauthorized(msg)` | 401 |
| `Forbidden(msg)` | 403 |
| `NotFound(msg)` | 404 |
| `MethodNotAllowed(msg)` | 405 |
| `Conflict(msg)` | 409 |
| `PayloadTooLarge(msg)` | 413 |
| `UnsupportedMediaType(msg)` | 415 |
| `UnprocessableEntity(msg)` | 422 |
| `TooManyRequests(msg)` | 429 |
| `InternalError(msg)` | 500 |
| `NewError(code, msg)` | any |

Any other error becomes a `500` whose message is not shown to the client
(it is logged instead), so internal details never leak.
