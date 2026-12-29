package aemeath_test

import (
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

type stringerStatus int

func (stringerStatus) String() string { return "active" }

type stringerName string

func (stringerName) String() string { return "<name>" }

type stringerError bool

func (stringerError) Error() string { return "error" }

type stringerIn struct {
	ID    stringerStatus    `path:"id"`
	One   stringerStatus    `query:"one"`
	Ptr   *stringerStatus   `query:"ptr"`
	List  []stringerStatus  `query:"list"`
	Ptrs  []*stringerStatus `query:"ptrs"`
	Wait  time.Duration     `query:"wait"`
	Name  stringerName      `header:"X-Name"`
	Err   stringerError     `query:"err"`
	Sess  stringerName      `cookie:"sess"`
	Ratio float64           `query:"ratio"`
	Small float32           `query:"small"`
}

// A type with String or Error, such as time.Duration or an enum, travels as
// its value: the server reads the number or the text, not what a log prints.
func TestTheClientSendsTheValueOfATypeWithString(t *testing.T) {
	app := aemeath.New()
	get := aemeath.GET(app, "/x/{id}", func(_ *aemeath.Ctx, in stringerIn) (stringerIn, error) { return in, nil })
	srv := httptest.NewServer(app)
	defer srv.Close()
	three := stringerStatus(3)
	in := stringerIn{ID: 7, One: 2, Ptr: &three, List: []stringerStatus{1, 0, 5}, Ptrs: []*stringerStatus{&three, &three}, Wait: 90 * time.Second, Name: "ann", Err: true, Sess: "abc", Ratio: 1e21, Small: 0.1}
	out, err := get.Call(t.Context(), aemeath.NewClient(srv.URL), in)
	if err != nil || !reflect.DeepEqual(out, in) {
		t.Errorf("%v\n%+v, want\n%+v", err, out, in)
	}
}
