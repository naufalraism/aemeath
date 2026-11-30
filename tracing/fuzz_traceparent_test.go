package tracing

import (
	"regexp"
	"testing"
)

// tpRe is the W3C traceparent shape: version, trace id, parent id, flags,
// and anything after a dash for a future version.
var tpRe = regexp.MustCompile(`^[0-9a-f]{2}-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}(-.*)?$`)

func FuzzTraceparent(f *testing.F) {
	f.Add("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	f.Fuzz(func(t *testing.T, h string) {
		tr, par, _, ok := parseTraceparent(h)
		want := tpRe.MatchString(h) && h[:2] != "ff" && (h[:2] != "00" || len(h) == 55) &&
			h[3:35] != "00000000000000000000000000000000" && h[36:52] != "0000000000000000"
		if ok != want {
			t.Fatalf("%q: ok=%v want %v (%s %s)", h, ok, want, tr, par)
		}
	})
}
