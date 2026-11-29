package docclaims

import (
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The website shows one row of the README's load-test table as three bars.
// Both are edited by hand, so this test keeps them in step: the same
// measurement, the same shares of net/http, bars as wide as those shares, the
// same p99 latencies and the same Aemeath version.
func TestWebsiteBenchmarkMatchesTheReadme(t *testing.T) {
	readme := read(t, "../../README.md")
	site := read(t, "../../website/index.html")

	row := regexp.MustCompile("(?m)^\\| `POST /users` \\| 200 \\| ([\\d,]+) req/s · p99 ([\\d.]+) ms \\| \\*\\*(\\d+)% · p99 ([\\d.]+) ms\\*\\* \\| (\\d+)% · p99 ([\\d.]+) ms \\|$").FindStringSubmatch(readme)
	if row == nil {
		t.Fatal("README: no `POST /users` row at 200 connections in the load-test table")
	}
	net, aemPct, ginPct := num(t, row[1]), num(t, row[3]), num(t, row[5])
	readmeP99 := []string{row[2], row[4], row[6]}

	i := strings.Index(site, `id="benchmarks"`)
	j := strings.Index(site[i:], "</section>")
	if i < 0 || j < 0 {
		t.Fatal(`website: no section with id="benchmarks"`)
	}
	sec := site[i : i+j]

	var rps []float64
	for _, m := range regexp.MustCompile(`([\d,]+) req/s</span>`).FindAllStringSubmatch(sec, -1) {
		rps = append(rps, num(t, m[1]))
	}
	var widths []float64
	for _, m := range regexp.MustCompile(`h-4 rounded-full[^"]*" style="width: (\d+)%"`).FindAllStringSubmatch(sec, -1) {
		widths = append(widths, num(t, m[1]))
	}
	if len(rps) != 3 || len(widths) != 3 {
		t.Fatalf("website: want 3 bars (net/http, Aemeath, Gin), found %d numbers and %d widths", len(rps), len(widths))
	}

	if rps[0] != net {
		t.Errorf("website net/http shows %v req/s, the README %v", rps[0], net)
	}
	for k, want := range []float64{100, aemPct, ginPct} {
		name := []string{"net/http", "Aemeath", "Gin"}[k]
		if got := math.Round(rps[k] / rps[0] * 100); got != want {
			t.Errorf("website %s: %v req/s is %v%% of net/http, the README says %v%%", name, rps[k], got, want)
		}
		if widths[k] != want {
			t.Errorf("website %s bar is %v%% wide, want %v%%", name, widths[k], want)
		}
	}

	p99 := regexp.MustCompile(`p99 latency: net/http ([\d.]+) ms, Aemeath ([\d.]+) ms, Gin ([\d.]+) ms`).FindStringSubmatch(sec)
	if p99 == nil {
		t.Fatal("website: no p99 sentence")
	}
	if got := p99[1:]; strings.Join(got, " ") != strings.Join(readmeP99, " ") {
		t.Errorf("website p99 %v, README %v", got, readmeP99)
	}

	ver := regexp.MustCompile(`Aemeath (v\d+\.\d+\.\d+)`)
	rv := regexp.MustCompile(`Measured on [^.]* with Aemeath (v\d+\.\d+\.\d+)`).FindStringSubmatch(readme)
	sv := ver.FindStringSubmatch(sec)
	if rv == nil || sv == nil || rv[1] != sv[1] {
		t.Errorf("Aemeath version of the measurement: README %v, website %v", rv, sv)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func num(t *testing.T, s string) float64 {
	t.Helper()
	f, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), 64)
	if err != nil {
		t.Fatal(err)
	}
	return f
}
