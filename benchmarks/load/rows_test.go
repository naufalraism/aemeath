package main

import (
	"fmt"
	"testing"
)

// The memory a server reports (runtime Sys) only ever grows. If one process
// served several rows, a light row measured after a heavy one would show the
// heavy row's peak: with one process per server, every POST /users row showed
// the memory of GET /hello at 1,600 connections. Each row must therefore get a
// process of its own, started after the previous one was stopped, and its
// memory must be read from that same process.
func TestEveryRowIsMeasuredOnAServerOfItsOwn(t *testing.T) {
	rows := plan([]string{"net/http", "Aemeath"}, []string{"GET /hello", "POST /users"}, []int{50, 1600})
	if len(rows) != 8 {
		t.Fatalf("plan gave %d rows, want 8", len(rows))
	}

	started, running := 0, 0
	start := func(server string) (string, func(), error) {
		if running != 0 {
			t.Errorf("a %s server was started while another one still ran", server)
		}
		started++
		running++
		base := fmt.Sprintf("proc-%d", started)
		return base, func() { running-- }, nil
	}
	measuredOn := map[string][]string{}
	measure := func(base, route string, conc int) result {
		key := fmt.Sprintf("%s c=%d", route, conc)
		measuredOn[base] = append(measuredOn[base], key)
		return result{Route: route, Conc: conc}
	}
	mem := func(base string) (float64, float64, uint64) {
		var n int
		_, _ = fmt.Sscanf(base, "proc-%d", &n)
		return float64(n), 0, 0
	}

	got, err := measureRows(rows, 3, start, measure, mem, func(result, int) {})
	if err != nil {
		t.Fatal(err)
	}
	if started != len(rows) {
		t.Errorf("started %d server processes for %d rows; each row needs its own", started, len(rows))
	}
	if running != 0 {
		t.Errorf("%d server processes were left running", running)
	}
	for base, keys := range measuredOn {
		for _, k := range keys[1:] {
			if k != keys[0] {
				t.Errorf("%s measured both %q and %q", base, keys[0], k)
			}
		}
		if len(keys) != 3 {
			t.Errorf("%s measured %d runs, want 3", base, len(keys))
		}
	}
	seen := map[float64]bool{}
	for i, r := range got {
		if r.Server != rows[i].server || r.Route != rows[i].route || r.Conc != rows[i].conc {
			t.Errorf("row %d is %s %s c=%d, want %+v", i, r.Server, r.Route, r.Conc, rows[i])
		}
		if seen[r.SysMiB] {
			t.Errorf("row %d (%s %s c=%d) shares its memory reading with an earlier row", i, r.Server, r.Route, r.Conc)
		}
		seen[r.SysMiB] = true
	}
}

func TestPlanSkipsNothingAndKeepsTheOrder(t *testing.T) {
	rows := plan([]string{"A", "B"}, []string{"GET /hello", "POST /users"}, []int{50, 200})
	want := []row{
		{"A", "GET /hello", 50}, {"A", "GET /hello", 200}, {"A", "POST /users", 50}, {"A", "POST /users", 200},
		{"B", "GET /hello", 50}, {"B", "GET /hello", 200}, {"B", "POST /users", 50}, {"B", "POST /users", 200},
	}
	if fmt.Sprint(rows) != fmt.Sprint(want) {
		t.Fatalf("plan = %v\nwant   %v", rows, want)
	}
}

// A server that does not start, or that accepts bad input, must stop the whole
// test: a report with a row missing or measured on a broken server is worse
// than no report.
func TestAServerThatFailsToStartStopsTheTest(t *testing.T) {
	rows := plan([]string{"net/http", "Aemeath"}, []string{"GET /hello"}, []int{50})
	measured := 0
	start := func(server string) (string, func(), error) {
		if server == "Aemeath" {
			return "", nil, fmt.Errorf("Aemeath: correctness check failed")
		}
		return "proc", func() {}, nil
	}
	measure := func(base, route string, conc int) result { measured++; return result{} }
	mem := func(string) (float64, float64, uint64) { return 0, 0, 0 }

	_, err := measureRows(rows, 1, start, measure, mem, func(result, int) {})
	if err == nil {
		t.Fatal("measureRows went on after a server failed to start")
	}
	if measured != 1 {
		t.Errorf("measured %d rows, want only the one before the failure", measured)
	}
}
