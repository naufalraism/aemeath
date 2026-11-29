package aemeath_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// A handler may send 103 Early Hints before its real status. With the access
// log installed, the 103 was taken for the final status: the 201 that
// followed was dropped, the client got 200, and the log said 103.
func TestEarlyHintsKeepTheFinalStatusWithTheAccessLog(t *testing.T) {
	app := aemeath.New()
	var log bytes.Buffer
	app.SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
	app.Use(aemeath.Logger())
	app.Handle("POST", "/x", func(c *aemeath.Ctx) error {
		c.W.Header().Set("Link", "</app.css>; rel=preload; as=style")
		c.W.WriteHeader(http.StatusEarlyHints)
		return c.JSON(http.StatusCreated, map[string]string{"ok": "yes"})
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/x", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("client got %d, want 201", resp.StatusCode)
	}
	if !strings.Contains(log.String(), "status=201") {
		t.Errorf("the access log does not record 201:\n%s", log.String())
	}
}
