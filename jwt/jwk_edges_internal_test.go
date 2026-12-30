package jwt

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// Keys of a JWKS that must be skipped: weak, cut short, of another curve or
// not on it. ed25519.Verify panics on a key of the wrong length.
func TestJWKsThatAreNoKeys(t *testing.T) {
	e := func(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
	strong := func(bits int) string { // only its size counts here
		n := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
		return e(n.SetBit(n, 0, 1).Bytes())
	}
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	point, err := ec.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	x, y := point[1:33], point[33:]
	ec384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if point, err = ec384.PublicKey.Bytes(); err != nil {
		t.Fatal(err)
	}
	x384, y384 := point[1:49], point[49:]
	off := append([]byte(nil), y...)
	off[31] ^= 1
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	for name, c := range map[string]struct {
		k  jwkJSON
		ok bool
	}{
		"RSA 2048":         {jwkJSON{Kty: "RSA", N: strong(2048), E: "AQAB"}, true},
		"RSA E of 3":       {jwkJSON{Kty: "RSA", N: strong(2048), E: "Aw"}, true},
		"RSA 2047":         {jwkJSON{Kty: "RSA", N: strong(2047), E: "AQAB"}, false},
		"RSA E of 2":       {jwkJSON{Kty: "RSA", N: strong(2048), E: "Ag"}, false},
		"RSA E of 1":       {jwkJSON{Kty: "RSA", N: strong(2048), E: "AQ"}, false},
		"RSA without E":    {jwkJSON{Kty: "RSA", N: strong(2048)}, false},
		"RSA N not base64": {jwkJSON{Kty: "RSA", N: strong(2048) + "!", E: "AQAB"}, false},
		"RSA 3072":         {jwkJSON{Kty: "RSA", N: strong(3072), E: "AQAB"}, true},
		"RSA 3072 junk":    {jwkJSON{Kty: "RSA", N: strong(3072) + "!", E: "AQAB"}, false},
		"P-384":            {jwkJSON{Kty: "EC", Crv: "P-384", X: e(x384), Y: e(y384)}, true},
		"P-384 X junk":     {jwkJSON{Kty: "EC", Crv: "P-384", X: e(x384) + "!", Y: e(y384)}, false},
		"P-384 Y junk":     {jwkJSON{Kty: "EC", Crv: "P-384", X: e(x384), Y: e(y384) + "!"}, false},
		"RSA E not base64": {jwkJSON{Kty: "RSA", N: strong(2048), E: "AQAB!"}, false},
		"EC":               {jwkJSON{Kty: "EC", Crv: "P-256", X: e(x), Y: e(y)}, true},
		"EC X too long":    {jwkJSON{Kty: "EC", Crv: "P-256", X: e(append([]byte{0}, x...)), Y: e(y)}, false},
		"EC Y too long":    {jwkJSON{Kty: "EC", Crv: "P-256", X: e(x), Y: e(append([]byte{0}, y...))}, false},
		"EC X not base64":  {jwkJSON{Kty: "EC", Crv: "P-256", X: e(x) + "!", Y: e(y)}, false},
		"EC Y not base64":  {jwkJSON{Kty: "EC", Crv: "P-256", X: e(x), Y: e(y) + "!"}, false},
		"EC off the curve": {jwkJSON{Kty: "EC", Crv: "P-256", X: e(x), Y: e(off)}, false},
		"EC empty":         {jwkJSON{Kty: "EC", Crv: "P-256"}, false},
		"EC other curve":   {jwkJSON{Kty: "EC", Crv: "secp256k1", X: e(x), Y: e(y)}, false},
		"Ed25519":          {jwkJSON{Kty: "OKP", Crv: "Ed25519", X: e(pub)}, true},
		"Ed25519 short":    {jwkJSON{Kty: "OKP", Crv: "Ed25519", X: e(pub[:31])}, false},
		"Ed25519 long":     {jwkJSON{Kty: "OKP", Crv: "Ed25519", X: e(append([]byte{1}, pub...))}, false},
		"Ed25519 no X":     {jwkJSON{Kty: "OKP", Crv: "Ed25519"}, false},
		"Ed25519 junk":     {jwkJSON{Kty: "OKP", Crv: "Ed25519", X: e(pub) + "!"}, false},
		"X25519":           {jwkJSON{Kty: "OKP", Crv: "X25519", X: e(pub)}, false},
		"oct":              {jwkJSON{Kty: "oct", N: "AQAB"}, false},
		"nothing":          {jwkJSON{}, false},
	} {
		key, err := c.k.publicKey()
		if (err == nil) != c.ok {
			t.Errorf("%s: %T %v", name, key, err)
		}
	}
}

// A document that is no key set is an error, and never an empty set that
// replaces the keys there are.
func TestJWKSThatCannotBeUsed(t *testing.T) {
	good := `{"kty":"RSA","kid":"a","n":"` + base64.RawURLEncoding.EncodeToString(append([]byte{0x80}, make([]byte, 255)...)) + `","e":"AQAB"%s}`
	for body, ok := range map[string]bool{
		`{"keys":[` + strings.Replace(good, "%s", "", 1) + `]}`:             true,
		`{"keys":[` + strings.Replace(good, "%s", `,"use":"sig"`, 1) + `]}`: true,
		`{"keys":[` + strings.Replace(good, "%s", `,"use":"enc"`, 1) + `]}`: false,
		`{"keys":[{"kty":"OKP","crv":"Ed25519","x":"AA"}]}`:                 false,
		`{"keys":[` + strings.Replace(good, "%s", "", 1) + `,5]}`:           false,
		`{"keys":[]}`: false, `{}`: false, `not JSON`: false, ``: false, `[]`: false,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		j, err := NewJWKS(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		keys, err := j.download(t.Context())
		if (err == nil) != ok || (len(keys) == 1) != ok {
			t.Errorf("%.60s: %d keys, %v", body, len(keys), err)
		}
		srv.Close()
	}
}

func TestOnlyBearerTokensAreRead(t *testing.T) {
	secret := strings.Repeat("s", 32)
	token, err := Issue("HS256", []byte(secret), IssueOptions{Subject: "7", TTL: 1 << 40})
	if err != nil {
		t.Fatal(err)
	}
	app := aemeath.New()
	app.Use(Middleware(Config{SecretKey: secret}))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error { return c.Text(200, UserID(c)) })
	for header, want := range map[string]int{
		"Bearer " + token: 200, "bearer " + token: 200, "Basic " + token: 401, " " + token: 401, token: 401,
		"Bearer": 401, "Bearer ": 401, "Bearer  " + token: 401, "Bearer " + token + " ": 401, "": 401, "Bearer," + token: 401,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Authorization", header)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != want || (want == 401) != (w.Header().Get("WWW-Authenticate") == "Bearer") {
			t.Errorf("%.12q: %d, want %d", header, w.Code, want)
		}
	}
}

func TestIssueRefusesNone(t *testing.T) {
	for _, alg := range []string{"", "none", "None", "NONE", "HS1"} {
		if tok, err := Issue(alg, []byte(strings.Repeat("s", 32)), IssueOptions{Subject: "7", TTL: 1 << 40}); err == nil {
			t.Errorf("%q: issued %s", alg, tok)
		}
	}
	weak, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Issue("HS256", weak, IssueOptions{Subject: "7", TTL: 1 << 40}); err == nil {
		t.Error("an RSA key made an HMAC token")
	}

}
