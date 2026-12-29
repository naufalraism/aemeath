// Package tracing adds distributed tracing without third-party dependencies.
//
// It speaks the two open standards that make traces portable:
//
//   - W3C Trace Context (the traceparent header) for propagation, and
//
//   - OTLP/HTTP with JSON encoding for export, which OpenTelemetry Collectors,
//     Jaeger, Tempo, Grafana Cloud, Honeycomb and others accept.
//
//     tr := tracing.New(tracing.Config{ServiceName: "api", Endpoint: "http://localhost:4318/v1/traces"})
//     app.Use(tr.Middleware())
//     app.RegisterPlugin(tr) // flushes pending spans on shutdown
//
// Spans never block or fail a request: when the collector is slow or down, the
// queue is bounded, and a span that finds it full is dropped (see
// Tracer.Dropped).
package tracing

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/internal/flush"
)

// Config configures a Tracer.
type Config struct {
	ServiceName string            // required; reported as service.name
	Endpoint    string            // OTLP/HTTP traces URL, e.g. http://localhost:4318/v1/traces; empty = trace but do not export
	Headers     map[string]string // for example an API key for a hosted backend
	// SampleRatio is the share of new traces that are recorded, above 0 and
	// up to 1. 0 (the zero value) and any value outside that range mean the
	// default, 1: every trace, so 0 does not turn sampling off; to record
	// almost none, use a small ratio such as 0.001. A request that
	// carries a traceparent follows the caller's decision instead, unless
	// IgnoreIncomingSampling is set.
	SampleRatio   float64
	QueueSize     int           // max buffered spans (default 2048)
	BatchSize     int           // spans per export request (default 256)
	FlushInterval time.Duration // default 5s
	HTTPClient    *http.Client  // sends the exports; default: a client with a 5s timeout. Redirects are not followed, unless it has a CheckRedirect
	// IgnoreIncomingSampling makes the sampling decision here even when the
	// request carries a traceparent: the trace still continues (same trace
	// ID, the caller as parent), but its "sampled" flag is ignored. Set it on
	// a service that faces the internet with SampleRatio below 1, where any
	// client could otherwise send "-01" and have every request traced and
	// exported. Leave it off behind your own services, so a trace sampled
	// upstream is complete.
	IgnoreIncomingSampling bool
	// Logger receives export failures. Default: the logger of the app the
	// tracer is registered with (App.SetLogger), or slog.Default() for a
	// tracer that is only used as middleware.
	Logger *slog.Logger
}

// Span is one unit of work. The identifying fields are set when the span
// starts and must not be changed; everything else changes through the
// methods (SetAttr, SetError, End), which are safe to call from several
// goroutines.
type Span struct {
	traceID, spanID, parentID string
	start                     time.Time

	mu      sync.Mutex // guards name, attrs, failed and end
	name    string
	attrs   map[string]string
	failed  bool
	end     time.Time
	sampled bool // set before the span is shared
	kind    int
	tracer  *Tracer
}

// TraceID returns the 32-hex-digit id the span shares with every span of
// its trace (taken from an incoming traceparent header when there is one).
func (s *Span) TraceID() string { return s.traceID }

// SpanID returns the span's own 16-hex-digit id.
func (s *Span) SpanID() string { return s.spanID }

// ParentID returns the id of the span this one is a child of, or "".
func (s *Span) ParentID() string { return s.parentID }

// Start returns when the span started.
func (s *Span) Start() time.Time { return s.start }

// Name returns the span's name: for a request, its method and route
// pattern ("GET /users/{id}") once the route is known.
func (s *Span) Name() string { s.mu.Lock(); defer s.mu.Unlock(); return s.name }

func (s *Span) setName(n string) { s.mu.Lock(); s.name = n; s.mu.Unlock() }

// Sampled reports whether the span is recorded and exported.
func (s *Span) Sampled() bool { return s.sampled }

// Tracer creates spans and exports them.
type Tracer struct {
	cfg     Config
	queue   chan *Span
	done    chan struct{}
	wg      sync.WaitGroup
	dropped atomic.Uint64
	flushCh chan chan struct{}

	logger atomic.Pointer[slog.Logger] // set by Config.Logger or Apply

	mu      sync.Mutex // guards started and closed
	started bool       // the exporter goroutine runs
	closed  bool
}

// New creates a Tracer and starts its exporter goroutine.
func New(cfg Config) *Tracer {
	if cfg.ServiceName == "" {
		panic("tracing: Config.ServiceName is required")
	}
	if cfg.Endpoint != "" && !strings.HasPrefix(cfg.Endpoint, "http://") && !strings.HasPrefix(cfg.Endpoint, "https://") {
		panic("tracing: Endpoint must be an http(s) URL")
	}
	if cfg.SampleRatio <= 0 || cfg.SampleRatio > 1 {
		cfg.SampleRatio = 1
	}
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = 2048
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 256
	}
	if cfg.FlushInterval <= 0 {
		cfg.FlushInterval = 5 * time.Second
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 5 * time.Second}
	}
	if cfg.HTTPClient.CheckRedirect == nil {
		// net/http sends Headers, the API key of a hosted backend among them,
		// along to whatever host a redirect names. A collector does not
		// redirect; when one does, the export fails and the log says so.
		c := *cfg.HTTPClient
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		cfg.HTTPClient = &c
	}
	// The exporter goroutine starts with the first span to export, so a
	// Tracer that is created but never used, or has no Endpoint, costs nothing.
	t := &Tracer{cfg: cfg, queue: make(chan *Span, cfg.QueueSize), done: make(chan struct{}), flushCh: make(chan chan struct{})}
	if cfg.Logger != nil {
		t.logger.Store(cfg.Logger)
	}
	return t
}

func (t *Tracer) log() *slog.Logger {
	if l := t.logger.Load(); l != nil {
		return l
	}
	return slog.Default()
}

// Apply flushes pending spans when the server shuts down, and logs export
// failures through the app's logger unless Config.Logger is set.
func (t *Tracer) Apply(app *aemeath.App) error {
	if t.cfg.Logger == nil {
		t.logger.Store(app.Logger())
	}
	aemeath.Provide(app, t)
	app.OnShutdown(t.Shutdown)
	return nil
}

// Dropped returns how many spans were lost: discarded because the queue was
// full, or in an export that failed (the collector refused them or could not
// be reached).
func (t *Tracer) Dropped() uint64 { return t.dropped.Load() }

func randHex(n int) string {
	b := make([]byte, n)
	for {
		if _, err := rand.Read(b); err != nil {
			panic("tracing: crypto/rand failed: " + err.Error())
		}
		if !allZero(b) { // all-zero ids are invalid in W3C Trace Context
			return hex.EncodeToString(b)
		}
	}
}

func allZero(b []byte) bool {
	for _, x := range b {
		if x != 0 {
			return false
		}
	}
	return true
}

func isHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// isID is isHex for trace and span ids, which must not be all zeroes.
func isID(s string, n int) bool { return isHex(s, n) && s != strings.Repeat("0", n) }

// parseTraceparent parses a W3C traceparent header ("00-<trace>-<parent>-<flags>").
func parseTraceparent(h string) (traceID, parentID string, sampled, ok bool) {
	p := strings.Split(strings.TrimSpace(h), "-")
	if len(p) < 4 || !isHex(p[0], 2) || p[0] == "ff" { // the version: two lower-case hex digits
		return "", "", false, false
	}
	if p[0] == "00" && len(p) != 4 {
		return "", "", false, false
	}
	if !isID(p[1], 32) || !isID(p[2], 16) || !isHex(p[3], 2) {
		return "", "", false, false
	}
	flags, _ := strconv.ParseUint(p[3], 16, 8)
	// Copies: a later version may have more after the flags, and a waiting span
	// would keep the whole header.
	return strings.Clone(p[1]), strings.Clone(p[2]), flags&1 == 1, true
}

// Traceparent formats the header for an outgoing request.
func (s *Span) Traceparent() string {
	f := "00"
	if s.sampled {
		f = "01"
	}
	return "00-" + s.traceID + "-" + s.spanID + "-" + f
}

type ctxKey struct{}

// FromContext returns the current span, or nil.
func FromContext(ctx context.Context) *Span {
	s, _ := ctx.Value(ctxKey{}).(*Span)
	return s
}

func randFloat() float64 {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	var n uint64
	for _, x := range b {
		n = n<<8 | uint64(x)
	}
	return float64(n>>11) / float64(1<<53)
}

func (t *Tracer) newSpan(name string, kind int, traceID, parentID string, sampled bool) *Span {
	if traceID == "" {
		traceID = randHex(16)
		sampled = t.cfg.SampleRatio >= 1 || randFloat() < t.cfg.SampleRatio
	}
	return &Span{traceID: traceID, spanID: randHex(8), parentID: parentID, name: strings.Clone(name), start: time.Now(), attrs: map[string]string{}, sampled: sampled, kind: kind, tracer: t}
}

// Start begins a child span of the span in ctx (or a new trace when there is none).
// Call End on the result.
func (t *Tracer) Start(ctx context.Context, name string) (context.Context, *Span) {
	var s *Span
	if p := FromContext(ctx); p != nil {
		s = t.newSpan(name, 1, p.traceID, p.spanID, p.sampled)
	} else {
		s = t.newSpan(name, 1, "", "", false)
	}
	return context.WithValue(ctx, ctxKey{}, s), s
}

// SetAttr sets a string attribute. Do not put secrets or personal data in attributes.
func (s *Span) SetAttr(k, v string) {
	k, v = strings.Clone(k), strings.Clone(v) // either may be a part of a long text, which the waiting span would keep
	s.mu.Lock()
	s.attrs[k] = v
	s.mu.Unlock()
}

// SetError marks the span as failed.
func (s *Span) SetError() { s.mu.Lock(); s.failed = true; s.mu.Unlock() }

// End finishes the span and queues it for export. Calling End twice is harmless.
func (s *Span) End() {
	s.mu.Lock()
	if !s.end.IsZero() {
		s.mu.Unlock()
		return
	}
	s.end = time.Now()
	s.mu.Unlock()
	s.tracer.enqueue(s)
}

// Middleware starts a server span per request and propagates the trace context.
func (t *Tracer) Middleware() aemeath.Middleware {
	return func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) (err error) {
			traceID, parent, sampled, ok := parseTraceparent(c.R.Header.Get("traceparent"))
			if !ok {
				traceID, parent, sampled = "", "", false
			}
			span := t.newSpan(c.R.Method, 2, traceID, parent, sampled)
			if ok && t.cfg.IgnoreIncomingSampling {
				span.sampled = t.cfg.SampleRatio >= 1 || randFloat() < t.cfg.SampleRatio
			}
			c.R = c.R.WithContext(context.WithValue(c.R.Context(), ctxKey{}, span))
			sw := &statusCapture{ResponseWriter: c.W, status: 200}
			c.W = sw
			returned := false
			// Deferred, so the span of a handler that panics (into a Recover
			// placed before this middleware) is ended and exported too.
			defer func() {
				status := sw.status
				switch {
				case !returned && !sw.wrote:
					status = http.StatusInternalServerError
				case err != nil && !sw.wrote:
					status = aemeath.AsHTTPError(err).Code
				}
				finishRequestSpan(c, span, status, !returned)
			}()
			err = next(c)
			returned = true
			return err
		}
	}
}

// standardMethod reports whether m is one of the HTTP methods of RFC 9110
// and RFC 5789. A route registered for another method keeps its name.
func standardMethod(m string) bool {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace:
		return true
	}
	return false
}

// maxClientAttr is the most bytes of a value the client chose that a span keeps.
const maxClientAttr = 1024

// clip shortens a value the client chose. Up to QueueSize spans wait in
// memory, and a path may be as long as the server's header limit: 3,000
// requests kept 160 MiB while the collector was slow.
func clip(s string) string {
	if len(s) <= maxClientAttr {
		return s
	}
	n := maxClientAttr
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "..." // a new string, which does not hold on to s
}

// finishRequestSpan names the request span after its route and ends it.
func finishRequestSpan(c *aemeath.Ctx, span *Span, status int, panicked bool) {
	route := c.R.Pattern
	if _, rest, ok := strings.Cut(route, " "); ok {
		route = rest
	}
	method := c.R.Method
	if route == "" && !standardMethod(method) {
		// Clients choose the method: on an unmatched path a made-up one
		// would make a new span name per request. OpenTelemetry's
		// convention: "_OTHER", the method itself in method_original.
		method = "_OTHER"
		span.SetAttr("http.request.method_original", clip(c.R.Method))
	}
	if route == "" {
		span.setName(method + " unmatched")
	} else {
		span.setName(method + " " + route)
		span.SetAttr("http.route", route)
	}
	span.SetAttr("http.request.method", clip(method))
	span.SetAttr("url.path", clip(c.R.URL.Path)) // never the query string
	span.SetAttr("http.response.status_code", strconv.Itoa(status))
	if status >= 500 || panicked {
		span.SetError()
	}
	span.End()
}

type statusCapture struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *statusCapture) WriteHeader(code int) {
	if code < 200 && code != http.StatusSwitchingProtocols || code > 999 { // above 999 net/http panics
		w.ResponseWriter.WriteHeader(code) // 103 Early Hints: the status is still to come
		return
	}
	if !w.wrote {
		w.wrote, w.status = true, code
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *statusCapture) Write(b []byte) (int, error) {
	w.wrote = true
	return w.ResponseWriter.Write(b)
}
func (w *statusCapture) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *statusCapture) Flush()                      { _ = w.FlushError() }
func (w *statusCapture) FlushError() error {
	if !flush.Supported(w.ResponseWriter) {
		return http.ErrNotSupported
	}
	w.wrote = true // a flush sends the headers, with 200
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (t *Tracer) enqueue(s *Span) {
	if !s.sampled || t.cfg.Endpoint == "" || !t.start() {
		return
	}
	select {
	case t.queue <- s:
	default:
		t.dropped.Add(1) // never block a request on the exporter
	}
}

// start launches the exporter goroutine once. It reports false after Shutdown.
func (t *Tracer) start() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return false
	}
	if !t.started {
		t.started = true
		t.wg.Add(1)
		go t.loop()
	}
	return true
}

func (t *Tracer) loop() {
	defer t.wg.Done()
	tick := time.NewTicker(t.cfg.FlushInterval)
	defer tick.Stop()
	var batch []*Span
	flush := func() {
		if len(batch) > 0 {
			t.export(batch)
			batch = nil
		}
	}
	for {
		select {
		case s := <-t.queue:
			batch = append(batch, s)
			if len(batch) >= t.cfg.BatchSize {
				flush()
			}
		case <-tick.C:
			flush()
		case ack := <-t.flushCh:
			for drained := false; !drained; {
				select {
				case s := <-t.queue:
					batch = append(batch, s)
				default:
					drained = true
				}
			}
			flush()
			close(ack)
		case <-t.done:
			for drained := false; !drained; {
				select {
				case s := <-t.queue:
					batch = append(batch, s)
				default:
					drained = true
				}
			}
			flush()
			return
		}
	}
}

// Flush exports everything queued so far and waits for it (or ctx). After
// Shutdown, or when nothing was ever queued, there is nothing to flush and it
// returns at once.
func (t *Tracer) Flush(ctx context.Context) error {
	t.mu.Lock()
	idle := !t.started || t.closed
	t.mu.Unlock()
	if idle {
		return nil
	}
	ack := make(chan struct{})
	select {
	case t.flushCh <- ack:
	case <-t.done: // Shutdown began meanwhile; it flushes
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-ack:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Shutdown flushes pending spans and stops the exporter.
func (t *Tracer) Shutdown(ctx context.Context) error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	started := t.started
	t.mu.Unlock()
	close(t.done)
	if !started {
		return nil
	}
	fin := make(chan struct{})
	go func() { t.wg.Wait(); close(fin) }()
	select {
	case <-fin:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type kv struct {
	Key   string         `json:"key"`
	Value map[string]any `json:"value"`
}

func str(k, v string) kv { return kv{k, map[string]any{"stringValue": v}} }

func (t *Tracer) payload(spans []*Span) ([]byte, error) {
	out := make([]map[string]any, 0, len(spans))
	for _, s := range spans {
		s.mu.Lock()
		keys := make([]string, 0, len(s.attrs))
		for k := range s.attrs {
			keys = append(keys, k)
		}
		sortStrings(keys)
		attrs := make([]kv, 0, len(keys))
		for _, k := range keys {
			attrs = append(attrs, str(k, s.attrs[k]))
		}
		sp := map[string]any{
			"traceId": s.traceID, "spanId": s.spanID, "name": s.name, "kind": s.kind, // s.mu is held
			"startTimeUnixNano": strconv.FormatInt(s.start.UnixNano(), 10),
			"endTimeUnixNano":   strconv.FormatInt(s.end.UnixNano(), 10),
			"attributes":        attrs,
		}
		if s.parentID != "" {
			sp["parentSpanId"] = s.parentID
		}
		if s.failed {
			sp["status"] = map[string]any{"code": 2}
		}
		s.mu.Unlock()
		out = append(out, sp)
	}
	return json.Marshal(map[string]any{"resourceSpans": []any{map[string]any{
		"resource":   map[string]any{"attributes": []kv{str("service.name", t.cfg.ServiceName)}},
		"scopeSpans": []any{map[string]any{"scope": map[string]any{"name": "aemeath"}, "spans": out}},
	}}})
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func (t *Tracer) export(spans []*Span) {
	// On this goroutine a panic, such as one in the app's http.RoundTripper,
	// ends the whole server.
	defer func() {
		if p := recover(); p != nil {
			t.log().Error("aemeath/tracing: the export panicked", "spans", len(spans), "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
			t.dropped.Add(uint64(len(spans)))
		}
	}()
	body, err := t.payload(spans)
	if err != nil {
		t.log().Error("aemeath/tracing: encoding spans failed", "spans", len(spans), "error", err)
		t.dropped.Add(uint64(len(spans)))
		return
	}
	req, err := http.NewRequest(http.MethodPost, t.cfg.Endpoint, bytes.NewReader(body))
	if err != nil {
		t.log().Error("aemeath/tracing: cannot build the export request", "endpoint", t.cfg.Endpoint, "error", err)
		t.dropped.Add(uint64(len(spans)))
		return
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range t.cfg.Headers {
		req.Header.Set(k, v)
	}
	resp, err := t.cfg.HTTPClient.Do(req)
	if err != nil {
		t.log().Error("aemeath/tracing: export failed", "spans", len(spans), "error", err)
		t.dropped.Add(uint64(len(spans)))
		return
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode/100 != 2 {
		t.log().Error("aemeath/tracing: the collector refused the spans", "status", resp.Status, "spans", len(spans))
		t.dropped.Add(uint64(len(spans)))
	}
}
