package metrics_test

import (
	"math"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath/metrics"
)

// A gauge can hold an infinity or NaN; the Prometheus text format spells
// them +Inf, -Inf and NaN. Other values use Go's shortest form (1e+06, 0.25),
// which Prometheus reads.
func TestNonFiniteValuesUseThePrometheusSpelling(t *testing.T) {
	r := metrics.New()
	g := r.Gauge("g", "help", "k")
	g.Set(math.Inf(1), "pos")
	g.Set(math.Inf(-1), "neg")
	g.Set(math.NaN(), "nan")
	g.Set(1e6, "big")
	g.Set(0.25, "small")
	out := r.Render()
	for _, line := range []string{`g{k="pos"} +Inf`, `g{k="neg"} -Inf`, `g{k="nan"} NaN`, `g{k="big"} 1e+06`, `g{k="small"} 0.25`} {
		if !strings.Contains(out, line+"\n") {
			t.Errorf("missing %q in\n%s", line, out)
		}
	}
}
