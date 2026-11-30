package docclaims

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var updateDocSearch = flag.Bool("update-docsearch", false, "rewrite the docs index of the website's search from docs/")

const docsBase = "https://naufalraism.github.io/aemeath/"

// The search box of the website searches the docs in the page itself: it
// holds every page title and ## / ### heading with its link. The index is
// built here from docs/; the test fails when the page holds another one, and
// -update-docsearch rewrites it, so the search cannot fall behind the docs.

// docSearchIndex returns [page title, heading, URL] for every page and
// heading of docs/guide and docs/cli, in file order. A ### heading carries
// its ## heading ("Sessions › Redis store"), so it is found by both.
func docSearchIndex(t *testing.T) [][3]string {
	t.Helper()
	var out [][3]string
	for _, dir := range []string{"guide", "cli"} {
		files, err := filepath.Glob(filepath.Join("../../docs", dir, "*.md"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			page := docsBase + dir + "/" + strings.TrimSuffix(filepath.Base(f), ".md")
			title, heads := mdHeadings(string(b))
			if title == "" {
				t.Fatalf("%s has no title", f)
			}
			out = append(out, [3]string{title, "", page})
			seen := map[string]int{}
			parent := ""
			for _, h := range heads {
				label := plainHeading(h.text)
				if h.level == 2 {
					parent = label
				} else if parent != "" {
					label = parent + " › " + label // a ### is found by its ## too
				}
				slug := vitepressSlug(h.text)
				// VitePress numbers a repeated slug: foo, foo-1, foo-2.
				if n := seen[slug]; n > 0 {
					seen[slug] = n + 1
					slug = slug + "-" + strconv.Itoa(n)
				} else {
					seen[slug] = 1
				}
				out = append(out, [3]string{title, label, page + "#" + slug})
			}
		}
	}
	return out
}

var (
	fenceRe   = regexp.MustCompile("^(```|~~~)")
	headingRe = regexp.MustCompile(`^(#{1,3}) (.+?)\s*$`)
	titleFMRe = regexp.MustCompile(`(?m)^title:\s*(.+)$`)
	linkRe    = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
)

type mdHeading struct {
	level int
	text  string
}

// mdHeadings returns the page title (the "# " heading, else the front
// matter's title) and the ## and ### headings outside code blocks.
func mdHeadings(src string) (string, []mdHeading) {
	var title string
	var heads []mdHeading
	inFence, inFM := false, false
	for i, line := range strings.Split(src, "\n") {
		if i == 0 && line == "---" {
			inFM = true
			continue
		}
		if inFM {
			if line == "---" {
				inFM = false
			} else if m := titleFMRe.FindStringSubmatch(line); m != nil && title == "" {
				title = strings.Trim(m[1], `"'`)
			}
			continue
		}
		if fenceRe.MatchString(strings.TrimSpace(line)) {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		m := headingRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		switch len(m[1]) {
		case 1:
			title = plainHeading(m[2])
		default:
			heads = append(heads, mdHeading{len(m[1]), m[2]})
		}
	}
	return title, heads
}

// plainHeading is the text of a heading as VitePress renders it: links keep
// their text, code loses its backticks.
func plainHeading(h string) string {
	h = linkRe.ReplaceAllString(h, "$1")
	return strings.ReplaceAll(h, "`", "")
}

var (
	slugControl   = regexp.MustCompile(`[\x00-\x1f]`)
	slugSpecial   = regexp.MustCompile(`[\s~` + "`" + `!@#$%^&*()\-_+=\[\]{}|\\;:"'“”‘’<>,.?/]+`)
	slugCombining = regexp.MustCompile(`[\x{0300}-\x{036F}]`)
	slugDashes    = regexp.MustCompile(`-{2,}`)
	slugEdges     = regexp.MustCompile(`^-+|-+$`)
	slugDigit     = regexp.MustCompile(`^(\d)`)
)

// vitepressSlug is the anchor VitePress gives a heading (slugify of
// @mdit-vue/shared). It leaves out the NFKD normalization, which changes
// nothing in headings without accented letters
// (the anchors were checked against a VitePress build when this was written).
func vitepressSlug(h string) string {
	s := plainHeading(h)
	s = slugCombining.ReplaceAllString(s, "")
	s = slugControl.ReplaceAllString(s, "")
	s = slugSpecial.ReplaceAllString(s, "-")
	s = slugDashes.ReplaceAllString(s, "-")
	s = slugEdges.ReplaceAllString(s, "")
	s = slugDigit.ReplaceAllString(s, "_$1")
	return strings.ToLower(s)
}

func TestWebsiteSearchIndexMatchesTheDocs(t *testing.T) {
	const path = "../../website/index.html"
	page, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := docSearchIndex(t)
	if len(want) < 100 {
		t.Fatalf("only %d entries: the extraction is broken", len(want))
	}
	const marker = "var DOCS="
	i := strings.Index(string(page), marker)
	if i < 0 {
		t.Fatal("the docs index of the search is missing from the website")
	}
	start := i + len(marker)
	dec := json.NewDecoder(strings.NewReader(string(page[start:])))
	var got [][3]string
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("the docs index does not parse: %v", err)
	}
	end := start + int(dec.InputOffset())

	if *updateDocSearch {
		b, err := json.Marshal(want)
		if err != nil {
			t.Fatal(err)
		}
		updated := string(page[:start]) + string(b) + string(page[end:])
		if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if len(got) != len(want) {
		t.Errorf("the website's search holds %d entries, the docs have %d (go test ./internal/docclaims -run SearchIndex -update-docsearch)", len(got), len(want))
	}
	for k := range min(len(got), len(want)) {
		if got[k] != want[k] {
			t.Errorf("entry %d: the website has %q, the docs %q (-update-docsearch)", k, got[k], want[k])
			break
		}
	}
}
