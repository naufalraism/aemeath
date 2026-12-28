package tracing

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHeadersOfTheWrongShape(t *testing.T) {
	const span = "00f067aa0ba902b7"
	for h, want := range map[string]bool{
		"00-" + parentTrace + "-" + span:                false,
		"00-" + parentTrace:                             false,
		"00":                                            false,
		"0-" + parentTrace + "-" + span + "-01":         false,
		"0g-" + parentTrace + "-" + span + "-01":        false,
		"0/-" + parentTrace + "-" + span + "-01":        false,
		"0:-" + parentTrace + "-" + span + "-01":        false,
		"0`-" + parentTrace + "-" + span + "-01":        false,
		"000-" + parentTrace + "-" + span + "-01":       false,
		"00-" + parentTrace + "0-" + span + "-01":       false,
		"00-" + parentTrace[1:] + "-" + span + "-01":    false,
		"00-" + parentTrace + "-" + span[1:] + "-01":    false,
		"00-" + parentTrace + "-" + span + "-1":         false,
		"00-" + parentTrace + "-" + span + "-01-":       false,
		"01-" + parentTrace + "-" + span + "-01-later":  true,
		"09-" + parentTrace + "-" + span + "-af":        true,
		"  00-" + parentTrace + "-" + span + "-00  ":    true,
		"fe-" + parentTrace + "-" + span + "-01":        true,
		"00-" + parentTrace + "-" + span + "-01, 00-x-": false,
	} {
		trace, parent, _, ok := parseTraceparent(h)
		if ok != want || (ok && (trace != parentTrace || parent != span)) || (!ok && trace+parent != "") {
			t.Errorf("%q: %q %q %v, want %v", h, trace, parent, ok, want)
		}
	}
	if allZero([]byte{0, 1}) || allZero([]byte{1, 0}) || !allZero([]byte{0, 0}) {
		t.Error("allZero")
	}
}

func TestDefaultsOfTheConfig(t *testing.T) {
	for ratio, want := range map[float64]float64{0: 1, -1: 1, 1: 1, 1.01: 1, .25: .25} {
		c := New(Config{ServiceName: "s", SampleRatio: ratio}).cfg
		if c.SampleRatio != want || c.QueueSize != 2048 || c.BatchSize != 256 || c.FlushInterval != 5*time.Second || c.HTTPClient.Timeout != 5*time.Second {
			t.Errorf("%v: %+v", ratio, c)
		}
	}
	mine := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return io.EOF }}
	c := New(Config{ServiceName: "s", Endpoint: "https://x", QueueSize: 1, BatchSize: 1, FlushInterval: 1, HTTPClient: mine}).cfg
	if c.QueueSize != 1 || c.BatchSize != 1 || c.FlushInterval != 1 || c.HTTPClient != mine {
		t.Errorf("%+v", c)
	}
}

// Every way an export can fail is logged and counted, and a 2xx is none.
func TestExportsThatFail(t *testing.T) {
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Key") != "k" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("headers: %v", r.Header)
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	for _, c := range []struct {
		endpoint, want string
		status         int
		client         *http.Client
	}{
		{srv.URL, "", 200, nil}, {srv.URL, "", 202, nil}, {srv.URL, "", 299, nil},
		{srv.URL, "refused the spans", 300, nil}, {srv.URL, "refused the spans", 400, nil}, {srv.URL, "refused the spans", 503, nil},
		{"http://127.0.0.1:1", "export failed", 200, nil},
		{"http://bad host/", "cannot build the export request", 200, nil},
		{srv.URL, "the export panicked", 200, &http.Client{Transport: panicking{}}},
	} {
		var log strings.Builder
		status = c.status
		tr := New(Config{ServiceName: "s", Endpoint: c.endpoint, HTTPClient: c.client, Headers: map[string]string{"X-Key": "k"}, Logger: slog.New(slog.NewTextHandler(&log, nil))})
		s := tr.newSpan("a", 1, "", "", false)
		s.end = time.Now()
		tr.export([]*Span{s, s, s})
		lost := uint64(3)
		if c.want == "" {
			lost = 0
		}
		if tr.Dropped() != lost || strings.Contains(log.String(), "spans=3") != (lost > 0 && c.want != "cannot build the export request") || !strings.Contains(log.String(), c.want) || (c.want == "" && log.Len() > 0) {
			t.Errorf("%s %d: %d lost, %s", c.endpoint, c.status, tr.Dropped(), log.String())
		}
	}
}

type panicking struct{}

func (panicking) RoundTrip(*http.Request) (*http.Response, error) { panic("boom") }

func TestAttributesComeSorted(t *testing.T) {
	tr := New(Config{ServiceName: "s"})
	s := tr.newSpan("a", 1, "", "", false)
	for _, k := range []string{"d", "a", "e", "c", "b"} {
		s.SetAttr(k, "v")
	}
	s.SetError()
	b, err := tr.payload([]*Span{s})
	if err != nil {
		t.Fatal(err)
	}
	last := -1
	for _, k := range []string{"a", "b", "c", "d", "e"} {
		at := strings.Index(string(b), `"key":"`+k+`"`)
		if at <= last {
			t.Fatalf("%s is not in its place: %s", k, b)
		}
		last = at
	}
	if !strings.Contains(string(b), `"status":{"code":2}`) || strings.Contains(string(b), "parentSpanId") {
		t.Error(string(b))
	}
}
