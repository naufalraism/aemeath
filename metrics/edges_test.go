package metrics_test

import (
	"math"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath/metrics"
)

func panics(f func()) (did bool) {
	defer func() { did = recover() != nil }()
	f()
	return false
}

func TestNamesAndLabelsAtTheEdges(t *testing.T) {
	for name, ok := range map[string]bool{
		"a": true, "z": true, "A": true, "Z": true, "_": true, ":": true, "a0": true, "a9": true, "aZ9_:": true,
		"": false, "0a": false, "9": false, "a-b": false, "a b": false, "a/": false, "a@": false, "a[": false, "a`": false, "a{": false, "é": false,
	} {
		if got := !panics(func() { metrics.New().Counter(name, "h") }); got != ok {
			t.Errorf("metric %q: accepted %v", name, got)
		}
		if got := !panics(func() { metrics.New().Counter("m", "h", name) }); got != (ok && !strings.Contains(name, ":")) {
			t.Errorf("label %q: accepted %v", name, got)
		}
	}
	r := metrics.New()
	c, g, h := r.Counter("c", "h", "a"), r.Gauge("g", "h", "a"), r.Histogram("h", "h", []float64{1, 2, math.Inf(1)}, "a")
	for _, bad := range [][]string{nil, {"a", "b"}} {
		if !panics(func() { c.Inc(bad...) }) {
			t.Errorf("a counter of one label took %q", bad)
		}
	}
	c.Add(2.5, "x")
	c.Add(0, "x")
	c.Add(-1, "x")
	c.Add(math.NaN(), "x")
	g.Set(5, "x")
	g.Add(-7, "x")
	for _, v := range []float64{1, 1.5, 2, 2.5, math.NaN()} {
		h.Observe(v, "x")
	}
	out := r.Render()
	for _, line := range []string{`c{a="x"} 2.5`, `g{a="x"} -2`, `h_bucket{a="x",le="1"} 1`, `h_bucket{a="x",le="2"} 3`, `h_bucket{a="x",le="+Inf"} 4`, `h_sum{a="x"} 7`, `h_count{a="x"} 4`} {
		if !strings.Contains(out, line+"\n") {
			t.Errorf("no %s in\n%s", line, out)
		}
	}
}
