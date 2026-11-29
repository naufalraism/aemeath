package aemeath_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
)

// panic(http.ErrAbortHandler) is how a handler (httputil.ReverseProxy, for
// one) tells net/http to cut the connection: the client must see a broken
// response, not a short one that looks complete. Recover turned it into an
// ordinary error, so a truncated stream ended cleanly, and it logged a stack
// trace for something that is not a bug.
func TestRecoverLetsErrAbortHandlerCutTheConnection(t *testing.T) {
	var log bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
	app.Use(aemeath.Recover())
	app.Handle("GET", "/x", func(c *aemeath.Ctx) error {
		_, _ = c.W.Write([]byte("partial"))
		c.W.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/x")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err == nil {
		t.Errorf("the client read %q as a complete response; it must see the connection cut", body)
	}
	if bytes.Contains(log.Bytes(), []byte("panic")) {
		t.Errorf("an abort was logged as a panic:\n%s", log.String())
	}
}
