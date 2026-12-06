package main

import (
	"strings"
	"testing"
	"time"
)

func sec(rps int, p99 time.Duration, errs int64) second {
	return second{OK: int64(rps), P99: p99, Errors: errs}
}

func TestSpikeSummaryFindsTheRecoveryTime(t *testing.T) {
	ms := time.Millisecond
	// 3 s before, 2 s of spike, then the tail: p99 back under 1.5x the
	// baseline (2 ms, so at most 3 ms) from the second second after the
	// spike, which is 1 s after it ended.
	secs := []second{
		sec(1000, 2*ms, 0), sec(1000, 2*ms, 0), sec(1000, 2*ms, 0),
		sec(3000, 40*ms, 5), sec(3000, 60*ms, 0),
		sec(900, 9*ms, 0), sec(1000, 2*ms, 0), sec(1000, 3*ms, 0),
	}
	s := summarize(secs, 3, 2)
	if s.BaseP99 != 2*ms || s.PeakP99 != 60*ms || s.PeakErrors != 5 {
		t.Fatalf("summary %+v", s)
	}
	if !s.Recovered || s.Recovery != time.Second {
		t.Fatalf("recovery %+v", s)
	}

	// Never back to normal within the tail.
	secs[6], secs[7] = sec(500, 20*ms, 0), sec(500, 30*ms, 0)
	if s := summarize(secs, 3, 2); s.Recovered {
		t.Fatalf("should not count as recovered: %+v", s)
	}

	// Errors after the spike also mean it has not recovered yet.
	secs[6], secs[7] = sec(1000, 2*ms, 3), sec(1000, 2*ms, 0)
	if s := summarize(secs, 3, 2); !s.Recovered || s.Recovery != 2*time.Second {
		t.Fatalf("errors in a second must delay recovery: %+v", s)
	}
}

func TestSpikeReportNamesEveryServer(t *testing.T) {
	out := spikeReport([]spikeResult{
		{Server: "net/http", Summary: spikeSummary{BaseP99: time.Millisecond, Recovered: true, Recovery: time.Second}},
		{Server: "Aemeath", Summary: spikeSummary{BaseP99: time.Millisecond}},
	}, spikeConfig{Base: 50, Peak: 1600, Before: 10 * time.Second, During: 10 * time.Second, After: 20 * time.Second, Route: "GET /hello"})
	for _, want := range []string{"| net/http |", "| Aemeath |", "1s", "not within 20s", "50 → 1600"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
}
