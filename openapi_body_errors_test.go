package aemeath_test

import (
	"encoding/json"
	"mime/multipart"
	"testing"

	"github.com/naufalraism/aemeath"
)

type bodyErrIn struct {
	Name string `json:"name"`
}

type bodyErrForm struct {
	File *multipart.FileHeader `form:"file"`
}

type bodyErrQuery struct {
	Q string `query:"q"`
}

// Every route that reads a body can answer 413 (too large) and 415 (wrong
// Content-Type); the document now says so. A route without a body cannot.
func TestOpenAPIListsBodyErrors(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/json", func(_ *aemeath.Ctx, in bodyErrIn) (string, error) { return "", nil })
	aemeath.POST(app, "/upload", func(_ *aemeath.Ctx, in bodyErrForm) (string, error) { return "", nil })
	aemeath.GET(app, "/search", func(_ *aemeath.Ctx, in bodyErrQuery) (string, error) { return "", nil })
	b, _ := json.Marshal(app.OpenAPI(aemeath.Info{Title: "t"}))
	var doc struct {
		Paths map[string]map[string]struct {
			Responses map[string]struct {
				Content map[string]any `json:"content"`
			} `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path, method string
		want         bool
	}{{"/json", "post", true}, {"/upload", "post", true}, {"/search", "get", false}} {
		res := doc.Paths[c.path][c.method].Responses
		for _, code := range []string{"413", "415"} {
			r, ok := res[code]
			if ok != c.want {
				t.Errorf("%s %s: response %s listed = %v, want %v", c.method, c.path, code, ok, c.want)
			}
			if ok && r.Content["application/json"] == nil {
				t.Errorf("%s %s: response %s has no JSON error body", c.method, c.path, code)
			}
		}
	}
}
