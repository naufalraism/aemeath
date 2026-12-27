package tracing_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/tracing"
)

// Spans wait in memory, and the client chooses the path and the method.
func TestLongPathsAreClipped(t *testing.T) {
	body := make(chan []byte, 1)
	collector := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body <- b
	}))
	defer collector.Close()
	tr := tracing.New(tracing.Config{ServiceName: "x", Endpoint: collector.URL})
	app := aemeath.New()
	app.Use(tr.Middleware())
	short := "/" + strings.Repeat("a", 1023)
	for _, c := range [][2]string{{"GET", short}, {"GET", "/" + strings.Repeat("é", 30_000)}, {strings.Repeat("M", 30_000), "/x"}} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Method, r.URL.Path = c[0], c[1]
		app.ServeHTTP(httptest.NewRecorder(), r)
	}
	if err := tr.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	raw := <-body
	if len(raw) > 8<<10 {
		t.Errorf("3 spans take %d bytes", len(raw))
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil || !utf8.Valid(raw) || strings.Contains(string(raw), "\uFFFD") {
		t.Errorf("not valid: %v", err)
	}
	if !strings.Contains(string(raw), `"`+short+`"`) {
		t.Error("a path of 1024 bytes was changed")
	}
}

// The path and the method are parts of the request line: a span that kept
// them kept a long query string too.
func TestSpansDoNotHoldTheRequestLine(t *testing.T) {
	stuck := make(chan struct{})
	collector := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-stuck }))
	defer collector.Close()
	defer close(stuck)
	tr := tracing.New(tracing.Config{ServiceName: "x", Endpoint: collector.URL, HTTPClient: &http.Client{Timeout: time.Second}})
	app := aemeath.New()
	app.Use(tr.Middleware())
	heap := func() int64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc) >> 20
	}
	before := heap()
	for i := range 2000 {
		line := "GET /a?q=" + strings.Repeat("x", 60_000) + strconv.Itoa(i)
		r := httptest.NewRequest("GET", "/", nil)
		r.Method, r.URL.Path = line[:3], line[4:6]
		app.ServeHTTP(httptest.NewRecorder(), r)
	}
	if held := heap() - before; held > 20 {
		t.Errorf("2000 spans hold %d MiB", held)
	}
	runtime.KeepAlive(tr)
}
