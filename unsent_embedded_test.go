package aemeath_test

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/csrf"
	"github.com/naufalraism/aemeath/session"
)

type UnsentInner struct {
	Must string `json:"must" validate:"required"`
	Free string `json:"free" validate:"min=3"`
}

type UnsentOuter struct {
	Deep struct {
		Must string `json:"must2" validate:"required"`
	} `json:"deep"`
}

// A required field of an embedded pointer that is nil because nothing of it
// was sent is still required.
func TestRequiredInAnEmbeddedPointer(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/", func(_ *aemeath.Ctx, in struct {
		*UnsentInner
		*UnsentOuter
		Name string `json:"name"`
	}) (string, error) {
		return "ok", nil
	})
	for body, want := range map[string][]string{
		`{"name":"a"}`:                        {`"must"`, `"deep"`},
		`{}`:                                  {`"must"`, `"deep"`},
		`{"must":"a"}`:                        {`"deep"`},
		`{"free":"abc","deep":{"must2":"a"}}`: {`"must"`},
		`{"must":"a","deep":{}}`:              {`"deep.must2"`},
		`{"must":"a","free":"","deep":{"must2":"b"}}`: {`"free"`},
		`{"must":"a","deep":{"must2":"b"}}`:           nil,
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		got := w.Body.String()
		if n := strings.Count(got, `"field"`); n != len(want) || (w.Code == 422) != (len(want) > 0) {
			t.Errorf("%s: %d %s", body, w.Code, got)
		}
		for _, f := range want {
			if !strings.Contains(got, `"field":`+f) {
				t.Errorf("%s: %s is not reported: %s", body, f, got)
			}
		}
	}
}

// The CSRF check reads a form before the route does: its limit is the same.
func TestTheCSRFCheckKeepsTheUploadLimit(t *testing.T) {
	app := aemeath.New()
	app.SetMaxMultipartBytes(1000)
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}), aemeath.MaxBodySize(-1), csrf.Middleware(csrf.Config{Insecure: true}))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { return c.Text(200, csrf.Token(c)) })
	app.Handle("POST", "/", func(c *aemeath.Ctx) error { return c.Text(200, "ok") })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	token, ck := w.Body.String(), w.Result().Cookies()[0]
	for size, want := range map[int]int{100: 200, 5000: 413} {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		_ = mw.WriteField("csrf_token", token)
		_ = mw.WriteField("x", strings.Repeat("x", size))
		_ = mw.Close()
		r := httptest.NewRequest("POST", "/", &b)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		r.AddCookie(ck)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%d bytes: %d %s", size, w.Code, w.Body)
		}
	}
}
