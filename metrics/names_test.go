package metrics_test

import (
	"strings"
	"testing"

	"github.com/naufalraism/aemeath/metrics"
)

// A name Prometheus cannot parse breaks the whole scrape, not only that
// metric, so it is refused when the metric is created.
func TestInvalidNamesPanic(t *testing.T) {
	for _, tc := range []struct {
		desc string
		add  func(*metrics.Registry)
		msg  string
	}{
		{"space in name", func(r *metrics.Registry) { r.Counter("jobs total", "x") }, `"jobs total"`},
		{"dash in name", func(r *metrics.Registry) { r.Gauge("queue-depth", "x") }, `"queue-depth"`},
		{"digit first", func(r *metrics.Registry) { r.Counter("2xx_total", "x") }, `"2xx_total"`},
		{"empty name", func(r *metrics.Registry) { r.Counter("", "x") }, `""`},
		{"bad label", func(r *metrics.Registry) { r.Counter("a_total", "x", "user-id") }, `"user-id"`},
		{"colon in label", func(r *metrics.Registry) { r.Counter("a_total", "x", "a:b") }, `"a:b"`},
		{"reserved label", func(r *metrics.Registry) { r.Counter("a_total", "x", "__name__") }, `"__name__"`},
		{"repeated label", func(r *metrics.Registry) { r.Counter("a_total", "x", "kind", "kind") }, `"kind"`},
		{"le on histogram", func(r *metrics.Registry) { r.Histogram("h", "x", nil, "le") }, `"le"`},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			defer func() {
				r := recover()
				if r == nil {
					t.Fatal("expected a panic")
				}
				if s, _ := r.(string); !strings.Contains(s, tc.msg) {
					t.Fatalf("panic %v does not name %s", r, tc.msg)
				}
			}()
			tc.add(metrics.New())
		})
	}
}

func TestValidNamesAreAccepted(t *testing.T) {
	r := metrics.New()
	r.Counter("app:jobs_total", "colons are allowed in metric names", "queue", "_kind")
	r.Gauge("_private", "x", "le") // "le" is only reserved on histograms
	r.Histogram("job_seconds", "x", nil, "queue")
}
