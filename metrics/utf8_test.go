package metrics_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/naufalraism/aemeath/metrics"
)

// A label value that is not UTF-8 made the whole page unreadable for
// Prometheus, and values with the byte 0xff counted together.
func TestLabelValuesAreValidUTF8(t *testing.T) {
	r := metrics.New()
	c := r.Counter("pairs_total", "h", "a", "b")
	g := r.Gauge("level", "h", "a")
	h := r.Histogram("size", "h", []float64{1}, "a")
	vals := []string{"x\xff", "y"}
	c.Inc(vals...)
	c.Inc("x", "\xffy")
	c.Inc("é", "日本")
	g.Set(1, "\xc3")
	h.Observe(1, "\xfe")
	out := r.Render()
	if !utf8.ValidString(out) {
		t.Errorf("the page is not UTF-8:\n%q", out)
	}
	for _, want := range []string{"pairs_total{a=\"x\uFFFD\",b=\"y\"} 1\n", "pairs_total{a=\"x\",b=\"\uFFFDy\"} 1\n", "pairs_total{a=\"é\",b=\"日本\"} 1\n", "level{a=\"\uFFFD\"} 1\n", "size_count{a=\"\uFFFD\"} 1\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if vals[0] != "x\xff" {
		t.Error("the caller's values were changed")
	}
}
