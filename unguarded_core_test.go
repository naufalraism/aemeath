package aemeath_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/aetest"
)

// More things that work and that no test would have missed: found by breaking
// the code in every place, one at a time.

func fetch(app http.Handler, path string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	return w
}

// Cookies go to another site only when the app says so.
func TestCORSCredentialsOnlyWhenConfigured(t *testing.T) {
	for _, allow := range []bool{true, false} {
		app := aemeath.New()
		app.Use(aemeath.CORS(aemeath.CORSConfig{AllowOrigins: []string{"https://a.example"}, AllowCredentials: allow}))
		app.Handle("GET", "/", func(c *aemeath.Ctx) error { return c.Text(200, "ok") })
		h := fetch(app, "/", "Origin", "https://a.example").Header()
		if got := h.Get("Access-Control-Allow-Credentials"); (got == "true") != allow || (!allow && got != "") {
			t.Errorf("AllowCredentials %v: header %q", allow, got)
		}
		if _, set := h["Access-Control-Expose-Headers"]; set {
			t.Error("an empty Access-Control-Expose-Headers was sent")
		}
		if h.Get("Vary") != "Origin" {
			t.Errorf("Vary %q", h.Get("Vary"))
		}
	}
	app := aemeath.New()
	app.Use(aemeath.CORS())
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { return c.Text(200, "ok") })
	if v := fetch(app, "/", "Origin", "https://a.example").Header().Get("Vary"); v != "" {
		t.Errorf("every origin gets the same answer, but Vary is %q", v)
	}
}

// An uploaded file never runs as a page, whichever way it is served.
func TestFilesAreNeverSniffed(t *testing.T) {
	dir := t.TempDir()
	page := []byte("<!doctype html><script>alert(1)</script>")
	for _, name := range []string{"note", "report.zzz", "page.html"} {
		if err := os.WriteFile(filepath.Join(dir, name), page, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := aemeath.New()
	app.Static("files", dir) // without its slash
	app.SPA("/app", dir)
	app.Handle("GET", "/one/{name}", func(c *aemeath.Ctx) error { return c.File(filepath.Join(dir, filepath.Base(c.Param("name")))) })
	app.Handle("GET", "/typed", func(c *aemeath.Ctx) error {
		c.W.Header().Set("Content-Type", "text/csv")
		return c.File(filepath.Join(dir, "note"))
	})
	for path, want := range map[string]string{
		"/files/note": "application/octet-stream", "/files/report.zzz": "application/octet-stream", "/files/page.html": "text/html; charset=utf-8",
		"/one/note": "application/octet-stream", "/one/report.zzz": "application/octet-stream", "/one/page.html": "text/html; charset=utf-8",
		"/app/note": "application/octet-stream", "/typed": "text/csv",
	} {
		w := fetch(app, path)
		if ct := w.Header().Get("Content-Type"); w.Code != 200 || ct != want || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %d %q %q, want %q and nosniff", path, w.Code, ct, w.Header().Get("X-Content-Type-Options"), want)
		}
	}
	if w := fetch(app, "/files"); w.Code != 301 || w.Header().Get("Location") != "/files/" {
		t.Errorf("/files: %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := fetch(app, "/one/missing"); w.Code != 404 || strings.Contains(w.Header().Get("Content-Type"), "octet") {
		t.Errorf("a missing file: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
}

// A page of the app gets index.html; a file it loads and that is missing does
// not, or a script would be read as HTML.
func TestSPAMissingAssets(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<p>app"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := aemeath.New()
	app.SPA("/", dir)
	w := fetch(app, "/tasks/7", "Accept", "text/html")
	if h := w.Header(); w.Code != 200 || h.Get("Content-Type") != "text/html; charset=utf-8" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "no-cache" {
		t.Errorf("a page: %d %v", w.Code, h)
	}
	for ext := range strings.FieldsSeq(`js mjs css map json wasm txt xml webmanifest pdf zip ico png jpg jpeg gif svg webp avif
		woff woff2 ttf otf mp4 webm mp3`) {
		if w := fetch(app, "/assets/x."+ext, "Accept", "text/html"); w.Code != 404 {
			t.Errorf(".%s: %d", ext, w.Code)
		}
	}
}

func TestStreamHeaders(t *testing.T) {
	app := aemeath.New()
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		s, err := c.SSE()
		if err != nil {
			return err
		}
		return s.Comment("a\nb")
	})
	w := fetch(app, "/")
	if h := w.Header(); h.Get("X-Accel-Buffering") != "no" || h.Get("Connection") != "keep-alive" || w.Body.String() != ": a b\n\n" {
		t.Errorf("%v %q", h, w.Body)
	}
}

func TestPanicIsInTheAccessLog(t *testing.T) {
	var logs bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	app.Use(aemeath.Recover(), aemeath.Logger())
	app.Handle("GET", "/", func(*aemeath.Ctx) error { panic("boom") })
	if w := fetch(app, "/"); w.Code != 500 || !strings.Contains(logs.String(), `msg="request panicked"`) || !strings.Contains(logs.String(), "panic=boom") {
		t.Errorf("%d, log: %s", w.Code, logs.String())
	}
}

// The middlewares around Timeout see their own request again, and its
// context ends with the handler.
func TestTimeoutPutsTheRequestBack(t *testing.T) {
	app := aemeath.New()
	var before, after *http.Request
	var inner context.Context
	app.Use(func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error {
			before = c.R
			err := next(c)
			after = c.R
			return err
		}
	}, aemeath.Timeout(time.Minute))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { inner = c.Context(); return nil })
	fetch(app, "/")
	if before != after || !errors.Is(inner.Err(), context.Canceled) {
		t.Errorf("same request %v, inner context: %v", before == after, inner.Err())
	}
}

func TestGzipDetails(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.Gzip(10))
	send := func(n int) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error {
			c.W.Header().Set("Content-Length", "999")
			_, err := c.W.Write(bytes.Repeat([]byte("a"), n))
			return err
		}
	}
	app.Handle("GET", "/10", send(10))
	app.Handle("GET", "/9", func(c *aemeath.Ctx) error { return c.Text(200, "123456789") })
	w := fetch(app, "/10", "Accept-Encoding", "gzip")
	if h := w.Header(); h.Get("Content-Encoding") != "gzip" || h.Get("Content-Length") != "" || h.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("as long as the minimum: %v", h)
	}
	if w := fetch(app, "/9", "Accept-Encoding", "gzip"); w.Header().Get("Content-Encoding") != "" || w.Body.String() != "123456789" {
		t.Errorf("shorter than the minimum: %v %q", w.Header(), w.Body)
	}
}

func TestClientHeadersAndErrors(t *testing.T) {
	app := aemeath.New()
	type in struct {
		Key  string    `header:"X-Key"`
		When time.Time `query:"when"`
	}
	hi := aemeath.GET(app, "/hi", func(c *aemeath.Ctx, v in) (string, error) {
		return c.R.Header.Get("X-App") + "|" + v.Key + "|" + v.When.Format(time.RFC3339), nil
	})
	moved := aemeath.GET(app, "/moved", func(*aemeath.Ctx, struct{}) (string, error) { return "", aemeath.NewError(300, "choose") })
	empty := aemeath.GET(app, "/empty", func(*aemeath.Ctx, struct{}) (string, error) { return "", aemeath.NewError(418, "") })
	srv := httptest.NewServer(app)
	defer srv.Close()
	c := aemeath.NewClient(srv.URL+"/", aemeath.WithHeader("X-App", "shop"))
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if got, err := hi.Call(t.Context(), c, in{Key: "k", When: when}); err != nil || got != "shop|k|2026-01-02T03:04:05Z" {
		t.Errorf("%q %v", got, err)
	}
	for want, call := range map[int]func() error{
		300: func() error { _, err := moved.Call(t.Context(), aetest.NewClient(app), struct{}{}); return err },
		418: func() error { _, err := empty.Call(t.Context(), c, struct{}{}); return err },
	} {
		var he *aemeath.HTTPError
		if err := call(); !errors.As(err, &he) || he.Code != want || he.Message == "" {
			t.Errorf("%d: %v", want, err)
		}
	}
}

// RealIP reads what proxies and operators write: spaces, and a connection
// without a port.
func TestRealIPSpacesAndNoPort(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.RealIP(" 10.0.0.0/8 "))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { return c.Text(200, c.R.RemoteAddr) })
	for peer, want := range map[string]string{"10.0.0.1": "8.8.8.8:0", "10.0.0.1:7": "8.8.8.8:7"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = peer
		r.Header.Set("X-Forwarded-For", "1.1.1.1, 8.8.8.8 , 10.0.0.9")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Body.String() != want {
			t.Errorf("%s: %s, want %s", peer, w.Body, want)
		}
	}
}

// Every rule that cannot work is refused when the route is registered, with
// the reason, instead of being skipped in silence.
func TestRulesThatCannotWorkSayWhy(t *testing.T) {
	try := func(register func(*aemeath.App)) (msg string) {
		defer func() {
			if r := recover(); r != nil {
				msg, _ = r.(string)
			}
		}()
		app := aemeath.New()
		app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
		register(app)
		return ""
	}
	for name, c := range map[string]struct {
		register func(*aemeath.App)
		want     string
	}{
		"min without a value": {post[struct {
			S string `json:"s" validate:"min"`
		}], "needs a value"},
		"min with an empty one": {post[struct {
			S string `json:"s" validate:"min="`
		}], "needs a value"},
		"gt without a value": {post[struct {
			N int `json:"n" validate:"gt"`
		}], "needs a value"},
		"oneof without a value": {post[struct {
			S string `json:"s" validate:"oneof"`
		}], "needs a value"},
		"oneof of spaces": {post[struct {
			S string `json:"s" validate:"oneof= "`
		}], "needs a value"},
		"pattern without one": {post[struct {
			S string `json:"s" validate:"pattern"`
		}], "needs a value"},
		"required=yes": {post[struct {
			S string `json:"s" validate:"required=yes"`
		}], "does not take a value"},
		"email=x": {post[struct {
			S string `json:"s" validate:"email=x"`
		}], "does not take a value"},
		"min=-1 of a string": {post[struct {
			S string `json:"s" validate:"min=-1"`
		}], "non-negative integer"},
		"max=1.5 of a string": {post[struct {
			S string `json:"s" validate:"max=1.5"`
		}], "non-negative integer"},
		"min=NaN": {post[struct {
			N float64 `json:"n" validate:"min=NaN"`
		}], "must be a number"},
		"lt=Inf": {post[struct {
			N float64 `json:"n" validate:"lt=Inf"`
		}], "must be a number"},
		"gt=x": {post[struct {
			N float64 `json:"n" validate:"gt=x"`
		}], "must be a number"},
		"gt of a string": {post[struct {
			S string `json:"s" validate:"gt=1"`
		}], "only supported on numbers"},
		"len of a number": {post[struct {
			N int `json:"n" validate:"len=1"`
		}], "only supported on strings, slices"},
		"min of a bool": {post[struct {
			B bool `json:"b" validate:"min=1"`
		}], "only supported on"},
		"oneof of a list": {post[struct {
			L []int `json:"l" validate:"oneof=1 2"`
		}], "only supported on strings and numbers"},
		"pattern of a number": {post[struct {
			N int `json:"n" validate:"pattern=^a$"`
		}], "only supported on strings"},
		"email of a number": {post[struct {
			N int `json:"n" validate:"email"`
		}], "only supported on strings"},
	} {
		if msg := try(c.register); !strings.Contains(msg, c.want) {
			t.Errorf("%s: %q, want %q", name, msg, c.want)
		}
	}
	if msg := try(post[struct {
		N int `json:"n" validate:"min=-1,max=0"`
	}]); msg != "" {
		t.Errorf("a number may be negative: %s", msg)
	}
}

func post[In any](app *aemeath.App) {
	aemeath.POST(app, "/", func(*aemeath.Ctx, In) (string, error) { return "", nil })
}

// A server that cannot start says why, and still runs the shutdown hooks; a
// hook that fails is in the log.
func TestServeOnAPortInUse(t *testing.T) {
	busy := httptest.NewServer(http.NotFoundHandler())
	defer busy.Close()
	var logs bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	closed := false
	app.OnShutdown(func(context.Context) error { closed = true; return nil })
	app.OnShutdown(func(context.Context) error { return errors.New("queue is gone") })
	err := app.Serve(&http.Server{Addr: busy.Listener.Addr().String(), ReadHeaderTimeout: time.Second})
	if err == nil || !strings.Contains(err.Error(), "server error") || !closed || !strings.Contains(logs.String(), "queue is gone") {
		t.Errorf("err %v, hook ran %v, log: %s", err, closed, logs.String())
	}
}

// What the document says about a route besides its types.
func TestOpenAPIDetails(t *testing.T) {
	app := aemeath.New()
	type item struct {
		ID   string   `json:"id" validate:"uuid"`
		Tags []string `json:"tags" validate:"min=1"`
	}
	aemeath.PUT(app, "/items/{id}/{rest...}", func(*aemeath.Ctx, item) (string, error) { return "", nil }, aemeath.Summary("Change an item"), aemeath.Tags("items"))
	doc := app.OpenAPI(aemeath.Info{Title: "Shop", Description: "Sells things"})
	if i := doc["info"].(map[string]any); i["description"] != "Sells things" || i["version"] != "0.1.0" {
		t.Errorf("info: %v", i)
	}
	op := doc["paths"].(map[string]any)["/items/{id}/{rest}"].(map[string]any)["put"].(map[string]any)
	names := []string{}
	for _, p := range op["parameters"].([]any) {
		p := p.(map[string]any)
		if p["in"] == "path" && p["required"] == true {
			names = append(names, p["name"].(string))
		}
	}
	if op["summary"] != "Change an item" || strings.Join(names, " ") != "id rest" {
		t.Errorf("summary %v, path parameters %v", op["summary"], names)
	}
}
