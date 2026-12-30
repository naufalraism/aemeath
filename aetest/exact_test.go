package aetest

import (
	"net/http"
	"testing"
)

// A transport leaves the request as it is, and the handler sees what a server
// would give it.
func TestTheRequestOfTheTransport(t *testing.T) {
	var seen *http.Request
	h := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = r; r.Header.Set("X-Mine", "1"); r.Method = "PUT" })
	for given, want := range map[string]string{"": "192.0.2.1:1234", "10.0.0.1:5": "10.0.0.1:5"} {
		req, err := http.NewRequest("GET", "http://x/a%2Fb?q=1", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.RemoteAddr = given
		res, err := transport{h}.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		if seen.Body == nil || seen.RemoteAddr != want || seen.RequestURI != "/a%2Fb?q=1" {
			t.Errorf("%q %q", seen.RemoteAddr, seen.RequestURI)
		}
		if req.Method != "GET" || len(req.Header) != 0 || req.RemoteAddr != given || req.RequestURI != "" {
			t.Errorf("the request was changed: %+v", req)
		}
		if res.Request == nil || res.Request.URL.String() != req.URL.String() {
			t.Errorf("the answer has the request %+v", res.Request)
		}
	}
}
