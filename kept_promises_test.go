package aemeath_test

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// Things the framework does that no test looked at: each could have been
// taken out without one failing.

// RequireAuth on a route of a group, given to Handle itself.
func TestRequireAuthOnAHandleOfAGroup(t *testing.T) {
	app := aemeath.New()
	ok := func(c *aemeath.Ctx) error { return c.Text(200, "in") }
	g := app.Group("/g")
	g.Handle("GET", "/closed", ok, aemeath.RequireAuth())
	g.Handle("GET", "/open", ok)
	for path, want := range map[string]int{"/g/closed": 401, "/g/open": 200} {
		if w := do(app, "GET", path, ""); w.Code != want {
			t.Errorf("%s: %d, want %d", path, w.Code, want)
		}
	}
	defer func() {
		if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "/g/typed") {
			t.Errorf("Summary on Handle: %v", r)
		}
	}()
	g.Handle("GET", "/typed", ok, aemeath.Summary("x"))
}

type shadowBase struct {
	Name string `json:"name" validate:"required,min=5"`
	Kept string `json:"kept"`
}

// ShadowBase is embedded and exported, so its fields travel.
type ShadowBase shadowBase

type shadowing struct {
	ShadowBase
	Name string `json:"name"`
}

type ShadowPlain struct{ Title string }

type ShadowTagged struct {
	T string `json:"Title" validate:"min=3"`
}

type shadowTagged struct {
	ShadowPlain
	ShadowTagged
}

// Two fields with one JSON name: encoding/json reads the outer one, or the
// tagged one. The rules of the other do not count, and the generators list
// one field.
func TestAShadowedFieldHasNoRulesAndIsListedOnce(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/outer", func(c *aemeath.Ctx, in shadowing) (shadowing, error) { return in, nil })
	aemeath.POST(app, "/tagged", func(c *aemeath.Ctx, in shadowTagged) (shadowTagged, error) { return in, nil })
	for _, c := range []struct {
		path, body string
		code       int
	}{
		{"/outer", `{"name":"ab"}`, 200}, {"/outer", `{}`, 200},
		{"/tagged", `{"Title":"ab"}`, 422}, {"/tagged", `{"Title":"abc"}`, 200},
	} {
		if w := do(app, "POST", c.path, c.body); w.Code != c.code {
			t.Errorf("%s %s: %d %s, want %d", c.path, c.body, w.Code, w.Body, c.code)
		}
	}
	doc, _ := json.Marshal(app.OpenAPI(aemeath.Info{}))
	if strings.Contains(string(doc), `"minLength":5`) || !strings.Contains(string(doc), `"minLength":3`) {
		t.Errorf("OpenAPI has the rules of the wrong field: %s", doc)
	}
	ts := app.TypeScriptClient()
	for _, name := range []string{"ShadowingInput", "ShadowTaggedInput", "Shadowing", "ShadowTagged"} {
		_, rest, ok := strings.Cut(ts, "export interface "+name+" {")
		if !ok {
			continue
		}
		body, _, _ := strings.Cut(rest, "\n}")
		if n := strings.Count(body, "name") + strings.Count(body, "Title"); n != 1 {
			t.Errorf("%s lists the field %d times:\n%s", name, n, body)
		}
	}
}

// `\\u0000` in JSON is a backslash and a word, no NUL character.
func TestAnEscapedBackslashIsNoNUL(t *testing.T) {
	type in struct {
		L []string          `json:"l"`
		M map[string]string `json:"m"`
		A any               `json:"a"`
		P *string           `json:"p"`
	}
	app := aemeath.New()
	aemeath.POST(app, "/", func(c *aemeath.Ctx, in in) (in, error) { return in, nil })
	for body, want := range map[string]int{
		`{"l":["a\\u0000"],"m":{"k\\u0000":"b\\u0000"},"a":["\\u0000",1,null,{"x":true}],"p":null}`: 200,
		`{"l":["a","\u0000"]}`:     400,
		`{"m":{"k\u0000":"b"}}`:    400,
		`{"m":{"k":"b\u0000"}}`:    400,
		`{"a":[1,{"x":"\u0000"}]}`: 400,
		`{"p":"\u0000"}`:           400,
	} {
		if w := do(app, "POST", "/", body); w.Code != want {
			t.Errorf("%s: %d %s, want %d", body, w.Code, w.Body, want)
		}
	}
}

// A middleware that lets a request through hands on the error of the
// handler. One that lost it answered an empty 200.
func TestMiddlewaresHandTheErrorOn(t *testing.T) {
	for name, m := range map[string]aemeath.Middleware{
		"CORS":        aemeath.CORS(aemeath.CORSConfig{AllowOrigins: []string{"https://a.example"}}),
		"RealIP":      aemeath.RealIP("10.0.0.0/8"),
		"Gzip":        aemeath.Gzip(),
		"Timeout":     aemeath.Timeout(time.Minute),
		"Security":    aemeath.SecurityHeaders(),
		"MaxBodySize": aemeath.MaxBodySize(10),
		"RateLimiter": aemeath.RateLimiter(100, time.Minute),
	} {
		app := aemeath.New()
		app.Use(m)
		app.Handle("GET", "/", func(c *aemeath.Ctx) error { return aemeath.NotFound("gone") }, aemeath.RequireAuth())
		app.Handle("GET", "/open", func(c *aemeath.Ctx) error { return aemeath.NotFound("gone") })
		for _, h := range [][2]string{{"X", "y"}, {"Origin", "https://a.example"}, {"Origin", "https://b.example"}, {"Accept-Encoding", "gzip"}, {"Upgrade", "websocket"}} {
			r := httptest.NewRequest("GET", "/open", nil)
			r.Header.Set(h[0], h[1])
			for _, addr := range []string{"10.0.0.1:1", "192.0.2.1:1", "@"} {
				r.RemoteAddr = addr
				w := httptest.NewRecorder()
				app.ServeHTTP(w, r)
				if w.Code != 404 || !strings.Contains(w.Body.String(), "gone") {
					t.Errorf("%s with %v from %s: %d %q", name, h, addr, w.Code, w.Body)
				}
			}
		}
	}
}

// Over plain HTTP the header means nothing, and behind a proxy without TLS
// it would lock visitors out for a year.
func TestStrictTransportSecurityOnlyOverTLS(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.SecurityHeaders())
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { return nil })
	r := httptest.NewRequest("GET", "/", nil)
	for _, on := range []bool{false, true} {
		if r.TLS = nil; on {
			r.TLS = &tls.ConnectionState{}
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if got := w.Header().Get("Strict-Transport-Security") != ""; got != on {
			t.Errorf("TLS %v: header %v", on, got)
		}
	}
}

// The pages of a single page app are asked for again each time, under every
// name they have; the hashed assets are not.
func TestSPAPagesAreNotCached(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"index.html": "<p>app</p>", "assets/x.js": "1", "sub/index.html": "<p>sub</p>", ".env": "secret"} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app := aemeath.New()
	app.SPA("/", dir)
	for path, noCache := range map[string]bool{"/": true, "/deep/link": true, "/sub/": true, "/assets/x.js": false} {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Accept", "text/html")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != 200 || (w.Header().Get("Cache-Control") == "no-cache") != noCache {
			t.Errorf("%s: %d, Cache-Control %q", path, w.Code, w.Header().Get("Cache-Control"))
		}
		if ct := w.Header().Get("Content-Type"); noCache && ct != "text/html; charset=utf-8" {
			t.Errorf("%s: Content-Type %q", path, ct)
		}
	}
	if w := do(app, "GET", "/.env", ""); strings.Contains(w.Body.String(), "secret") {
		t.Error("the SPA sent a dotfile")
	}
}

func upload(fields map[string]string, files map[string]string) (body *bytes.Buffer, ct string) {
	body = &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	for k, v := range files {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename="f"`, k))
		pw, _ := mw.CreatePart(h)
		_, _ = io.WriteString(pw, v)
	}
	_ = mw.Close()
	return body, mw.FormDataContentType()
}

func TestUploadLimitsAreExact(t *testing.T) {
	type in struct {
		F *multipart.FileHeader `form:"f" maxsize:"1kb"`
		N int                   `form:"n" validate:"max=5"`
		L []int                 `form:"l"`
	}
	app := aemeath.New()
	aemeath.POST(app, "/", func(c *aemeath.Ctx, in in) (map[string]any, error) {
		return map[string]any{"n": in.N, "file": in.F != nil}, nil
	})
	send := func(body io.Reader, ct string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/", body)
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	for size, want := range map[int]int{1023: 200, 1024: 200, 1025: 422} {
		if w := send(upload(nil, map[string]string{"f": strings.Repeat("x", size)})); w.Code != want {
			t.Errorf("%d bytes: %d %s, want %d", size, w.Code, w.Body, want)
		}
	}
	for v, want := range map[string]int{"5": 200, "6": 422, "x": 400, "\x00": 400} {
		if w := send(upload(map[string]string{"n": v}, nil)); w.Code != want {
			t.Errorf("n=%q: %d %s, want %d", v, w.Code, w.Body, want)
		}
	}
	if w := send(strings.NewReader("n=1"), "application/x-www-form-urlencoded"); w.Code != 415 || !strings.Contains(w.Body.String(), "multipart/form-data") {
		t.Errorf("a urlencoded body for a form with a file: %d %s", w.Code, w.Body)
	}
	if w := send(nil, ""); w.Code != 200 {
		t.Errorf("no body, nothing required: %d %s", w.Code, w.Body)
	}
}

func TestFileTagsOnOtherFields(t *testing.T) {
	try := func(reg func(app *aemeath.App)) (msg string) {
		defer func() { msg = fmt.Sprint(recover()) }()
		reg(aemeath.New())
		return
	}
	if m := try(func(app *aemeath.App) {
		aemeath.POST(app, "/", func(c *aemeath.Ctx, _ struct {
			N string `form:"n" maxsize:"1KB"`
		}) (int, error) {
			return 0, nil
		})
	}); !strings.Contains(m, "`maxsize` only applies to file fields") {
		t.Errorf("maxsize: %s", m)
	}
	if m := try(func(app *aemeath.App) {
		aemeath.POST(app, "/", func(c *aemeath.Ctx, _ struct {
			N string `form:"n" accept:"image/png"`
		}) (int, error) {
			return 0, nil
		})
	}); !strings.Contains(m, "`accept` only applies to file fields") {
		t.Errorf("accept: %s", m)
	}
}

// No more errors than the limit, and none left out below it.
func TestTheLimitOfValidationErrors(t *testing.T) {
	type item struct {
		A string `json:"a" validate:"required"`
		B string `json:"b" validate:"required"`
	}
	type in struct {
		L []item          `json:"l"`
		M map[string]item `json:"m"`
	}
	for limit := 1; limit <= 9; limit++ {
		app := aemeath.New()
		app.SetMaxValidationErrors(limit)
		aemeath.POST(app, "/", func(c *aemeath.Ctx, _ in) (int, error) { return 0, nil })
		w := do(app, "POST", "/", `{"l":[{},{}],"m":{"x":{},"y":{}}}`) // 8 errors
		var got struct{ Errors []aemeath.FieldError }
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Errors) != min(limit, 8) {
			t.Errorf("limit %d: %d errors, %v", limit, len(got.Errors), err)
		}
	}
}

func TestTheAccessLogOfPlainAnswers(t *testing.T) {
	var log bytes.Buffer
	app := aemeath.New()
	app.Use(aemeath.SlogLogger(slog.New(slog.NewJSONHandler(&log, nil))))
	app.Handle("GET", "/write", func(c *aemeath.Ctx) error { _, err := io.WriteString(c.W, "x"); return err })
	app.Handle("GET", "/flush", func(c *aemeath.Ctx) error { return http.NewResponseController(c.W).Flush() })
	app.Handle("GET", "/after", func(c *aemeath.Ctx) error { _ = c.Text(202, "x"); return errors.New("late") })
	app.Handle("GET", "/slow", func(c *aemeath.Ctx) error { time.Sleep(20 * time.Millisecond); return aemeath.Conflict("c") })
	for path, want := range map[string]float64{"/write": 200, "/flush": 200, "/after": 202, "/slow": 409} {
		log.Reset()
		do(app, "GET", path, "")
		var line map[string]any
		for l := range bytes.Lines(log.Bytes()) {
			var m map[string]any
			if json.Unmarshal(l, &m) == nil && m["status"] != nil {
				line = m
			}
		}
		if line["status"] != want {
			t.Errorf("%s: status %v, want %v", path, line["status"], want)
		}
		if _, there := line["request_id"]; there {
			t.Errorf("%s: a request_id without RequestID: %v", path, line)
		}
		if ms, _ := line["duration_ms"].(float64); path == "/slow" && (ms < 20 || ms > 5000) {
			t.Errorf("duration_ms = %v for 20 ms", line["duration_ms"])
		}
	}
}

func TestGeneratedFilesHaveTheirContentType(t *testing.T) {
	app := aemeath.New()
	aemeath.GET(app, "/x", func(c *aemeath.Ctx, _ struct{}) (int, error) { return 0, nil })
	app.EnableDocs(aemeath.Info{Title: "T"})
	app.EnableClient()
	for path, want := range map[string]string{"/docs": "text/html; charset=utf-8", "/openapi.json": "application/json", "/client.ts": "text/plain; charset=utf-8"} {
		if w := do(app, "GET", path, ""); w.Code != 200 || w.Header().Get("Content-Type") != want {
			t.Errorf("%s: %d %q", path, w.Code, w.Header().Get("Content-Type"))
		}
	}
}

// A handler that does not look at its context is not stopped by Timeout, and
// what it answers is sent: the work was done.
func TestALateAnswerIsStillSent(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.Timeout(time.Millisecond))
	aemeath.GET(app, "/late", func(c *aemeath.Ctx, _ struct{}) (string, error) {
		time.Sleep(10 * time.Millisecond)
		return "done", nil
	})
	aemeath.GET(app, "/stops", func(c *aemeath.Ctx, _ struct{}) (string, error) {
		<-c.Context().Done()
		return "", c.Context().Err()
	})
	aemeath.GET(app, "/own", func(c *aemeath.Ctx, _ struct{}) (string, error) {
		<-c.Context().Done()
		return "", aemeath.Conflict("own")
	})
	for path, want := range map[string]int{"/late": 200, "/stops": 504, "/own": 409} {
		if w := do(app, "GET", path, ""); w.Code != want {
			t.Errorf("%s: %d %s, want %d", path, w.Code, w.Body, want)
		}
	}
}
