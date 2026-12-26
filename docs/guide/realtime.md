# Realtime: SSE & WebSocket

Two ways to push data to a browser:

- **Server-Sent Events (SSE)**: one-way, server to browser, over plain
  HTTP. The browser's `EventSource` reconnects by itself. In the core.
- **WebSocket**: two-way messages. In the optional `aemeath/ws` package,
  built on [`coder/websocket`](https://github.com/coder/websocket).

Pick SSE when the server only notifies (progress, a feed, live
counters); pick WebSocket when the browser also sends a stream of
messages (chat, a shared editor).

## Server-Sent Events

```go
app.Handle("GET", "/events", func(c *aemeath.Ctx) error {
	sse, err := c.SSE()
	if err != nil {
		return err
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for n := 1; ; n++ {
		select {
		case <-c.Context().Done(): // the client left, or the server is stopping
			return nil
		case <-tick.C:
			if err := sse.Send("tick", map[string]int{"n": n}); err != nil {
				return nil // the client stopped reading
			}
		}
	}
})
```

```js
const events = new EventSource("/events")
events.addEventListener("tick", (e) => console.log(JSON.parse(e.data).n))
```

- `Send(event, data)` writes one event; `data` is encoded as JSON, and
  `event` may be empty (the browser's `onmessage` gets it then).
- `Comment(text)` writes a comment line, a keep-alive that some proxies
  need to keep a quiet stream open.
- The server's write timeout does not apply to the stream, so it stays
  open for as long as it is read. Each `Send` or `Comment` must reach the
  client within 10 seconds (`aemeath.DefaultSSEWriteTimeout`;
  `sse.SetWriteTimeout(d)` changes it, `0` turns it off): a client that
  stops reading but keeps the connection open gets an error instead of
  holding the handler for ever.
- `c.Context()` ends when the client disconnects **and** when the server
  starts to shut down, so a stream never delays a deploy.
- The response carries `X-Accel-Buffering: no`, so nginx passes events
  through at once, and `Gzip` leaves `text/event-stream` uncompressed.

### Tell every open page that something changed

`c.SSE()` is one stream to one page. To reach all of them, keep a list of the open streams. This is all it takes on one server:

```go
type hub struct {
	mu   sync.Mutex
	open map[chan string]string // one channel per open page, and whose page it is
}

func newHub() *hub { return &hub{open: map[chan string]string{}} }

// send tells the pages of one user what changed; "" means everybody.
func (h *hub) send(user, what string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch, owner := range h.open {
		if user == "" || user == owner {
			select {
			case ch <- what:
			default: // this page is behind: do not make the others wait for it
				h.drop(ch) // it reconnects and loads everything again
			}
		}
	}
}

// disconnect ends the streams of a user: call it after a logout.
func (h *hub) disconnect(user string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch, owner := range h.open {
		if user == owner {
			h.drop(ch)
		}
	}
}

// drop ends one stream; h.mu is held.
func (h *hub) drop(ch chan string) {
	if _, ok := h.open[ch]; ok {
		delete(h.open, ch)
		close(ch)
	}
}

func (h *hub) events(c *aemeath.Ctx) error {
	sse, err := c.SSE()
	if err != nil {
		return err
	}
	ch := make(chan string, 16)
	h.mu.Lock()
	h.open[ch] = session.From(c).String("user")
	h.mu.Unlock()
	defer func() { h.mu.Lock(); h.drop(ch); h.mu.Unlock() }()
	for {
		select {
		case <-c.Context().Done(): // the page was closed, or the server is stopping
			return nil
		case what, ok := <-ch:
			if !ok || sse.Send("changed", what) != nil {
				return nil
			}
		}
	}
}
```

Register it once, and call `send` after a change:

```go
live := newHub()
app.Handle("GET", "/api/events", live.events, aemeath.RequireAuth())

aemeath.POST(app, "/api/tasks", func(c *aemeath.Ctx, in NewTask) (Task, error) {
	// ... save the task ...
	live.send("", "tasks")
	return task, nil
}, aemeath.RequireAuth())
```

The page then loads the data again through the usual route, which checks who may see it, so nothing secret goes over the stream:

```ts
const events = new EventSource("/api/events")
events.addEventListener("changed", () => queryClient.invalidateQueries())
events.onopen = () => queryClient.invalidateQueries() // also after a lost connection: something may have been missed
```

- **Log out ends the stream only if you do it**: the login is checked when a request starts, and this one is already running. Call `live.disconnect(user)` after `Destroy`, [`LogoutOthers` or `LogoutUser`](./auth.md#log-out-on-every-device). The browser reconnects by itself, and a page that is not logged in any more gets a `401` and stops.
- **Several servers**: each one has its own list, so a change on one does not reach the pages of the other. Pass it on through Redis pub/sub, which calls `send` on every server.

The TypeScript client does not generate typed SSE yet; use `EventSource`
directly.

## WebSocket

```go
app.Handle("GET", "/ws", func(c *aemeath.Ctx) error {
	conn, err := ws.Upgrade(c)
	if err != nil {
		return nil // Upgrade has already answered (403 for a foreign origin)
	}
	defer func() { _ = conn.CloseNow() }()
	for {
		kind, msg, err := conn.Read(c.Context())
		if err != nil {
			return nil // the client left, or the server is stopping
		}
		if err := conn.Write(c.Context(), kind, msg); err != nil {
			return nil
		}
	}
})
```

```js
const socket = new WebSocket(`${location.origin.replace("http", "ws")}/ws`)
socket.onmessage = (e) => console.log(e.data)
socket.onopen = () => socket.send("hello")
```

### Safe by default

| Setting (`ws.Config`) | Default | Why |
| :--- | :--- | :--- |
| `TrustedOrigins` | only the server's own origin | blocks cross-site WebSocket hijacking: another site's page cannot open a connection with your visitor's cookies. Clients that send no `Origin` (not browsers) are accepted. |
| `ReadLimit` | 1 MiB (`ws.DefaultReadLimit`) | a whole message is kept in memory; a larger one closes the connection (code 1009) |
| `IdleTimeout` | 60 s (`ws.DefaultIdleTimeout`) | the server pings every 30 s; a client that stops answering is closed instead of holding a goroutine for ever |

To let a frontend on another origin connect, list it exactly:

```go
conn, err := ws.Upgrade(c, ws.Config{TrustedOrigins: []string{"https://app.example.com"}})
```

A page from an origin that is not allowed gets `403`, and `Upgrade`
returns `ws.ErrOriginNotAllowed`.

### A handler that only writes

Pings, pongs and the close handshake are only answered while the
connection is read. A handler that only sends calls `CloseRead` once and
stops when its context ends:

```go
conn, err := ws.Upgrade(c)
if err != nil {
	return nil
}
defer func() { _ = conn.CloseNow() }()
ctx := conn.CloseRead(c.Context())
for {
	select {
	case <-ctx.Done():
		return nil
	case update := <-updates:
		if err := conn.Write(ctx, websocket.MessageText, update); err != nil {
			return nil
		}
	}
}
```

## Shutdown and many connections

At shutdown, streams end at once (their context is cancelled) and
WebSockets are closed with code 1001 ("going away"), while ordinary
requests get their grace period. Each open
connection costs a goroutine and some memory; the framework does not cap
their number. See [Protecting against DDoS](./ddos.md) for limits to put
in front of a public app.
