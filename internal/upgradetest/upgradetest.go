// Package upgradetest answers and sends protocol upgrades (101 Switching
// Protocols) without a WebSocket library, so the tests of middleware
// packages can check how they treat 101 without needing one.
package upgradetest

import (
	"net/http"

	"github.com/naufalraism/aemeath"
)

// Handler answers 101 Switching Protocols and takes over the connection, as
// a WebSocket upgrade does, then closes it.
func Handler(c *aemeath.Ctx) error {
	c.W.Header().Set("Connection", "Upgrade")
	c.W.Header().Set("Upgrade", "test")
	c.W.WriteHeader(http.StatusSwitchingProtocols)
	conn, brw, err := http.NewResponseController(c.W).Hijack()
	if err != nil {
		return err
	}
	_ = brw.Flush()
	return conn.Close()
}

// Do sends an upgrade request to url and returns the response, whose body
// is already closed.
func Do(url string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "test")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	_ = res.Body.Close()
	return res, nil
}
