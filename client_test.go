package aemeath_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

func TestClientRoundTrip(t *testing.T) {
	srv := httptest.NewServer(newApp())
	defer srv.Close()
	ctx := context.Background()
	client := aemeath.NewClient(srv.URL)

	hello := aemeath.NewEndpoint[helloIn, helloOut]("GET", "/hello/{name}")
	out, err := hello.Call(ctx, client, helloIn{Name: "Aemeath", Lang: "id"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Message != "id:Aemeath" {
		t.Fatalf("message = %q", out.Message)
	}

	create := aemeath.NewEndpoint[userIn, userOut]("POST", "/users")
	u, err := create.Call(ctx, client, userIn{Name: "Aemeath"})
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != 1 || u.Name != "Aemeath" {
		t.Fatalf("user = %+v", u)
	}

	_, err = create.Call(ctx, client, userIn{})
	var he *aemeath.HTTPError
	if !errors.As(err, &he) || he.Code != 422 {
		t.Fatalf("err = %v, want HTTPError 422", err)
	}
}

func TestClientPathEscaping(t *testing.T) {
	srv := httptest.NewServer(newApp())
	defer srv.Close()
	client := aemeath.NewClient(srv.URL)
	hello := aemeath.NewEndpoint[helloIn, helloOut]("GET", "/hello/{name}")
	out, err := hello.Call(context.Background(), client, helloIn{Name: "a b&c", Lang: "id"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Message != "id:a b&c" {
		t.Fatalf("message = %q", out.Message)
	}
}

func TestClientPathWithPointer(t *testing.T) {
	type ptrIn struct {
		ID *int `path:"id"`
	}
	type ptrOut struct {
		ID int `json:"id"`
	}
	app := aemeath.New()
	aemeath.GET(app, "/ptr/{id}", func(c *aemeath.Ctx, in ptrIn) (ptrOut, error) {
		if in.ID == nil {
			return ptrOut{}, aemeath.BadRequest("id is empty")
		}
		return ptrOut{ID: *in.ID}, nil
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	client := aemeath.NewClient(srv.URL)
	id := 42
	ep := aemeath.NewEndpoint[ptrIn, ptrOut]("GET", "/ptr/{id}")
	out, err := ep.Call(context.Background(), client, ptrIn{ID: &id})
	if err != nil {
		t.Fatal(err)
	}
	if out.ID != 42 {
		t.Fatalf("id = %d", out.ID)
	}
}

func TestClientErrorMessageFromServer(t *testing.T) {
	srv := httptest.NewServer(newApp())
	defer srv.Close()
	client := aemeath.NewClient(srv.URL)
	create := aemeath.NewEndpoint[userIn, userOut]("POST", "/users")
	_, err := create.Call(context.Background(), client, userIn{})
	var he *aemeath.HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("err is not an HTTPError: %v", err)
	}
	if he.Message != "validation failed" || len(he.Errors) != 1 || he.Errors[0].Field != "name" ||
		!strings.Contains(he.Errors[0].Message, "required") {
		t.Fatalf("server error details lost: %+v", he)
	}
}

// Call returns any response outside 2xx as *HTTPError, as its comment says.
// A 3xx the http.Client does not follow (304, or any redirect when
// CheckRedirect stops it) used to count as success, with an empty result.
func TestCallReturnsANon2xxResponseAsAnError(t *testing.T) {
	for _, code := range []int{304, 300, 302} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(code)
		}))
		noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		ep := aemeath.NewEndpoint[struct{}, struct{ A int }]("GET", "/x")
		_, err := ep.Call(context.Background(), aemeath.NewClient(srv.URL, aemeath.WithHTTPClient(noFollow)), struct{}{})
		srv.Close()
		var he *aemeath.HTTPError
		if !errors.As(err, &he) || he.Code != code {
			t.Errorf("%d: err %v, want *HTTPError with code %d", code, err, code)
		}
	}
}
