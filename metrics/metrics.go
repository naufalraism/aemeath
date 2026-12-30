// Package metrics exposes Prometheus metrics with no third-party dependency.
//
//	reg := metrics.New()
//	app.Use(reg.Middleware())
//	app.Handle("GET", "/metrics", reg.Handler())
//
// The middleware records http_requests_total, http_request_duration_seconds and
// http_requests_in_flight, labelled by the route PATTERN (never the raw path),
// so label cardinality stays bounded no matter what clients request.
//
// Counter, Gauge and Histogram take names Prometheus can read, and panic on
// any other, since one bad name makes the whole scrape fail: a metric name
// is letters, digits, _ and : (not starting with a digit), a label name
// letters, digits and _ (not starting with a digit or __), each label at
// most once, and a histogram cannot have a label called le.
package metrics

import (
	"fmt"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/internal/flush"
)

// DefaultBuckets returns the histogram buckets (seconds) New uses for request
// durations when Config.DurationBuckets is empty. Each call returns a new
// slice, so changing it affects only your copy.
func DefaultBuckets() []float64 {
	return []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10}
}

// Config changes the HTTP metrics New registers. Its zero value keeps the
// defaults.
type Config struct {
	// DurationBuckets are the upper bounds, in seconds, of the
	// http_request_duration_seconds histogram. Empty means DefaultBuckets().
	DurationBuckets []float64
}

// maxSeries bounds the number of label combinations per metric. Extra
// combinations are folded into one "overflow" series instead of growing forever.
const maxSeries = 2000

// Registry holds metrics and renders them in the Prometheus text format.
type Registry struct {
	mu      sync.Mutex
	metrics []*family
	byName  map[string]*family

	requests *Counter
	duration *Histogram
	inflight *Gauge
}

type family struct {
	name, help, typ string
	labels          []string
	buckets         []float64
	mu              sync.Mutex
	series          map[string]*series
	order           []string
}

type series struct {
	values  []string
	val     float64
	buckets []uint64
	sum     float64
	count   uint64
}

// Counter only goes up.
type Counter struct{ f *family }

// Gauge goes up and down.
type Gauge struct{ f *family }

// Histogram observes values into buckets.
type Histogram struct{ f *family }

// New creates a Registry with the HTTP metrics already registered. It takes
// one Config at most:
//
//	reg := metrics.New(metrics.Config{DurationBuckets: []float64{.05, .25, 1, 5}})
func New(config ...Config) *Registry {
	if len(config) > 1 {
		panic("metrics: New takes one Config, got " + strconv.Itoa(len(config)))
	}
	buckets := DefaultBuckets()
	if len(config) == 1 && len(config[0].DurationBuckets) > 0 {
		buckets = config[0].DurationBuckets
	}
	r := &Registry{byName: map[string]*family{}}
	r.requests = r.Counter("http_requests_total", "Total HTTP requests.", "method", "route", "status")
	r.duration = r.Histogram("http_request_duration_seconds", "HTTP request latency in seconds.", buckets, "method", "route")
	r.inflight = r.Gauge("http_requests_in_flight", "HTTP requests currently being served.")
	return r
}

func (r *Registry) register(name, help, typ string, buckets []float64, labels []string) *family {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !validName(name, true) {
		panic(fmt.Sprintf("metrics: invalid metric name %q: use letters, digits, _ and :, not starting with a digit", name))
	}
	seen := map[string]bool{}
	for _, l := range labels {
		switch {
		case !validName(l, false) || strings.HasPrefix(l, "__"):
			panic(fmt.Sprintf("metrics: %s: invalid label name %q: use letters, digits and _, not starting with a digit or __", name, l))
		case seen[l]:
			panic(fmt.Sprintf("metrics: %s: label %q given twice", name, l))
		case l == "le" && typ == "histogram":
			panic(fmt.Sprintf("metrics: histogram %s: label %q is reserved for its buckets", name, l))
		}
		seen[l] = true
	}
	if _, dup := r.byName[name]; dup {
		panic("metrics: duplicate metric " + name)
	}
	f := &family{name: name, help: help, typ: typ, labels: labels, buckets: buckets, series: map[string]*series{}}
	r.byName[name] = f
	r.metrics = append(r.metrics, f)
	return f
}

// validName reports whether s is a valid Prometheus metric name (colons
// allowed) or label name.
func validName(s string, metric bool) bool {
	for i, c := range s {
		switch {
		case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
		case c >= '0' && c <= '9' && i > 0:
		case c == ':' && metric:
		default:
			return false
		}
	}
	return s != ""
}

// Counter registers a counter. It panics on a duplicate name, and on a
// metric or label name Prometheus cannot read (see the package doc).
func (r *Registry) Counter(name, help string, labels ...string) *Counter {
	return &Counter{r.register(name, help, "counter", nil, labels)}
}

// Gauge registers a gauge. It panics like Counter.
func (r *Registry) Gauge(name, help string, labels ...string) *Gauge {
	return &Gauge{r.register(name, help, "gauge", nil, labels)}
}

// Histogram registers a histogram with the given upper bounds, in any order.
// The +Inf bucket is always added, so listing it is optional. It panics on a
// bound given twice or a NaN, which the Prometheus format cannot hold, and
// on names like Counter (le, the bucket label, is reserved).
func (r *Registry) Histogram(name, help string, buckets []float64, labels ...string) *Histogram {
	b := make([]float64, 0, len(buckets))
	for _, ub := range buckets {
		if math.IsNaN(ub) {
			panic("metrics: histogram " + name + " has a NaN bucket")
		}
		if !math.IsInf(ub, 1) {
			b = append(b, ub)
		}
	}
	sort.Float64s(b)
	for i := 1; i < len(b); i++ {
		if b[i] == b[i-1] {
			panic("metrics: histogram " + name + " has the bucket " + fmtFloat(b[i]) + " twice")
		}
	}
	return &Histogram{r.register(name, help, "histogram", b, labels)}
}

func (f *family) get(vals []string) *series {
	if len(vals) != len(f.labels) {
		panic(fmt.Sprintf("metrics: %s expects %d label values, got %d", f.name, len(f.labels), len(vals)))
	}
	vals = validUTF8(vals)
	key := strings.Join(vals, "\xff") // a byte that valid UTF-8 never has
	s, ok := f.series[key]
	if ok {
		return s
	}
	// Copies: a series stays for good, and a value may be a part of a long text.
	key, vals = strings.Clone(key), slices.Clone(vals)
	for i, v := range vals {
		vals[i] = strings.Clone(v)
	}
	if len(f.series) >= maxSeries {
		over := make([]string, len(vals))
		for i := range over {
			over[i] = "overflow"
		}
		key = strings.Join(over, "\xff")
		if s, ok = f.series[key]; ok {
			return s
		}
		vals = over
	}
	s = &series{values: vals, buckets: make([]uint64, len(f.buckets))}
	f.series[key] = s
	f.order = append(f.order, key)
	return s
}

// validUTF8 replaces what is not UTF-8 in label values. One such value, from a
// header or a form for example, made Prometheus refuse the whole page. The
// caller's slice stays as it is.
func validUTF8(vals []string) []string {
	for i, v := range vals {
		if !utf8.ValidString(v) {
			out := append([]string(nil), vals...)
			for j := i; j < len(out); j++ {
				out[j] = strings.ToValidUTF8(out[j], "\uFFFD")
			}
			return out
		}
	}
	return vals
}

// Inc adds 1.
func (c *Counter) Inc(labels ...string) { c.Add(1, labels...) }

// Add adds v (ignored when negative or NaN: counters never decrease).
func (c *Counter) Add(v float64, labels ...string) {
	if v < 0 || math.IsNaN(v) {
		return
	}
	c.f.mu.Lock()
	defer c.f.mu.Unlock() // get panics on a wrong number of labels
	c.f.get(labels).val += v
}

// Set sets the value.
func (g *Gauge) Set(v float64, labels ...string) {
	g.f.mu.Lock()
	defer g.f.mu.Unlock()
	g.f.get(labels).val = v
}

// Add adds v (may be negative).
func (g *Gauge) Add(v float64, labels ...string) {
	g.f.mu.Lock()
	defer g.f.mu.Unlock()
	g.f.get(labels).val += v
}

// Observe records one value.
func (h *Histogram) Observe(v float64, labels ...string) {
	if math.IsNaN(v) {
		return
	}
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	s := h.f.get(labels)
	s.sum += v
	s.count++
	for i, ub := range h.f.buckets {
		if v <= ub {
			s.buckets[i]++
		}
	}
}

// Middleware records the HTTP metrics. Put it first so it sees every request.
func (r *Registry) Middleware() aemeath.Middleware {
	return func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) (err error) {
			start := time.Now()
			r.inflight.Add(1)
			sw := &statusCapture{ResponseWriter: c.W, status: 200}
			c.W = sw
			returned := false
			// Deferred, so a panic that a Recover placed before this middleware
			// will turn into a 500 is counted too, and leaves the gauge.
			defer func() {
				r.inflight.Add(-1)
				status := sw.status
				switch {
				case !returned && !sw.wrote:
					status = http.StatusInternalServerError
				case err != nil && !sw.wrote:
					status = aemeath.AsHTTPError(err).Code
				}
				route := routeOf(c.R)
				method := methodOf(c.R, route)
				r.requests.Inc(method, route, strconv.Itoa(status))
				r.duration.Observe(time.Since(start).Seconds(), method, route)
			}()
			err = next(c)
			returned = true
			return err
		}
	}
}

// routeOf returns the matched route pattern without the method ("/users/{id}"),
// or "unmatched" when no route matched (so scanners cannot create series).
func routeOf(r *http.Request) string {
	p := r.Pattern
	if p == "" {
		return "unmatched"
	}
	if _, rest, ok := strings.Cut(p, " "); ok {
		return rest
	}
	return p // of a ServeMux around the app, when no route matched
}

// methodOf returns the method label: the request's method when a route
// matched (it was registered) or it is a standard one, "OTHER" otherwise.
// Clients choose the method, so made-up ones must not each get a series.
func methodOf(r *http.Request, route string) string {
	if route != "unmatched" {
		return r.Method
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace:
		return r.Method
	}
	return "OTHER"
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

// Handler serves the metrics in the Prometheus text format. It exposes route
// patterns and traffic volumes, so do not publish it to the internet:
// protect it or serve it on an internal port.
func (r *Registry) Handler() aemeath.HandlerFunc {
	return func(c *aemeath.Ctx) error {
		c.W.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, err := c.W.Write([]byte(r.Render()))
		return err
	}
}

func esc(s string) string {
	return strings.NewReplacer(`\`, `\\`, "\n", `\n`, `"`, `\"`).Replace(s)
}

func labelStr(names, vals []string, extra ...string) string {
	var parts []string
	for i, n := range names {
		parts = append(parts, n+`="`+esc(vals[i])+`"`)
	}
	parts = append(parts, extra...)
	if len(parts) == 0 {
		return ""
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func fmtFloat(v float64) string {
	switch {
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	case math.IsNaN(v):
		return "NaN"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// Render returns the exposition text.
func (r *Registry) Render() string {
	r.mu.Lock()
	fams := append([]*family(nil), r.metrics...)
	r.mu.Unlock()
	var b strings.Builder
	for _, f := range fams {
		f.mu.Lock()
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", f.name, strings.NewReplacer(`\`, `\\`, "\n", `\n`).Replace(f.help), f.name, f.typ)
		if len(f.order) == 0 && len(f.labels) == 0 && f.typ != "histogram" {
			fmt.Fprintf(&b, "%s 0\n", f.name)
		}
		for _, k := range f.order {
			s := f.series[k]
			switch f.typ {
			case "histogram":
				for i, ub := range f.buckets {
					fmt.Fprintf(&b, "%s_bucket%s %d\n", f.name, labelStr(f.labels, s.values, `le="`+fmtFloat(ub)+`"`), s.buckets[i])
				}
				fmt.Fprintf(&b, "%s_bucket%s %d\n", f.name, labelStr(f.labels, s.values, `le="+Inf"`), s.count)
				fmt.Fprintf(&b, "%s_sum%s %s\n", f.name, labelStr(f.labels, s.values), fmtFloat(s.sum))
				fmt.Fprintf(&b, "%s_count%s %d\n", f.name, labelStr(f.labels, s.values), s.count)
			default:
				fmt.Fprintf(&b, "%s%s %s\n", f.name, labelStr(f.labels, s.values), fmtFloat(s.val))
			}
		}
		f.mu.Unlock()
	}
	return b.String()
}
