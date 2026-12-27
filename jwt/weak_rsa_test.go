package jwt_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath/jwt"
)

// The documentation says RSA keys under 2048 bits are rejected; that was so
// for keys from a JWKS only.
func TestShortRSAKeysAreRefused(t *testing.T) {
	testKeys(t)
	msg := ""
	func() {
		defer func() { msg = fmt.Sprint(recover()) }()
		jwt.NewVerifier(jwt.Config{PublicKey: &weakRSA.PublicKey})
	}()
	if !strings.Contains(msg, "1024") {
		t.Errorf("Config.PublicKey: panic %q", msg)
	}
	if _, err := jwt.Issue("RS256", weakRSA, jwt.IssueOptions{TTL: time.Hour}); err == nil || !strings.Contains(err.Error(), "1024") {
		t.Errorf("Issue: %v", err)
	}
	jwt.NewVerifier(jwt.Config{PublicKey: &rsaKey.PublicKey}) // 2048 bits are fine
}
