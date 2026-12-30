package password

import (
	"errors"
	"strings"
	"testing"
)

func TestHashesAtTheEdges(t *testing.T) {
	old := derive
	t.Cleanup(func() { derive = old })
	derive = func(plain string, _ []byte, _, size int) ([]byte, error) {
		if plain == "fails" {
			return nil, errors.New("no key")
		}
		return []byte(strings.Repeat(plain[:1], size)), nil
	}
	h := func(iter string, salt, key int) string {
		return scheme + "$" + iter + "$" + b64.EncodeToString(make([]byte, salt)) + "$" + b64.EncodeToString([]byte(strings.Repeat("a", key)))
	}
	for hash, ok := range map[string]bool{
		h("1", 8, keyBytes): true, h("10000000", 16, keyBytes): true,
		h("0", 16, keyBytes): false, h("-1", 16, keyBytes): false, h("10000001", 16, keyBytes): false, h("x", 16, keyBytes): false, h("", 16, keyBytes): false,
		h("1", 7, keyBytes): false, h("1", 16, keyBytes-1): false, h("1", 16, keyBytes+1): false, h("1", 16, 0): false,
		scheme + "$1$" + b64.EncodeToString(make([]byte, 16)) + "!$" + b64.EncodeToString([]byte(strings.Repeat("a", keyBytes))): false, h("99999999999999999999", 16, keyBytes): false,
		h("1", 8, keyBytes) + "$": false, h("1", 8, keyBytes) + "!": false, scheme + "$1$!!!!!!!!!!!!$" + b64.EncodeToString([]byte(strings.Repeat("a", keyBytes))): false, "bcrypt$1$a$b": false, "x": false,
	} {
		got, err := Check(hash, "a")
		if got != ok || (err == nil) != ok || !ok && !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: %v %v", hash, got, err)
		}
		if wrong, _ := Check(hash, "b"); wrong {
			t.Errorf("%s: a wrong password is right", hash)
		}
	}
	for hash, want := range map[string]bool{h("599999", 16, keyBytes): true, h("600000", 16, keyBytes): false, h("600001", 16, keyBytes): false, "x": true, "": true} {
		if Outdated(hash) != want {
			t.Errorf("Outdated(%s) = %v", hash, !want)
		}
	}
	for what, err := range map[string]error{
		"Hash":             func() error { _, err := Hash("fails"); return err }(),
		"Check":            func() error { _, err := Check(h("1", 8, keyBytes), "fails"); return err }(),
		"Check of no hash": func() error { _, err := Check("", "fails"); return err }(),
	} {
		if err == nil {
			t.Errorf("%s: no error", what)
		}
	}
	if ok, _ := Check(h("1", 8, keyBytes), "fails"); ok {
		t.Error("a check that failed is a yes")
	}
	a, _ := Hash("a")
	b, _ := Hash("a")
	if a == b || !strings.HasPrefix(a, scheme+"$600000$") {
		t.Errorf("the salt is not random: %s %s", a, b)
	}
}
