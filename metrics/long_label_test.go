package metrics_test

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath/metrics"
)

// A series stays for good, so it must not hold the long text its label value
// was cut from.
func TestSeriesDoNotHoldLongTexts(t *testing.T) {
	reg := metrics.New()
	one := reg.Counter("one_total", "h", "lang")
	two := reg.Counter("two_total", "h", "lang", "kind")
	heap := func() int64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc) >> 20
	}
	before := heap()
	for i := range 300 {
		for range 2 {
			long := fmt.Sprintf("%06d", i) + strings.Repeat("x", 60_000)
			one.Inc(long[:6])
			two.Inc(long[:6], "a")
		}
	}
	if grew := heap() - before; grew > 6 {
		t.Errorf("600 series hold %d MiB", grew)
	}
	if out := reg.Render(); !strings.Contains(out, `one_total{lang="000299"} 2`) || !strings.Contains(out, `two_total{lang="000299",kind="a"} 2`) {
		t.Error("the counts are not right")
	}
}
