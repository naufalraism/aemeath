package aemeath

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"reflect"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// HandlerFunc handles a request inside Aemeath.
type HandlerFunc func(*Ctx) error

// Middleware wraps a HandlerFunc to modify the request or response.
type Middleware func(HandlerFunc) HandlerFunc

// App is the main Aemeath application.
type App struct {
	logger     *slog.Logger
	plugins    map[pluginID]bool // registered plugins, guarded by depsMu
	mux        *http.ServeMux
	mws        []Middleware
	specs      []routeSpec
	errHandler func(*Ctx, error)
	docsInfo   Info // set by EnableDocs; used for the document written for EnvOpenAPIOut

	depsMu sync.RWMutex
	deps   map[reflect.Type]any

	readyMu     sync.Mutex
	readyChecks []namedCheck

	hooksMu       sync.Mutex
	shutdownHooks []func(context.Context) error
	lastHooks     []func(context.Context) error // OnShutdownLast

	// Set by SetMaxBodyBytes and the others; nil means the default (limits.go).
	maxBody, maxMultipart, maxRequest *int64
	maxValidation                     *int

	shutdownDelay   time.Duration
	shutdownTimeout time.Duration
	shuttingDown    atomic.Bool
	serving         atomic.Bool // set by the first request; Use panics afterwards

	stopping     chan struct{} // closed when the server starts to shut down
	stoppingOnce sync.Once
}

// Stopping returns a channel that is closed when the server starts to shut
// down (after the delay of SetShutdownDelay). Requests in flight still get
// their time to finish (SetShutdownTimeout), but handlers that would run for ever, such as a
// polling loop or a WebSocket read loop, should return when it closes.
// Streams opened with Ctx.SSE and connections from ws.Upgrade already do: the
// stream's context is cancelled and the WebSocket is closed.
//
// The channel never closes when the app is not run by Listen or Serve (for
// example inside httptest); call Stop yourself then.
func (a *App) Stopping() <-chan struct{} { return a.stopping }

// Stop marks the app as shutting down (ShuttingDown reports true, /readyz
// answers 503) and closes the Stopping channel. Listen and Serve call it when
// a stop signal arrives; call it yourself only when you run the http.Server
// on your own. It is safe to call more than once.
func (a *App) Stop() {
	a.shuttingDown.Store(true)
	a.stoppingOnce.Do(func() { close(a.stopping) })
}

// SetShutdownDelay makes the server keep serving for d after SIGINT/SIGTERM
// while GET /readyz already answers 503, before it stops accepting
// connections. Kubernetes and other load balancers then have time to stop
// sending traffic, so no request is refused during a rolling update. A second
// signal skips the wait. The default is 0 (stop at once).
//
// Keep d below the platform's grace period (30 seconds on Kubernetes), minus
// the time given to in-flight requests (SetShutdownTimeout, 10 s by default).
func (a *App) SetShutdownDelay(d time.Duration) {
	if d < 0 {
		d = 0
	}
	a.shutdownDelay = d
}

// DefaultShutdownTimeout is how long Listen and Serve wait, after a stop
// signal, for requests in flight to finish before closing their connections.
const DefaultShutdownTimeout = 10 * time.Second

// SetShutdownTimeout changes how long requests in flight get to finish after
// SIGINT/SIGTERM (DefaultShutdownTimeout, 10 s). When it runs out, the
// remaining connections are closed: their clients get no response and their
// handlers see c.Context() cancelled. Keep the delay of SetShutdownDelay plus
// this timeout below the platform's grace period (30 s on Kubernetes, 10 s on
// some PaaS), or the process is killed first. d <= 0 restores the default.
func (a *App) SetShutdownTimeout(d time.Duration) { a.shutdownTimeout = d }

// ShuttingDown reports whether a stop signal has arrived: from then on
// /readyz answers 503, while the server may keep serving for the delay of
// SetShutdownDelay. Handlers that should end their long work (streams,
// polling loops) wait for Stopping instead, which closes after that delay.
func (a *App) ShuttingDown() bool { return a.shuttingDown.Load() }

// OnShutdown registers a function that runs when the server stops (after
// in-flight requests have finished), for example to flush a queue or close a
// connection. Hooks run in reverse order of registration. Each hook gets its
// own 10 second limit, so a slow one cannot use up the time of the others,
// and a hook that fails or panics is logged without stopping the rest.
func (a *App) OnShutdown(fn func(context.Context) error) {
	a.hooksMu.Lock()
	defer a.hooksMu.Unlock()
	a.shutdownHooks = append(a.shutdownHooks, fn)
}

// OnShutdownLast is OnShutdown for closing what the other hooks still need:
// the hooks registered here run after all of OnShutdown's, in reverse order
// too. The database and cache plugins close their connections in one, so a
// background job that is finishing (package jobs) still has them, whichever
// was registered first.
func (a *App) OnShutdownLast(fn func(context.Context) error) {
	a.hooksMu.Lock()
	defer a.hooksMu.Unlock()
	a.lastHooks = append(a.lastHooks, fn)
}

func (a *App) runShutdownHooks() {
	a.hooksMu.Lock()
	hooks := append(append([]func(context.Context) error(nil), a.lastHooks...), a.shutdownHooks...) // run from the end
	a.hooksMu.Unlock()
	if len(hooks) == 0 {
		return
	}
	for i := len(hooks) - 1; i >= 0; i-- {
		a.runShutdownHook(hooks[i])
	}
}

// runShutdownHook runs one hook. A panic is logged like an error, so that the
// hooks after it, which close the database, still run.
func (a *App) runShutdownHook(hook func(context.Context) error) {
	defer func() {
		if r := recover(); r != nil {
			a.Logger().Error("aemeath: shutdown hook panicked", "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), shutdownHookTimeout)
	defer cancel()
	if err := hook(ctx); err != nil {
		a.Logger().Error("aemeath: shutdown hook failed", "error", err)
	}
}

// notifySignals is signal.Notify (a variable so a test can watch when the
// stop signals start being caught).
var notifySignals = signal.Notify

// shutdownHookTimeout is the time each shutdown hook gets (a variable so
// tests can shorten it).
var shutdownHookTimeout = 10 * time.Second

// New creates a new Aemeath application.
func New() *App { return &App{mux: http.NewServeMux(), stopping: make(chan struct{})} }

// OnError replaces the default error responder. fn receives every error a
// handler or middleware returns, plus 404 and 405 errors; use AsHTTPError to
// get the status code. The default writes {"error": "..."} as JSON.
//
// It decides how an error looks, not what it is: the access log, metrics and
// tracing take the status from the error, before fn sees it. Give an error of
// your own its status where it is returned (NotFound, NewError, ...), or
// in a middleware.
func (a *App) OnError(fn func(*Ctx, error)) { a.errHandler = fn }

// writeError sends err to the client through the configured error handler.
func (a *App) writeError(c *Ctx, err error) {
	if c.rw.started {
		// The handler already sent (part of) a response; anything written now
		// would be glued onto it. Log the error instead.
		c.Logger().Error("aemeath: error after the response was sent", "error", err)
		return
	}
	// The cause of a 500 is logged here, once, with the request; the client
	// only gets "internal server error".
	if unexpected(err) {
		c.Logger().Error("aemeath: internal error", "error", err)
	}
	dropBodyHeaders(c.W.Header(), statusOf(err))
	if a.errHandler != nil {
		a.errHandler(c, err)
		return
	}
	he := toHTTPError(err)
	if !finalStatus(he.Code) {
		// net/http panics on a status outside 100-999, and a 1xx does not
		// end the response: either would leave the client without one.
		c.Logger().Error(fmt.Sprintf("aemeath: an HTTPError has the invalid status %d; sending 500", he.Code), "error", err)
		he = NewError(http.StatusInternalServerError, "internal server error")
	}
	writeJSON(c, c.W, he.Code, he)
}

// dropBodyHeaders removes the headers a handler set for the body it did not
// get to send. With its Content-Length the error was cut off, with its
// Content-Encoding it could not be read, and with its Cache-Control a CDN kept
// a 500 for as long as the picture that was meant. On a 4xx Cache-Control
// stays: a 404 may be cached on purpose.
func dropBodyHeaders(h http.Header, status int) {
	if status < 400 {
		return // a 304 has the ETag of the answer it stands for
	}
	for _, name := range []string{"Content-Length", "Content-Encoding", "Content-Range", "ETag", "Last-Modified"} {
		h.Del(name)
	}
	if status >= 500 && !strings.Contains(strings.ToLower(h.Get("Cache-Control")), "no-store") {
		h.Del("Cache-Control")
	}
}

// finalStatus reports whether code can end a response: 200 to 999.
func finalStatus(code int) bool { return code >= 200 && code <= 999 }

// Provide makes a service available to every handler through Get[T] and
// MustGet[T]. Call it during startup, before the server runs. For an
// interface, name it explicitly: Provide[storage.Storage](app, store).
func Provide[T any](a *App, v T) {
	a.depsMu.Lock()
	defer a.depsMu.Unlock()
	if a.deps == nil {
		a.deps = map[reflect.Type]any{}
	}
	t := reflect.TypeFor[T]()
	if _, ok := a.deps[t]; ok {
		// Usually a mistake: two plugins of the same kind (say a main and an
		// analytics database), and every handler now reads the last one.
		a.Logger().Warn("aemeath: Provide replaces the value provided earlier for this type; give each a type of its own (for example type AnalyticsDB struct{ *gorm.DB }) to keep both", "type", t.String())
	}
	a.deps[t] = v
}

// Lookup is like Get, but for use during startup, when there is no request yet
// (for example inside a plugin's Apply).
func Lookup[T any](a *App) (T, bool) {
	var zero T
	a.depsMu.RLock()
	v, ok := a.deps[reflect.TypeFor[T]()]
	a.depsMu.RUnlock()
	if !ok {
		return zero, false
	}
	t, ok := v.(T)
	return t, ok
}

// Get returns the service of type T that was registered with Provide.
func Get[T any](c *Ctx) (T, bool) {
	var zero T
	if c == nil || c.app == nil {
		return zero, false
	}
	c.app.depsMu.RLock()
	v, ok := c.app.deps[reflect.TypeFor[T]()]
	c.app.depsMu.RUnlock()
	if !ok {
		return zero, false
	}
	t, ok := v.(T)
	return t, ok
}

// MustGet is like Get but panics with a clear message when the service is
// missing (Recover turns that into a 500), instead of a bare nil dereference.
func MustGet[T any](c *Ctx) T {
	v, ok := Get[T](c)
	if !ok {
		panic(fmt.Sprintf("aemeath: no %s has been provided; register its plugin or call aemeath.Provide first", reflect.TypeFor[T]()))
	}
	return v
}

// Use registers one or more global middlewares.
//
// Middlewares are resolved lazily on the first request to each route, so
// calling Use after registering routes still works, but only until the first
// request has been served.
func (a *App) Use(m ...Middleware) {
	a.mustNotBeServing("App.Use")
	a.mws = append(a.mws, m...)
}

// mustNotBeServing panics when a middleware is added after the first request.
// Each route builds its middleware chain once, on its first request, so a
// later Use would apply to some routes and silently not to others.
func (a *App) mustNotBeServing(what string) {
	if a.serving.Load() {
		panic("aemeath: " + what + " was called after the app started serving requests; set up middlewares and limits during startup")
	}
}

// wrap wraps a handler with every registered global middleware.
func (a *App) wrap(h HandlerFunc) HandlerFunc {
	for i := len(a.mws) - 1; i >= 0; i-- {
		h = a.mws[i](h)
	}
	return h
}

// Handle registers a plain route (no automatic JSON binding). It is not part
// of the OpenAPI document, so of the route options it only takes RequireAuth:
//
//	app.Handle("GET", "/events", events, aemeath.RequireAuth())
func (a *App) Handle(method, path string, h HandlerFunc, opts ...RouteOption) {
	checkMethod(method, path)
	h = plainOptions(method, path, h, opts)
	var once sync.Once
	var wrapped HandlerFunc
	a.mux.Handle(method+" "+path, routeHandler(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { wrapped = a.wrap(h) })
		a.respond(newCtx(w, r, a), wrapped)
	}))
}

// routeHandler is the handler of a route, as opposed to one the mux made
// itself: its redirects.
type routeHandler func(http.ResponseWriter, *http.Request)

func (h routeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h(w, r) }

// respond runs the handler of one request and answers its error.
func (a *App) respond(c *Ctx, h HandlerFunc) {
	defer c.removeUploads(c.R)
	if err := h(c); err != nil {
		a.writeError(c, err)
	}
}

// removeUploads deletes the temporary files of a multipart form that was
// parsed on a copy of the request. net/http does that for the request it
// made, orig; RealIP, Timeout, jwt and tracing put a copy in c.R, and a form
// parsed on the copy is unknown to it: the files stayed on the disk for good.
func (c *Ctx) removeUploads(orig *http.Request) {
	if f := c.R.MultipartForm; f != nil && c.R != orig {
		_ = f.RemoveAll()
	}
}

// plainOptions applies the options of a plain route to its handler.
func plainOptions(method, path string, h HandlerFunc, opts []RouteOption) HandlerFunc {
	cfg := newRouteConfig(opts)
	secure := cfg.secure
	cfg.secure = false
	if !reflect.DeepEqual(cfg, newRouteConfig(nil)) {
		panic(fmt.Sprintf("aemeath: %s %s: a route registered with Handle only takes RequireAuth; Summary, Tags, Status, ... describe a typed route (aemeath.GET, POST, ...)", method, path))
	}
	if secure {
		return requireAuth(h)
	}
	return h
}

// requireAuth answers 401 unless a middleware authenticated the caller.
func requireAuth(h HandlerFunc) HandlerFunc {
	return func(c *Ctx) error {
		if !c.authed {
			return Unauthorized("authentication required")
		}
		return h(c)
	}
}

// checkMethod refuses a method no client sends. Methods are case-sensitive,
// so a route registered as "get" never matched a GET request (405).
func checkMethod(method, path string) {
	ok := method != ""
	for _, r := range method {
		if (r < 'A' || r > 'Z') && r != '-' {
			ok = false
		}
	}
	if !ok {
		panic(fmt.Sprintf("aemeath: route %q: method %q is not an HTTP method; methods are uppercase (GET, POST, ...)", path, method))
	}
}

// probeWriter captures the status code and headers that the standard
// ServeMux would send for an unmatched request, without writing anything.
type probeWriter struct {
	header http.Header
	code   int
}

func (p *probeWriter) Header() http.Header         { return p.header }
func (p *probeWriter) Write(b []byte) (int, error) { return len(b), nil }
func (p *probeWriter) WriteHeader(code int)        { p.code = code }

// ServeHTTP implements http.Handler.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !a.serving.Load() {
		a.serving.Store(true)
	}
	a.limitBody(w, r)
	// net/http serves a request with both Content-Length and
	// Transfer-Encoding by the chunked body and keeps the connection, but
	// RFC 9112 section 6.1 says the server MUST close it: a proxy in front
	// that read the Content-Length would see the rest of the chunked body
	// as the next request (request smuggling). net/http deletes the
	// Content-Length header before the handler runs, so every HTTP/1.x
	// request with a Transfer-Encoding closes its connection. Browsers do
	// not send chunked request bodies, and HTTP/2 requests have none.
	if len(r.TransferEncoding) > 0 {
		w.Header().Set("Connection", "close")
	}
	// "*" is the request target of "OPTIONS *" (a question about the server,
	// not a resource). ServeMux.ServeHTTP answers it 400 before routing;
	// asking mux.Handler directly would skip that and answer 404 or 405.
	star := r.RequestURI == "*"
	var allow string
	var known bool
	var redirect http.Handler
	if !star {
		h, pattern := a.mux.Handler(r)
		if _, ok := h.(routeHandler); ok {
			a.mux.ServeHTTP(w, r)
			return
		}
		if pattern != "" {
			// The mux redirects //x and /a/../x to /x, and /x to a route
			// /x/. That is an answer of the app's too.
			redirect = h
		}

		// Nothing matched. Let the standard mux tell us whether this is a
		// 404 (unknown path) or a 405 (known path, wrong method).
		if redirect == nil {
			probe := &probeWriter{header: http.Header{}, code: http.StatusNotFound}
			h.ServeHTTP(probe, r)
			allow = probe.header.Get("Allow")
			known = probe.code == http.StatusMethodNotAllowed
		}
	}

	// Unmatched requests still pass through the global middlewares, so they
	// are logged, rate limited, and carry CORS and security headers.
	c := newCtx(w, r, a)
	if allow != "" {
		w.Header().Set("Allow", allow)
	}
	wrapped := a.wrap(func(c *Ctx) error {
		switch {
		case star:
			return BadRequest("request target * is not supported")
		case redirect != nil:
			redirect.ServeHTTP(c.W, c.R)
			return nil
		case r.Method == http.MethodOptions && known:
			// Plain OPTIONS on a known path (CORS preflights are answered by the CORS middleware).
			c.W.WriteHeader(http.StatusNoContent)
			return nil
		case known:
			return MethodNotAllowed("method not allowed")
		default:
			return NotFound("route not found")
		}
	})
	a.respond(c, wrapped)
}

// DefaultMaxHeaderBytes is the header limit NewServer sets (64 KiB): plenty
// for cookies and tokens, and 16 times less memory per connection than
// net/http's default of 1 MiB. Larger headers are answered 431.
const DefaultMaxHeaderBytes = 64 << 10

// NewServer returns an http.Server with safe default timeouts and a header
// limit (DefaultMaxHeaderBytes) that serves the application. Adjust the returned server (for example WriteTimeout for
// streaming responses) and pass it to Serve.
func (a *App) NewServer(addr string) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           a,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       60 * time.Second, // the largest default upload (32 MiB) at about 0.5 MiB/s
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    DefaultMaxHeaderBytes,
	}
}

// Listen starts an HTTP server with graceful shutdown on SIGINT/SIGTERM.
func (a *App) Listen(addr string) error {
	return a.Serve(a.NewServer(addr))
}

// ListenTLS starts an HTTPS server with graceful shutdown on SIGINT/SIGTERM.
func (a *App) ListenTLS(addr, certFile, keyFile string) error {
	srv := a.NewServer(addr)
	return a.run(srv, func() error { return srv.ListenAndServeTLS(certFile, keyFile) })
}

// Serve runs a custom http.Server with graceful shutdown on SIGINT/SIGTERM.
// The server's Handler is replaced with the application. A server whose
// TLSConfig has certificates (Certificates, GetCertificate or
// GetConfigForClient, as autocert sets) is served over HTTPS.
func (a *App) Serve(srv *http.Server) error {
	srv.Handler = a
	if c := srv.TLSConfig; c != nil && (len(c.Certificates) > 0 || c.GetCertificate != nil || c.GetConfigForClient != nil) {
		return a.run(srv, func() error { return srv.ListenAndServeTLS("", "") })
	}
	return a.run(srv, srv.ListenAndServe)
}

// EnvTypeScriptOut is the environment variable the Aemeath CLI sets to ask an
// application for its TypeScript files (see App.Listen).
const EnvTypeScriptOut = "AEMEATH_TS_OUT"

// GeneratingTypeScript reports whether the program was started only to write
// its TypeScript files ("aemeath ts", "aemeath dev --ts-out"). Listen then
// writes the files and exits without serving. Startup code that talks to the
// outside world (connecting to a queue, calling an API, seeding data) can skip
// that work; the database plugin already does (see package db).
func GeneratingTypeScript() bool { return os.Getenv(EnvTypeScriptOut) != "" }

// EnvOpenAPIOut is the environment variable the Aemeath CLI sets, next to
// EnvTypeScriptOut, to ask for the OpenAPI document as well: Listen then
// also writes it, as JSON, to the file the variable names. "aemeath dev"
// compares it between builds to say what changed, and "aemeath routes"
// lists it. Without EnvTypeScriptOut it does nothing.
const EnvOpenAPIOut = "AEMEATH_OPENAPI_OUT"

func (a *App) run(srv *http.Server, start func() error) error {
	// "aemeath ts" and "aemeath dev --ts-out" run the program with this
	// variable set: write client.ts, schemas.ts and hooks.ts, then exit without
	// serving. All routes are registered before Listen is called, so they are
	// known by now.
	if GeneratingTypeScript() {
		dir := os.Getenv(EnvTypeScriptOut)
		if err := a.WriteTypeScript(dir); err != nil {
			return fmt.Errorf("aemeath: writing TypeScript to %s: %w", dir, err)
		}
		if path := os.Getenv(EnvOpenAPIOut); path != "" {
			doc, err := json.MarshalIndent(a.OpenAPI(a.docsInfo), "", "  ")
			if err == nil {
				err = writeFileIfChanged(path, append(doc, '\n'))
			}
			if err != nil {
				return fmt.Errorf("aemeath: writing the OpenAPI document to %s: %w", path, err)
			}
		}
		a.Logger().Info("aemeath: "+EnvTypeScriptOut+" is set: wrote the TypeScript files and exited without starting the server", "dir", dir)
		return nil
	}
	defer a.runShutdownHooks()

	// Catch Ctrl+C or SIGTERM (Docker/Kubernetes) before the server starts:
	// a signal that arrived in between would kill the process, with no
	// graceful shutdown and no shutdown hooks.
	shutdown := make(chan os.Signal, 1)
	notifySignals(shutdown, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(shutdown)

	// Capture errors from the server goroutine.
	serverErrors := make(chan error, 1)
	go func() {
		a.Logger().Info("aemeath: server listening", "addr", srv.Addr)
		serverErrors <- start()
	}()

	select {
	case err := <-serverErrors:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("aemeath: server error: %w", err)
		}
		return nil

	case sig := <-shutdown:
		a.shuttingDown.Store(true) // /readyz answers 503 from now on
		if a.shutdownDelay > 0 {
			a.Logger().Info("aemeath: stop signal received: not ready any more, still serving so load balancers can drain (send it again to stop now)", "signal", sig.String(), "delay", a.shutdownDelay.String())
			t := time.NewTimer(a.shutdownDelay)
			select {
			case <-t.C:
			case <-shutdown:
				t.Stop()
			case err := <-serverErrors:
				t.Stop()
				if err != nil && !errors.Is(err, http.ErrServerClosed) {
					return fmt.Errorf("aemeath: server error: %w", err)
				}
				return nil
			}
		}
		a.Logger().Info("aemeath: shutting down gracefully", "signal", sig.String())
		a.Stop() // streams and WebSockets end now, so they do not hold up the shutdown

		// Give in-flight requests time to finish.
		grace := a.shutdownTimeout
		if grace <= 0 {
			grace = DefaultShutdownTimeout
		}
		ctx, cancel := context.WithTimeout(context.Background(), grace)
		defer cancel()

		if err := srv.Shutdown(ctx); err != nil {
			a.Logger().Error("aemeath: graceful shutdown failed", "error", err)
			// Force close once the deadline has passed.
			if err := srv.Close(); err != nil {
				return fmt.Errorf("aemeath: failed to close server: %w", err)
			}
			a.Logger().Warn("aemeath: server closed forcefully")
			return nil
		}
		a.Logger().Info("aemeath: server stopped gracefully")
	}

	return nil
}
