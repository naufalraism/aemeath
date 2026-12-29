package aemeath_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type CornerPage struct {
	Page  int     `query:"page" validate:"max=9"`
	Token *string `header:"X-Token"`
}

type CornerDeep struct{ *CornerPage }

type CornerLeft struct {
	Same string `json:"same"`
}

type CornerRight struct {
	Same string `json:"same"`
}

type (
	cornerLoop  []cornerRound
	cornerRound map[string]cornerLoop
	cornerIn    []cornerRound // leads to a round without being in it
)

type cornerWhen struct {
	Name string `json:"name"`
}

type cornerDoc struct {
	When cornerWhen `json:"when" description:"Said here"`
	Day  string     `json:"day" validate:"date"`
}

// Parameters in embedded pointers are bound, and the pointers are made.
func TestParametersInAnEmbeddedPointer(t *testing.T) {
	app := aemeath.New()
	aemeath.GET(app, "/", func(_ *aemeath.Ctx, in struct {
		*CornerDeep
		Q string `query:"q"`
	}) (string, error) {
		if in.CornerDeep == nil || in.CornerPage == nil {
			return "nil " + in.Q, nil
		}
		token := "none"
		if in.Token != nil {
			token = *in.Token
		}
		return fmt.Sprint(in.Page, " ", token, " ", in.Q), nil
	})
	for query, want := range map[string]string{"?page=3&q=a": `"3 none a"`, "?page=x": "invalid value for query parameter 'page'", "?page=10": `"field":"page"`, "?q=a": "a"} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/"+query, nil))
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %s, want %s", query, w.Code, w.Body, want)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Token", "abc")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "0 abc") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func refusal(f func()) (text string) {
	defer func() {
		if p := recover(); p != nil {
			text = fmt.Sprint(p)
		}
	}()
	f()
	return ""
}

// What is refused at startup names the fields, through pointers too.
func TestRefusalsNameTheField(t *testing.T) {
	app := aemeath.New()
	for want, register := range map[string]func(){
		`fields CornerLeft.Same and CornerRight.Same both have the JSON name "same"`: func() {
			aemeath.POST(app, "/a", func(*aemeath.Ctx, struct {
				*CornerLeft
				*CornerRight
			}) (string, error) {
				return "", nil
			})
		},
		"the rule needs": func() {
			aemeath.POST(app, "/b", func(*aemeath.Ctx, struct {
				A string `json:"a" validate:"oneof= "`
			}) (string, error) {
				return "", nil
			})
		},
	} {
		if got := refusal(register); !strings.Contains(got, want) {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
	// A list that leads to one that never ends is not one itself.
	if got := refusal(func() {
		aemeath.POST(app, "/c", func(*aemeath.Ctx, struct {
			A cornerIn  `json:"a"`
			B cornerDoc `json:"b"`
		}) (cornerIn, error) {
			return nil, nil
		})
	}); got != "" {
		t.Error(got)
	}
	doc := fmt.Sprint(app.OpenAPI(aemeath.Info{}))
	if ts := app.TypeScriptClient() + app.ZodSchemas(); !strings.Contains(ts, "a?: ") || !strings.Contains(doc, "Said here") {
		t.Errorf("%s\n%s", ts, doc)
	}
	for day, code := range map[string]int{"2026-12-29": 200, "2026-02-30": 422, "2024-02-29": 200, "2023-02-29": 422, "29-12-2026": 422, "": 422} {
		r := httptest.NewRequest("POST", "/c", strings.NewReader(`{"b":{"day":"`+day+`"}}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != code {
			t.Errorf("%q: %d %s", day, w.Code, w.Body)
		}
	}
}

// One bad value in a list of a form is a 400 that names the field.
func TestABadValueInAListOfAForm(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/", func(_ *aemeath.Ctx, in struct {
		N []int  `form:"n"`
		B []bool `form:"b"`
	}) (string, error) {
		return fmt.Sprint(in.N, in.B), nil
	})
	for form, want := range map[string]string{"n=1&n=2": "[1 2] []", "n=1&n=x": "invalid value for form field 'n'", "b=true&b=maybe": "invalid value for form field 'b'", "n=1&n=99999999999999999999": "invalid value for form field 'n'"} {
		for _, multi := range []bool{false, true} {
			var body, typ = form, "application/x-www-form-urlencoded"
			if multi {
				var b strings.Builder
				for _, kv := range strings.Split(form, "&") {
					k, v, _ := strings.Cut(kv, "=")
					b.WriteString("--x\r\nContent-Disposition: form-data; name=\"" + k + "\"\r\n\r\n" + v + "\r\n")
				}
				body, typ = b.String()+"--x--\r\n", "multipart/form-data; boundary=x"
			}
			r := httptest.NewRequest("POST", "/", strings.NewReader(body))
			r.Header.Set("Content-Type", typ)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if !strings.Contains(w.Body.String(), want) || (w.Code == 200) != strings.HasPrefix(want, "[") {
				t.Errorf("%s (%v): %d %s", form, multi, w.Code, w.Body)
			}
		}
	}
}

// goneWriter is a client that went away after n bytes.
type goneWriter struct {
	http.ResponseWriter
	left int
}

func (g *goneWriter) Write(b []byte) (int, error) {
	if g.left -= len(b); g.left < 0 {
		return 0, errors.New("the client is gone")
	}
	return g.ResponseWriter.Write(b)
}

// With Logger and Gzip, a flush before anything was written sends the 200, an
// error after part of the answer ends it, and a client that is gone is an
// error of the handler, not a panic.
func TestAnswersThatEndEarly(t *testing.T) {
	var log bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
	app.Use(aemeath.Logger(), aemeath.Gzip(10))
	text := strings.Repeat("abc ", 3000)
	var failed error
	app.Handle("GET", "/flush", func(c *aemeath.Ctx) error {
		if err := http.NewResponseController(c.W).Flush(); err != nil {
			return err
		}
		_, err := io.WriteString(c.W, "later")
		return err
	})
	app.Handle("GET", "/half", func(c *aemeath.Ctx) error { _, _ = io.WriteString(c.W, text); return errors.New("broke") })
	app.Handle("GET", "/gone", func(c *aemeath.Ctx) error {
		for range 200 {
			if _, failed = io.WriteString(c.W, fmt.Sprint(text, failed, len(text))); failed != nil {
				return failed
			}
			if failed = http.NewResponseController(c.W).Flush(); failed != nil {
				return failed
			}
		}
		return nil
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	for path, want := range map[string]string{"/flush": "later", "/half": text} {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != 200 || string(b) != want || err != nil {
			t.Errorf("%s: %d %v %d bytes", path, res.StatusCode, err, len(b))
		}
	}
	if !strings.Contains(log.String(), "error after the response was sent") {
		t.Errorf("%s", log.String())
	}
	r := httptest.NewRequest("GET", "/gone", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	app.ServeHTTP(&goneWriter{httptest.NewRecorder(), 100}, r)
	if failed == nil {
		t.Error("the handler was not told that the client is gone")
	}
}
