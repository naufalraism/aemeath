package flush_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath/internal/flush"
)

type bare struct{ http.ResponseWriter }     // hides everything
type below struct{ http.ResponseWriter }    // says what is below
type both struct{ below }                   // flushes by asking the one below
type own struct{ below }                    // flushes a buffer of its own
type last struct{ bare }                    // as net/http: nothing below
func (w below) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w both) FlushError() error            { return http.NewResponseController(w.ResponseWriter).Flush() }
func (w both) Flush()                       { _ = w.FlushError() }
func (own) Flush()                          {}
func (last) FlushError() error              { return nil }

func TestSupported(t *testing.T) {
	rec := httptest.NewRecorder()
	for i, c := range []struct {
		w    http.ResponseWriter
		want bool
	}{
		{rec, true},
		{bare{rec}, false},
		{below{rec}, true},
		{both{below{rec}}, true},
		{both{below{bare{rec}}}, false},
		{both{below{both{below{bare{rec}}}}}, false},
		{own{below{bare{rec}}}, true},
		{below{own{below{bare{rec}}}}, true},
		{last{bare{rec}}, true},
		{both{below{last{bare{rec}}}}, true},
	} {
		got := flush.Supported(c.w)
		if got != c.want {
			t.Errorf("%d: %v", i, got)
		}
		if err := http.NewResponseController(c.w).Flush(); (err == nil) != got {
			t.Errorf("%d: %v, but a flush says %v", i, got, err)
		}
	}
}
