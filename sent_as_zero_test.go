package aemeath_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type zeroPaging struct {
	Page int `query:"page" validate:"min=1"`
}

type zeroIn struct {
	ID    int     `path:"id" validate:"gt=0"`
	Level float64 `query:"level" validate:"min=1"`
	Size  int     `header:"X-Size" validate:"oneof=1 2"`
	Shop  uint8   `cookie:"shop" validate:"gte=3"`
	Limit *int    `query:"limit" validate:"min=1"`
	Free  int     `query:"free"`
	Name  string  `query:"name" validate:"min=2"`
	zeroPaging
}

type zeroForm struct {
	Qty  int `form:"qty" validate:"min=1"`
	Page int `query:"page" validate:"min=1"`
}

type zeroMixed struct {
	Page int    `query:"page" validate:"min=1"`
	Qty  int    `json:"qty" validate:"min=1"`
	Site string `json:"site" validate:"url"`
}

// ?page=0 passed min=1: outside a JSON body, a zero looked like "not sent".
func TestAZeroIsSent(t *testing.T) {
	app := aemeath.New()
	aemeath.GET(app, "/z/{id}", func(*aemeath.Ctx, zeroIn) (bool, error) { return true, nil })
	aemeath.POST(app, "/form", func(*aemeath.Ctx, zeroForm) (bool, error) { return true, nil })
	aemeath.POST(app, "/mixed", func(*aemeath.Ctx, zeroMixed) (bool, error) { return true, nil })

	for _, tc := range []struct{ method, target, body, header, cookie, wrong string }{
		{"GET", "/z/1", "", "", "", ""},
		{"GET", "/z/1?level=&name=&limit=&page=", "", "", "", ""}, // empty is still not sent
		{"GET", "/z/1?free=0", "", "", "", ""},
		{"GET", "/z/0", "", "", "", "id"},
		{"GET", "/z/00", "", "", "", "id"},
		{"GET", "/z/1?level=0", "", "", "", "level"},
		{"GET", "/z/1?level=-0.0", "", "", "", "level"},
		{"GET", "/z/1?limit=0", "", "", "", "limit"},
		{"GET", "/z/1?page=0", "", "", "", "page"}, // through an embedded struct
		{"GET", "/z/1", "", "0", "", "X-Size"},
		{"GET", "/z/1", "", "", "0", "shop"},
		{"POST", "/form", "qty=0", "", "", "qty"},
		{"POST", "/form?page=0", "qty=1", "", "", "page"},
		{"POST", "/form", "qty=", "", "", ""},
		{"POST", "/mixed?page=0", `{"qty":1}`, "", "", "page"},
		{"POST", "/mixed", `{"qty":0}`, "", "", "qty"},
		{"POST", "/mixed", `{}`, "", "", ""},
	} {
		r := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body))
		switch {
		case strings.HasPrefix(tc.body, "{"):
			r.Header.Set("Content-Type", "application/json")
		case tc.body != "":
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if tc.header != "" {
			r.Header.Set("X-Size", tc.header)
		}
		if tc.cookie != "" {
			r.Header.Set("Cookie", "shop="+tc.cookie)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		want := 200
		if tc.wrong != "" {
			want = 422
		}
		if w.Code != want || (tc.wrong != "" && (strings.Count(w.Body.String(), `"rule"`) != 1 || !strings.Contains(w.Body.String(), `"field":"`+tc.wrong+`"`))) {
			t.Errorf("%s %s %s%s%s: %d %s, want %d about %q", tc.method, tc.target, tc.body, tc.header, tc.cookie, w.Code, w.Body, want, tc.wrong)
		}
	}
}
