package ws

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The WebSocket library reaches the real ResponseWriter through
// http.ResponseController (deadlines, flushing). hijackable sits in between,
// so it must let ResponseController see what it wraps.
func TestHijackableLetsResponseControllerReachTheWriter(t *testing.T) {
	rec := httptest.NewRecorder()
	h := &hijackable{ResponseWriter: rec}
	if err := http.NewResponseController(h).Flush(); err != nil {
		t.Fatalf("Flush through hijackable: %v", err)
	}
	if !rec.Flushed {
		t.Error("the flush did not reach the ResponseWriter")
	}
}
