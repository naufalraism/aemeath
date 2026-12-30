package aemeath

import (
	"regexp"
	"testing"
)

// Every escape that has a faithful translation gets it. One that is left out
// is not wrong, so no other test tells: the generated schema just checks less.
func TestEveryEscapeIsTranslated(t *testing.T) {
	for src, want := range map[string]string{
		`^\d\D\w\W\t\n\r\f\v$`:  `^\d\D\w\W\t\n\r\f\v$`,
		`[\d\D\w\W\t\n\r\f\v]`:  `[\d\D\w\W\t\n\r\f\v]`,
		`\Aa\z`:                 `^a$`,
		`\Qa.b\E.`:              `a\.b[^\n]`,
		`\Qa.b`:                 `a\.b`,
		`\Q\E`:                  ``,
		`\x41\x{1F600}\101\077`: `\x41\u{1F600}\u{41}\u{3f}`,
		`\0008`:                 `\u{0}8`,
		`\018`:                  `\u{1}8`,
		`\p{Lu}\PL\p{^Greek}`:   `\p{Lu}\P{L}\P{Script=Greek}`,
		`\#\:\_\-\~`:            `#:_-~`,
		`(?P<n>a)(?<m>b)`:       `(a)(b)`,
		`(?ii)a`:                `a`,
		`[ad][xs][^wd]`:         `[ad][xs][^wd]`,
		`\77\177\01-`:           `\u{3f}\u{7f}\u{1}-`,
	} {
		if _, err := regexp.Compile(src); err != nil {
			t.Errorf("%s is no pattern for Go: %v", src, err)
			continue
		}
		flags := "u"
		if src == `(?ii)a` {
			flags = "ui" // a flag given twice is a SyntaxError
		}
		if got, f, ok := jsRegexp(src); !ok || got != want || f != flags {
			t.Errorf("jsRegexp(%s) = %s %s %v, want %s %s", src, got, f, ok, want, flags)
		}
	}
	// Names only Go knows (Letter is L there) are left to the server.
	for _, src := range []string{`a\p{Letter}`, `a\p{ASCII}`, `a\p{latin}`} {
		if got, _, ok := jsRegexp(src); ok && regexp.MustCompile(src) != nil {
			t.Errorf("jsRegexp(%s) = %s", src, got)
		}
	}
}
