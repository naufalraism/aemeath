# Deploy & production

An Aemeath app compiles to one binary. The SQLite driver is pure Go, so
`CGO_ENABLED=0` works with every database, and the binary runs on a
plain Alpine or distroless image, a VPS, or a platform such as Railway,
Fly.io or Render.

## Start the server

```go
port := os.Getenv("PORT")
if port == "" {
	port = "3000"
}
if err := app.Listen(":" + port); err != nil {
	log.Fatal(err)
}
```

`Listen` stops on SIGINT or SIGTERM, shuts down gracefully and then
returns `nil`. Do not write `log.Fatal(app.Listen(...))`: `log.Fatal(nil)`
exits with status 1, which makes a clean stop look like a crash to
Docker, Kubernetes and CI.

The server `Listen` starts has these limits (see
[Protecting against DDoS](./ddos.md) for why):

| Limit | Value |
| :--- | :--- |
| Reading the headers | 5 s |
| Reading the whole request | 60 s |
| Writing the response: the client reads nothing for | 15 s |
| Idle keep-alive connection | 60 s |
| Header size | 64 KiB (`aemeath.DefaultMaxHeaderBytes`) |

For TLS without a proxy, `app.ListenTLS(":443", "cert.pem", "key.pem")`.
To change a limit, build the server yourself and keep the rest:

```go
srv := app.NewServer(":3000")
srv.WriteTimeout = time.Minute // for clients that pause longer
if err := app.Serve(srv); err != nil {
	log.Fatal(err)
}
```

The write timeout counts only while the client does not read. The time an
upload takes, the work of a handler and a long download are not in it, so
none of them needs another value (plain `net/http` counts them, and cuts
the answer off). To limit the work itself, use `aemeath.Timeout(d)`.

## Request limits

Each app has its own limits; an app that sets none uses the defaults.

```go
app.SetMaxBodyBytes(2 << 20)      // JSON and urlencoded bodies, default 1 MiB
app.SetMaxMultipartBytes(64 << 20) // whole multipart uploads, default 32 MiB
app.SetMaxRequestBytes(0)          // any body; 0 = the larger of the two above
app.SetMaxValidationErrors(100)    // errors listed in one 422, default 100
```

Call them while setting up: they panic once the app has served a
request. `MaxBodySize(n)` on a group or route replaces the cap there, and
raises the multipart limit when `n` is larger (for example on an upload
group). JSON and urlencoded bodies keep `SetMaxBodyBytes`.

## Graceful shutdown

On SIGINT or SIGTERM:

1. `app.ShuttingDown()` turns true and `/readyz` answers `503`, so a load
   balancer stops sending traffic.
2. After `app.SetShutdownDelay(d)` (default `0`), the server stops
   accepting connections, and `app.Stopping()` (also `c.Stopping()`) is
   closed: streams and WebSockets end, and long loops should return.
3. Requests in flight get `app.SetShutdownTimeout(d)` to finish (default
   10 s, `aemeath.DefaultShutdownTimeout`); after that their connections
   are closed.
4. Hooks registered with `app.OnShutdown(fn)` run in reverse order, each
   with 10 seconds of its own. After them, those of
   `app.OnShutdownLast(fn)`: the database and cache plugins close their
   connections there, so a background job that is finishing still has them.

Stopping right after opening a page in a browser can take about 5 to 6
seconds although nothing is in flight. Browsers open a spare connection
ahead of time and may never send a request on it; Go's `net/http` waits
for such a connection until it is more than 5 seconds old
([golang/go#22682](https://github.com/golang/go/issues/22682)). Nothing
is wrong, and `SetShutdownTimeout` still caps the wait: with a grace time
below 5 seconds the server closes the connection when it runs out.

On Kubernetes, give the load balancer time to notice, and keep the total
below the pod's grace period (30 s by default):

```go
app.SetShutdownDelay(10 * time.Second)
app.SetShutdownTimeout(15 * time.Second)
```

A handler that runs for a long time watches both the client and the
shutdown:

```go
for {
	select {
	case <-c.Context().Done(): // the client left
		return nil
	case <-c.Stopping(): // the server is stopping
		return nil
	case job := <-work:
		handle(job)
	}
}
```

Run your own `http.Server` (for example inside another framework)? Call
`app.Stop()` when it begins to shut down, so the steps above still
happen.

## Health checks

```go
app.EnableHealth() // GET /healthz (liveness), GET /readyz (readiness)
```

Point the platform's liveness probe at `/healthz` and its readiness
probe at `/readyz`. See [Middleware & security](./middleware.md#health-checks)
to add checks of your own.

## Behind a proxy

Platforms put a proxy in front of the app, so every request seems to
come from it. Put `aemeath.RealIP(aemeath.PrivateNetworks()...)` before
the rate limiter and the loggers; see
[Middleware & security](./middleware.md#behind-a-reverse-proxy).

## Logs

`app.SetLogger` takes any `*slog.Logger`. JSON to stdout is what most
platforms collect:

```go
app.SetLogger(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
app.Use(aemeath.RequestID(), aemeath.Logger())
```

[What Aemeath logs](./observability.md#what-aemeath-logs) lists the
fields, and what is never logged.

## Docker

The CLI writes a Dockerfile for your project:

```bash
aemeath generate docker
```

It builds a static binary with `CGO_ENABLED=0` in a Go image, copies it
into `alpine:3`, runs it as a non-root user and exposes port 3000 (the
`PORT` variable). For the `fullstack` template it also builds the React
app and copies `web/dist`. `docker-compose.yml` adds the database, and
for SQLite a volume for the file.

## Checklist

- [ ] `Listen`'s error is checked, not passed to `log.Fatal` directly.
- [ ] `RealIP` lists your proxy (or `PrivateNetworks()` when the app is
  not reachable directly).
- [ ] Secrets (`JWT` key, database URL, session keys) come from
  environment variables, never from the repository.
- [ ] `EnableHealth()` is on and the platform's probes use it.
- [ ] `SetShutdownDelay` plus `SetShutdownTimeout` stay below the
  platform's grace period.
- [ ] `aemeath routes` shows a login on every route that needs one, and
  routes with an id check
  [whose row it is](./auth.md#who-may-see-which-row).
- [ ] The folders given to `Static` hold no backups, exports or database
  files.
- [ ] A CDN or proxy sits in front of a public app
  ([Protecting against DDoS](./ddos.md)).
- [ ] `govulncheck ./...` runs in CI.
