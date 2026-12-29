package csrf_test

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/csrf"
	"github.com/naufalraism/aemeath/session"
)

// The token of a large upload may be a field of the form: csrf reads the
// form with the limit the route has.
func TestAFormTokenInALargeUpload(t *testing.T) {
	app := aemeath.New()
	app.SetMaxMultipartBytes(2000)
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore()}))
	g := app.Group("/up", aemeath.MaxBodySize(5000), csrf.Middleware(csrf.Config{}))
	g.Handle("GET", "/token", func(c *aemeath.Ctx) error { return c.Text(200, csrf.Token(c)) })
	aemeath.POST(g, "", func(c *aemeath.Ctx, in struct {
		F *multipart.FileHeader `form:"f" validate:"required"`
	}) (int64, error) {
		return in.F.Size, nil
	})
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/up/token", nil))
	ck, token := w.Result().Cookies()[0], w.Body.String()
	for size, want := range map[int]int{100: 200, 4000: 200, 6000: 413} {
		for _, sent := range []string{token, "wrong"} {
			var b bytes.Buffer
			mw := multipart.NewWriter(&b)
			_ = mw.WriteField("csrf_token", sent)
			f, _ := mw.CreateFormFile("f", "a")
			_, _ = f.Write(make([]byte, size))
			_ = mw.Close()
			r := httptest.NewRequest("POST", "/up", &b)
			r.Header.Set("Content-Type", mw.FormDataContentType())
			r.AddCookie(ck)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			want := want
			if sent == "wrong" && want == 200 {
				want = 403
			}
			if w.Code != want {
				t.Errorf("%d bytes, token %.8s: %d %s, want %d", size, sent, w.Code, w.Body, want)
			}
		}
	}
}
