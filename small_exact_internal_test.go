package aemeath

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTagsWithABadPart(t *testing.T) {
	for tag, want := range map[string]string{
		``:                            "",
		`json:"a"`:                    "",
		` json:"a"  `:                 "",
		`doc:"see json:" `:            "",
		`   a:"x" json:"b\d"`:         "json",
		`   a:"x" json:"b"`:           "",
		`a"b:"x" json:"y"`:            "json",
		`a:x json:"y"`:                "json",
		`a b:"c" json:"y"`:            "json",
		`a "x" json:"y"`:              "json",
		`:"x" json:"y"`:               "json",
		`json:"name validate:"max=1"`: "validate",
		`x:"a" validate:max json:"b"`: "validate",
		"a\x7f:\"x\" json:\"y\"":      "json",
		`json:"a`:                     "json",
		`other:"\d" json:"a"`:         "",
	} {
		if key, why := badTagKey(reflect.StructTag(tag)); key != want {
			t.Errorf("%s: %q (%s), want %q", tag, key, why, want)
		}
	}
}

func TestTextInJavaScript(t *testing.T) {
	const bell = "\x07"
	for in, want := range map[string]string{
		"a é 日":              `"a é 日"`,
		"\u2028\u2029\u200b": `"\u2028\u2029\u200b"`,
		"\u00a0" + bell:      `"\u00a0\u0007"`,
		"\U000e0067":         `"\udb40\udc67"`,
	} {
		if got := jsString(in); got != want {
			t.Errorf("%+q: %s, want %s", in, got, want)
		}
	}
}

func TestLimitsWithoutAnApp(t *testing.T) {
	var a *App
	if got := fmt.Sprint(a.bodyBytes(), a.multipartBytes(), a.requestBytes(), a.validationErrors()); got !=
		fmt.Sprint(New().bodyBytes(), New().multipartBytes(), New().requestBytes(), New().validationErrors()) {
		t.Error(got)
	}
}

func TestTheOutermostLimitOnABody(t *testing.T) {
	read := func(c *Ctx) error { _, err := io.ReadAll(c.R.Body); return err }
	open, _ := loggedApp()
	open.SetMaxRequestBytes(-1)
	open.Handle("POST", "/", read)
	open.Group("", MaxBodySize(0)).Handle("POST", "/none", read)
	small, _ := loggedApp()
	small.SetMaxRequestBytes(2)
	small.Handle("POST", "/", read)
	for _, c := range []struct {
		app  *App
		path string
		code int
	}{{open, "/", 200}, {open, "/none", 413}, {small, "/", 413}} {
		w := httptest.NewRecorder()
		if c.app.ServeHTTP(w, httptest.NewRequest("POST", c.path, strings.NewReader("abc"))); w.Code != c.code {
			t.Errorf("%s: %d, want %d", c.path, w.Code, c.code)
		}
	}
}

func TestCORSOnlyAnswersOtherSites(t *testing.T) {
	for origin, want := range map[string]bool{"": false, "https://a.example": true} {
		for _, allowed := range []string{"*", "https://a.example"} {
			app, _ := loggedApp()
			app.Use(CORS(CORSConfig{AllowOrigins: []string{allowed}}))
			app.Handle("GET", "/", func(*Ctx) error { return nil })
			r := httptest.NewRequest("GET", "/", nil)
			if origin != "" {
				r.Header.Set("Origin", origin)
			}
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if _, has := w.Header()["Access-Control-Allow-Origin"]; has != want {
				t.Errorf("origin %q, allowed %q: %v", origin, allowed, w.Header())
			}
			r.Header.Set("Origin", "https://b.example")
			w = httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if _, has := w.Header()["Access-Control-Allow-Origin"]; has != (allowed == "*") {
				t.Errorf("another origin, allowed %q: %v", allowed, w.Header())
			}
		}
	}
}

func TestWhomRealIPTrusts(t *testing.T) {
	for _, c := range []struct {
		trusted, peer string
		want          bool
	}{
		{"fd00::1", "[fd00::1]:1", true},
		{"fd00::1", "[2001:db8::1]:1", false},
		{"fd00::1", "[fd00:0:5::1]:1", false},
		{"fd00::/112", "[2001:db8::1]:1", false},
		{"10.0.0.1", "[::ffff:10.0.0.1]:1", true},
		{"::ffff:10.0.0.1", "10.0.0.1:1", true},
		{"::ffff:10.0.0.1", "10.0.0.2:1", false},
		{"::ffff:10.0.0.0/104", "10.9.9.9:1", true},
		{"::/0", "nobody", false},
	} {
		app, _ := loggedApp()
		app.Use(RealIP(c.trusted))
		got := ""
		app.Handle("GET", "/", func(c *Ctx) error { got = c.R.RemoteAddr; return nil })
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		r.Header.Set("X-Forwarded-For", "9.9.9.9")
		if app.ServeHTTP(httptest.NewRecorder(), r); strings.HasPrefix(got, "9.9.9.9") != c.want {
			t.Errorf("%s trusts %s: %s", c.trusted, c.peer, got)
		}
	}
}

func TestSentWithoutAName(t *testing.T) {
	app, _ := loggedApp()
	POST(app, "/", func(c *Ctx, _ struct {
		Q string `query:"q"`
		A int    `json:"a"`
	},
	) (sent []bool, err error) {
		sent = append(sent, c.Sent("a"))
		defer func() { sent = append(sent, recover() != nil) }()
		return append(sent, c.Sent("")), nil
	})
	for body, want := range map[string]string{`{"A":1}`: "[true,true]", `{}`: "[false,true]", ``: "[false,true]", `null`: "[false,true]"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if app.ServeHTTP(w, r); strings.TrimSpace(w.Body.String()) != want {
			t.Errorf("%s: %s, want %s", body, w.Body, want)
		}
	}
}

// Clients over IPv4 share nothing, however many there are.
func TestIPv4ClientsAreCountedOneByOne(t *testing.T) {
	app, _ := loggedApp()
	app.Use(RateLimiter(1, time.Hour))
	app.Handle("GET", "/", func(*Ctx) error { return nil })
	for i := range 2*networkClients + 1 {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = fmt.Sprintf("10.0.%d.%d:1", i/200, i%200)
		if app.ServeHTTP(w, r); w.Code != 200 {
			t.Fatalf("client %d: %d", i, w.Code)
		}
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.0:1"
	if app.ServeHTTP(w, r); w.Code != 429 || w.Header().Get("Retry-After") != "3600" {
		t.Errorf("the second request: %d %v", w.Code, w.Header())
	}
	for d, want := range map[time.Duration]int64{1: 1, time.Second: 1, time.Second + 1: 2, 2 * time.Second: 2, math.MaxInt64: 9223372037} {
		if got := wholeSeconds(d); got != want {
			t.Errorf("%v: %d, want %d", d, got, want)
		}
	}
}

func TestPrefixesOfAGroup(t *testing.T) {
	for in, want := range map[string]string{"": "", "/": "", "//": "", "api": "/api", "/api//": "/api", "/a/../b": "/b"} {
		if got := cleanPrefix(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestWhatTheLogsSayOfARequest(t *testing.T) {
	app, log := loggedApp()
	(&Ctx{app: app}).Logger().Info("no request")
	app.Use(Logger())
	app.Handle("GET", "/late", func(c *Ctx) error {
		c.Logger().Info("mine")
		_, _ = c.W.Write([]byte("a"))
		return errors.New("after the answer")
	})
	app.Handle("GET", "/flushed", func(c *Ctx) error {
		_ = http.NewResponseController(c.W).Flush()
		return errors.New("after the answer")
	})
	app.Handle("GET", "/switch", func(c *Ctx) error { c.W.WriteHeader(101); return nil })
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/late", nil))
	if strings.Contains(log.String(), "request_id") || !strings.Contains(log.String(), "msg=mine method=GET path=/late\n") {
		t.Errorf("%s", log)
	}
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/flushed", nil))
	app.ServeHTTP(newLedger(), httptest.NewRequest("GET", "/switch", nil))
	var status []string
	for line := range strings.Lines(log.String()) {
		if strings.Contains(line, "msg=request ") {
			status = append(status, line[strings.Index(line, "status="):len(line)-1])
		}
	}
	if fmt.Sprint(status) != "[status=200 status=200 status=101]" {
		t.Errorf("%v\n%s", status, log)
	}
}

func TestAnAddressWithoutAHost(t *testing.T) {
	for s, want := range map[string]bool{"http://@/x": false, "https://ann@": false, "http://ann@a.b/": true, "http://a.b": true} {
		if validURL(s) != want {
			t.Errorf("%s: %v", s, !want)
		}
	}
}
