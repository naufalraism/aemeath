package docclaims

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The website states how many fuzz targets the repository has. Count them,
// so adding or removing one fails until the page follows.
func TestWebsiteFuzzTargetCount(t *testing.T) {
	root := "../.."
	fuzz := regexp.MustCompile(`(?m)^func Fuzz\w*\(`)
	n := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == "testdata") {
			return filepath.SkipDir
		}
		if strings.HasSuffix(p, "_test.go") {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			n += len(fuzz.FindAll(b, -1))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	site, err := os.ReadFile(root + "/website/index.html")
	if err != nil {
		t.Fatal(err)
	}
	claims := regexp.MustCompile(`(\d+) fuzz targets`).FindAllSubmatch(site, -1)
	if len(claims) == 0 {
		t.Fatal("the website no longer states the number of fuzz targets; drop this test with it")
	}
	for _, c := range claims {
		if got, _ := strconv.Atoi(string(c[1])); got != n {
			t.Errorf("the website says %d fuzz targets; the repository has %d", got, n)
		}
	}
}

// The website and SECURITY.md say that every fuzz target runs each week. CI
// fuzzed one of 18, so the claim was wrong: it holds as long as the weekly job
// runs the script that finds the targets by itself.
func TestEveryFuzzTargetRunsWeekly(t *testing.T) {
	workflow, err := os.ReadFile("../../.github/workflows/fuzz.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^    - cron: "\d+ \d+ \* \* \d"$`).Match(workflow) || !strings.Contains(string(workflow), "run: bash .github/fuzz.sh") {
		t.Error("fuzz.yml does not run .github/fuzz.sh every week")
	}
	script, err := os.ReadFile("../../.github/fuzz.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(script), "go list ./...") || !strings.Contains(string(script), "-list '^Fuzz'") {
		t.Error("fuzz.sh does not look for the targets of every package")
	}
}
