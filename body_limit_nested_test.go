package aemeath_test

import (
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// The limit nearest to the route counts. With a MaxBodySize for the whole
// app, the larger one of a group for uploads did nothing: the uploads were
// refused at the size of the app.
func TestTheNearestMaxBodySizeCounts(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.MaxBodySize(10))
	read := func(c *aemeath.Ctx) error {
		b := make([]byte, 0, 64)
		for {
			n, err := c.R.Body.Read(b[len(b):cap(b)])
			if b = b[:len(b)+n]; err != nil {
				if err.Error() == "EOF" {
					return c.Text(200, string(b))
				}
				return err
			}
		}
	}
	app.Handle("POST", "/plain", read)
	app.Group("/large", aemeath.MaxBodySize(20)).Handle("POST", "/x", read)
	app.Group("/small", aemeath.MaxBodySize(5)).Handle("POST", "/x", read)
	app.Group("/any", aemeath.MaxBodySize(-1)).Handle("POST", "/x", read)
	app.Group("/twice", aemeath.MaxBodySize(20)).Group("/in", aemeath.MaxBodySize(15)).Handle("POST", "/x", read)
	for path, limit := range map[string]int{"/plain": 10, "/large/x": 20, "/small/x": 5, "/twice/in/x": 15, "/any/x": 60} {
		for size, want := range map[int]int{limit: 200, limit + 1: http.StatusRequestEntityTooLarge} {
			if limit == 60 && size > limit {
				continue
			}
			if w := do(app, "POST", path, strings.Repeat("x", size)); w.Code != want {
				t.Errorf("%s, %d bytes: %d %s, want %d", path, size, w.Code, w.Body, want)
			}
		}
	}
}

// A typed upload on a group with a larger MaxBodySize: it was refused at the
// multipart limit of the app, whatever the group and the maxsize tag said.
func TestMaxBodySizeRaisesTheMultipartLimit(t *testing.T) {
	app := aemeath.New()
	app.SetMaxMultipartBytes(2000)
	type in struct {
		F *multipart.FileHeader `form:"f" validate:"required"`
	}
	for path, n := range map[string]int64{"/plain": 0, "/large": 5000, "/small": 1000, "/any": -1} {
		var r aemeath.Router = app
		if n != 0 {
			r = app.Group(path, aemeath.MaxBodySize(n))
			path = ""
		}
		aemeath.POST(r, path, func(c *aemeath.Ctx, in in) (int64, error) { return in.F.Size, nil })
	}
	json := app.Group("/json", aemeath.MaxBodySize(5<<20))
	aemeath.POST(json, "", func(c *aemeath.Ctx, in struct{ S string }) (int, error) { return len(in.S), nil })
	for path, limit := range map[string]int{"/plain": 2000, "/large": 5000, "/small": 1000, "/any": 2000} {
		for _, over := range []int{0, 1} {
			empty, _ := upload(nil, map[string]string{"f": ""})
			body, ct := upload(nil, map[string]string{"f": strings.Repeat("x", limit-empty.Len()+over)})
			if body.Len() != limit+over {
				t.Fatal(body.Len())
			}
			r := httptest.NewRequest("POST", path, body)
			r.Header.Set("Content-Type", ct)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if want := []int{200, 413}[over]; w.Code != want {
				t.Errorf("%s, %d bytes: %d %s, want %d", path, limit+over, w.Code, w.Body, want)
			}
		}
	}
	if w := do(app, "POST", "/json", `{"S":"`+strings.Repeat("x", 2<<20)+`"}`); w.Code != 413 {
		t.Errorf("JSON of 2 MiB: %d", w.Code)
	}
}
