package metrics

import (
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

func TestWhatIsRenderedOfAMetric(t *testing.T) {
	r := New(Config{})
	if got := len(r.duration.f.buckets); got != len(DefaultBuckets()) {
		t.Errorf("an empty Config: %d buckets", got)
	}
	r.Counter("unused", "h")
	r.Histogram("unused_h", "h", []float64{1})
	r.Counter("unused_l", "h", "a")
	r.Counter("used", "h").Inc()
	r.Counter("zero", "h", "a").Add(0, "x")
	r.Gauge("odd", "h").Set(math.Inf(-1))
	var got []string
	for line := range strings.Lines(r.Render()) {
		if !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "http_") {
			got = append(got, strings.TrimSpace(line))
		}
	}
	if s := strings.Join(got, "; "); s != `unused 0; used 1; zero{a="x"} 0; odd -Inf` {
		t.Error(s)
	}
}

type deadWriter struct{ *httptest.ResponseRecorder }

func (deadWriter) FlushError() error         { return io.ErrClosedPipe }
func (deadWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestTheStatusThatIsCounted(t *testing.T) {
	refuse := aemeath.NewError(418, "teapot")
	for name, c := range map[string]struct {
		h    aemeath.HandlerFunc
		want string
	}{
		"200, then an error": {func(c *aemeath.Ctx) error { c.W.WriteHeader(200); return refuse }, "200"},
		"an error":           {func(*aemeath.Ctx) error { return refuse }, "418"},
		"103":                {func(c *aemeath.Ctx) error { c.W.WriteHeader(103); return refuse }, "418"},
		"999":                {func(c *aemeath.Ctx) error { c.W.WriteHeader(999); return nil }, "999"},
		"1000":               {func(c *aemeath.Ctx) error { c.W.WriteHeader(1000); return nil }, "500"},
		"201 and 500":        {func(c *aemeath.Ctx) error { c.W.WriteHeader(201); c.W.WriteHeader(500); return nil }, "201"},
		"a panic after 202":  {func(c *aemeath.Ctx) error { c.W.WriteHeader(202); panic("boom") }, "202"},
		"a panic":            {func(*aemeath.Ctx) error { panic("boom") }, "500"},
		"a dead client": {func(c *aemeath.Ctx) error {
			if err := http.NewResponseController(c.W).Flush(); !errors.Is(err, io.ErrClosedPipe) {
				t.Errorf("a flush that failed: %v", err)
			}
			return refuse
		}, "200"},
	} {
		r := New()
		app := aemeath.New()
		app.SetLogger(slog.New(slog.DiscardHandler))
		app.Use(aemeath.Recover(), r.Middleware())
		app.Handle("GET", "/x", c.h)
		app.ServeHTTP(deadWriter{httptest.NewRecorder()}, httptest.NewRequest("GET", "/x", nil))
		if s := r.Render(); !strings.Contains(s, `http_requests_total{method="GET",route="/x",status="`+c.want+`"} 1`) {
			t.Errorf("%s: want %s in\n%s", name, c.want, s)
		}
	}
}

func TestAPageThatCannotBeSent(t *testing.T) {
	app := aemeath.New()
	var got error
	app.Use(func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error { got = next(c); return nil }
	})
	app.Handle("GET", "/metrics", New().Handler())
	app.ServeHTTP(deadWriter{httptest.NewRecorder()}, httptest.NewRequest("GET", "/metrics", nil))
	if !errors.Is(got, io.ErrClosedPipe) {
		t.Errorf("%v", got)
	}
}

// In a ServeMux around the app, a path without a route has the pattern of
// that mux.
func TestTheRouteOfARequest(t *testing.T) {
	for pattern, want := range map[string]string{"": "unmatched", "GET /a/{id}": "/a/{id}", "/": "/", "/api/": "/api/"} {
		if got := routeOf(&http.Request{Pattern: pattern}); got != want {
			t.Errorf("%q: %q, want %q", pattern, got, want)
		}
	}
}
