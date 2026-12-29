package mailer

import (
	"net/smtp"
	"testing"
)

// The LOGIN mechanism gives the password to nobody but the server it is for,
// and only over TLS or on this machine.
func TestLoginAuthKeepsThePassword(t *testing.T) {
	for _, c := range []struct {
		name string
		tls  bool
		host string
		ok   bool
	}{
		{"mail.example", true, "mail.example", true}, {"mail.example", false, "mail.example", false}, {"evil.example", true, "mail.example", false},
		{"localhost", false, "localhost", true}, {"127.0.0.1", false, "127.0.0.1", true}, {"::1", false, "::1", true}, {"localhost", false, "mail.example", false},
		{"localhost.evil.example", false, "localhost.evil.example", false},
	} {
		_, _, err := (&loginAuth{"u", "p", c.host}).Start(&smtp.ServerInfo{Name: c.name, TLS: c.tls, Auth: []string{"LOGIN"}})
		if (err == nil) != c.ok {
			t.Errorf("%+v: %v", c, err)
		}
	}
	a := &loginAuth{"u", "p", "h"}
	for ask, want := range map[string]string{"Username:": "u", "username": "u", "Password:": "p", "PASSWORD:": "p"} {
		if got, err := a.Next([]byte(ask), true); string(got) != want || err != nil {
			t.Errorf("%q: %q %v", ask, got, err)
		}
	}
	if got, err := a.Next([]byte("Card number:"), true); err == nil {
		t.Errorf("answered %q", got)
	}
	if got, err := a.Next([]byte("bye"), false); got != nil || err != nil {
		t.Errorf("after the end: %q %v", got, err)
	}
	for host, want := range map[string]bool{"localhost": true, "LOCALHOST": true, "127.0.0.1": true, "127.9.9.9": true, "::1": true, "10.0.0.1": false, "mail.example": false, "": false} {
		if isLoopback(host) != want {
			t.Errorf("isLoopback(%q) = %v", host, !want)
		}
	}
}
