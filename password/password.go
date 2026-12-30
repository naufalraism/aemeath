// Package password hashes the passwords of your users.
//
//	hash, err := password.Hash(in.Password)              // when the account is made
//	ok, err := password.Check(user.PasswordHash, in.Password) // at login
//
// Store the hash, never the password. It uses PBKDF2-SHA256 from the Go
// standard library with 600,000 iterations, the number OWASP recommends, and
// a random salt, so equal passwords get different hashes and a stolen
// database cannot be looked up in a table. One check takes about a tenth of a
// second of CPU on purpose. That is also work an attacker can ask for: put
// aemeath.RateLimiter in front of the login route.
//
// A hash is text of about 90 characters that says how it was made:
//
//	pbkdf2-sha256$600000$<salt, base64>$<key, base64>
package password

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
)

const (
	scheme     = "pbkdf2-sha256"
	iterations = 600_000
	saltBytes  = 16
	keyBytes   = 32

	// maxIterations bounds the work a stored hash can ask for.
	maxIterations = 10_000_000
)

var b64 = base64.RawStdEncoding

// ErrMalformed is returned by Check for a stored value that Hash did not
// write, for example a column that was cut short.
var ErrMalformed = errors.New("password: the stored value is not a hash made by password.Hash")

// Hash returns a new hash of plain, with a random salt.
func Hash(plain string) (string, error) {
	salt := make([]byte, saltBytes)
	_, _ = rand.Read(salt) // never fails (crypto/rand)
	key, err := derive(plain, salt, iterations, keyBytes)
	if err != nil {
		return "", err
	}
	return scheme + "$" + strconv.Itoa(iterations) + "$" + b64.EncodeToString(salt) + "$" + b64.EncodeToString(key), nil
}

// derive computes the key. Tests replace it to count the work.
var derive = func(plain string, salt []byte, iter, size int) ([]byte, error) {
	return pbkdf2.Key(sha256.New, plain, salt, iter, size)
}

// Check reports whether plain is the password that hash was made of.
//
// For an empty hash it does the work of a real check and returns false. So
// call it also when no account has the email: the answer then takes as long
// as for a wrong password, and does not tell which emails have an account.
//
//	var user User
//	err := db.From(c).Where("email = ?", in.Email).Limit(1).Find(&user).Error // no error when there is none
//	...
//	ok, err := password.Check(user.PasswordHash, in.Password)
func Check(hash, plain string) (bool, error) {
	if hash == "" {
		_, err := derive(plain, make([]byte, saltBytes), iterations, keyBytes)
		return false, err
	}
	iter, salt, want, err := parse(hash)
	if err != nil {
		return false, err
	}
	got, err := derive(plain, salt, iter, len(want))
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// Outdated reports whether hash was made with fewer iterations than Hash uses
// now. After a login that succeeded, the plain password is at hand to make a
// new one:
//
//	if ok && password.Outdated(user.PasswordHash) {
//		// store password.Hash(in.Password)
//	}
func Outdated(hash string) bool {
	iter, _, _, _ := parse(hash) // 0 for no hash
	return iter < iterations
}

func parse(hash string) (iter int, salt, key []byte, err error) {
	parts := strings.Split(hash, "$")
	if len(parts) != 4 || parts[0] != scheme {
		return 0, nil, nil, ErrMalformed
	}
	iter, _ = strconv.Atoi(parts[1]) // 0 for no number, and the largest for one too large
	if iter < 1 || iter > maxIterations {
		return 0, nil, nil, ErrMalformed
	}
	salt, err = b64.DecodeString(parts[2])
	if err != nil || len(salt) < 8 {
		return 0, nil, nil, ErrMalformed
	}
	// A key that was cut short is refused: with a few bytes left, other
	// passwords would match too.
	key, _ = b64.DecodeString(parts[3])
	if len(key) != keyBytes {
		return 0, nil, nil, ErrMalformed
	}
	return iter, salt, key, nil
}
