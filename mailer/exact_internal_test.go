package mailer

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"mime"
	"net"
	"net/mail"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// script is a server that answers each command from a table (250 without an
// entry) and writes the commands down. It ends when the client hangs up.
func script(t *testing.T, secure bool, answers map[string]string) (Config, func() []string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	said := make(chan []string, 1)
	cert := ownCertificate(t)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		if secure {
			conn = tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{cert}})
		}
		_, _ = conn.Write([]byte("220 hi\r\n"))
		var got []string
		inData := false
		for r := bufio.NewReader(conn); ; {
			line, err := r.ReadString('\n')
			if err != nil {
				said <- got
				return
			}
			line = strings.TrimSpace(line)
			if inData {
				if inData = line != "."; !inData {
					_, _ = conn.Write([]byte("250 taken\r\n"))
				}
				continue
			}
			got = append(got, line)
			verb, _, _ := strings.Cut(line, " ")
			answer := answers[verb]
			switch {
			case answer != "":
			case verb == "DATA":
				inData, answer = true, "354 go on"
			default:
				answer = "250 ok"
			}
			_, _ = conn.Write([]byte(answer + "\r\n"))
		}
	}()
	cfg := Config{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, From: "a@app.example", SSL: secure,
		TLSConfig: &tls.Config{InsecureSkipVerify: true}} //nolint:gosec // a certificate of its own
	return cfg, func() []string {
		select {
		case got := <-said:
			return got
		case <-time.After(5 * time.Second):
			t.Error("the connection is still open")
			return nil
		}
	}
}

func ownCertificate(t *testing.T) tls.Certificate {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestWhatIsSaidToTheServer(t *testing.T) {
	const from, to = "MAIL FROM:<a@app.example>", "RCPT TO:<b@example.com>"
	sent := []string{"EHLO localhost", from, to, "DATA", "QUIT"}
	for name, c := range map[string]struct {
		secure  bool
		user    string
		answers map[string]string
		want    []string
	}{
		"plain":                     {false, "", nil, sent},
		"TLS, and offered again":    {true, "", map[string]string{"EHLO": "250-x\r\n250 STARTTLS"}, sent},
		"a login nobody asked for":  {false, "", map[string]string{"EHLO": "250-x\r\n250 AUTH PLAIN"}, sent},
		"a login that is not taken": {false, "u", nil, sent},
		"PLAIN before LOGIN": {false, "u", map[string]string{"EHLO": "250-x\r\n250 AUTH LOGIN PLAIN", "AUTH": "235 ok"},
			slices.Insert(slices.Clone(sent), 1, "AUTH PLAIN AHUAcA==")},
		"neither": {false, "u", map[string]string{"EHLO": "250-x\r\n250 AUTH XOAUTH2", "AUTH": "235 ok"},
			slices.Insert(slices.Clone(sent), 1, "AUTH PLAIN AHUAcA==")},
		"refused": {false, "", map[string]string{"MAIL": "550 no"}, []string{"EHLO localhost", from}},
	} {
		cfg, said := script(t, c.secure, c.answers)
		cfg.Username, cfg.Password = c.user, "p"
		err := New(cfg).Send("b@example.com", "s", "x")
		if (err != nil) != (name == "refused") || (err != nil && (strings.Contains(err.Error(), "nil") || !strings.HasSuffix(err.Error(), "550 \"no\""))) {
			t.Errorf("%s: %v", name, err)
		}
		if got := said(); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestTheHeadersOfAMessage(t *testing.T) {
	for _, subject := range []string{"short", "é", strings.Repeat("é", 700), "a" + strings.Repeat("é", 700), strings.Repeat("a", 900), strings.Repeat("a", 901)} {
		m, err := newMessage("A <a@app.example>", "b@example.com", subject, "x", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		msg, err := mail.ReadMessage(strings.NewReader(string(m.data)))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject")); err != nil || got != subject {
			t.Errorf("%.20q arrives as %.60q (%v)", subject, got, err)
		}
		for _, word := range strings.Fields(msg.Header.Get("Subject")) { // each is read by itself
			if got, _ := new(mime.WordDecoder).DecodeHeader(word); !utf8.ValidString(got) || strings.Contains(got, "\uFFFD") {
				t.Errorf("%.20q: a character is cut in two: %q", subject, got)
			}
		}
		if id := msg.Header.Get("Message-ID"); !strings.HasSuffix(id, "@app.example>") || strings.Count(id, "@") != 1 || len(id) != 1+32+len("@app.example>") {
			t.Errorf("Message-ID %s", id)
		}
	}
	a, _ := newMessage("a@b", "c@d", "", "", time.Now())
	b, _ := newMessage("a@b", "c@d", "", "", time.Now())
	if string(a.data) == string(b.data) {
		t.Error("two messages have one id")
	}
}
