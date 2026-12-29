// Package mailer sends email over SMTP.
package mailer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/naufalraism/aemeath"
)

// Config describes one SMTP server and the sender.
type Config struct {
	Host     string // e.g. "smtp.gmail.com"
	Port     int    // usually 587 (STARTTLS) or 465 (TLS from the start)
	Username string // empty: no authentication
	Password string
	From     string // e.g. "Admin <admin@example.com>"

	// SSL speaks TLS from the first byte (port 465 always does). Otherwise
	// the connection switches to TLS with STARTTLS, and Send refuses a server
	// that does not offer it (see AllowPlaintext).
	SSL bool
	// AllowPlaintext lets Send go on without TLS when the server does not
	// offer STARTTLS. Without TLS, anyone on the network path can read the
	// messages and the login, and can force that by deleting the server's
	// STARTTLS offer. Leave it off, except for a relay on a network you
	// trust, such as a MailHog container. A server on localhost or a
	// loopback address needs no opt-in.
	AllowPlaintext bool
	// TLSConfig overrides the TLS settings (server name, roots, minimum
	// version). Nil: verify Host's certificate, TLS 1.2 or later. Without a
	// ServerName, the certificate is checked against Host.
	TLSConfig *tls.Config
	// Timeout limits one Send, from connecting to the server's last answer.
	// Zero means DefaultTimeout.
	Timeout time.Duration
}

// Plugin sends email through one SMTP server.
type Plugin struct {
	cfg Config
}

// New creates a Plugin. The connection is made on each Send.
//
//	mailer.New(mailer.Config{Host: "smtp.gmail.com", Port: 587,
//		Username: "email@gmail.com", Password: os.Getenv("SMTP_PASSWORD"),
//		From: "Admin <admin@example.com>"})
func New(cfg Config) *Plugin {
	if cfg.Port == 465 {
		cfg.SSL = true
	}
	return &Plugin{cfg: cfg}
}

// Apply provides the *Plugin to handlers.
func (p *Plugin) Apply(app *aemeath.App) error {
	aemeath.Provide(app, p)
	return nil
}

// From returns the mailer of the application handling c.
func From(c *aemeath.Ctx) *Plugin { return aemeath.MustGet[*Plugin](c) }

// DefaultTimeout is the time one Send may take when Plugin.Timeout is zero.
const DefaultTimeout = 30 * time.Second

// Send sends an HTML email to the recipient. It blocks until the SMTP
// exchange finishes or Timeout passes (DefaultTimeout when unset).
func (p *Plugin) Send(to, subject, body string) error {
	return p.SendContext(context.Background(), to, subject, body)
}

// SendContext is Send with a context: the exchange is abandoned when ctx is
// cancelled (a job's time limit, a request that ended) or Timeout passes,
// whichever comes first. A server that accepts the connection and then stays
// silent can therefore no longer block the caller for ever.
func (p *Plugin) SendContext(ctx context.Context, to, subject, body string) error {
	msg, err := newMessage(p.cfg.From, to, subject, body, time.Now())
	if err != nil {
		return fmt.Errorf("aemeath/mailer: %w", err)
	}

	timeout := p.cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := p.deliver(ctx, msg); err != nil {
		if ctx.Err() != nil {
			err = fmt.Errorf("%w (%v)", ctx.Err(), err)
		}
		return fmt.Errorf("aemeath/mailer: failed to send email: %w", err)
	}
	return nil
}

// deliver runs the SMTP exchange on a connection that is closed when ctx
// ends: implicit TLS when Config.SSL is set, STARTTLS when offered, then
// CRAM-MD5, LOGIN or PLAIN.
func (p *Plugin) deliver(ctx context.Context, msg *message) error {
	d := p.cfg
	var nd net.Dialer
	conn, err := nd.DialContext(ctx, "tcp", net.JoinHostPort(d.Host, strconv.Itoa(d.Port)))
	if err != nil {
		return err
	}
	conn = &shortAnswers{Conn: conn, left: maxAnswers}
	raw := conn                                                // below TLS
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() }) // unblocks any read or write; not conn, which TLS replaces
	defer stop()
	defer func() { _ = conn.Close() }()

	tlsConfig := d.TLSConfig
	switch {
	case tlsConfig == nil:
		tlsConfig = &tls.Config{ServerName: d.Host, MinVersion: tls.VersionTLS12}
	case tlsConfig.ServerName == "":
		// A config that only adds roots still checks the certificate
		// against Host; crypto/tls refuses to connect without a name.
		tlsConfig = tlsConfig.Clone()
		tlsConfig.ServerName = d.Host
	}
	if d.SSL {
		conn = tls.Client(conn, tlsConfig)
	}
	c, err := smtp.NewClient(conn, d.Host)
	if err != nil {
		return err
	}
	if !d.SSL {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsConfig); err != nil {
				return err
			}
		} else if !d.AllowPlaintext && !isLoopback(d.Host) {
			return fmt.Errorf("%s does not offer STARTTLS, so the login and the message would cross the network unencrypted; use SSL on port 465 if the server supports it, or set AllowPlaintext for a relay you trust", d.Host)
		}
	}
	var auth smtp.Auth
	if d.Username != "" {
		if ok, mechanisms := c.Extension("AUTH"); ok {
			switch {
			case strings.Contains(mechanisms, "CRAM-MD5"):
				auth = smtp.CRAMMD5Auth(d.Username, d.Password)
			case strings.Contains(mechanisms, "LOGIN") && !strings.Contains(mechanisms, "PLAIN"):
				auth = &loginAuth{d.Username, d.Password, d.Host}
			default:
				auth = smtp.PlainAuth("", d.Username, d.Password, d.Host)
			}
		}
	}
	if auth != nil {
		if err := c.Auth(auth); err != nil {
			return err
		}
	}
	if err := c.Mail(msg.from); err != nil {
		return err
	}
	if err := c.Rcpt(msg.to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg.data); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	// The server has taken the message. Some close the connection right away,
	// and a failed goodbye reported as a failed Send made a job send the
	// same email again on each retry.
	// Nor is the answer to it worth waiting for: a slow one held the caller
	// until the timeout.
	_ = raw.SetDeadline(time.Now().Add(goodbyeTimeout))
	_ = c.Quit()
	return nil
}

// maxAnswers is how much the server may say while it takes one message, the
// TLS handshake included. net/smtp keeps an answer in memory until it ends.
const maxAnswers = 1 << 20

type shortAnswers struct {
	net.Conn
	left int
}

func (c *shortAnswers) Read(p []byte) (int, error) {
	if c.left == 0 {
		return 0, errors.New("the answers of the server are too long")
	}
	n, err := c.Conn.Read(p[:min(len(p), c.left)])
	c.left -= n
	return n, err
}

// goodbyeTimeout is how long the server may take to answer QUIT, once it has
// the message.
const goodbyeTimeout = time.Second

// isLoopback reports whether host is this machine, where plain TCP crosses no
// network.
func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// message is one email ready for SMTP: the envelope addresses and the bytes
// sent after DATA.
type message struct {
	from, to string
	data     []byte
}

// newMessage builds an HTML email for one recipient. from and to are parsed
// as RFC 5322 addresses ("Name <user@example.com>" or a bare address), so a
// line break in them is an error rather than a new header; so is an address
// that needs quotes (see needsQuotes). The subject and
// display names are encoded (RFC 2047) when they hold anything but printable
// ASCII, which also keeps a line break in the subject from starting a
// header. The body is quoted-printable, so no line exceeds SMTP's limit.
func newMessage(from, to, subject, html string, now time.Time) (*message, error) {
	f, err := mail.ParseAddress(from)
	if err != nil {
		return nil, fmt.Errorf("From %q is not an email address: %w", from, err)
	}
	r, err := mail.ParseAddress(to)
	if err != nil {
		return nil, fmt.Errorf("recipient %q is not one email address: %w", to, err)
	}
	for _, a := range []string{f.Address, r.Address} {
		if needsQuotes(a) {
			return nil, fmt.Errorf("the address %q needs quotes, which are not supported", a)
		}
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	domain := f.Address[strings.LastIndexByte(f.Address, '@')+1:]

	var b bytes.Buffer
	for _, h := range [][2]string{
		{"From", f.String()},
		{"To", r.String()},
		{"Subject", encodeSubject(subject)},
		{"Date", now.Format(time.RFC1123Z)},
		{"Message-ID", "<" + hex.EncodeToString(id) + "@" + domain + ">"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/html; charset=UTF-8"},
		{"Content-Transfer-Encoding", "quoted-printable"},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&b)
	if _, err := qp.Write([]byte(html)); err != nil {
		return nil, err
	}
	if err := qp.Close(); err != nil {
		return nil, err
	}
	return &message{from: f.Address, to: r.Address, data: b.Bytes()}, nil
}

// needsQuotes reports whether the part of an address before the @ holds
// characters that are only allowed in quotes, such as a space, > or a second
// @. ParseAddress takes the quotes off, and SMTP reads the rest for itself:
// "ann@evil.example> "@company.example went to ann@evil.example, though the
// address ends in the domain an app may have checked. Real mailboxes do not
// have such names.
func needsQuotes(address string) bool {
	return strings.HasPrefix((&mail.Address{Address: address}).String(), `<"`)
}

// encodeSubject encodes a subject for its header line. Non-ASCII text
// becomes encoded words, one per line (foldEncoded). ASCII needs no
// encoding, but one longer than a header line may be (SMTP allows 998
// bytes) is sent as encoded words too, which fold the same way.
func encodeSubject(s string) string {
	if enc := mime.QEncoding.Encode("UTF-8", s); enc != s || len(s) <= 900 {
		return foldEncoded(enc)
	}
	var words []string
	for len(s) > 0 {
		n := min(45, len(s)) // ASCII: any cut is between characters
		words = append(words, "=?UTF-8?b?"+base64.StdEncoding.EncodeToString([]byte(s[:n]))+"?=")
		s = s[n:]
	}
	return strings.Join(words, "\r\n ")
}

// foldEncoded puts each encoded word of a long encoded header on a line of
// its own, so the header stays under SMTP's line limit.
func foldEncoded(v string) string {
	return strings.ReplaceAll(v, "?= =?", "?=\r\n =?")
}

// loginAuth is the LOGIN mechanism, for servers that do not offer PLAIN. Like
// smtp.PlainAuth, it only sends the password over TLS or to localhost.
type loginAuth struct{ username, password, host string }

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	local := server.Name == "localhost" || server.Name == "127.0.0.1" || server.Name == "::1"
	if !server.TLS && !local {
		return "", nil, errors.New("unencrypted connection")
	}
	if server.Name != a.host {
		return "", nil, errors.New("wrong host name")
	}
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSuffix(string(fromServer), ":")) {
	case "username":
		return []byte(a.username), nil
	case "password":
		return []byte(a.password), nil
	}
	return nil, fmt.Errorf("unexpected server challenge %q", fromServer)
}
