# Protecting against DDoS

No web framework can stop a real distributed denial-of-service attack on
its own: a flood large enough fills the network link or the machine before
a single request reaches Go code. What Aemeath does is make sure each
connection and each request costs a bounded amount, so that a small flood
(one machine, a few thousand connections) does not take the app down, and
so that what you put in front of it has less to do.

## What the framework does

`app.Listen` and `app.NewServer` start the server with these limits:

| Attack | Limit | What happens |
|---|---|---|
| Headers sent slowly (slowloris) | `ReadHeaderTimeout` 5 s | the connection is closed |
| Body sent slowly | `ReadTimeout` 60 s | the request fails and the connection is closed |
| Idle keep-alive connections | `IdleTimeout` 60 s | the connection is closed |
| Huge or numerous headers | 64 KiB (`DefaultMaxHeaderBytes`) | `431` |
| Huge JSON body on a typed route | 1 MiB (`SetMaxBodyBytes`) | `413` before the handler runs |
| Small JSON body that grows in memory (`[{},{},...]` for a list of large structs) | only a few such bodies are decoded at the same time | the others wait their turn; none is refused |
| Huge body on any route | 32 MiB (`SetMaxRequestBytes`) | `413`, also when the handler reads `c.R.Body` itself |
| Huge multipart form | 32 MiB (`SetMaxMultipartBytes`), at most 1,000 parts | `413` or `400` |
| Deep nesting, huge numbers, broken JSON | — | `400`, no 500s |
| Thousands of validation errors | 100 (`SetMaxValidationErrors`) | the list is cut off |
| Many requests from one client | `RateLimiter(n, window)` | `429` with `Retry-After` |
| Many clients for the rate limiter | 100,000 tracked (`RateLimitMaxClients`) | new clients share one bucket; a warning is logged once |

Each of these is tested in `internal/hostile` and `internal/pentest`.

Put a `max` on every list a client may send. Without one the handler gets
all of it, and the memory is in use until the handler returns.

A multipart form is the most expensive request: Go keeps up to 18 MiB of
its text fields in memory (more goes to `413` or `400`), and twice that
while it reads them. 40 of those at once took 1.9 GB. On a small server
without uploads, lower the limit:

```go
app.SetMaxMultipartBytes(2 << 20) // 2 MiB
```

### Measured

On one machine, against the default server:

- **8,000 connections** that send nothing, send half a header, or sit idle
  after a request cost about **80 MiB** together. The first two kinds are
  closed after 5 seconds, idle keep-alive connections after 60 seconds.
- While those 8,000 connections were open, normal requests were still
  answered with a 99th percentile under **1 ms**.
- **300,000 distinct clients** hitting `RateLimiter` in one window cost
  about **8 MB**, and the sweep at the end of the window takes about 14 ms
  (before the cap: 28 MB and 52 ms).

## What it does not do

- **There is no limit on the number of connections.** Each open
  connection costs memory (about 10 KiB) and a goroutine until a timeout
  closes it. A flood of tens of thousands of connections at once will use
  hundreds of MiB, or run the process out of file descriptors.
- **`RateLimiter` counts per process.** Three instances behind a load
  balancer allow three times the limit, and the counts are lost on a
  restart. For a shared limit, put it in the proxy or use a store such as
  Redis in your own middleware.
- **Nothing below HTTP.** SYN floods, UDP floods and attacks that fill the
  network link never reach Go code; only the network in front can stop
  them.

## What to put in front

For an app on the public internet, put one of these in front of it:

- **A CDN or DDoS protection service** (Cloudflare, Fastly, AWS Shield,
  Google Cloud Armor, ...). This is the only defence against a large
  attack, because it absorbs the traffic before it reaches your network.
- **A reverse proxy** with connection and request limits. With nginx:

  ```nginx
  limit_conn_zone $binary_remote_addr zone=perip:10m;
  limit_req_zone  $binary_remote_addr zone=req:10m rate=20r/s;

  server {
      location / {
          limit_conn perip 50;
          limit_req  zone=req burst=40 nodelay;
          proxy_pass http://127.0.0.1:3000;
      }
  }
  ```

- **A firewall rule** that caps connections per address, for example
  `iptables -A INPUT -p tcp --dport 443 -m connlimit --connlimit-above 100 -j REJECT`.

Most hosting platforms (Railway, Fly.io, Render, a Kubernetes ingress)
already run a proxy in front of the app. Behind any proxy, install
`aemeath.RealIP` before `RateLimiter`, so the limit applies to each client
and not to the proxy's address:

```go
app.Use(
	aemeath.RealIP(aemeath.PrivateNetworks()...),
	aemeath.RateLimiter(100, time.Minute),
)
```

Raise the file descriptor limit of the process too (`ulimit -n 65535`, or
`LimitNOFILE=65535` in a systemd unit), so a burst of connections is closed
by the timeouts above instead of making `accept` fail.

## Shutdown during a flood

On SIGINT or SIGTERM the server stops accepting connections and waits for
the requests in flight. A connection that has not finished sending its
first request header is only treated as idle once it is 5 seconds old (a
rule of Go's `net/http`), so during a slowloris flood a stop can take up to
5 seconds longer than the slowest request. It still ends within the
shutdown timeout (10 s by default, `SetShutdownTimeout`).
