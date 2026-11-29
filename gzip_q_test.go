package aemeath_test

import "testing"

// Only q=0 refuses an encoding; "gzip;q=0.8" asks for it. Gzip read any q
// value starting with 0 as a refusal.
func TestGzipReadsTheQualityValue(t *testing.T) {
	srv := gzipServer(t)
	for ae, want := range map[string]string{
		"gzip":                   "gzip",
		"gzip;q=0.8":             "gzip",
		"gzip; q=0.001":          "gzip",
		"gzip;q=1.0, br;q=0.5":   "gzip",
		"gzip;q=0":               "",
		"gzip;q=0.0":             "",
		"gzip; q=0.000":          "",
		"br, deflate":            "",
		"identity;q=1, gzip;q=0": "",
	} {
		resp := roundTrip(t, "GET", srv.URL+"/s/big.txt", map[string]string{"Accept-Encoding": ae})
		if got := resp.Header.Get("Content-Encoding"); got != want {
			t.Errorf("Accept-Encoding %q: Content-Encoding %q, want %q", ae, got, want)
		}
	}
}
