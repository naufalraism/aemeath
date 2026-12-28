package aemeath

import "testing"

// An entry of AllowOrigins that no browser would ever send is refused.
func TestOriginsNoBrowserSends(t *testing.T) {
	for o, ok := range map[string]bool{
		"https://a.example": true, "http://a.example": true, "http://localhost:3000": true, "https://a.example:80": true, "http://a.example:443": true, "https://[::1]:8443": true, "app://x": true,
		"https://a.example:443": false, "http://a.example:80": false,
		"https://a.example/": false, "https://a.example/x": false, "https://a.example?": false, "https://a.example?x=1": false, "https://a.example#": false, "https://a.example#x": false,
		"a.example": false, "//a.example": false, "https://": false, "https:a.example": false, "a.example:443": false, "": false, "null": false, "https://a b": false,
		"https://me@a.example": false, "https://*.example": false, "https://A.example": false, "HTTPS://a.example": false,
	} {
		if why := badOrigin(o); (why == "") != ok {
			t.Errorf("%q: %q", o, why)
		}
	}
}
