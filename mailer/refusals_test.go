package mailer_test

import (
	"bufio"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath/mailer"
)

// A server may refuse at every step. Send says so with the server's words, and
// does not call a message sent that was not taken.
func TestAServerThatRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		refuse, answer string // the command that is refused; the first answer of it
		want           string // "" is sent
		user           string
	}{
		"nothing":        {"", "", "", ""},
		"the visitor":    {"greeting", "554 go away", "go away", ""},
		"nonsense":       {"greeting", "HTTP/1.1 400 Bad Request", "", ""},
		"an old server":  {"EHLO", "502 what is EHLO", "", ""}, // it takes HELO
		"STARTTLS":       {"STARTTLS", "454 no TLS now", "no TLS now", ""},
		"the password":   {"AUTH", "535 bad password", "bad password", "ann"},
		"the sender":     {"MAIL", "550 not you", "not you", ""},
		"the recipient":  {"RCPT", "550 no such user", "no such user", ""},
		"the data":       {"DATA", "451 later", "later", ""},
		"the message":    {".", "552 too big", "too big", ""},
		"hangs up early": {".", "", "", ""},
	} {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				go func() {
					defer func() { _ = conn.Close() }()
					say := func(cmd, ok string) bool {
						if cmd == c.refuse {
							if c.answer == "" {
								return false
							}
							ok = c.answer
						}
						_, err := io.WriteString(conn, ok+"\r\n")
						return err == nil
					}
					if !say("greeting", "220 hi") {
						return
					}
					ext := "250-hi\r\n250 AUTH PLAIN"
					if c.refuse == "STARTTLS" {
						ext = "250-hi\r\n250 STARTTLS"
					}
					in, data := bufio.NewScanner(conn), false
					for in.Scan() {
						line := in.Text()
						cmd, _, _ := strings.Cut(line, " ")
						ok := "250 ok"
						switch {
						case data && line != ".":
							continue
						case data:
							data = false
						case cmd == "EHLO":
							ok = ext
						case cmd == "DATA":
							ok, data = "354 go on", c.refuse != "DATA"
						case cmd == "AUTH":
							ok = "235 ok"
						}
						if !say(cmd, ok) {
							return
						}
					}
				}()
			}
		}()
		m := mailer.New(mailer.Config{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, From: "a@example.com", Username: c.user, Password: "p", Timeout: 5 * time.Second})
		err = m.Send("b@example.com", "hi", "<p>hi</p>")
		if (err == nil) != (name == "nothing" || name == "an old server") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
		_ = ln.Close()
	}
	// 465 is TLS from the first byte, without being told.
	ln, err := net.Listen("tcp", "127.0.0.1:465")
	if err != nil {
		t.Log("port 465 is not for this user:", err)
		return
	}
	defer func() { _ = ln.Close() }()
	first := make(chan byte, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		b := make([]byte, 1)
		_, _ = conn.Read(b)
		first <- b[0]
		_ = conn.Close()
	}()
	if err := mailer.New(mailer.Config{Host: "127.0.0.1", Port: 465, From: "a@example.com", Timeout: 5 * time.Second}).Send("b@example.com", "hi", "hi"); err == nil {
		t.Error("sent to nobody")
	}
	if b := <-first; b != 0x16 { // a TLS handshake
		t.Errorf("port 465 got %q first", b)
	}
}
