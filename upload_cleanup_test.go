package aemeath_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/csrf"
	"github.com/naufalraism/aemeath/session"
)

// bigForm is a multipart body whose file does not fit in the 8 MiB kept in
// memory, so parsing it writes a temporary file.
func bigForm(t *testing.T, token string) (contentType string, body []byte) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	_ = w.WriteField("csrf_token", token)
	f, err := w.CreateFormFile("f", "a.bin")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write(make([]byte, 9<<20))
	_ = w.Close()
	return w.FormDataContentType(), b.Bytes()
}

// The temporary files of an upload are gone after the request, whoever parsed
// the form, also when a middleware replaced the request by a copy. RealIP and
// csrf together left every upload on the disk, refused ones too: anybody
// could fill it without logging in.
func TestUploadsLeaveNoTemporaryFiles(t *testing.T) {
	copies := map[string]aemeath.Middleware{
		"none":    nil,
		"RealIP":  aemeath.RealIP("127.0.0.1", "::1"),
		"Timeout": aemeath.Timeout(time.Minute),
		"own": func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
			return func(c *aemeath.Ctx) error {
				c.R = c.R.WithContext(context.WithValue(c.R.Context(), t, 1))
				return next(c)
			}
		},
	}
	for name, mw := range copies {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TMPDIR", dir)
			t.Setenv("TMP", dir) // Windows

			app := aemeath.New()
			if mw != nil {
				app.Use(mw)
			}
			// Parsing is the handler's own, without csrf.
			app.Handle("POST", "/plain", func(c *aemeath.Ctx) error { return c.R.ParseMultipartForm(1 << 20) })
			web := app.Group("/web", session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}), csrf.Middleware(csrf.Config{}))
			web.Handle("GET", "/token", func(c *aemeath.Ctx) error { return c.Text(200, csrf.Token(c)) })
			web.Handle("POST", "/up", func(c *aemeath.Ctx) error { return c.Text(200, "ok") })
			srv := httptest.NewServer(app)
			defer srv.Close()

			jar, _ := cookiejar.New(nil)
			client := &http.Client{Jar: jar}
			res, err := client.Get(srv.URL + "/web/token")
			if err != nil {
				t.Fatal(err)
			}
			token, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()

			for _, c := range []struct {
				path, token string
				want        int
			}{{"/plain", "", 200}, {"/web/up", "wrong", 403}, {"/web/up", string(token), 200}} {
				ct, body := bigForm(t, c.token)
				req, _ := http.NewRequest("POST", srv.URL+c.path, bytes.NewReader(body))
				req.Header.Set("Content-Type", ct)
				req.Header.Set("X-Forwarded-For", "203.0.113.7")
				res, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				_ = res.Body.Close()
				if res.StatusCode != c.want {
					t.Errorf("%s: %d, want %d", c.path, res.StatusCode, c.want)
				}
				left := -1
				for end := time.Now().Add(2 * time.Second); left != 0 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
					files, _ := os.ReadDir(dir)
					left = len(files)
				}
				if left != 0 {
					t.Errorf("%s (token %q) left %d temporary files", c.path, c.token, left)
				}
			}
		})
	}
}
