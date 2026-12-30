package csrf

import (
	"strings"
	"testing"
)

func TestTokensOfTheWrongShape(t *testing.T) {
	secret := []byte(strings.Repeat("s", secretSize))
	stored := enc.EncodeToString(secret)
	good := mask(secret)
	if !valid(good, stored) || !valid(stored, stored) || mask(secret) == good {
		t.Fatal("a good token")
	}
	for name, c := range map[string]struct{ got, stored string }{
		"nothing": {"", stored}, "junk after it": {good + "!", stored}, "junk after the secret": {stored + "!", stored},
		"cut short": {good[:len(good)-1], stored}, "too long": {good + "AAAA", stored}, "junk": {"!" + good, stored},
		"no secret": {"", ""}, "a token, but no secret": {good, ""}, "a secret cut short": {good, stored[:40]}, "junk as the secret": {good, stored + "!"},
		"one that is too long": {enc.EncodeToString(append(secret, 1)), enc.EncodeToString(append(secret, 1))},
	} {
		if valid(c.got, c.stored) {
			t.Errorf("%s is taken", name)
		}
	}
}

func TestTheNameOfTheCookieIsChecked(t *testing.T) {
	for name, ok := range map[string]bool{"": true, "csrf": true, "a b": false, "a;b": false} {
		func() {
			defer func() {
				if (recover() == nil) != ok {
					t.Errorf("%q: accepted %v", name, !ok)
				}
			}()
			Middleware(Config{Cookie: name})
		}()
	}
}
