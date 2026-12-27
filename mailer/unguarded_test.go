package mailer_test

import (
	"testing"

	"github.com/naufalraism/aemeath/mailer"
)

// A server that offers only CRAM-MD5 gets it, and never the password.
func TestCRAMMD5IsUsedWhenOffered(t *testing.T) {
	f, cfg := startFake(t, fakeOpts{cramOnly: true})
	cfg.Username, cfg.Password = "ann", "secret-password"
	if err := mailer.New(cfg).Send("bob@example.com", "Hi", "x"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.authTried || f.delivered != 1 || f.pass == "secret-password" {
		t.Errorf("tried %v, delivered %d, password seen %q", f.authTried, f.delivered, f.pass)
	}
}
