package redistest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath/cache"
)

// A typing error in REDIS_URL printed the password: the panic quoted the URL,
// or the part of the password after a "#" or "/" as a bad port.
func TestBadURLDoesNotShowThePassword(t *testing.T) {
	for _, raw := range []string{
		"redis://user:s3cr3t@host:63 79/0", "redis://user:s3cr3t%@host:6379", "redis://user:s3#cr3t@host:6379/0",
		"redis://user:s3/cr3t@host:6379/0", "redis://:s3cr3t@host:port/0", "http://user:s3cr3t@host", "redis://user:s3cr3t@host:6379/nine",
	} {
		func() {
			defer func() {
				msg := fmt.Sprint(recover())
				if !strings.Contains(msg, "Config.URL") {
					t.Errorf("%s: panic %q, want one that names Config.URL", raw, msg)
				}
				if strings.Contains(msg, "s3") || strings.Contains(msg, "cr3t") {
					t.Errorf("%s: the panic shows the password: %s", raw, msg)
				}
			}()
			cache.New(cache.Config{URL: raw})
		}()
	}
}
