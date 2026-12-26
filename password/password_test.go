package password

import (
	"errors"
	"strings"
	"testing"
)

func TestHashAndCheck(t *testing.T) {
	for _, plain := range []string{"rahasia-sekali", "", "kata sandi dengan spasi ", "пароль🙂", strings.Repeat("x", 5000)} {
		hash, err := Hash(plain)
		if err != nil {
			t.Fatal(err)
		}
		if plain != "" && strings.Contains(hash, plain) {
			t.Error("the hash contains the password")
		}
		if ok, err := Check(hash, plain); !ok || err != nil {
			t.Errorf("%.20q: %v %v", plain, ok, err)
		}
		if ok, err := Check(hash, plain+"x"); ok || err != nil {
			t.Errorf("%.20q: another password: %v %v", plain, ok, err)
		}
		if Outdated(hash) {
			t.Error("a new hash is outdated")
		}
	}
	a, _ := Hash("same")
	b, _ := Hash("same")
	if a == b {
		t.Error("two hashes of one password are equal: the salt is not random")
	}
	if len(a) > 100 {
		t.Errorf("a hash has %d characters, the docs say about 90", len(a))
	}
}

// A hash from another program (Python's hashlib.pbkdf2_hmac), so that the
// format and the algorithm cannot both be wrong in the same way.
func TestCheckKnownHash(t *testing.T) {
	const hash = "pbkdf2-sha256$1000$MDEyMzQ1Njc4OWFiY2RlZg$cBg8D2DungRB9k76szThf5ehfyBz991ay6PT8Srwk4M"
	if ok, err := Check(hash, "correct horse"); !ok || err != nil {
		t.Errorf("%v %v", ok, err)
	}
	if !Outdated(hash) {
		t.Error("1000 iterations are outdated")
	}
}

func TestMalformedHashesNeverMatch(t *testing.T) {
	good, _ := Hash("p")
	p := strings.Split(good, "$")
	for name, hash := range map[string]string{
		"plain text":      "p",
		"other scheme":    "bcrypt$" + strings.Join(p[1:], "$"),
		"cut short":       good[:len(good)-20],
		"no key":          strings.Join(p[:3], "$") + "$",
		"no salt":         p[0] + "$" + p[1] + "$$" + p[3],
		"no iterations":   p[0] + "$0$" + p[2] + "$" + p[3],
		"negative":        p[0] + "$-1$" + p[2] + "$" + p[3],
		"endless work":    p[0] + "$999999999999$" + p[2] + "$" + p[3],
		"too much work":   p[0] + "$10000001$" + p[2] + "$" + p[3],
		"not base64":      p[0] + "$" + p[1] + "$" + p[2] + "$!!!",
		"something added": good + "$x",
	} {
		if ok, err := Check(hash, "p"); ok || !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: %v %v, want ErrMalformed", name, ok, err)
		}
		if !Outdated(hash) {
			t.Errorf("%s: not outdated", name)
		}
	}
}

// A login for an email without an account must cost as much as a real check:
// otherwise the time of the answer tells which emails exist.
func TestCheckWithoutAnAccountDoesTheSameWork(t *testing.T) {
	hash, _ := Hash("p")
	real := derive
	defer func() { derive = real }()
	var work []int
	derive = func(plain string, salt []byte, iter, size int) ([]byte, error) {
		work = append(work, iter*size)
		return make([]byte, size), nil
	}
	_, _ = Check(hash, "x")
	if ok, err := Check("", "x"); ok || err != nil {
		t.Errorf("no account: %v %v", ok, err)
	}
	if len(work) != 2 || work[0] != work[1] {
		t.Errorf("work: %v, want twice the same", work)
	}
	// Not even a password whose key is all zeros gets in.
	if ok, _ := Check("", ""); ok {
		t.Error("an empty password opens an account that does not exist")
	}
}

func BenchmarkCheck(b *testing.B) {
	hash, _ := Hash("p")
	for b.Loop() {
		_, _ = Check(hash, "p")
	}
}
