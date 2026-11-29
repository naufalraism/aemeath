package aemeath

import "testing"

// A file name in a validation message may hold invisible format characters:
// a right-to-left override makes "evil\u202Egnp.exe" read "evilexe.png".
// safeName dropped control characters only; storage.cleanName already
// drops both.
func TestSafeNameDropsInvisibleFormatCharacters(t *testing.T) {
	for in, want := range map[string]string{
		"evil\u202Egnp.exe": "evilgnp.exe",
		"a\u200Bb.png":      "ab.png",
		"line\nbreak.txt":   "linebreak.txt",
		"ok-name.pdf":       "ok-name.pdf",
		"café.jpg":          "café.jpg",
	} {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q, want %q", in, got, want)
		}
	}
}
