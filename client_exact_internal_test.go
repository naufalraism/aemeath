package aemeath

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type clientPage struct {
	Limit int `query:"limit"`
}

func TestWhatTheClientSends(t *testing.T) {
	one := 1
	var page any = clientPage{3}
	var body any = map[string]int{"a": 1}
	for name, c := range map[string]struct {
		method, path string
		in           any
		want         string // path ? query body
	}{
		"a pointer to an any": {"POST", "/", &body, `/ {"a":1}`},
		"a struct in an any":  {"GET", "/", &page, `/ limit=3`},
		"an embedded nil pointer in the path": {"GET", "/f/{rest...}", struct {
			*clientRest
			Limit int `query:"limit"`
		}{nil, 5}, `/f/ limit=5`},
		"nil":                     {"POST", "/", nil, `/ `},
		"a nil pointer":           {"POST", "/", (*clientPage)(nil), `/ `},
		"an embedded nil pointer": {"GET", "/", struct{ *clientPage }{}, `/ `},
		"nothing left of the path": {"GET", "/f/{rest...}", struct {
			Rest  string `path:"rest"`
			Limit int    `query:"limit"`
		}{"", 5}, `/f/ limit=5`},
		"a list of texts and nil": {"GET", "/", struct {
			N []*int `query:"n"`
		}{[]*int{nil, &one, nil}}, `/ n=1`},
		"a list that is a text": {"GET", "/", struct {
			IP net.IP `query:"ip"`
		}{net.IPv4(1, 2, 3, 4)}, `/ ip=1.2.3.4`},
		// A parameter that is not in the body took the field with its name out.
		"a name used twice": {"POST", "/{id}", struct {
			ID    int    `path:"id" json:"-"`
			Other string `json:"ID"`
			Page  int    `query:"page" json:"page"`
		}{1, "x", 2}, `/1 page=2{"ID":"x"}`},
	} {
		enc, err := encodeRequest(c.method, c.path, c.in)
		if got := enc.path + " " + enc.query.Encode() + string(enc.body); err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", name, got, err, c.want)
		}
	}
	if _, err := encodeRequest("GET", "/{id}", struct {
		*clientPath
	}{}); err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Errorf("an empty path: %v", err)
	}
}

type clientRest struct {
	Rest string `path:"rest"`
}

type clientPath struct {
	ID int `path:"id"`
}

func TestAClientWithoutABodySaysSo(t *testing.T) {
	app, _ := loggedApp()
	app.Handle("GET", "/", func(c *Ctx) error { return c.JSON(200, c.R.Header.Get("Content-Type")) })
	srv := httptest.NewServer(app)
	defer srv.Close()
	if ct, err := (Endpoint[struct{}, string]{Method: "GET", Path: "/"}).Call(t.Context(), NewClient(srv.URL), struct{}{}); err != nil || ct != "" {
		t.Errorf("%q %v", ct, err)
	}
}

// 101 is no answer to a request that did not ask for another protocol.
func TestAnAnswerBelow200(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		_, _ = conn.Read(make([]byte, 4096))
		_, _ = conn.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nConnection: upgrade\r\nUpgrade: x\r\n\r\n"))
		_ = conn.Close()
	}()
	get := Endpoint[struct{}, int]{Method: "GET", Path: "/"}
	_, err = get.Call(t.Context(), NewClient("http://"+ln.Addr().String()), struct{}{})
	if he, ok := asHTTP(err); !ok || he.Code != http.StatusSwitchingProtocols {
		t.Errorf("%v", err)
	}
}

type noText struct{ A int }

func (noText) MarshalText() ([]byte, error)  { return nil, nil }
func (*noText) UnmarshalText(_ []byte) error { return nil }

// The rest of an address may be nothing, and what comes after it is sent.
func TestARestThatIsNothing(t *testing.T) {
	enc, err := encodeRequest("GET", "/a/{rest...}", struct {
		Rest noText `path:"rest"`
		Q    string `query:"q"`
	}{noText{1}, "x"})
	if err != nil || enc.path != "/a/" || enc.query.Get("q") != "x" {
		t.Errorf("%v %+v", err, enc)
	}
}
