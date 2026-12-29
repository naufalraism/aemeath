package ws_test

import (
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/ws"
)

// Who may not connect, or does not ask to, gets an answer and no connection.
func TestWhoIsNotUpgraded(t *testing.T) {
	app := aemeath.New()
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		conn, err := ws.Upgrade(c, ws.Config{TrustedOrigins: []string{"https://app.example.com"}})
		if err == nil || conn != nil {
			t.Errorf("%v: connected", c.R.Header)
		}
		return nil
	})
	upgrade := map[string]string{"Upgrade": "websocket", "Connection": "Upgrade", "Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ=="}
	for _, c := range []struct {
		origin string
		change map[string]string
		code   int
	}{
		{"http://[::1", nil, 403}, {"null", nil, 403}, {"https://evil.example", nil, 403}, {"%zz", nil, 403}, {"https://app.example.com.evil.example", nil, 403},
		{"", map[string]string{"Upgrade": ""}, 426}, {"", map[string]string{"Sec-WebSocket-Version": "8"}, 400}, {"", map[string]string{"Sec-WebSocket-Key": ""}, 400},
		{"https://app.example.com", map[string]string{"Connection": "close"}, 426},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		for k, v := range upgrade {
			r.Header.Set(k, v)
		}
		for k, v := range c.change {
			r.Header.Set(k, v)
		}
		r.Header.Set("Origin", c.origin)
		if c.origin == "" {
			r.Header.Del("Origin")
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != c.code {
			t.Errorf("%q %v: %d %s", c.origin, c.change, w.Code, w.Body)
		}
	}
}
