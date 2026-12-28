package aemeath_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

type textID struct{ s string }

func (t textID) MarshalText() ([]byte, error) {
	if t.s == "bad" {
		return nil, errors.New("bad id")
	}
	return []byte("id-" + t.s), nil
}

type ptrText struct{ N int }

func (p *ptrText) MarshalText() ([]byte, error) {
	if p.N < 0 {
		return nil, errors.New("negative")
	}
	return []byte(strings.Repeat("x", p.N)), nil
}

type everyParam struct {
	ID      string    `path:"id"`
	Rest    string    `path:"rest"`
	Tags    []string  `query:"tag"`
	Nums    []int     `query:"n"`
	At      time.Time `query:"at"`
	Text    textID    `query:"text"`
	Ptr     ptrText   `query:"ptr"`
	Zero    *int      `query:"zero"`
	Off     *bool     `query:"off"`
	List    *[]string `query:"list"`
	Token   string    `header:"X-Token"`
	Session string    `cookie:"sid"`
	Name    string    `json:"name"`
}

// What the Go client puts on the wire, for every kind of input.
func TestClientRequest(t *testing.T) {
	type seen struct{ method, uri, body, typ, token, cookie, own string }
	var got seen
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = seen{r.Method, r.RequestURI, string(b), r.Header.Get("Content-Type"), r.Header.Get("X-Token"), r.Header.Get("Cookie"), r.Header.Get("X-Own")}
		_, _ = io.WriteString(w, `"ok"`)
	}))
	defer srv.Close()
	c := aemeath.NewClient(srv.URL+"/", aemeath.WithHeader("X-Own", "own"))
	zero, off, list := 0, false, []string{"p", "q"}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	call := func(what, method, path string, in any, want seen) {
		t.Helper()
		got = seen{}
		out, err := aemeath.NewEndpoint[any, string](method, path).Call(t.Context(), c, in)
		want.method, want.own = method, "own"
		if err != nil || out != "ok" || got != want {
			t.Errorf("%s: %v %q\n got %+v\nwant %+v", what, err, out, got, want)
		}
	}
	call("nothing set", "GET", "/a/{id}/{rest...}", everyParam{ID: "1"}, seen{uri: "/a/1/"})
	call("all", "POST", "/a/{id}/{rest...}", everyParam{ID: "a/b {rest}", Rest: "c/d", Tags: []string{"x", ""}, Nums: []int{0, 2}, At: at, Text: textID{"7"}, Ptr: ptrText{3}, Zero: &zero, Off: &off, List: &list, Token: "tok", Session: "s1", Name: "n"},
		seen{uri: "/a/a%2Fb%20%7Brest%7D/c%2Fd?at=2026-01-02T03%3A04%3A05Z&list=p&list=q&n=0&n=2&off=false&ptr=xxx&tag=x&tag=&text=id-7&zero=0", body: `{"name":"n"}`, typ: "application/json", token: "tok", cookie: "sid=s1"})
	call("a pointer to it", "DELETE", "/a/{id}/{rest...}", &everyParam{ID: "2"}, seen{uri: "/a/2/"})
	call("nil", "GET", "/a", nil, seen{uri: "/a"})
	call("a nil pointer", "POST", "/a", (*everyParam)(nil), seen{uri: "/a"})
	call("a list as the body", "POST", "/a", []int{1, 2}, seen{uri: "/a", body: "[1,2]", typ: "application/json"})
	call("a list without a body", "GET", "/a", []int{1, 2}, seen{uri: "/a"})
	call("only a body", "PUT", "/a", struct {
		A int `json:"a"`
	}{1}, seen{uri: "/a", body: `{"a":1}`, typ: "application/json"})

	type RestOnly struct {
		Rest string `path:"rest"`
	}
	type embedded struct{ *RestOnly }
	call("a nil embedded struct and a rest", "GET", "/b/{rest...}", embedded{}, seen{uri: "/b/"})
	if _, err := aemeath.NewEndpoint[any, string]("GET", "/b/{rest}").Call(t.Context(), c, embedded{}); err == nil {
		t.Error("a path param in a nil embedded struct was sent")
	}
	for what, in := range map[string]any{
		"no id": everyParam{}, "a dot": everyParam{ID: "."}, "two dots": everyParam{ID: ".."}, "a cookie with a semicolon": everyParam{ID: "1", Rest: "r", Session: "a;b"},
	} {
		if _, err := aemeath.NewEndpoint[any, string]("GET", "/a/{id}/{rest...}").Call(t.Context(), c, in); err == nil {
			t.Errorf("%s was sent: %+v", what, got)
		}
	}
	type textPath struct {
		N *string `path:"rest"`
	}
	empty := ""
	if _, err := aemeath.NewEndpoint[any, string]("GET", "/c/{rest}").Call(t.Context(), c, textPath{N: &empty}); err == nil {
		t.Error("an empty path param was sent")
	}
	call("an empty rest", "GET", "/c/{rest...}", textPath{N: &empty}, seen{uri: "/c/"})
	for _, in := range []any{make(chan int), struct {
		A int `query:"a"`
		C chan int
	}{}} {
		if _, err := aemeath.NewEndpoint[any, string]("POST", "/a").Call(t.Context(), c, in); err == nil {
			t.Errorf("%T was sent", in)
		}
	}
	if _, err := aemeath.NewEndpoint[any, string]("GE T", "/a").Call(t.Context(), c, nil); err == nil {
		t.Error("a method with a space was sent")
	}
}

type closing struct {
	io.Reader
	closed bool
}

func (c *closing) Close() error { c.closed = true; return nil }

type answers func(*http.Request) (*http.Response, error)

func (f answers) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// What the Go client makes of an answer.
func TestClientResponse(t *testing.T) {
	const most = 32 << 20
	quoted := func(n int) io.Reader { return strings.NewReader(`"` + strings.Repeat("a", n-2) + `"`) }
	for what, x := range map[string]struct {
		status int
		body   io.Reader
		ok     bool
		msg    string
	}{
		"200": {200, strings.NewReader(`"x"`), true, ""}, "299": {299, strings.NewReader(`"x"`), true, ""}, "204": {204, strings.NewReader(""), true, ""}, "blank": {200, strings.NewReader(" \n"), true, ""},
		"300":      {300, strings.NewReader(`"x"`), false, "Multiple Choices"},
		"404":      {404, strings.NewReader(`{"error":"gone"}`), false, "gone"},
		"no JSON":  {502, strings.NewReader("<html>"), false, "Bad Gateway"},
		"bad JSON": {200, strings.NewReader("<html>"), false, "failed to decode"},
		"cut":      {200, io.MultiReader(strings.NewReader(`"x"`), errReader{}), false, "cut"},
		"most":     {200, quoted(most), true, ""}, "one more": {200, quoted(most + 1), false, "exceeds"},
	} {
		b := &closing{Reader: x.body}
		c := aemeath.NewClient("http://x", aemeath.WithHTTPClient(&http.Client{Transport: answers(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: x.status, Header: http.Header{}, Body: b, Request: r}, nil
		})}))
		_, err := aemeath.NewEndpoint[any, string]("GET", "/").Call(context.Background(), c, nil)
		if (err == nil) != x.ok || err != nil && !strings.Contains(err.Error(), x.msg) {
			t.Errorf("%s: %v", what, err)
		}
		var he *aemeath.HTTPError
		if x.status > 299 && (!errors.As(err, &he) || he.Code != x.status) {
			t.Errorf("%s: %#v", what, err)
		}
		if !b.closed {
			t.Errorf("%s: the body stays open", what)
		}
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("cut off") }
