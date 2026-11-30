package docclaims

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Every ```go block of the README and the docs is compiled against the
// current API, so an example cannot keep a name that was renamed or removed.
//
// Most blocks are fragments: they use app, c or ctx without declaring them,
// and names the reader supplies (User, handler). The check declares the usual
// variables and imports the packages a block mentions, and it accepts
// "undefined: X" for a bare name. Anything else is an error in the docs: a
// name of an Aemeath package that does not exist, a wrong argument, a wrong
// field. A block that cannot compile on purpose starts its fence with
// "```go nocompile".

const module = "github.com/naufalraism/aemeath"

var snippetImports = map[string]string{
	"aemeath": module, "db": module + "/db", "postgres": module + "/db/postgres", "mysql": module + "/db/mysql",
	"sqlite": module + "/db/sqlite", "session": module + "/session", "csrf": module + "/csrf", "jwt": module + "/jwt",
	"oidc": module + "/oidc", "oauth2": module + "/oauth2", "metrics": module + "/metrics", "tracing": module + "/tracing",
	"jobs": module + "/jobs", "ws": module + "/ws", "cache": module + "/cache", "mailer": module + "/mailer",
	"storage": module + "/storage", "aetest": module + "/aetest",
	"websocket": "github.com/coder/websocket", "gorm": "gorm.io/gorm",
	"http": "net/http", "time": "time", "log": "log", "os": "os", "context": "context", "errors": "errors",
	"fmt": "fmt", "slog": "log/slog", "strings": "strings", "json": "encoding/json", "testing": "testing",
	"httptest": "net/http/httptest", "io": "io", "sync": "sync", "cmp": "cmp", "strconv": "strconv",
	"multipart": "mime/multipart", "url": "net/url", "cookiejar": "net/http/cookiejar", "filepath": "path/filepath",
}

var namedImports = map[string]string{
	"xoauth2":     "golang.org/x/oauth2",
	"githuboauth": "golang.org/x/oauth2/github",
}

// Variables most fragments assume.
const snippetVars = `var (
	app               *aemeath.App
	c                 *aemeath.Ctx
	ctx               context.Context
	group, admin      *aemeath.Group
	runner            *jobs.Runner
	reg               *metrics.Registry
	tr                *tracing.Tracer
	t                 *testing.T
)

var _ = aemeath.New
var _ = context.Background
`

var alwaysImported = []string{"aemeath", "context", "jobs", "metrics", "tracing", "testing"}

type snippet struct {
	file string
	line int
	code string
	// cli is set for a whole file written by aemeath-cli and shown in
	// docs/cli after a "<!-- aemeath-cli: ... -->" comment. It belongs to
	// a generated project (it imports my-app/models), so it does not build
	// here; the CLI repository's CI builds those projects against this
	// repository's main and checks that the blocks equal what it writes.
	cli bool
}

func docSnippets(t *testing.T, root string) []snippet {
	t.Helper()
	files := []string{filepath.Join(root, "README.md")}
	err := filepath.WalkDir(filepath.Join(root, "docs"), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		if strings.HasSuffix(p, ".md") {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var out []snippet
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(b), "\n")
		for i := 0; i < len(lines); i++ {
			info := strings.Fields(strings.TrimPrefix(strings.TrimSpace(lines[i]), "```"))
			if !strings.HasPrefix(strings.TrimSpace(lines[i]), "```") || len(info) == 0 || info[0] != "go" {
				continue
			}
			start := i + 1
			cli := i > 0 && strings.HasPrefix(lines[i-1], "<!-- aemeath-cli: ")
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
			}
			if len(info) > 1 && info[1] == "nocompile" {
				continue
			}
			rel, _ := filepath.Rel(root, f)
			out = append(out, snippet{file: filepath.ToSlash(rel), line: start + 1, code: strings.Join(lines[start:i], "\n"), cli: cli})
		}
	}
	return out
}

var (
	declStart  = regexp.MustCompile(`^(func|type|var|const|import)\b`)
	importLine = regexp.MustCompile(`(?:(\w+)\s+)?"([^"]+)"`)
)

// snippetSource turns a block into a Go file: top-level declarations stay
// at the top, the rest goes into a function, and imports are added for the
// packages the block names.
func snippetSource(code string) string {
	if regexp.MustCompile(`(?m)^package `).MatchString(code) {
		return code
	}
	lines := strings.Split(code, "\n")
	var top, stmts, imports []string
	for i := 0; i < len(lines); i++ {
		m := declStart.FindStringSubmatch(lines[i])
		if m == nil {
			stmts = append(stmts, lines[i])
			continue
		}
		block := []string{lines[i]}
		if t := strings.TrimRight(lines[i], " "); strings.HasSuffix(t, "{") || strings.HasSuffix(t, "(") {
			for i++; i < len(lines); i++ {
				block = append(block, lines[i])
				if strings.HasPrefix(lines[i], "}") || strings.HasPrefix(lines[i], ")") {
					break
				}
			}
		}
		if m[1] == "import" {
			imports = append(imports, strings.TrimPrefix(strings.Join(block, "\n"), "import"))
		} else {
			top = append(top, strings.Join(block, "\n"))
		}
	}
	have := map[string]bool{}
	var specs []string
	for _, imp := range imports {
		for _, m := range importLine.FindAllStringSubmatch(imp, -1) {
			have[m[2]] = true
			specs = append(specs, fmt.Sprintf("%s %q", m[1], m[2]))
		}
	}
	add := func(name, path string, named bool) {
		if have[path] {
			return
		}
		have[path] = true
		if named {
			specs = append(specs, fmt.Sprintf("%s %q", name, path))
		} else {
			specs = append(specs, fmt.Sprintf("%q", path))
		}
	}
	for _, name := range alwaysImported {
		add(name, snippetImports[name], false)
	}
	names := make([]string, 0, len(snippetImports))
	for name := range snippetImports {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if regexp.MustCompile(`(^|[^\w.])` + name + `\.`).MatchString(code) {
			add(name, snippetImports[name], false)
		}
	}
	for name, path := range namedImports {
		if regexp.MustCompile(`(^|[^\w.])` + name + `\.`).MatchString(code) {
			add(name, path, true)
		}
	}
	src := "package snippet\n\nimport (\n\t" + strings.Join(specs, "\n\t") + "\n)\n\n" + snippetVars + "\n" + strings.Join(top, "\n\n") + "\n"
	if strings.TrimSpace(strings.Join(stmts, "")) != "" {
		src += "\nfunc _() {\n" + strings.Join(stmts, "\n") + "\n}\n"
	}
	return src
}

// Errors a fragment has because it is a fragment.
var fragmentError = regexp.MustCompile(`declared and not used|imported and not used|is not used|undefined: \w+$|missing return|too many return values|have \(|want \(|^\s`)

func TestDocsGoSnippetsCompile(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles every Go block of the docs")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	var snippets []snippet
	for _, s := range docSnippets(t, root) {
		if !s.cli {
			snippets = append(snippets, s)
		}
	}
	if len(snippets) < 40 {
		t.Fatalf("found %d Go blocks; the extraction is broken", len(snippets))
	}
	if _, err := os.Stat("testdata"); os.IsNotExist(err) {
		if err := os.Mkdir("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Remove("testdata") })
	}
	// Under testdata, so "go build ./..." never sees these packages.
	dir, err := os.MkdirTemp("testdata", "snippets-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	var pkgs []string
	for i, s := range snippets {
		d := filepath.Join(dir, fmt.Sprintf("s%03d", i))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "x.go"), []byte(snippetSource(s.code)), 0o600); err != nil {
			t.Fatal(err)
		}
		pkgs = append(pkgs, "./"+filepath.ToSlash(d))
	}
	cmd := exec.Command("go", append([]string{"build", "-gcflags=-e", "-o", os.DevNull}, pkgs...)...)
	out, _ := cmd.CombinedOutput()

	for _, line := range strings.Split(string(out), "\n") {
		m := regexp.MustCompile(`snippets-\w+[/\\]s(\d{3})[/\\]x\.go:\d+:\d+: (.*)$`).FindStringSubmatch(line)
		if m == nil || fragmentError.MatchString(m[2]) {
			continue
		}
		i, _ := strconv.Atoi(m[1])
		s := snippets[i]
		t.Errorf("%s:%d: %s", s.file, s.line, m[2])
	}
	if strings.Contains(string(out), "cannot find package") || strings.Contains(string(out), "no required module") {
		t.Fatalf("the blocks could not be built:\n%s", out)
	}
}

// CORS() lets every origin read the answers. The examples are copied into
// real projects, so none of them turns it on: an app whose pages come from
// its own origin needs no CORS at all, and one that does names its origins.
func TestExamplesDoNotAllowEveryOrigin(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	files := []string{"README.md", "doc.go", "examples/basic/main.go", "examples/notes/main.go"}
	for _, s := range docSnippets(t, root) {
		files = append(files, s.file)
	}
	seen := map[string]bool{}
	for _, f := range files {
		if seen[f] {
			continue
		}
		seen[f] = true
		b, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, "aemeath.CORS()") {
				t.Errorf("%s:%d enables CORS for every origin: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// Runner.Every returns ErrClosed once the runner has stopped; an example
// that drops the error teaches dropping it.
func TestExamplesCheckTheErrorOfEvery(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range docSnippets(t, root) {
		for i, line := range strings.Split(s.code, "\n") {
			code := strings.TrimSpace(line)
			if strings.HasPrefix(code, "runner.Every(") || strings.HasPrefix(code, "_ = runner.Every(") {
				t.Errorf("%s:%d drops the error of Every: %s", s.file, s.line+i, code)
			}
		}
	}
}

// The website shows a main.go too; it must compile and follow the README's
// advice on Listen.
func TestWebsiteExampleCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles the website's example")
	}
	b, err := os.ReadFile("../../website/index.html")
	if err != nil {
		t.Fatal(err)
	}
	code := ""
	for _, m := range regexp.MustCompile(`(?s)<pre><code[^>]*>(.*?)</code></pre>`).FindAllSubmatch(b, -1) {
		text := regexp.MustCompile(`<[^>]+>`).ReplaceAllString(string(m[1]), "")
		text = strings.NewReplacer("&quot;", `"`, "&lt;", "<", "&gt;", ">", "&amp;", "&", "&#39;", "'").Replace(text)
		if strings.HasPrefix(text, "package main") {
			code = text
		}
	}
	if code == "" {
		t.Fatal("no Go example found on the website")
	}
	if strings.Contains(code, "log.Fatal(app.Listen") {
		t.Error("the website uses log.Fatal(app.Listen(...)), which exits with status 1 after a clean shutdown")
	}
	if _, err := os.Stat("testdata"); os.IsNotExist(err) {
		if err := os.Mkdir("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Remove("testdata") })
	}
	dir, err := os.MkdirTemp("testdata", "website-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "vet", "./"+filepath.ToSlash(dir)).CombinedOutput(); err != nil {
		t.Fatalf("the website's example does not compile: %v\n%s\n%s", err, out, code)
	}
}
