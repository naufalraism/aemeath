package aemeath

import (
	"regexp"
	"strings"
	"testing"
)

// What a "-", a "[" or a "]" means in a character class, as Go reads it.
// JavaScript refused the first ones, and with one of them the whole schemas
// file did not load; "[[:]" ended the generator with a panic.
func TestClassesInJavaScript(t *testing.T) {
	for src, want := range map[string]string{
		`^[\w-\.]+@([\w-]+\.)+[\w-]{2,4}$`: `^[\w\-\.]+@([\w\-]+\.)+[\w\-]{2,4}$`,
		`[\w-.]`:                           `[\w\-.]`,
		`[\d-x]`:                           `[\d\-x]`,
		`[[:alpha:]-_]`:                    `[A-Za-z\-_]`,
		`[a-c-e]`:                          `[a-c\-e]`,
		`[a-]`:                             `[a\-]`,
		`[-a]`:                             `[\-a]`,
		`[^-a]`:                            `[^\-a]`,
		`[+--]`:                            `[+-\-]`,
		`[\--/]`:                           `[\--/]`,
		`[]-a]`:                            `[\]-a]`,
		`[]]`:                              `[\]]`,
		`[^]]`:                             `[^\]]`,
		`[[:]`:                             `[\[:]`,
		`[a[:]`:                            `[a\[:]`,
		`[[:a]`:                            `[\[:a]`,
		`[[-a]`:                            `[\[-a]`,
		`[X-[]`:                            `[X-\[]`,
		`[[:upper:][:]`:                    `[A-Z\[:]`,
		`[\x41-\x43]`:                      `[\x41-\x43]`,
		`[\101-\103]`:                      `[\u{41}-\u{43}]`,
		`[[:^alpha:]]`:                     "",
		`[^\S]`:                            "",
		`a\Bb`:                             "", // JavaScript finds a \B in the middle of an emoji
	} {
		if _, err := regexp.Compile(src); err != nil {
			t.Errorf("%s is no pattern for Go: %v", src, err)
		}
		got, flags, ok := jsRegexp(src)
		if got != want || ok != (want != "") || (ok && flags != "u") {
			t.Errorf("jsRegexp(%s) = %s %s %v, want %s", src, got, flags, ok, want)
		}
	}
	// Cut anywhere, a pattern is refused by Go before it gets here; if one does
	// get here, it must not panic.
	const long = `(?is)^[^]\w-.[:alpha:][:]-\x{41}\101]{2,3}(?P<n>\Qa.\E|\p{Greek}|\pL)\x41$`
	for i := range long {
		for j := i; j <= len(long); j++ {
			_, _, _ = jsRegexp(long[i:j])
			_, _, _ = jsRegexp(strings.ToUpper(long[i:j]))
		}
	}
}
