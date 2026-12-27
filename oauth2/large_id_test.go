package oauth2_test

import (
	"io"
	"net/http"
	"testing"

	xoauth2 "golang.org/x/oauth2"
)

// Two users of a provider whose ids are over 2^53 came out as one.
func TestUserInfoKeepsLargeIDs(t *testing.T) {
	body := ""
	p := provider(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }, nil)
	for in, want := range map[string]any{
		"1234567890123456789": int64(1234567890123456789),
		"1234567890123456790": int64(1234567890123456790),
		"583231":              583231.0,
	} {
		body = `{"id":` + in + `}`
		user, err := p.UserInfo(t.Context(), &xoauth2.Token{AccessToken: "x"})
		if err != nil || user["id"] != want {
			t.Errorf("id %s: %v (%T), %v", in, user["id"], user["id"], err)
		}
	}
}
