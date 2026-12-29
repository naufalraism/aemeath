package aemeath_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// itemID and lines are texts both ways; not every value of them is one.
type itemID struct{ s string }

func (i itemID) MarshalText() ([]byte, error) {
	if i.s == "bad" {
		return nil, errors.New("not an id")
	}
	return []byte("id-" + i.s), nil
}

func (i *itemID) UnmarshalText(b []byte) error { i.s = string(b); return nil }

type lines struct{ N int }

func (l *lines) MarshalText() ([]byte, error) {
	if l.N < 0 {
		return nil, errors.New("negative")
	}
	return []byte(strings.Repeat("x", l.N)), nil
}

func (l *lines) UnmarshalText(b []byte) error { l.N = len(b); return nil }

// A parameter whose MarshalText fails has no text. The client sent what
// fmt.Sprint made of it, such as /items/{bad}, and a server that takes any
// text answered for that. It is an error, as it is for a field of the body.
func TestAParameterThatHasNoTextIsNotSent(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.RequestURI)
		_, _ = w.Write([]byte("1"))
	}))
	defer srv.Close()
	c := aemeath.NewClient(srv.URL)
	type in struct {
		ID     itemID    `path:"id"`
		At     time.Time `query:"at"`
		Tags   []itemID  `query:"tag"`
		Ptr    lines     `query:"ptr"`
		Token  itemID    `header:"X-Token"`
		Cookie itemID    `cookie:"c"`
	}
	ep := aemeath.GET(aemeath.New(), "/items/{id}", func(*aemeath.Ctx, in) (int, error) { return 0, nil })
	good, bad := itemID{"7"}, itemID{"bad"}
	for name, x := range map[string]in{
		"id":  {ID: bad},
		"at":  {ID: good, At: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)},
		"tag": {ID: good, Tags: []itemID{good, bad}},
		"ptr": {ID: good, Ptr: lines{-1}},
		"X-T": {ID: good, Token: bad},
		`"c"`: {ID: good, Cookie: bad},
	} {
		if _, err := ep.Call(context.Background(), c, x); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: error %v", name, err)
		}
	}
	if len(asked) != 0 {
		t.Errorf("sent anyway: %q", asked)
	}
	if out, err := ep.Call(context.Background(), c, in{ID: good, Tags: []itemID{good}, Ptr: lines{2}}); out != 1 || err != nil || len(asked) != 1 || asked[0] != "/items/id-7?ptr=xx&tag=id-7" {
		t.Errorf("%v %v %q", out, err, asked)
	}
}
