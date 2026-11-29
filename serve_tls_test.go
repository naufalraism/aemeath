package aemeath_test

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// A server given to Serve with certificates in its TLSConfig (autocert's
// GetCertificate, or Certificates) was started with ListenAndServe: plain
// HTTP on the port meant for HTTPS, without a word. It is now served over TLS.
func TestServeUsesTLSWhenTheServerHasCertificates(t *testing.T) {
	cert := httptest.NewTLSServer(http.NotFoundHandler()) // only for its certificate
	cert.Close()
	certs := cert.TLS.Certificates
	for name, cfg := range map[string]*tls.Config{
		"Certificates":   {Certificates: certs},
		"GetCertificate": {GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return &certs[0], nil }},
		"GetConfigForClient": {GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			return &tls.Config{Certificates: certs}, nil
		}},
	} {
		t.Run(name, func(t *testing.T) { serveOverTLS(t, cfg) })
	}
}

func serveOverTLS(t *testing.T, cfg *tls.Config) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()

	app := aemeath.New()
	app.Handle("GET", "/x", func(c *aemeath.Ctx) error { return c.Text(200, "over tls") })
	srv := app.NewServer(addr)
	srv.TLSConfig = cfg
	done := make(chan error, 1)
	go func() { done <- app.Serve(srv) }()
	t.Cleanup(func() { _ = srv.Close(); <-done })

	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // the test's own self-signed certificate
	}}
	var resp *http.Response
	for i := 0; i < 50; i++ {
		if resp, err = client.Get("https://" + addr + "/x"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("HTTPS request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || resp.TLS == nil {
		t.Fatalf("status %d, TLS %v", resp.StatusCode, resp.TLS != nil)
	}
}
