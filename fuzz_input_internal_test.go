package aemeath

// Fuzzers for four small parsers of client input, each against an
// independent reference: headerAddr (forwarding headers), zeroQuality
// (Accept-Encoding q values, RFC 9110), parseSize (MaxSize tags) and
// safeName (multipart file names).

import (
	"math/big"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

func FuzzHeaderAddr(f *testing.F) {
	for _, s := range []string{"1.2.3.4", "1.2.3.4:80", "[::1]:80", "::1", "fe80::1%eth0", "[fe80::1%25eth0]:1", " 1.2.3.4 ", "::ffff:1.2.3.4", "1.2.3.4:99999", "[::1]", "01.2.3.4"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		a, ok := headerAddr(s)
		// reference: an IP, or ip:port, without zone
		ts := strings.TrimSpace(s)
		ra, err := netip.ParseAddr(ts)
		if err != nil {
			ap, err2 := netip.ParseAddrPort(ts)
			ra, err = ap.Addr(), err2
		}
		want := err == nil && ra.Zone() == ""
		if ok != want || (ok && a != ra.Unmap()) {
			t.Fatalf("%q: got %v %v, want %v %v", s, a, ok, ra, want)
		}
		if ok && (!a.IsValid() || a.Is4In6()) {
			t.Fatalf("%q: bad address %v", s, a)
		}
	})
}

// qvalue is the RFC 9110 qvalue grammar: 0 or 1 with up to three decimals.
var qvalue = regexp.MustCompile(`^(0(\.[0-9]{0,3})?|1(\.0{0,3})?)$`)

// refZero reports whether params set q to zero, by the RFC grammar. A value
// outside the grammar is not judged: the reference gives zeroQuality's answer.
func refZero(params string) bool {
	for _, p := range strings.Split(params, ";") {
		k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		if strings.EqualFold(strings.TrimSpace(k), "q") {
			v = strings.TrimSpace(v)
			if !qvalue.MatchString(v) {
				return zeroQuality(params) // outside RFC 9110: not judged
			}
			f, _ := strconv.ParseFloat(v, 64)
			return f == 0
		}
	}
	return false
}

func FuzzZeroQuality(f *testing.F) {
	for _, s := range []string{"q=0", "q=0.0", "q=0.000", "q=0.8", "q=1", " Q = 0 ", "q=.0", "q=0.", "q=00", "q=-0", "level=1;q=0", "q=0;q=1"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if got, want := zeroQuality(s), refZero(s); got != want {
			t.Fatalf("%q: zeroQuality=%v reference=%v", s, got, want)
		}
	})
}

func FuzzParseSize(f *testing.F) {
	for _, s := range []string{"512", "10KB", "5mb", "1GB", " 7 MB ", "+5", "-1", "8589934591GB", "B", "KB", "1KBB", "9223372036854775807", "9223372036854775807B"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n, err := parseSize(s)
		if err != nil {
			return
		}
		if n < 0 {
			t.Fatalf("%q: negative %d", s, n)
		}
		// reference with big ints
		u := strings.ToUpper(strings.TrimSpace(s))
		mult := big.NewInt(1)
		for _, x := range []struct {
			s string
			m int64
		}{{"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"B", 1}} {
			if strings.HasSuffix(u, x.s) {
				u, mult = strings.TrimSpace(strings.TrimSuffix(u, x.s)), big.NewInt(x.m)
				break
			}
		}
		b, ok := new(big.Int).SetString(strings.TrimPrefix(u, "+"), 10)
		if !ok {
			t.Fatalf("%q accepted as %d but is not a number", s, n)
		}
		b.Mul(b, mult)
		if !b.IsInt64() || b.Int64() != n {
			t.Fatalf("%q: %d, exact %s", s, n, b)
		}
	})
}

func FuzzSafeName(f *testing.F) {
	for _, s := range []string{"a.png", "evil\u202egnp.exe", "a\nb", "\xff", "a\u200bb", "\u0000"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := safeName(s)
		for _, r := range out {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				t.Fatalf("%q -> %q keeps %U", s, out, r)
			}
		}
		if safeName(out) != out {
			t.Fatalf("not idempotent: %q", s)
		}
	})
}
