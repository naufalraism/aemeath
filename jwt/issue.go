package jwt

import (
	"crypto/rsa"
	"errors"
	"fmt"
	"strings"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
)

// IssueOptions describes a token for Issue.
type IssueOptions struct {
	Subject  string         // the "sub" claim
	Issuer   string         // the "iss" claim, if set
	Audience string         // the "aud" claim, if set
	Claims   map[string]any // extra claims; exp and iat are always Issue's, and sub, iss and aud come from the fields above when those are set (see Issue)
	TTL      time.Duration  // how long the token is valid; required
	KeyID    string         // the "kid" header, if set (lets a verifier pick the right key after a rotation)
}

// Issue creates a signed token that Middleware accepts.
//
// alg is "HS256", "HS384" or "HS512" (key is a []byte secret), "RS256", "RS384",
// "RS512", "PS256", "PS384" or "PS512" (key is a *rsa.PrivateKey), "ES256",
// "ES384" or "ES512" (key is a *ecdsa.PrivateKey), or "EdDSA" (key is an
// ed25519.PrivateKey). An RSA key needs at least 2048 bits. "exp" is always set: a token that never expires is not offered.
//
// "exp" and "iat" in Claims are replaced. "sub", "iss" and "aud" in Claims
// are replaced by Subject, Issuer and Audience when those are set, and kept
// when they are empty: that is how to issue a token for several audiences
// (Claims: {"aud": []string{"api", "admin"}}).
func Issue(alg string, key any, o IssueOptions) (string, error) {
	if alg == "" || alg == "none" {
		return "", errors.New("jwt: unsigned tokens are not supported")
	}
	if o.TTL <= 0 {
		return "", errors.New("jwt: IssueOptions.TTL must be positive")
	}
	method := gojwt.GetSigningMethod(alg)
	if method == nil {
		return "", fmt.Errorf("jwt: unsupported algorithm %q", alg)
	}
	if secret, ok := key.([]byte); ok && strings.HasPrefix(alg, "HS") && len(secret) < MinSecretBytes {
		return "", fmt.Errorf("jwt: the HMAC secret is %d bytes; it must be at least %d", len(secret), MinSecretBytes)
	}
	if k, ok := key.(*rsa.PrivateKey); ok && k.N.BitLen() < minRSABits {
		return "", fmt.Errorf("jwt: the RSA key has %d bits; it must have at least %d", k.N.BitLen(), minRSABits)
	}
	now := time.Now()
	claims := gojwt.MapClaims{}
	for k, v := range o.Claims {
		claims[k] = v
	}
	claims["iat"] = now.Unix()
	claims["exp"] = now.Add(o.TTL).Unix()
	if o.Subject != "" {
		claims["sub"] = o.Subject
	}
	if o.Issuer != "" {
		claims["iss"] = o.Issuer
	}
	if o.Audience != "" {
		claims["aud"] = o.Audience
	}
	tok := gojwt.NewWithClaims(method, claims)
	if o.KeyID != "" {
		tok.Header["kid"] = o.KeyID
	}
	signed, err := tok.SignedString(key)
	if err != nil {
		return "", fmt.Errorf("jwt: signing: %w", err)
	}
	return signed, nil
}
