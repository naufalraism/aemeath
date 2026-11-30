package session_test

import (
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/internal/upgradetest"
	"github.com/naufalraism/aemeath/session"
)

// A 1xx response (103 Early Hints) is not the response: the session must be
// saved, and its cookie sent, with the final status, which must arrive as the
// handler wrote it.
func TestEarlyHintsKeepTheFinalStatusAndCookie(t *testing.T) {
	store := session.NewMemoryStore()
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: store, Insecure: true}))
	app.Handle("GET", "/x", func(c *aemeath.Ctx) error {
		c.W.Header().Set("Link", "</a.css>; rel=preload")
		c.W.WriteHeader(http.StatusEarlyHints)
		session.From(c).Set("user", "ann") // after the hint: must still be saved
		c.W.WriteHeader(http.StatusCreated)
		_, err := c.W.Write([]byte("made"))
		return err
	})
	srv := httptest.NewServer(app)
	defer srv.Close()

	req, _ := http.NewRequest("GET", srv.URL+"/x", nil)
	var hintCookie bool
	var hints int
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		Got1xxResponse: func(code int, h textproto.MIMEHeader) error {
			hints++
			hintCookie = hintCookie || h.Get("Set-Cookie") != ""
			return nil
		},
	}))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Errorf("final status = %d, want 201", res.StatusCode)
	}
	if hints != 1 {
		t.Errorf("got %d 1xx responses, want 1", hints)
	}
	if hintCookie {
		t.Error("the session cookie was sent with the 103, before the session was final")
	}
	var id string
	for _, c := range res.Cookies() {
		if c.Name == "aemeath_session" {
			id = c.Value
		}
	}
	if id == "" {
		t.Fatal("the final response carries no session cookie")
	}
	data, ok, err := store.Load(req.Context(), id)
	if err != nil || !ok || data["user"] != "ann" {
		t.Errorf("stored session = %v, %v, %v; want the value set after the hint", data, ok, err)
	}
}

// 101 Switching Protocols is the final response of an upgrade (a WebSocket):
// the session cookie has to go with it.
func TestUpgradeResponseCarriesTheSessionCookie(t *testing.T) {
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}))
	app.Handle("GET", "/up", func(c *aemeath.Ctx) error {
		session.From(c).Set("user", "ann")
		return upgradetest.Handler(c)
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	res, err := upgradetest.Do(srv.URL + "/up")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusSwitchingProtocols || res.Header.Get("Set-Cookie") == "" {
		t.Errorf("upgrade response: %d, Set-Cookie %q; want 101 with the session cookie", res.StatusCode, res.Header.Get("Set-Cookie"))
	}
}
