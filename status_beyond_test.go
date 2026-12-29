package aemeath_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/metrics"
	"github.com/naufalraism/aemeath/session"
	"github.com/naufalraism/aemeath/tracing"
)

// net/http panics on a status above 999, such as an error code of the app's
// own put in the wrong place. Recover made that an empty 200: the writers had
// noted that the response was sent. Below 100 it was a 500 already.
func TestAStatusBeyond999IsA500(t *testing.T) {
	for name, mw := range map[string]aemeath.Middleware{
		"none": func(next aemeath.HandlerFunc) aemeath.HandlerFunc { return next }, "Logger": aemeath.Logger(), "Gzip": aemeath.Gzip(1), "Timeout": aemeath.Timeout(time.Second),
		"metrics": metrics.New().Middleware(), "tracing": tracing.New(tracing.Config{ServiceName: "x"}).Middleware(),
		"session": session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}),
	} {
		app := aemeath.New()
		app.SetLogger(slog.New(slog.DiscardHandler))
		app.Use(aemeath.Recover(), mw)
		for path, h := range map[string]aemeath.HandlerFunc{
			"json":  func(c *aemeath.Ctx) error { return c.JSON(1000, "x") },
			"text":  func(c *aemeath.Ctx) error { return c.Text(4001, "x") },
			"redir": func(c *aemeath.Ctx) error { return c.Redirect(3020, "/x") },
			"raw":   func(c *aemeath.Ctx) error { c.W.WriteHeader(1000); return nil },
			"low":   func(c *aemeath.Ctx) error { return c.JSON(99, "x") },
		} {
			app.Handle("GET", "/"+path, h)
		}
		srv := httptest.NewUnstartedServer(app)
		srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
		srv.Start()
		for _, path := range []string{"json", "text", "redir", "raw", "low"} {
			res, err := http.Get(srv.URL + "/" + path)
			if err != nil {
				t.Errorf("%s /%s: %v", name, path, err)
				continue
			}
			body, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if res.StatusCode != 500 || !strings.Contains(string(body), "internal server error") {
				t.Errorf("%s /%s: %d %s", name, path, res.StatusCode, body)
			}
		}
		srv.Close()
	}
}
