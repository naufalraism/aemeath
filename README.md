<p align="center">
  <img src="docs/public/logo.svg" width="96" alt="Aemeath logo">
</p>

# Aemeath 🚀

[![Go](https://github.com/naufalraism/aemeath/actions/workflows/go.yml/badge.svg)](https://github.com/naufalraism/aemeath/actions/workflows/go.yml)
[![golangci-lint](https://github.com/naufalraism/aemeath/actions/workflows/golangci-lint.yml/badge.svg)](https://github.com/naufalraism/aemeath/actions/workflows/golangci-lint.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/naufalraism/aemeath.svg)](https://pkg.go.dev/github.com/naufalraism/aemeath)
[![GitHub release](https://img.shields.io/github/v/release/naufalraism/aemeath?sort=semver&display_name=tag&cacheSeconds=3600)](https://github.com/naufalraism/aemeath/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

**Write your API once in Go. Get the docs, the TypeScript client, the Zod schemas and the React hooks for free.**

🌐 [Website](https://aemeath-go.vercel.app) · 📚 [Documentation](https://naufalraism.github.io/aemeath/) · 🛠️ [CLI](https://github.com/naufalraism/aemeath-cli)

Aemeath is a Go web framework built on the standard `net/http` (Go 1.22+ `ServeMux` patterns). You describe each route with a plain input struct and an output struct. From those same structs Aemeath derives request binding, validation, OpenAPI, a typed TypeScript client, Zod schemas and TanStack Query hooks, and they all follow the **same rules the server enforces**.

> **Status:** pre-1.0. The API may still change between minor versions. See the [changelog](CHANGELOG.md).
> The core package has **no third-party dependencies**; plugins live in their own packages (see [Packages](#-packages)).

## ✨ Features

- **Type-safe routes**: define request/response structs once; binding and validation are automatic.
- **Rich validation**: `required`, `min`, `max`, `len`, `gt/gte/lt/lte`, `oneof`, `email`, `url`, `uuid`, `date`, `pattern`. Every failure (up to 100 per request) is reported at once as a `422` with per-field errors.
- **One source of truth**: the same tags drive the server, the OpenAPI document (`$ref` components, constraints, security, error schemas), the TypeScript client, the Zod schemas and the React Query hooks.
- **Binding** from path, query (including repeated keys), headers, cookies, JSON, and **forms and file uploads** (`form:` tag, type detected from the file's bytes, size limits); embedded structs; `time.Time`, UUIDs and any `encoding.TextUnmarshaler`.
- **Typed dependencies**: `aemeath.Get[*gorm.DB](c)`, checked by the compiler, instead of a value looked up by a string key and cast.
- **Operations**: request IDs, structured logging (`slog`), gzip, timeouts, `/healthz` and `/readyz`, graceful shutdown.
- **Authentication**: sessions (memory or Redis), CSRF protection, JWT with shared secret, public key or JWKS (RS256, ES256, EdDSA), and OpenID Connect login with PKCE.
- **Databases**: SQLite, PostgreSQL and MySQL/MariaDB through one plugin API.
- **Observability**: Prometheus metrics and W3C tracing exported over OTLP, with no third-party dependency.
- **Realtime**: Server-Sent Events and WebSockets.
- **Testing**: `aetest` calls your app in-process through the same typed endpoints.
- **Security by default**: strict JWT, same-origin WebSockets, no directory listings, no CORS wildcard with credentials.

---

## 📊 Performance

Aemeath adds typed binding and validation on top of `net/http` for a small fixed cost per request. Under load over real TCP that cost all but disappears.

### Under load

Requests per second as a share of plain `net/http` (higher is better), with the p99 latency. Median of three 30-second runs, 0 errors in about 19 million requests. `POST /users` validates a name (3 to 50 characters) and an email.

| Route | Connections | `net/http` | **Aemeath** | Gin |
| :--- | :--- | :--- | :--- | :--- |
| `GET /hello` | 50 | 53,641 req/s · p99 4.2 ms | **100% · p99 4.3 ms** | 104% · p99 4.1 ms |
| `GET /hello` | 200 | 62,079 req/s · p99 12.8 ms | **99% · p99 13.0 ms** | 101% · p99 12.5 ms |
| `POST /users` | 50 | 47,222 req/s · p99 4.9 ms | **97% · p99 5.0 ms** | 98% · p99 4.9 ms |
| `POST /users` | 200 | 52,793 req/s · p99 15.7 ms | **97% · p99 16.8 ms** | 94% · p99 19.6 ms |

**Stress test** (measured with v0.18.0 on 29 November; 50 up to 1,600 connections, one 15-second run each): throughput stops growing at 200 to 400 connections (around 63,000 to 66,000 req/s for `GET /hello` and 51,000 to 55,000 for `POST /users`), after which latency grows instead, for all three servers. None of them returned a single error in about 31 million requests; memory grew to about 100 MiB at 1,600 connections for all three (Aemeath 103 MiB). Under heavy `POST` load Aemeath's p99 stayed between `net/http` and Gin up to 800 connections (52.6 ms against 45.6 and 56.3 ms) and matched Gin at 1,600 (78.9 against 78.4 ms; `net/http` 71.1 ms). For `GET /hello` at 1,600 connections its p99 was the highest of the three (56.6 ms against 49.3 and 50.7 ms), in a single run.

Measured on 30 November 2026 with Aemeath v0.24.0, Go 1.27.4 on Windows, Intel i7-10750H (12 threads), on mains power. Every row runs on a server process of its own, so its memory is that row's peak. The servers and the load generator share that machine, so the absolute numbers are lower than on a real server; the comparison is what matters. Reproduce with `cd benchmarks && go run ./load all` (stress: `go run ./load all -c 50,100,200,400,800,1600 -d 15s -runs 1`).

**Spike test** (v0.26.0, 6 December, `go run ./load spike` with Chrome and other heavy apps closed): `GET /hello` at 50 connections for 10 seconds, then 1,600 at once for 10 seconds, then 50 again for 20 seconds.

| Server | Steady | Spike | Worst p99 in spike | Refused during spike | Back to normal after | Goroutines before → after |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `net/http` | 52,358 req/s | 56,241 req/s | 333 ms | 3,777 | 0 s | 4 → 3 |
| **Aemeath** | **53,201 req/s** | **57,950 req/s** | **268 ms** | **3,267** | **0 s** | **3 → 3** |
| Gin | 54,940 req/s | 58,662 req/s | 397 ms | 5,129 | 0 s | 3 → 3 |

Every failed request, for all three servers, was a connection refused by Windows before the server saw it (`dial`, errno 10061): when 1,550 connections arrive in the same instant, the operating system's queue of connections waiting to be accepted fills up and it turns the rest away. That is about 0.6% to 0.9% of the requests during the spike, nothing outside it, and no request that reached a server failed. The stress test above opened the same 1,600 connections gradually without a single error. All three were back to their steady p99 within the first second after the spike, with no goroutines left behind. An earlier run with Chrome open gave the same picture. In production a reverse proxy or load balancer in front absorbs such bursts.

### Microbenchmark

*A single JSON route using `httptest`, no network (lower is better).*

| Framework | Time (ns/op) | Memory (B/op) | Allocations |
| :--- | :--- | :--- | :--- |
| `net/http` (baseline) | 1,131 | 1,040 B | 10 |
| **Aemeath** | **1,915** | **1,153 B** | **12** |
| Gin | 2,220 | 1,433 B | 16 |

That table is the median of ten runs of `go test -run '^$' -bench 'NetHTTP|Gin|Aemeath' -benchmem -count 10 -benchtime 2s` on 30 November 2026, with Aemeath v0.24.0 and Go 1.27.4 on the same i7-10750H, on mains power. On battery power the same laptop gave times four to five times higher for all three, so only compare numbers from one run: here Aemeath takes about 1.69 times as long as `net/http` and 0.86 times as long as Gin. A microbenchmark says nothing about real-world throughput, where your handlers and database dominate.

Allocation counts do not depend on the machine (they do depend on the Go version), so they are the part worth watching. The framework's own benchmarks, which also count building the test request, on the current code with Go 1.27:

| Route | Allocations | Memory |
| :--- | :--- | :--- |
| plain `GET`, no input | 15 | 1,496 B |
| JSON `POST`, two validated fields | 30 | 7.2 KB |

Both include the cost of building the test request. To tell `{"website": ""}` from a missing key, Aemeath reads the JSON body a second time, but only when a validated value turns out to be empty; a body whose validated values are all filled in is decoded once. Measure your own routes:

```bash
go test -run '^$' -bench . -benchmem .      # Aemeath alone
cd benchmarks && go test -bench . -benchmem -count 5 -benchtime 2s   # comparison with Gin and Fiber
cd benchmarks && go run ./load all                                    # load test over TCP: net/http, Aemeath, Gin
cd benchmarks && go run ./load spike                                  # spike: 50 → 1600 → 50 connections, errors and recovery time
```

Fiber is intentionally not listed because its `app.Test` helper goes through an in-memory connection and is not comparable to calling `ServeHTTP` directly.

## 📦 Installation

Requires the Go version declared in [`go.mod`](go.mod) (currently **Go 1.27**). Use its latest patch release: security fixes to the standard library ship only there.

```bash
go get github.com/naufalraism/aemeath
```

## ⚡ Aemeath CLI

Scaffold a project, generate CRUD handlers and tests, and run a hot-reload dev server.

```bash
go install github.com/naufalraism/aemeath-cli/cmd/aemeath@latest   # or download a binary from the CLI's Releases page

aemeath new my-app                       # a minimal API
aemeath new my-app --template db         # + SQLite and a Task resource
aemeath new my-app --template fullstack  # + a React + TypeScript app that uses the generated client
aemeath generate api Product --db        # CRUD handlers + tests, registered in main.go for you
aemeath generate job SendEmail           # a background job on the job runner
aemeath dev --ts-out web/src/api         # hot reload that also rewrites the TypeScript files
```

[View the Aemeath CLI repository](https://github.com/naufalraism/aemeath-cli)

---

## 🚀 Quick Start

```go
package main

import (
	"log"

	"github.com/naufalraism/aemeath"
)

type HelloIn struct {
	Name string `path:"name"`
	Lang string `query:"lang" validate:"oneof=en es"`
}

type HelloOut struct {
	Message string `json:"message"`
}

func main() {
	app := aemeath.New()
	app.Use(aemeath.Logger(), aemeath.Recover())

	aemeath.GET(app, "/hello/{name}", func(c *aemeath.Ctx, in HelloIn) (HelloOut, error) {
		greeting := "Hello"
		if in.Lang == "es" {
			greeting = "Hola"
		}
		return HelloOut{Message: greeting + ", " + in.Name}, nil
	}, aemeath.Summary("Greet a user"))

	app.EnableDocs(aemeath.Info{Title: "Hello API", Version: "1.0.0"}) // /docs, /openapi.json
	app.EnableClient()                                               // /client.ts, /schemas.ts, /hooks.ts

	if err := app.Listen(":3000"); err != nil { // graceful shutdown included
		log.Fatal(err)
	}
}
```

```bash
curl "http://localhost:3000/hello/Aemeath?lang=es"
# {"message":"Hola, Aemeath"}
curl "http://localhost:3000/hello/Aemeath?lang=fr"
# 422 {"error":"validation failed","errors":[{"field":"lang","rule":"oneof","param":"en es","message":"must be one of: en, es"}]}
```

---

## 🧭 Routing & Binding

| Tag | Source | Methods |
| :--- | :--- | :--- |
| `path:"name"` | URL path parameter, e.g. `/users/{id}` (the route must have `{name}`) | all |
| `query:"name"` | query string; slices use repeated keys (`?tag=a&tag=b`) | all |
| `header:"X-Name"` | request header | all |
| `cookie:"name"` | request cookie | all |
| `json:"name"` | JSON request body | `POST`, `PUT`, `PATCH` |

- Path/query/header/cookie values override anything with the same name in the body.
- Supported parameter types: `string`, integers, floats, `bool` (`true`/`false`, `1`/`0`, and `on`/`off`, which an HTML checkbox sends), pointers and slices of those (slices: query only), and any type implementing `encoding.TextUnmarshaler` (`time.Time` as RFC 3339, UUID types, ...).
- Embedded structs are flattened, exactly like `encoding/json` does, and can carry path/query/header tags (handy for shared pagination structs).
- A `json`-tagged field on a `GET`/`DELETE` route is **never bound** (no body). Aemeath logs a warning at startup; use `query:"..."`.
- Unknown paths return `404`; known paths with the wrong method return `405` with an `Allow` header. Both pass through your global middlewares.

```go
aemeath.POST(app, "/users", handler, aemeath.Status(201))        // custom success status
aemeath.DELETE(app, "/users/{id}", handler, aemeath.Status(204)) // 204 sends no body
```

### Errors

Return `aemeath.NewError(code, msg)` (or `BadRequest`, `NotFound`, `Conflict`, `Forbidden`, ...) to send `{"error": "message"}`. Any other error becomes a generic `500` and is only logged. Replace the responder with `app.OnError(func(c *aemeath.Ctx, err error) { ... })` (use `aemeath.AsHTTPError(err)` for the status).

### Responses you write yourself

Use the `Handled` output type when the handler sends the response itself:

```go
aemeath.GET(app, "/old", func(c *aemeath.Ctx, _ struct{}) (aemeath.Handled, error) {
	return aemeath.Handled{}, c.Redirect(http.StatusMovedPermanently, "/new")
})
```

`Ctx` also has `SetCookie`, `File`, `Text`, and `SSE()` for Server-Sent Events:

```go
sse, err := c.SSE()          // no overall write timeout; c.Context() ends on disconnect and at shutdown
sse.Send("tick", map[string]int{"n": 1})
```

Each `Send` must reach the client within 10 seconds (`sse.SetWriteTimeout` changes it, 0 turns it off). A client that stops reading but keeps the connection open gets an error from `Send` instead of holding the handler forever; a stream that is only quiet between events is not affected.

---

## 🛡️ Validation

```go
type CreateUserIn struct {
	Name  string   `json:"name"  validate:"required,min=3,max=50" description:"Display name" example:"Ana"`
	Email string   `json:"email" validate:"required,email"`
	Role  string   `json:"role"  validate:"oneof=admin user guest"`
	Age   *int     `json:"age"   validate:"required,gte=18,lt=120"`
	Tags  []string `json:"tags"  validate:"max=5"`
	Site  string   `json:"site"  validate:"url"`
}
```

| Rule | Applies to | Meaning |
| :--- | :--- | :--- |
| `required` | all | present and non-empty |
| `min=N`, `max=N` | string (characters), slice/map (items), number (value) | inclusive bounds |
| `len=N` | string, slice, map | exactly N |
| `gt`, `gte`, `lt`, `lte` | numbers | comparisons |
| `oneof=a b c` | string, number | one of the space separated values |
| `email`, `url`, `uuid` | string | `email`: `local@domain.tld` (non-ASCII letters allowed; `a@b` is refused). `url`: absolute http/https. `uuid`: 8-4-4-4-12 hex, any version. The generated Zod schemas and OpenAPI use the same patterns as the server |
| `date` | string | A day that exists, `YYYY-MM-DD` (`2026-02-30` is refused) |
| `pattern=REGEX` | string | regular expression (RE2); must be the last rule (it may contain commas) |

How it behaves:

- **All** failures are collected and returned together as `422`:
  `{"error":"validation failed","errors":[{"field":"age","rule":"gte","param":"18","message":"must be at least 18"}]}`. Nested fields are named `address.city`, `items[1].qty`, `extra[home].city`.
- Rules other than `required` only run when a value was provided, so an optional field can still be constrained. In a **JSON body**, a key that is present is provided, even when it is empty: `{"website": ""}` fails `url` and `{"tags": []}` fails `min=1`; leave the key out (or send `null`) for "no value". In **forms and query strings** an empty value counts as not sent, because an HTML form always submits its empty inputs. The generated Zod schemas do the same.
- For **scalars** (`int`, `bool`, `float`) with `required` you **must** use a pointer so "not sent" differs from "sent as zero". Aemeath panics at **startup** for that, for `required`+`omitempty`, and for unknown or misapplied rules (`min` on a bool, `email` on a number, a bad regex, ...). A typo never becomes a silent runtime bug.
- Nested structs, pointers to structs, slices and maps of structs are validated recursively; recursive types are supported.
- Checks only your handler can make: `return aemeath.ValidationError(aemeath.FieldError{Field: "email", Rule: "unique", Message: "is already taken"})`.
- Malformed input (invalid JSON, `?page=abc`) is a `400`; a body over 1 MiB (`app.SetMaxBodyBytes`) is `413`; every other body, including one a handler reads itself from `c.R.Body`, is capped at 32 MiB by default (`app.SetMaxRequestBytes`) and returning the read error gives `413`; a JSON body whose `Content-Type` is missing or not JSON is `415`. With `curl -d`, add `-H 'Content-Type: application/json'`.

---

## 🗂️ Route Groups & Middleware

```go
admin := app.Group("/admin", authMiddleware)
admin.Options(aemeath.Tags("admin"), aemeath.RequireAuth()) // before the routes: applies to all of them

aemeath.GET(admin, "/dashboard", dashboard)
v1 := app.Group("/api/v1")
users := v1.Group("/users") // inherits /api/v1 and its middlewares
```

- A group's `"/"` route matches the prefix exactly (`/admin`), not everything below it.
- Register a group's middlewares and options **before** creating sub-groups; a sub-group copies them when it is created.

### Middleware

Middlewares run in the order they are registered (the first one is the outermost):

```go
app.Use(
	aemeath.SecurityHeaders(),
	aemeath.RequestID(),
	aemeath.Logger(),          // outside Recover, so it logs the final status (a recovered panic shows as 500)
	aemeath.Recover(),
	aemeath.Gzip(),
	aemeath.MaxBodySize(2<<20),
)

// Only when a frontend on another origin calls this API, and only for it:
app.Use(aemeath.CORS(aemeath.CORSConfig{AllowOrigins: []string{"https://app.example.com"}}))
```

| Middleware | What it does |
| :--- | :--- |
| `Logger()` / `SlogLogger(l)` | access log, one structured record per request (method, path without the query string, status, duration_ms, remote address, request_id; never bodies, headers or cookies, see [What Aemeath logs](docs/guide/observability.md#what-aemeath-logs)), to the app's logger (`app.SetLogger`) / to `l`, for example a file of its own; keeps `http.Flusher`/`Hijacker` working |
| `Recover()` | recovers panics, logs the stack, answers `500` |
| `RequestID()` | reads a safe `X-Request-Id` or makes one; echoed in the response and the logs |
| `CORS(cfg...)` | CORS headers and preflight. Not needed when the pages come from the same origin (or a dev server's proxy); otherwise list the origins in `CORSConfig.AllowOrigins`. `CORS()` allows any origin without credentials, which on an internal network lets any page a visitor opens read the API. One `CORSConfig` at most; an empty `AllowOrigins`, or credentials with the `*` origin, panics at startup |
| `SecurityHeaders()` | `X-Frame-Options`, `X-Content-Type-Options`, `Referrer-Policy`, `Cross-Origin-Resource-Policy`, HSTS (only over TLS) |
| `Gzip(min...)` | compresses JSON/text for clients that accept it; leaves streams, tiny bodies and WebSockets alone. Keep it off pages that hold a secret next to what a visitor typed ([BREACH](docs/guide/auth.md#compression-and-secrets-breach)) |
| `Timeout(d)` | deadline on `c.Context()`; `504` when a handler that honors the context runs out |
| `MaxBodySize(n)` | sets the body limit in place of the default cap (raise it on an upload group, `-1` removes it; the one nearest to the route counts); reading past it is `413` |
| `RateLimiter(n, window)` | per-IP fixed window; sends `Retry-After` on `429`; tracks up to 100,000 clients one by one (`RateLimitMaxClients`) |
| `RealIP(trusted...)` | behind trusted proxies, takes the client address from `X-Forwarded-For` / `X-Real-IP` |

> **Behind a reverse proxy** (Railway, Fly.io, Render, a Kubernetes ingress), every request comes from the proxy's address. Put `aemeath.RealIP(aemeath.PrivateNetworks()...)` before `RateLimiter` and the loggers so they see the real client. Headers from any other address are ignored, so clients cannot spoof them; only use `PrivateNetworks` when the app is not reachable directly from the internet.

### Health checks

`app.EnableHealth()` adds `GET /healthz` (liveness) and `GET /readyz` (readiness: `200`, or `503` when a check added with `app.AddReadyCheck(name, fn)` fails). The database and cache plugins register their own checks.

On Kubernetes or behind another load balancer, add `app.SetShutdownDelay(10 * time.Second)`: after SIGTERM, `/readyz` answers `503` at once while the server keeps serving for that long, so traffic is moved away before connections are refused. The default is `0`.

---

## 📦 Packages

Import only what you use; each plugin's dependencies are only compiled into your binary if you import it.

| Package | Provides | Third-party dependency |
| :--- | :--- | :--- |
| `aemeath` (core) | routing, validation, OpenAPI, TypeScript/Zod/hooks generators, middleware (Logger, Recover, CORS, Gzip, RateLimiter, ...), static files, local file storage | **none** |
| `aemeath/aetest` | in-process typed test client | none |
| `aemeath/jwt` | Bearer auth: secret (HS*), public key (RS*/PS*/ES*/EdDSA) or JWKS URL; `jwt.Issue` | `golang-jwt/jwt` |
| `aemeath/session` | server-side sessions (`MemoryStore`; Redis store in `aemeath/cache`) | none |
| `aemeath/password` | password hashes (PBKDF2-SHA256, 600,000 iterations): `Hash`, `Check`, `Outdated` | none |
| `aemeath/csrf` | CSRF token + Origin checks for cookie auth | none |
| `aemeath/oidc` | OpenID Connect login: discovery, PKCE, nonce, ID-token verification | `golang-jwt/jwt`, `golang.org/x/oauth2` |
| `aemeath/metrics` | Prometheus metrics and an HTTP middleware | none |
| `aemeath/tracing` | W3C Trace Context and an OTLP/HTTP span exporter | none |
| `aemeath/ws` | WebSocket upgrade (same-origin by default) | `coder/websocket` |
| `aemeath/db` | GORM plugin: `db.From`, `db.Translate`, options | `gorm` |
| `aemeath/db/sqlite`, `aemeath/db/postgres`, `aemeath/db/mysql` | SQLite (pure Go), PostgreSQL and MySQL/MariaDB drivers for the same plugin: a project compiles only the one it imports | `glebarez/sqlite` / `gorm.io/driver/postgres` / `mysql` |
| `aemeath/cache` | Redis plugin and Redis session store | `go-redis` |
| `aemeath/mailer` | SMTP mailer (TLS required for remote servers) | none |
| `aemeath/oauth2` | OAuth2 login for providers without OpenID Connect (GitHub, ...): state kept and checked in the session | `golang.org/x/oauth2` |
| `aemeath/jobs` | background jobs: queue, workers, retries, periodic jobs | none |

### Plugins and typed dependencies

A plugin provides a service once at startup; handlers read it with a type-safe getter:

```go
plugin, err := sqlite.Open("app.db", db.WithModels(&User{})) // migrates your models
if err != nil { log.Fatal(err) }
if err := app.RegisterPlugin(plugin); err != nil { log.Fatal(err) } // also adds a "database" readiness check

aemeath.GET(app, "/users", func(c *aemeath.Ctx, _ struct{}) ([]User, error) {
	var users []User
	return users, db.From(c).Find(&users).Error // *gorm.DB; panics with a clear message if not registered
})
```

Your own services work the same way: `aemeath.Provide(app, mySvc)` then `aemeath.Get[*MySvc](c)` / `aemeath.MustGet[*MySvc](c)` (for an interface, `aemeath.Provide[MyIface](app, impl)`).

JWT:

```go
group := app.Group("/api", jwt.Middleware(jwt.Config{SecretKey: os.Getenv("JWT_SECRET")}))
group.Options(aemeath.RequireAuth()) // 401 unless a middleware authenticated the caller; also documented in /docs
// in a handler: jwt.UserID(c), jwt.Claims(c)
```

Tokens must carry `exp` unless `AllowNoExpiry` is set; an empty secret panics at startup.

Sessions, CSRF, OpenID Connect, PostgreSQL/MySQL, forms, logging, metrics and tracing have their own pages in the [documentation](https://naufalraism.github.io/aemeath/): [Authentication](docs/guide/auth.md), [Databases](docs/guide/database.md), [Forms and uploads](docs/guide/forms.md), [Logging, metrics and tracing](docs/guide/observability.md), and a [step-by-step tutorial](docs/guide/tutorial.md) whose finished code is [`examples/notes`](examples/notes).

```go
// A form with a validated image upload
type AvatarIn struct {
	Name   string                `form:"name" validate:"required"`
	Avatar *multipart.FileHeader `form:"avatar" accept:"image/png,image/jpeg" maxsize:"2MB" validate:"required"`
}

// Postgres instead of SQLite
plugin, err := postgres.Open(os.Getenv("DATABASE_URL"), db.WithModels(&User{}))

// Sessions + CSRF for a browser app
app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore()}), csrf.Middleware(csrf.Config{}))
```

Other notes:

- `db` and `cache` close their connection when the server shuts down; register your own cleanup with `app.OnShutdown(func(ctx context.Context) error { ... })` (hooks run in reverse order, each with 10 seconds of its own).
- `storage.Local` (`storage.NewLocal(dir)`, registered with `aemeath.Provide[storage.Storage](app, ...)`) stores uploads on disk. `Save(c.Context(), name, file)` returns a unique stored name (`<unix>_<random>_<original>`) and strips any directory part, replaces control and invisible formatting characters with `_`, and appends `.txt` to names a browser would render or run (`.html`, `.svg`, `.xsd`, `.js`, ...). `Static` sends every file with `X-Content-Type-Options: nosniff`, a file of unknown type as `application/octet-stream` and an XML file with `Content-Security-Policy: sandbox`, so a served upload folder cannot become stored XSS. It does **not** reject file types: use the `accept` tag, which checks the file's bytes. Files are private to the server's user (mode `0600` on Linux and macOS; on Windows, access follows the folder's permissions); if a reverse proxy must read them, set `FileMode` and `DirMode` (for example `0o644` and `0o755`).
- For login, `oidc` (Google, Microsoft, ...) and `oauth2` (GitHub, ...) both keep the `state` in the server-side session and check it: call `Begin` on the login route and `Complete` on the callback, behind `session.Middleware`. See `examples/basic`.
- WebSockets only accept **same-origin** browser connections by default. To allow others, list them: `ws.Upgrade(c, ws.Config{TrustedOrigins: []string{"https://app.example.com"}})`. Messages are limited to 1 MiB (`ReadLimit`), and a connection whose client stops answering pings is closed after 60 seconds (`IdleTimeout`; the server pings every 30 seconds, and browsers answer by themselves). The connection is a [`coder/websocket`](https://github.com/coder/websocket) `*websocket.Conn`: `conn.Read(c.Context())` and `conn.Write(c.Context(), kind, data)`. A handler that only writes calls `ctx := conn.CloseRead(c.Context())` once, so pings and the close handshake are still answered.

---

## ⏱️ Background jobs

`aemeath/jobs` runs work inside the process: a bounded queue, a pool of workers, retries with exponential backoff and periodic jobs. It stops cleanly when the server shuts down.

```go
type SendWelcomeEmail struct{ To string }

func (j *SendWelcomeEmail) Run(ctx context.Context) error { /* ... */ return nil }

runner := jobs.New(jobs.WithWorkers(4), jobs.WithRetries(2))
if err := app.RegisterPlugin(runner); err != nil { log.Fatal(err) } // starts the workers; stops them on shutdown

// in a handler:
if err := jobs.From(c).Enqueue(&SendWelcomeEmail{To: user.Email}); err != nil { // never blocks
	return err // jobs.ErrQueueFull when there is no room
}

if err := runner.Every(time.Hour, &CleanupExpiredSessions{}); err != nil { // a tick is skipped while the previous run is unfinished
	log.Fatal(err) // jobs.ErrClosed: the runner has stopped
}
```

A job that returns an error or panics is retried (3 attempts by default); the final failure is logged with `slog`. **The queue is in memory**: jobs that are waiting when the process crashes are lost, so use a durable queue for work that must never be lost. `aemeath generate job SendEmail` creates the job and registers the runner in `main.go`.

---

## 🧰 TypeScript: client, Zod schemas, React hooks

`app.EnableClient()` serves three files generated from your Go types; `app.WriteTypeScript("web/src/api")` writes them to disk.

| File | Needs | What it is |
| :--- | :--- | :--- |
| `client.ts` | nothing | typed `fetch` client, `ApiError` with per-field `errors` |
| `schemas.ts` | `zod` 4.5 or later | one Zod schema per type, plus `<operation>BodySchema`, `...QuerySchema`, `...PathSchema`, `...HeadersSchema` |
| `hooks.ts` | `@tanstack/react-query` v5 | `createHooks(client)`: `GET` → `useQuery`, everything else → `useMutation` |

With the [Aemeath CLI](https://github.com/naufalraism/aemeath-cli) you do not even have to open the URL:

```bash
aemeath ts --out web/src/api           # build the project, write the three files, exit
aemeath dev --ts-out web/src/api       # hot reload that also rewrites them after every successful build
```

The CLI cannot read Go types from outside, so it builds your program and runs it with `AEMEATH_TS_OUT=<dir>`; `app.Listen` sees the variable, writes the files and returns without serving. Nothing to add to `main.go`, but code that runs before `Listen` (opening a database, ...) does run. Files whose content did not change are left untouched, so Vite or webpack do not reload for nothing.

```ts
import { createClient } from "./client";
import { postUsersBodySchema } from "./schemas";
import { createHooks } from "./hooks";

const client = createClient({ baseUrl: "http://localhost:3000" });
const { useGetUsers, usePostUsers } = createHooks(client);

postUsersBodySchema.safeParse(formValues); // the same rules the server enforces
```

The generated Zod schemas and the server make the same accept/reject decision: a test compares them on more than 120,000 values in node, and 4,000 random regular expressions on 140 strings each. A few details:

- **Input**: a field is required only if it has `validate:"required"` (or is a non-pointer struct containing a required field). `oneof` becomes a literal union / `z.enum`. Constraints appear as JSDoc and Zod checks. A required pointer is not nullable.
- **Output**: a field is required unless it has `json:",omitempty"`. Nil slices and maps are sent as `[]` and `{}`, so a list is never `null` (`Array<T>`, `Record<K, V>`); a nil pointer is `null`.
- `pattern` rules are Go (RE2) expressions. They are translated so that JavaScript (with the `u` flag) accepts exactly the same strings: `.` is `[^\n]`, `\s` is `[\t\n\f\r ]`, `\pL` and `[[:alpha:]]` are spelled the JavaScript way, and so on. The few constructs with no faithful translation (`(?m)`, flags in the middle of a pattern, `\b` or `\p` together with `(?i)`) are left out of Zod and OpenAPI; the server still enforces them.
- Cookie parameters are not part of the browser client (the browser manages cookies).
- The function name comes from `aemeath.OperationID("...")`, or from the method and path (`getHelloByName`).

### Go client and tests

Share one contract between server and client, and call it in tests without a network:

```go
var Hello = aemeath.NewEndpoint[HelloIn, HelloOut]("GET", "/hello/{name}")

aemeath.Register(app, Hello, handler)                                    // server
out, err := Hello.Call(ctx, aemeath.NewClient("http://localhost:3000"), HelloIn{Name: "Ana"}) // real client
out, err = Hello.Call(ctx, aetest.NewClient(app), HelloIn{Name: "Ana"})  // in-process, for tests
```

Responses with status ≥ 400 are returned as `*aemeath.HTTPError`, with `Errors` set for validation failures. Zero values of non-pointer parameters are omitted; use a pointer (`*bool`, `*int`) to send an explicit `false` or `0`.

---

## 📖 OpenAPI

```go
app.EnableDocs(aemeath.Info{Title: "My API", Version: "1.0.0"})
```

`GET /openapi.json` (OpenAPI 3.0.3) and `GET /docs` (the Scalar UI, loaded from a CDN). Named structs reached from an output, and named structs reached *inside* an input (a shared `Address`, for example), become `components.schemas` entries (`$ref`), the latter named `<Type>Input`; the input struct of the operation itself is written into the operation rather than as a component, validation rules become constraints (`minLength`, `enum`, `format`, ...), `description`/`example` struct tags are used (an `example` must be a value of the field's type, written as JSON for a list or an object; registration refuses one that is not), and every operation documents `400`/`422`/`500` (plus `401` with `aemeath.RequireAuth()`). Extra route options: `Description`, `Deprecated`, `Tags`, `Summary`, `OperationID`.

Both are public. To show them only to admins, register them on a group: `admin := app.Group("/admin", requireAdmin); admin.EnableDocs(info)` serves `/admin/docs` behind the group's middlewares (`admin.EnableClient()` works the same way). See [API docs in production](docs/guide/auth.md#api-docs-in-production) for the trade-off.

## 📂 Static files & server

```go
app.Static("/public", "./public") // no directory listings, no dotfiles, no links leading outside ./public; global middlewares apply
app.SPA("/", "web/dist")          // a React or Vue build: reloading /tasks/7 gets index.html instead of a 404
if err := app.Listen(":3000"); err != nil { // read header 5 s, read 60 s, write 15 s without progress, idle 60 s, headers 64 KiB
	log.Fatal(err)
}
```

`Listen` returns `nil` after a graceful shutdown (Ctrl+C, `SIGTERM`), so do not write `log.Fatal(app.Listen(...))`: `log.Fatal(nil)` prints `<nil>` and exits with status 1, which makes a clean shutdown look like a crash to Docker, Kubernetes and CI. Check the error instead, as above.

For custom timeouts, limits or TLS: `srv := app.NewServer(":3000"); srv.ReadTimeout = 5 * time.Minute; app.Serve(srv)`, or `app.ListenTLS(addr, cert, key)`. Requests whose headers exceed 64 KiB (`aemeath.DefaultMaxHeaderBytes`; net/http alone allows 1 MiB) get `431`; raise `srv.MaxHeaderBytes` if your clients send very large cookies.

What the server does under pressure (each point is tested in `internal/hostile`):

- **Shutdown**: after SIGINT/SIGTERM new connections are refused, streams and WebSockets end at once, and requests in flight get 10 seconds (`app.SetShutdownTimeout(d)` changes it). After that their connections are closed: the client gets no response. Keep `SetShutdownDelay` plus this timeout below the platform's grace period. A connection that has not finished its first header is only closed once it is 5 seconds old (a net/http rule), so a stop during a slowloris flood can take up to 5 seconds longer.
- **Request smuggling**: a request with a `Transfer-Encoding` (for example both `Content-Length` and `Transfer-Encoding: chunked`) is answered with `Connection: close`, as RFC 9112 requires, so a proxy in front cannot be made to read part of its body as another request.
- **Slow clients** are closed by the timeouts above: headers after 5 s, a request (body included) after 60 s, a response the client does not read for 15 s (the work of the handler does not count, however long it takes), an idle keep-alive after 60 s.
- **No limit on the number of connections**: a thousand slow clients cost a thousand goroutines until the timeouts close them. On the open internet, put a reverse proxy or load balancer (nginx, Caddy, a cloud load balancer) in front to cap connections per client; [Protecting against DDoS](docs/guide/ddos.md) has the measurements and examples.
- **`Timeout(d)`** cancels `c.Context()` and answers `504`, but cannot stop a handler that ignores its context: such a handler runs to the end, and its response is sent, late. Pass `c.Context()` to database and HTTP calls.
- **A client that leaves** cancels `c.Context()`; the request is recorded as `499`, not as a server error. `c.Context()` is also cancelled once the response is sent, so background work must use `context.WithoutCancel(c.Context())` or the `jobs` package.

## 🔄 Upgrading from the first versions

Plugins moved to their own packages and now provide typed dependencies instead of `c.State`:

| Before | Now |
| :--- | :--- |
| `aemeath.JWTMiddleware(aemeath.JWTConfig{...})` | `jwt.Middleware(jwt.Config{...})`; `jwt.UserID(c)` |
| `aemeath.OpenDB(file, models...)`, `c.State["db"].(*gorm.DB)` | `sqlite.Open(file, db.WithModels(models...))`, `db.From(c)` |
| `aemeath.NewCache(...)`, `c.State["cache"]` | `cache.New(...)`, `cache.From(c)` |
| `aemeath.NewMailer(...)`, `c.State["mailer"]` | `mailer.New(...)`, `mailer.From(c)` |
| `aemeath.NewOAuth2(...)`, `aemeath.OAuthFrom(c, "google")` | `oauth2.New(...)`, `oauth2.From(c, "google")` |
| `c.Upgrade()` | `ws.Upgrade(c)` |
| `c.State["storage"].(aemeath.Storage)` | `aemeath.MustGet[storage.Storage](c)` (package `storage`) |
| `c.State[key] = v`, `c.State[key]` (a value for one request) | `c.Set(key, v)`, `c.Value(key)` |
| `aemeath.RealIP(aemeath.PrivateNetworks...)` | `aemeath.RealIP(aemeath.PrivateNetworks()...)` |
| `metrics.DefaultBuckets = []float64{...}`, then `metrics.New()` | `metrics.New(metrics.Config{DurationBuckets: []float64{...}})` |
| `client.BaseURL` | `client.BaseURL()` (set once by `NewClient`) |
| `tracing.Config{Client: ...}` | `tracing.Config{HTTPClient: ...}` |

Validation failures are now `422` with a list of field errors (they were `400` with a single message).

v0.24.0 removed the APIs deprecated since v0.6.0:

| Before | Now |
| :--- | :--- |
| `aemeath.GroupGET(g, path, fn)` (and `GroupPOST`, `GroupPUT`, `GroupPATCH`, `GroupDELETE`) | `aemeath.GET(g, path, fn)` (and `POST`, `PUT`, `PATCH`, `DELETE`) |
| `aemeath.GroupRoute(g, method, path, fn)`, `aemeath.RegisterGroup(g, e, fn)` | `aemeath.Route(g, method, path, fn)`, `aemeath.Register(g, e, fn)` |
| `aemeath.NewFileLogger(path)` | `aemeath.SlogLogger(slog.New(slog.NewJSONHandler(f, nil)))` with `f` opened by you and closed in `app.OnShutdown` |
| `aemeath.DefaultMaxBodyBytes = n` | `app.SetMaxBodyBytes(n)` |
| `aemeath.DefaultMaxMultipartBytes = n` | `app.SetMaxMultipartBytes(n)` |
| `aemeath.DefaultMaxRequestBytes = n` | `app.SetMaxRequestBytes(n)` |
| `aemeath.MaxValidationErrors = n` | `app.SetMaxValidationErrors(n)` |

## 🧪 Testing

```bash
go test -race ./...
go test -run '^$' -fuzz '^FuzzBind$' -fuzztime 30s .   # fuzz the request binder
```

## 📝 Technical Notes

- Route paths use Go 1.22 syntax: `/hello/{name}`, not `/hello/:name`.
- A request body is only read for `POST`, `PUT` and `PATCH`; `DELETE` bodies are not supported.
- JSON, form (`application/x-www-form-urlencoded`) and multipart bodies are supported. Other content types are not bound; read them from `c.R`.
- OpenAPI is 3.0.3 (no 3.1), without per-operation request size limits or content negotiation.
- Middlewares attached with `Use` take effect when a route first serves a request; do not call `Use` while the server is running.
- Not included yet: the OpenTelemetry SDK (tracing exports OTLP/HTTP itself), a durable job queue (the queue lives in memory), and typed SSE in the TypeScript client.

## 🤝 Contributing & security

> **Security status:** Aemeath has not been independently audited. It is tested (including race, fuzz, static analysis and `govulncheck` in CI) and built to be secure by default, but you remain responsible for how you configure and deploy your app. Report problems privately, see [SECURITY.md](SECURITY.md).

See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md). For an honest comparison with Huma, Fuego, Gin and others, see [docs/guide/comparison.md](docs/guide/comparison.md).

## 📝 License

MIT License. See [LICENSE](LICENSE).
