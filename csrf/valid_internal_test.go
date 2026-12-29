package csrf

import (
	"bytes"
	"testing"
)

func TestTokensOfTheWrongSize(t *testing.T) {
	secret := bytes.Repeat([]byte{7}, secretSize)
	stored := enc.EncodeToString(secret)
	one, two := mask(secret), mask(secret)
	if !valid(one, stored) || !valid(two, stored) || !valid(stored, stored) || one == two {
		t.Fatal("the session's own token is refused, or is always the same")
	}
	for _, got := range []string{"", "!", enc.EncodeToString(secret[1:]), enc.EncodeToString(append(secret, 7)), enc.EncodeToString(make([]byte, secretSize)), enc.EncodeToString(make([]byte, 2*secretSize)), enc.EncodeToString(make([]byte, 3*secretSize)), mask(make([]byte, secretSize))} {
		if valid(got, stored) {
			t.Errorf("%q is accepted", got)
		}
	}
	// A stored secret that is not one opens nothing, whatever is sent.
	for _, bad := range []string{"", "!", enc.EncodeToString(secret[1:]), enc.EncodeToString(append(secret, 7))} {
		if valid(bad, bad) || valid(mask(make([]byte, secretSize)), bad) {
			t.Errorf("the stored secret %q is accepted", bad)
		}
	}
}
