package aemeath_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
)

type restIn struct {
	Bucket string `path:"bucket"`
	Rest   string `path:"rest"`
}

// The route /b/{bucket}/{rest...} also answers /b/x/, but both clients
// refused an empty rest as a missing path parameter.
func TestClientSendsAnEmptyRest(t *testing.T) {
	app := aemeath.New()
	files := aemeath.GET(app, "/b/{bucket}/{rest...}", func(_ *aemeath.Ctx, in restIn) (string, error) { return in.Bucket + ":" + in.Rest, nil })
	srv := httptest.NewServer(app)
	defer srv.Close()
	client := aemeath.NewClient(srv.URL)
	for _, rest := range []string{"", "a", "a/b", "../x"} {
		if got, err := files.Call(context.Background(), client, restIn{Bucket: "x", Rest: rest}); err != nil || got != "x:"+rest {
			t.Errorf("rest %q: %q, %v", rest, got, err)
		}
	}
	for _, in := range []restIn{{Rest: "a"}, {Bucket: "x", Rest: ".."}} {
		if got, err := files.Call(context.Background(), client, in); err == nil {
			t.Errorf("%+v was sent and answered %q", in, got)
		}
	}
}
