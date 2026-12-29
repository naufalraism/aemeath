package jwt_test

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath/jwt"
)

// What is set is in the token, and what is not is left out, not empty.
func TestTheOptionsOfIssue(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	for want, o := range map[string]jwt.IssueOptions{
		`{"alg":"HS256","typ":"JWT"} {"sub"`:                        {Subject: "7"},
		`{"alg":"HS256","kid":"k1","typ":"JWT"} {"aud","iss","sub"`: {Subject: "7", Issuer: "me", Audience: "you", KeyID: "k1"},
	} {
		o.TTL = time.Hour
		token, err := jwt.Issue("HS256", key, o)
		if err != nil {
			t.Fatal(err)
		}
		parts := strings.Split(token, ".")
		head, _ := base64.RawURLEncoding.DecodeString(parts[0])
		body, _ := base64.RawURLEncoding.DecodeString(parts[1])
		wantHead, names, _ := strings.Cut(want, " ")
		if string(head) != wantHead {
			t.Errorf("header %s, want %s", head, wantHead)
		}
		for _, name := range []string{`"aud"`, `"iss"`, `"sub"`} {
			if strings.Contains(string(body), name) != strings.Contains(names, name) {
				t.Errorf("claims %s, want %s", body, names)
			}
		}
	}
	for _, alg := range []string{"", "none", "HS999"} {
		if _, err := jwt.Issue(alg, key, jwt.IssueOptions{TTL: time.Hour}); err == nil {
			t.Errorf("signed with %q", alg)
		}
	}
}
