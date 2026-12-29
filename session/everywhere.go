package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"time"
)

// Logging a user out everywhere.
//
// A Store finds sessions by id, not by user, and a store of your own has only
// Load, Save and Delete. So nothing is searched: the store keeps one note per
// user who was ever logged out everywhere, holding a random mark. Login copies
// the mark into the session, and the middleware refuses a session whose mark
// is not the current one. A new mark therefore ends every older session at
// once, also one that a request is just saving.

const (
	// userPrefix starts the id of a user's note. A session id has 43
	// characters without a colon, so no cookie can name a note (validID).
	userPrefix = "user:"
	noteMark   = "mark"

	loginUser = internalPrefix + "login_user" // session key: the id of the user's note
	loginMark = internalPrefix + "login_mark" // session key: the mark at login

	// noteTTL is longer than any session cookie: browsers keep a cookie for
	// at most 400 days.
	noteTTL = 401 * 24 * time.Hour
)

// ErrNoLogin is returned by LogoutOthers for a session that Login did not
// start: whose it is, is not known.
var ErrNoLogin = errors.New("session: LogoutOthers needs a session started with Login")

// noteID is the store id of the note about the user whose sessions hold value
// under key. It is a hash, so the store's keys do not list your users.
//
// A whole number and its text are one user: an id often comes from the
// database as 7 in one place and from a URL as "7" in another, and
// LogoutUser would otherwise end nothing without saying so.
func noteID(key string, value any) (string, error) {
	if v := reflect.ValueOf(value); v.Kind() == reflect.String && wholeNumber.MatchString(v.String()) {
		value = json.Number(v.String())
	}
	raw, err := json.Marshal([]any{key, value})
	if err != nil {
		return "", fmt.Errorf("session: a value cannot be stored: %w", err)
	}
	sum := sha256.Sum256(raw)
	return userPrefix + base64.RawURLEncoding.EncodeToString(sum[:]), nil
}

// wholeNumber matches an integer as encoding/json writes it ("7", not "07").
var wholeNumber = regexp.MustCompile(`^(0|-?[1-9][0-9]*)$`)

// currentMark is the mark in a user's note, "" when there is none.
func currentMark(ctx context.Context, store Store, note string) (string, error) {
	data, ok, err := store.Load(ctx, note)
	if err != nil || !ok {
		return "", err
	}
	mark, _ := data[noteMark].(string)
	return mark, nil
}

// newMark ends every session of the user, and returns the mark that sessions
// need from now on.
func newMark(ctx context.Context, store Store, note string) (string, error) {
	mark := rand.Text()
	return mark, store.Save(ctx, note, map[string]any{noteMark: mark}, noteTTL)
}

// loggedOut reports whether a stored session was ended by LogoutOthers or
// LogoutUser after its login.
func loggedOut(ctx context.Context, store Store, data map[string]any) (bool, error) {
	note, _ := data[loginUser].(string)
	if note == "" {
		return false, nil // not started with Login
	}
	mark, err := currentMark(ctx, store, note)
	if err != nil {
		return false, err
	}
	return data[loginMark] != mark, nil
}

// LogoutOthers logs this session's user out on every other device and gives
// this session a new id. Call it when the password changes: someone who
// stole a session keeps it otherwise.
//
// It knows the user from Login, so a session whose user was stored with Set
// gets ErrNoLogin. The other devices are logged out at their next request,
// and one whose request is running now gets ErrEnded here.
func (s *Session) LogoutOthers(ctx context.Context) error {
	s.mu.Lock()
	note, _ := s.data[loginUser].(string)
	s.mu.Unlock()
	if note == "" {
		return ErrNoLogin
	}
	ok, err := s.lockedAlive(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return ErrEnded // logged out meanwhile: not the one who decides who stays
	}
	mark, err := newMark(ctx, s.cfg.Store, note)
	if err != nil {
		return err
	}
	if err := s.lockedRenew(ctx); err != nil { // the check of Renew would refuse the old mark
		return err
	}
	s.Set(loginMark, mark)
	return nil
}

// lockedAlive and lockedRenew let go of the lock when the Store panics too:
// the response of the 500 needs it.
func (s *Session) lockedAlive(ctx context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.alive(ctx)
}

func (s *Session) lockedRenew(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.renew(ctx)
}

// LogoutUser logs a user out on every device: after a password reset by
// email, or when you block an account. Give it the store of your
// session.Config and the key and value your login passes to Login:
//
//	session.LogoutUser(ctx, store, "user_id", user.ID)
//
// Only sessions started with Login are ended.
func LogoutUser(ctx context.Context, store Store, key string, value any) error {
	note, err := noteID(key, value)
	if err != nil {
		return err
	}
	_, err = newMark(ctx, store, note)
	return err
}
