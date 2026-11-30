package aetest_test

import (
	"context"
	"fmt"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/aetest"
)

type AddIn struct {
	A int `json:"a"`
	B int `json:"b"`
}

type AddOut struct {
	Sum int `json:"sum"`
}

// A test calls the app through the same typed endpoint a real client
// uses, without a network or a port: the request goes straight into the
// app's ServeHTTP.
func ExampleNewClient() {
	app := aemeath.New()
	add := aemeath.POST(app, "/add", func(c *aemeath.Ctx, in AddIn) (AddOut, error) {
		return AddOut{Sum: in.A + in.B}, nil
	})

	client := aetest.NewClient(app)
	out, err := add.Call(context.Background(), client, AddIn{A: 2, B: 3})
	fmt.Println(out.Sum, err)
	// Output:
	// 5 <nil>
}
