package jwt_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath/jwt"
)

type brokenTransport struct{}

func (brokenTransport) RoundTrip(*http.Request) (*http.Response, error) { panic("a bug") }

// The keys are fetched on a goroutine, where a panic ended the whole server.
func TestPanicWhileFetchingKeys(t *testing.T) {
	set, err := jwt.NewJWKS("https://login.example.com/keys", jwt.WithJWKSHTTPClient(&http.Client{Transport: brokenTransport{}}))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second finds no fetch that hangs
		if _, _, err := set.Key(context.Background(), "a"); err == nil || !strings.Contains(err.Error(), "a bug") {
			t.Fatalf("%v", err)
		}
	}
}
