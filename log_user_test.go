package aemeath_test

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// After an incident the log has to answer who, when and from where. The
// access log had the time and the address, never the user.
func TestLogsNameTheUser(t *testing.T) {
	var buf bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewJSONHandler(&buf, nil)))
	app.Use(aemeath.Logger(), aemeath.Recover(), func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error {
			switch u := c.R.Header.Get("X-Test-User"); u {
			case "":
			case "unnamed":
				c.MarkAuthenticated()
			default:
				c.MarkAuthenticatedAs(u)
			}
			return next(c)
		}
	})
	aemeath.DELETE(app, "/things/{id}", func(c *aemeath.Ctx, _ struct {
		ID int `path:"id"`
	}) (struct{}, error) {
		c.Logger().Info("deleted by " + c.AuthenticatedUser())
		return struct{}{}, nil
	}, aemeath.RequireAuth())
	aemeath.GET(app, "/fail", func(*aemeath.Ctx, struct{}) (struct{}, error) {
		return struct{}{}, errors.New("disk is gone")
	})
	aemeath.GET(app, "/panic", func(*aemeath.Ctx, struct{}) (struct{}, error) { panic("oops") })

	do := func(method, path, user string) (int, string) {
		buf.Reset()
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("X-Test-User", user)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w.Code, buf.String()
	}

	code, log := do("DELETE", "/things/7", "42")
	if code != 200 || strings.Count(log, `"user":"42"`) != 2 || !strings.Contains(log, "deleted by 42") {
		t.Errorf("status %d; the handler's message and the access log must both have the user:\n%s", code, log)
	}
	for _, path := range []string{"/fail", "/panic"} {
		if _, log := do("GET", path, "42"); strings.Count(log, `"user":"42"`) != strings.Count(log, "\n") {
			t.Errorf("%s: a message without the user:\n%s", path, log)
		}
	}
	// A line break in the name cannot start a log line of its own.
	if _, log := do("DELETE", "/things/7", "42\nfake"); strings.Count(log, "\n") != 2 {
		t.Errorf("the user's name broke the log:\n%s", log)
	}
	if code, log := do("DELETE", "/things/7", ""); code != 401 || strings.Contains(log, `"user"`) {
		t.Errorf("nobody logged in: status %d, log:\n%s", code, log)
	}
	if code, log := do("DELETE", "/things/7", "unnamed"); code != 200 || strings.Contains(log, `"user"`) {
		t.Errorf("MarkAuthenticated alone: status %d, log:\n%s", code, log)
	}
}
