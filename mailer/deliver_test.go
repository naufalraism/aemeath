package mailer_test

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/naufalraism/aemeath/mailer"
)

type fakeOpts struct {
	silent      bool   // accept the connection and never answer
	implicitTLS bool   // TLS from the first byte (port 465 style)
	startTLS    bool   // offer STARTTLS
	loginOnly   bool   // offer AUTH LOGIN only
	cramOnly    bool   // offer AUTH CRAM-MD5 only
	hangUp      bool   // close the connection right after taking the message
	mute        bool   // never answer QUIT
	listen      string // address to listen on (default 127.0.0.1)
}

type fakeServer struct {
	cert      tls.Certificate // the self-signed certificate it presents
	mu        sync.Mutex
	authTried bool
	delivered int
	sawTLS    bool
	user      string
	pass      string
}

func selfSigned(t *testing.T) tls.Certificate {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// startFake returns the server and a Config pointing at it; tests adjust the
// Config, then call mailer.New.
func startFake(t *testing.T, o fakeOpts) (*fakeServer, mailer.Config) {
	t.Helper()
	cert := selfSigned(t)
	ip := o.listen
	if ip == "" {
		ip = "127.0.0.1"
	}
	l, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	f := &fakeServer{cert: cert}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go f.serve(conn, o, cert)
		}
	}()
	host, port, _ := net.SplitHostPort(l.Addr().String())
	n, _ := strconv.Atoi(port)
	return f, mailer.Config{
		Host: host, Port: n, From: "noreply@app.example",
		TLSConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // test server with a self-signed certificate
		SSL:       o.implicitTLS,
	}
}

func (f *fakeServer) serve(conn net.Conn, o fakeOpts, cert tls.Certificate) {
	defer func() { _ = conn.Close() }()
	if o.silent {
		_, _ = conn.Read(make([]byte, 1)) // hold the connection, say nothing
		return
	}
	onTLS := false
	if o.implicitTLS {
		conn, onTLS = tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{cert}}), true
	}
	r := bufio.NewReader(conn)
	say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
	say("220 fake")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"):
			say("250-fake")
			if o.startTLS && !onTLS {
				say("250-STARTTLS")
			}
			if o.cramOnly {
				say("250 AUTH CRAM-MD5")
			} else if o.loginOnly {
				say("250 AUTH LOGIN")
			} else {
				say("250 OK")
			}
		case upper == "STARTTLS":
			say("220 go ahead")
			conn, onTLS = tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{cert}}), true
			r = bufio.NewReader(conn)
		case upper == "AUTH CRAM-MD5":
			f.mu.Lock()
			f.authTried = true
			f.mu.Unlock()
			say("334 " + base64.StdEncoding.EncodeToString([]byte("<1@fake>")))
			_, _ = r.ReadString('\n')
			say("235 ok")
		case upper == "AUTH LOGIN":
			f.mu.Lock()
			f.authTried = true
			f.mu.Unlock()
			say("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
			u, _ := r.ReadString('\n')
			say("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
			pw, _ := r.ReadString('\n')
			ub, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(u))
			pb, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(pw))
			f.mu.Lock()
			f.user, f.pass = string(ub), string(pb)
			f.mu.Unlock()
			say("235 ok")
		case strings.HasPrefix(upper, "MAIL FROM"), strings.HasPrefix(upper, "RCPT TO"):
			say("250 ok")
		case upper == "DATA":
			say("354 go")
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
			}
			f.mu.Lock()
			f.delivered++
			f.sawTLS = onTLS
			f.mu.Unlock()
			say("250 queued")
			if o.hangUp {
				return
			}
		case upper == "QUIT" && o.mute:
			// the client gives up and closes the connection
		case upper == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (f *fakeServer) state() (int, bool, string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.delivered, f.sawTLS, f.user, f.pass
}

// A server that accepts the connection and then stays silent used to block
// Send for ever: gomail sets no deadline and takes no context.
func TestSendGivesUpOnASilentServer(t *testing.T) {
	_, cfg := startFake(t, fakeOpts{silent: true})
	cfg.Timeout = 300 * time.Millisecond
	p := mailer.New(cfg)
	start := time.Now()
	err := p.Send("user@example.com", "hi", "<p>hi</p>")
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want a deadline error", err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("Send took %v with a 300ms timeout", took)
	}
}

func TestSendContextStopsWhenTheContextIsCancelled(t *testing.T) {
	_, cfg := startFake(t, fakeOpts{silent: true})
	p := mailer.New(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	start := time.Now()
	err := p.SendContext(ctx, "user@example.com", "hi", "<p>hi</p>")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("SendContext returned after %v", took)
	}
}

// The delivery code replaced gomail's dialer; it must still speak the same
// TLS modes and the LOGIN mechanism.
func TestDeliveryModes(t *testing.T) {
	for name, o := range map[string]fakeOpts{
		"plain":        {},
		"implicit TLS": {implicitTLS: true},
		"STARTTLS":     {startTLS: true},
	} {
		t.Run(name, func(t *testing.T) {
			f, cfg := startFake(t, o)
			p := mailer.New(cfg)
			if err := p.Send("user@example.com", "hi", "<p>hi</p>"); err != nil {
				t.Fatal(err)
			}
			n, onTLS, _, _ := f.state()
			if n != 1 || onTLS != (o.implicitTLS || o.startTLS) {
				t.Fatalf("delivered=%d tls=%v", n, onTLS)
			}
		})
	}
	t.Run("AUTH LOGIN", func(t *testing.T) {
		f, cfg := startFake(t, fakeOpts{loginOnly: true})
		cfg.Username, cfg.Password = "ann", "s3cret"
		p := mailer.New(cfg)
		if err := p.Send("user@example.com", "hi", "<p>hi</p>"); err != nil {
			t.Fatal(err)
		}
		if n, _, u, pw := f.state(); n != 1 || u != "ann" || pw != "s3cret" {
			t.Fatalf("delivered=%d user=%q pass=%q", n, u, pw)
		}
	})
}

// Concurrent sends share the Plugin; gomail's dialer wrote to itself on each
// dial, which the race detector flags.
func TestConcurrentSends(t *testing.T) {
	f, cfg := startFake(t, fakeOpts{loginOnly: true})
	cfg.Username, cfg.Password = "ann", "s3cret"
	p := mailer.New(cfg)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := p.Send("user@example.com", "hi", "<p>hi</p>"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n, _, _, _ := f.state(); n != 8 {
		t.Fatalf("delivered %d of 8", n)
	}
}

// A TLSConfig that only adds trusted roots (a company CA) still checks the
// certificate against Host. Without a ServerName, crypto/tls refused to
// connect at all.
func TestTLSConfigWithoutServerNameUsesHost(t *testing.T) {
	for _, o := range []fakeOpts{{implicitTLS: true}, {startTLS: true}} {
		f, cfg := startFake(t, o)
		pool := x509.NewCertPool()
		leaf, err := x509.ParseCertificate(f.cert.Certificate[0])
		if err != nil {
			t.Fatal(err)
		}
		pool.AddCert(leaf)
		cfg.TLSConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
		if err := mailer.New(cfg).Send("user@example.com", "hi", "<p>hi</p>"); err != nil {
			t.Fatalf("implicit TLS %v: %v", o.implicitTLS, err)
		}
		if cfg.TLSConfig.ServerName != "" {
			t.Error("Send changed the caller's TLSConfig")
		}
	}
}
