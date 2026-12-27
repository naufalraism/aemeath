# Logging, metrics and tracing

Neither package adds a third-party dependency, and both speak open standards, so they work with Prometheus, Grafana, Jaeger, Tempo, Honeycomb and any OpenTelemetry Collector.

## Logging

Aemeath writes its own messages (the cause of a `500`, a panic, a failed readiness check, the server starting and stopping, warnings at startup, session and tracing failures) to one `*slog.Logger`. By default that is `slog.Default()`, which prints through the standard `log` package. Choose another with `SetLogger`, before registering routes:

```go
app := aemeath.New()
app.SetLogger(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
app.Use(aemeath.RequestID(), aemeath.Logger()) // the access log goes to the app's logger too
```

The cause of a `500` is logged **once**, with `request_id`, `method` and `path`, so it can be matched with the access log line of the same request:

```json
{"level":"ERROR","msg":"aemeath: internal error","method":"GET","path":"/orders/7","request_id":"req-42","error":"db connection refused"}
```

`AsHTTPError` logs nothing, so middleware and `OnError` handlers may call it freely.

`OnError` decides how an error looks to the client. The access log, metrics and traces take the status from the error before that, so an error that `OnError` answers with a 404 is a 500 there. Give it its status where it is returned: `return aemeath.NotFound("no such order")`.

In a handler, `c.Logger()` is the app's logger with the request's method, path and request id already attached:

```go
c.Logger().Info("payment accepted", "order", in.ID, "amount", in.Amount)
```

A tracer registered with `RegisterPlugin` logs through the app's logger too; `tracing.Config{Logger: ...}` sets one for a tracer used only as middleware. `SlogLogger(l)` writes the same access log to another logger, for example a file of its own.

### Who did it

After an incident a log has to answer three questions: who, when and from where. Time and address are always there. For **who**, name the caller in the middleware that checks the login, with `MarkAuthenticatedAs` instead of `MarkAuthenticated`:

```go
app.Use(func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
	return func(c *aemeath.Ctx) error {
		if id := session.From(c).Int("user_id"); id > 0 {
			c.MarkAuthenticatedAs(strconv.Itoa(id))
		}
		return next(c)
	}
})
```

The access log and every `c.Logger()` message of the request then have `user`:

```json
{"level":"INFO","msg":"request","method":"DELETE","path":"/contents/7","remote":"203.0.113.9:52144","request_id":"req-42","user":"3","status":204}
```

Pass an id, not an email address: log files are copied to more places than your database. The access log says who sent a request, not what changed in it, so for data that matters (balances, roles, prices) also write a row to a history table in the same transaction as the change.

### What Aemeath logs

So you know what ends up in your log files and in the log service you ship them to:

| Source | When | Fields |
| :--- | :--- | :--- |
| `Logger()` / `SlogLogger(l)` (access log) | every request | `method`, `path` (without the query string), `status`, `duration_ms`, `remote` (the client address; behind a proxy, what `RealIP` restored), `request_id`, and `user` when you name the caller (below). Level `ERROR` for 5xx, `WARN` for 4xx, `INFO` otherwise |
| the error responder | a handler returns an error that is not an `*aemeath.HTTPError` (a `500`) | `method`, `path`, `request_id` and the error's text, which can hold a value a database refused |
| `Recover()` | a handler panics | the panic value and the stack trace |
| `aemeath/jobs` | a job fails, is retried or dropped | the job's Go type, the attempt and the error's text, and the stack trace of a panic |
| `aemeath/session`, readiness checks, shutdown hooks | the store or a check fails | the error's text (and the check's name) |
| the server | start, stop signal, shutdown | the address and the signal |
| `aemeath/db` | a statement fails (`ERROR`) or takes over 200 ms (`WARN`) | `sql` **with placeholders** (`$1`, `?`), never its values, `duration_ms`, `rows`, the error's text (values in it are `***`) and `source`, the line of your code |

Never logged by Aemeath: the query string, request and response bodies, headers (so neither `Authorization` nor cookies), form fields and uploaded files. Tracing records `url.path` only, for the same reason.

What you can still leak, and how not to:

- **A secret in the path** is logged with it, here and by every proxy on the way: `/reset/{token}` puts the token in the access log. Send tokens in a `POST` body (or a header) instead, and keep paths to ids that are not secret.
- **An error's text** is logged as it is. `fmt.Errorf("login failed for %s with %s", email, password)` writes both; name what failed, not the data.
- **A panic** logs its value: `panic(user)` prints the whole struct. Panic with a message, not with data.
- Your own `c.Logger().Info(...)` calls log what you give them.

## Metrics (Prometheus)

```go
import "github.com/naufalraism/aemeath/metrics"

reg := metrics.New()
app.Use(reg.Middleware())                    // first, so it sees every request
app.Handle("GET", "/metrics", reg.Handler())
```

You get `http_requests_total{method,route,status}`, `http_request_duration_seconds` (histogram) and `http_requests_in_flight`.

The duration histogram uses `metrics.DefaultBuckets()` (5 ms to 10 s). To choose your own upper bounds, in seconds:

```go
reg := metrics.New(metrics.Config{DurationBuckets: []float64{.05, .25, 1, 5}})
```

- The `route` label is the route **pattern** (`/users/{id}`), never the raw path, so cardinality stays small. Requests that match no route share one `unmatched` series, so a scanner probing thousands of URLs cannot flood your metrics. For the same reason the `method` label of an unmatched request is `OTHER` unless the method is a standard one (`GET`, `POST`, ...): clients choose the method, and made-up ones would otherwise each take a series.
- Every metric is also capped at 2000 label combinations; extras are folded into an `overflow` series.
- `/metrics` lists your routes and traffic. **Do not expose it to the internet**: serve it on an internal port, or protect it with a middleware.

Custom metrics:

```go
processed := reg.Counter("jobs_total", "Jobs processed.", "kind")
processed.Inc("email")
depth := reg.Gauge("queue_depth", "Jobs waiting.")
depth.Set(12)
lat := reg.Histogram("job_seconds", "Job time.", []float64{.1, .5, 1, 5})
lat.Observe(0.42)
```

Never use unbounded values (user ids, URLs, error messages) as label values.

## Tracing (W3C Trace Context + OTLP)

```go
import "github.com/naufalraism/aemeath/tracing"

tr := tracing.New(tracing.Config{
	ServiceName: "api",
	Endpoint:    "http://localhost:4318/v1/traces", // OTLP/HTTP, JSON encoding
})
app.Use(tr.Middleware())
if err := app.RegisterPlugin(tr); err != nil { // flushes pending spans on graceful shutdown
	log.Fatal(err)
}
```

Every request becomes a server span named `GET /users/{id}`; a request that matches no route is `GET unmatched`, and one with a made-up method on such a path `_OTHER unmatched` (the method itself goes in `http.request.method_original`), so clients cannot fill your tracing backend with span names. An incoming `traceparent` header continues the caller's trace (including its sampled flag); a malformed one starts a fresh trace. Create child spans around slow work:

```go
ctx, span := tr.Start(c.Context(), "db.query")
defer span.End()
span.SetAttr("db.system", "postgres")
rows, err := queryWith(ctx)
if err != nil {
	span.SetError()
}
```

To continue the trace into another service, send `span.Traceparent()` as the `traceparent` header.

To find a request's trace from its log lines, add the trace id to them. `tracing.FromContext` returns the request's current span (`nil` when the request is not traced):

```go
if span := tracing.FromContext(c.Context()); span != nil && span.Sampled() {
	c.Logger().Info("payment failed", "trace_id", span.TraceID(), "span_id", span.SpanID())
}
```

Guarantees:

- Tracing **never blocks or fails a request**. The queue is bounded (`QueueSize`, default 2048); when the collector is slow or down, new spans that find the queue full are dropped, and so are the spans of an export that fails; `tr.Dropped()` counts both.
- Only the path is recorded (`url.path`), never the query string, which often carries tokens. Do not put secrets or personal data in attributes.
- `SampleRatio` (default 1) samples new traces. `0` is the default, not "none": to record almost nothing, use a small ratio such as `0.001`; the decision of an incoming trace is honored. On a service that faces the internet, set `IgnoreIncomingSampling: true` so a client cannot send `traceparent: ...-01` to have every request traced and exported; the trace ID still continues.

This is an exporter for the OTLP/HTTP protocol, not the OpenTelemetry SDK. It covers HTTP server spans, child spans and propagation. If you need auto-instrumentation of other libraries, use the official SDK; you can run both against the same Collector.
