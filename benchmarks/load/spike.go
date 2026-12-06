package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// A spike test: a steady load, then many more connections at once for a short
// time, then the steady load again. It answers three questions a steady load
// test cannot: does the server refuse or drop requests during the spike, how
// slow does it get, and how long until it is back to normal afterwards.
//
//	go run ./load spike                       (50 → 1600 connections, 10 s + 10 s + 20 s per server)
//	go run ./load spike -peak 800 -route "POST /users"

type spikeConfig struct {
	Base, Peak            int
	Before, During, After time.Duration
	Route                 string
}

// second is what happened in one second of the test.
type second struct {
	OK, Errors int64
	P99        time.Duration
}

type spikeSummary struct {
	BaseP99, PeakP99      time.Duration
	BaseRPS, PeakRPS      float64
	PeakErrors, AllErrors int64
	Recovered             bool
	Recovery              time.Duration // from the end of the spike
}

type spikeResult struct {
	Server           string
	Summary          spikeSummary
	GoroutinesBefore uint64
	GoroutinesAfter  uint64
	SysMiB           float64
	Errors           []errorCount // by kind, most frequent first
}

type errorCount struct {
	Kind  string
	Count int64
}

// errorKind names why one request failed, in a form that is the same for
// every request that failed the same way: the operation (dial, read, write)
// with the operating system's error and its number, a timeout, a connection
// closed by the server, or an unexpected status. The port and URL are left
// out, so equal failures add up.
func errorKind(err error, status, want int) string {
	if err == nil {
		if status != want {
			return fmt.Sprintf("HTTP %d", status)
		}
		return ""
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return "timeout"
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "connection closed by the server (EOF)"
	}
	var op *net.OpError
	var errno syscall.Errno
	if errors.As(err, &op) && errors.As(err, &errno) {
		return fmt.Sprintf("%s: %s (errno %d)", op.Op, errno.Error(), uint(errno))
	}
	if op != nil {
		return op.Op + ": " + op.Err.Error()
	}
	return err.Error()
}

func countKinds(kinds map[string]int64) []errorCount {
	var out []errorCount
	for k, n := range kinds {
		out = append(out, errorCount{k, n})
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Count != out[b].Count {
			return out[a].Count > out[b].Count
		}
		return out[a].Kind < out[b].Kind
	})
	return out
}

// summarize reads the per-second record of one run: before seconds of steady
// load, then during seconds of spike, then the tail. The server has recovered
// in the first second of the tail from which every second has no errors and
// a p99 at most 1.5 times the steady p99 (and at least 1 ms above it, so a
// sub-millisecond baseline does not make normal jitter look like trouble).
func summarize(secs []second, before, during int) spikeSummary {
	var s spikeSummary
	p99s := func(from, to int) []time.Duration {
		var d []time.Duration
		for _, x := range secs[from:to] {
			d = append(d, x.P99)
		}
		return d
	}
	rps := func(from, to int) float64 {
		var n int64
		for _, x := range secs[from:to] {
			n += x.OK
		}
		return float64(n) / float64(to-from)
	}
	base := p99s(0, before)
	sort.Slice(base, func(i, j int) bool { return base[i] < base[j] })
	s.BaseP99 = base[len(base)/2]
	s.BaseRPS = rps(0, before)
	s.PeakRPS = rps(before, before+during)
	for _, x := range secs[before : before+during] {
		if x.P99 > s.PeakP99 {
			s.PeakP99 = x.P99
		}
		s.PeakErrors += x.Errors
	}
	for _, x := range secs {
		s.AllErrors += x.Errors
	}
	limit := s.BaseP99 * 3 / 2
	if limit < s.BaseP99+time.Millisecond {
		limit = s.BaseP99 + time.Millisecond
	}
	tail := secs[before+during:]
	for i := range tail {
		ok := true
		for _, x := range tail[i:] {
			if x.Errors > 0 || x.P99 > limit {
				ok = false
				break
			}
		}
		if ok {
			s.Recovered, s.Recovery = true, time.Duration(i)*time.Second
			break
		}
	}
	return s
}

func runSpike(args []string) {
	fs := flag.NewFlagSet("spike", flag.ExitOnError)
	var c spikeConfig
	fs.IntVar(&c.Base, "base", 50, "connections before and after the spike")
	fs.IntVar(&c.Peak, "peak", 1600, "connections during the spike")
	fs.DurationVar(&c.Before, "before", 10*time.Second, "steady load before the spike")
	fs.DurationVar(&c.During, "during", 10*time.Second, "length of the spike")
	fs.DurationVar(&c.After, "after", 20*time.Second, "steady load after the spike")
	fs.StringVar(&c.Route, "route", "GET /hello", `route to load: "GET /hello" or "POST /users"`)
	_ = fs.Parse(args)

	self, err := os.Executable()
	if err != nil {
		panic(err)
	}
	fmt.Printf("Spike: %d → %d → %d connections (%v, %v, %v) on %s\n\n", c.Base, c.Peak, c.Base, c.Before, c.During, c.After, c.Route)
	var results []spikeResult
	for _, s := range servers {
		if s.name == "Gin" && ginMaker == nil {
			continue
		}
		base, stop, err := startServer(self, s.name)
		if err != nil {
			panic(err)
		}
		_, _, gBefore := memOf(base)
		secs, kinds := spike(base, c)
		time.Sleep(2 * time.Second) // let idle connections close before counting goroutines
		sys, _, gAfter := memOf(base)
		stop()
		r := spikeResult{Server: s.name, Summary: summarize(secs, int(c.Before/time.Second), int(c.During/time.Second)),
			GoroutinesBefore: gBefore, GoroutinesAfter: gAfter, SysMiB: sys, Errors: countKinds(kinds)}
		fmt.Printf("  %-8s steady p99 %-9v spike p99 %-9v spike errors %d, recovered %v\n",
			r.Server, r.Summary.BaseP99, r.Summary.PeakP99, r.Summary.PeakErrors, recoveryText(r.Summary, c.After))
		for _, e := range r.Errors {
			fmt.Printf("           %6d × %s\n", e.Count, e.Kind)
		}
		results = append(results, r)
	}
	out := spikeReport(results, c)
	fmt.Println()
	fmt.Print(out)
	_ = os.WriteFile("spike.md", []byte(out), 0o644)
	fmt.Println("\nSaved to spike.md")
}

// spike runs the three phases against one server and returns what happened
// in each second, and how many requests failed in each way.
func spike(base string, c spikeConfig) ([]second, map[string]int64) {
	tr := &http.Transport{MaxIdleConns: c.Peak * 2, MaxIdleConnsPerHost: c.Peak * 2, DisableCompression: true}
	client := &http.Client{Transport: tr, Timeout: 10 * time.Second}
	defer tr.CloseIdleConnections()
	method, path, _ := strings.Cut(c.Route, " ")
	want := 200
	if method == "POST" {
		want = 201
	}

	type sample struct {
		at   int // second since the start
		lat  time.Duration
		ok   bool
		kind string // why it failed; empty when ok
	}
	total := c.Before + c.During + c.After
	start := time.Now()
	var mu sync.Mutex
	var all []sample
	worker := func(ctx context.Context, wg *sync.WaitGroup) {
		defer wg.Done()
		var mine []sample
		for ctx.Err() == nil {
			var body io.Reader
			if method == "POST" {
				body = bytes.NewReader(validUser)
			}
			req, _ := http.NewRequestWithContext(ctx, method, base+path, body)
			if method == "POST" {
				req.Header.Set("Content-Type", "application/json")
			}
			t0 := time.Now()
			resp, err := client.Do(req)
			status := 0
			if err == nil {
				status = resp.StatusCode
			}
			kind := errorKind(err, status, want)
			ok := kind == ""
			if err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			}
			if ctx.Err() != nil {
				break // stopped by the test, not a failure of the server
			}
			mine = append(mine, sample{at: int(t0.Sub(start) / time.Second), lat: time.Since(t0), ok: ok, kind: kind})
		}
		mu.Lock()
		all = append(all, mine...)
		mu.Unlock()
	}

	steadyCtx, stopSteady := context.WithTimeout(context.Background(), total)
	defer stopSteady()
	var wg sync.WaitGroup
	for i := 0; i < c.Base; i++ {
		wg.Add(1)
		go worker(steadyCtx, &wg)
	}
	time.Sleep(c.Before)
	spikeCtx, stopSpike := context.WithTimeout(context.Background(), c.During)
	defer stopSpike()
	for i := 0; i < c.Peak-c.Base; i++ {
		wg.Add(1)
		go worker(spikeCtx, &wg)
	}
	wg.Wait()

	n := int(total / time.Second)
	secs := make([]second, n)
	lats := make([][]time.Duration, n)
	kinds := map[string]int64{}
	for _, s := range all {
		if s.at < 0 || s.at >= n {
			continue
		}
		if !s.ok {
			secs[s.at].Errors++
			kinds[s.kind]++
			continue
		}
		secs[s.at].OK++
		lats[s.at] = append(lats[s.at], s.lat)
	}
	for i, l := range lats {
		if len(l) == 0 {
			continue
		}
		sort.Slice(l, func(a, b int) bool { return l[a] < l[b] })
		secs[i].P99 = l[int(0.99*float64(len(l)-1))].Round(time.Microsecond)
	}
	return secs, kinds
}

func recoveryText(s spikeSummary, after time.Duration) string {
	if !s.Recovered {
		return "not within " + after.String()
	}
	return s.Recovery.String()
}

func spikeReport(rs []spikeResult, c spikeConfig) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Spike test results\n\n%s, connections %d → %d → %d (%v steady, %v spike, %v steady). Recovered = from the end of the spike until every following second has no errors and a p99 within 1.5× the steady p99, or 1 ms above it when that is more.\n\n",
		c.Route, c.Base, c.Peak, c.Base, c.Before, c.During, c.After)
	b.WriteString("| Server | Steady req/s | Steady p99 | Spike req/s | Worst p99 in spike | Errors in spike | Errors in total | Recovered after | Goroutines before → after | Process memory (Sys) |\n|---|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range rs {
		s := r.Summary
		fmt.Fprintf(&b, "| %s | %.0f | %v | %.0f | %v | %d | %d | %s | %d → %d | %.1f MiB |\n",
			r.Server, s.BaseRPS, s.BaseP99, s.PeakRPS, s.PeakP99, s.PeakErrors, s.AllErrors, recoveryText(s, c.After), r.GoroutinesBefore, r.GoroutinesAfter, r.SysMiB)
	}
	b.WriteString("\n## Errors by kind\n\n")
	for _, r := range rs {
		if len(r.Errors) == 0 {
			fmt.Fprintf(&b, "- %s: none\n", r.Server)
			continue
		}
		fmt.Fprintf(&b, "- %s:\n", r.Server)
		for _, e := range r.Errors {
			fmt.Fprintf(&b, "  - %d × %s\n", e.Count, e.Kind)
		}
	}
	return b.String()
}
