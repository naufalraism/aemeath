package docclaims

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

var updateTryIt = flag.Bool("update-tryit", false, "rewrite the Try-it data of website/index.html from the generators")

// The "Try it" demo of the website says it shows the real output of the
// generators for TaskIn with any of three optional fields. It did not: the
// generators changed (minLength for required, nullable optional fields) and
// the page kept the old text. The demo's data is now built here from the
// generators; the test fails when the page differs, and -update-tryit
// rewrites it.

type TaskOut struct {
	ID string `json:"id"`
}

type tryIn0 struct {
	Title string `json:"title" validate:"required,max=100"`
	Done  bool   `json:"done"`
}
type tryIn1 struct {
	Title    string `json:"title" validate:"required,max=100"`
	Done     bool   `json:"done"`
	Priority int    `json:"priority" validate:"min=1,max=5"`
}
type tryIn2 struct {
	Title string   `json:"title" validate:"required,max=100"`
	Done  bool     `json:"done"`
	Tags  []string `json:"tags" validate:"max=5"`
}
type tryIn3 struct {
	Title    string   `json:"title" validate:"required,max=100"`
	Done     bool     `json:"done"`
	Priority int      `json:"priority" validate:"min=1,max=5"`
	Tags     []string `json:"tags" validate:"max=5"`
}
type tryIn4 struct {
	Title string `json:"title" validate:"required,max=100"`
	Done  bool   `json:"done"`
	Note  string `json:"note" validate:"max=500"`
}
type tryIn5 struct {
	Title    string `json:"title" validate:"required,max=100"`
	Done     bool   `json:"done"`
	Priority int    `json:"priority" validate:"min=1,max=5"`
	Note     string `json:"note" validate:"max=500"`
}
type tryIn6 struct {
	Title string   `json:"title" validate:"required,max=100"`
	Done  bool     `json:"done"`
	Tags  []string `json:"tags" validate:"max=5"`
	Note  string   `json:"note" validate:"max=500"`
}
type tryIn7 struct {
	Title    string   `json:"title" validate:"required,max=100"`
	Done     bool     `json:"done"`
	Priority int      `json:"priority" validate:"min=1,max=5"`
	Tags     []string `json:"tags" validate:"max=5"`
	Note     string   `json:"note" validate:"max=500"`
}

// tryApp registers POST /tasks with the input of one combination (the bits
// of the demo: 1 Priority, 2 Tags, 4 Note).
func tryApp(mask int) *aemeath.App {
	app := aemeath.New()
	switch mask {
	case 0:
		aemeath.POST(app, "/tasks", func(*aemeath.Ctx, tryIn0) (TaskOut, error) { return TaskOut{}, nil })
	case 1:
		aemeath.POST(app, "/tasks", func(*aemeath.Ctx, tryIn1) (TaskOut, error) { return TaskOut{}, nil })
	case 2:
		aemeath.POST(app, "/tasks", func(*aemeath.Ctx, tryIn2) (TaskOut, error) { return TaskOut{}, nil })
	case 3:
		aemeath.POST(app, "/tasks", func(*aemeath.Ctx, tryIn3) (TaskOut, error) { return TaskOut{}, nil })
	case 4:
		aemeath.POST(app, "/tasks", func(*aemeath.Ctx, tryIn4) (TaskOut, error) { return TaskOut{}, nil })
	case 5:
		aemeath.POST(app, "/tasks", func(*aemeath.Ctx, tryIn5) (TaskOut, error) { return TaskOut{}, nil })
	case 6:
		aemeath.POST(app, "/tasks", func(*aemeath.Ctx, tryIn6) (TaskOut, error) { return TaskOut{}, nil })
	case 7:
		aemeath.POST(app, "/tasks", func(*aemeath.Ctx, tryIn7) (TaskOut, error) { return TaskOut{}, nil })
	}
	return app
}

var (
	tsOutRe   = regexp.MustCompile(`(?s)export interface TaskOut \{.*?\n\}`)
	tsRouteRe = regexp.MustCompile(`postTasks: \(input: \{ body: \{ (.*) \} \}\) =>\n\s*(request<TaskOut>\(opts, "POST", "/tasks", input\)),`)
	tsFieldRe = regexp.MustCompile(`(/\*\*.*?\*/ )?([a-z]+\??: [^;]+)(?:; |$)`)
	zodBodyRe = regexp.MustCompile(`(?s)export const postTasksBodySchema = z\.object\(\{.*?\n\}\);`)
)

// tryData builds the three trimmed outputs the demo shows for one
// combination, from the generators' real output. Only the layout of the
// client's input type is changed (one field per line), as the page says.
func tryData(t *testing.T, mask int) map[string]string {
	t.Helper()
	app := tryApp(mask)

	ts := app.TypeScriptClient()
	out := tsOutRe.FindString(ts)
	m := tsRouteRe.FindStringSubmatch(ts)
	if out == "" || m == nil {
		t.Fatalf("mask %d: the TypeScript client has an unexpected shape:\n%s", mask, ts)
	}
	var body strings.Builder
	for _, f := range tsFieldRe.FindAllStringSubmatch(m[1], -1) {
		if f[1] != "" {
			fmt.Fprintf(&body, "        %s\n", strings.TrimSpace(f[1]))
		}
		fmt.Fprintf(&body, "        %s;\n", f[2])
	}
	tsShown := out + "\n\nexport function createClient(opts: ClientOptions) {\n  return {\n    postTasks: (input: {\n      body: {\n" +
		body.String() + "      };\n    }) =>\n      " + m[2] + ",\n  };\n}"

	zod := zodBodyRe.FindString(app.ZodSchemas())
	if zod == "" {
		t.Fatalf("mask %d: no postTasksBodySchema in the Zod schemas", mask)
	}

	var doc struct {
		Paths map[string]map[string]struct {
			RequestBody json.RawMessage `json:"requestBody"`
		} `json:"paths"`
	}
	raw, err := json.Marshal(app.OpenAPI(aemeath.Info{Title: "t", Version: "1"}))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var rb any
	if err := json.Unmarshal(doc.Paths["/tasks"]["post"].RequestBody, &rb); err != nil {
		t.Fatal(err)
	}
	api, err := json.MarshalIndent(map[string]any{"paths": map[string]any{"/tasks": map[string]any{"post": map[string]any{"requestBody": rb}}}}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	return map[string]string{
		"ts":      tsShown,
		"zod":     "import { z } from \"zod\";\n\n" + zod,
		"openapi": string(api),
	}
}

func TestWebsiteTryItIsRealOutput(t *testing.T) {
	const path = "../../website/index.html"
	page, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]string{}
	for mask := range 8 {
		want[fmt.Sprint(mask)] = tryData(t, mask)
	}

	const marker = "var DATA="
	i := strings.Index(string(page), marker)
	if i < 0 {
		t.Fatal("the Try-it data is missing from the website")
	}
	start := i + len(marker)
	dec := json.NewDecoder(strings.NewReader(string(page[start:])))
	var got map[string]map[string]string
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("the Try-it data does not parse: %v", err)
	}
	end := start + int(dec.InputOffset())

	if *updateTryIt {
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
	for mask := range 8 {
		k := fmt.Sprint(mask)
		for _, part := range []string{"ts", "zod", "openapi"} {
			if got[k][part] != want[k][part] {
				t.Errorf("Try it, fields %s, %s: the page shows\n%s\nbut the generator writes\n%s\n(go test ./internal/docclaims -run TryIt -update-tryit)", k, part, got[k][part], want[k][part])
			}
		}
	}
}
