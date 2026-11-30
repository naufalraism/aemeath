package aemeath

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Times cross the API as RFC 3339 text with an offset. These tests use
// offsets far from UTC (Jakarta +07:00, Kiritimati +14:00, Newfoundland
// -03:30) and times around midnight, where a lost offset moves the date.
// CI also runs the whole suite with TZ set to such zones (go.yml).

var zonedTimes = []string{
	"2026-12-01T00:30:00+07:00",           // still 30 November in UTC
	"2026-12-31T23:59:59.999999999+14:00", // nanoseconds, the largest offset
	"2026-03-08T02:30:00.5-03:30",         // a half-hour offset
	"2026-11-30T17:30:00Z",
}

type zonedIn struct {
	At    time.Time  `json:"at"`
	Since *time.Time `query:"since"`
}

type zonedOut struct {
	At    time.Time  `json:"at"`
	Since *time.Time `json:"since,omitempty"`
}

func zonedApp() (*App, Endpoint[zonedIn, zonedOut]) {
	app := New()
	ep := POST(app, "/zoned", func(c *Ctx, in zonedIn) (zonedOut, error) {
		return zonedOut(in), nil
	})
	return app, ep
}

// A time in the body and in the query string comes back as the same
// instant with the same offset: nothing converts it to the server's zone
// or to UTC.
func TestTimesKeepTheirInstantAndOffset(t *testing.T) {
	app, _ := zonedApp()
	for _, s := range zonedTimes {
		q := strings.ReplaceAll(s, "+", "%2B")
		rec := doJSON(app, "POST", "/zoned?since="+q, `{"at":"`+s+`"}`)
		want := `{"at":"` + s + `","since":"` + s + `"}`
		if got := strings.TrimSpace(rec.Body.String()); rec.Code != 200 || got != want {
			t.Errorf("%s: %d %s, want %s", s, rec.Code, got, want)
		}
	}
}

// A "+" written as is in a query string is a space (form encoding), so
// "...+07:00" arrives as "... 07:00" and is refused with a 400, like a
// date without a time. The typed clients encode it as %2B (next test).
func TestTimeInTheQueryNeedsAnEncodedPlus(t *testing.T) {
	app, _ := zonedApp()
	for _, q := range []string{"2026-12-01T00:30:00+07:00", "2026-12-01", "2026-12-01 00:30:00"} {
		rec := doJSON(app, "POST", "/zoned?since="+strings.ReplaceAll(q, " ", "%20"), `{"at":"2026-12-01T00:30:00Z"}`)
		if rec.Code != 400 {
			t.Errorf("since=%s: %d %s, want 400", q, rec.Code, rec.Body)
		}
	}
}

// The typed Go client sends a time in the query and the body and gets the
// same instant and offset back, whatever zone the time is in.
func TestTypedClientSendsTimesInAnyZone(t *testing.T) {
	app, ep := zonedApp()
	srv := httptest.NewServer(app)
	defer srv.Close()
	client := NewClient(srv.URL)
	for _, s := range zonedTimes {
		at, _ := time.Parse(time.RFC3339Nano, s)
		out, err := ep.Call(context.Background(), client, zonedIn{At: at, Since: &at})
		if err != nil {
			t.Fatalf("%s: %v", s, err)
		}
		if !out.At.Equal(at) || out.Since == nil || !out.Since.Equal(at) {
			t.Errorf("%s came back as %v and %v", s, out.At, out.Since)
		}
		if got := out.At.Format(time.RFC3339Nano); got != s {
			t.Errorf("%s came back as %s: the offset changed", s, got)
		}
	}
}

// The Zod schema accepts the times the server accepts, with any offset and
// any number of fractional digits, and refuses what the server refuses.
func TestZodAcceptsTheSameTimesAsTheServer(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		skipNode(t, "node is not installed")
	}
	zodDir, _ := filepath.Abs("examples/tscheck/node_modules/zod")
	if !fileExistsForTest(zodDir) {
		skipNode(t, "zod is not installed (npm ci in examples/tscheck)")
	}
	app, _ := zonedApp()
	values := append([]string{
		"2026-12-01T00:30:00.123+07:00", "2026-12-01T00:30:00+00:00",
		"2026-12-01", "2026-12-01 00:30:00Z", "2026-12-01T00:30:00", "2026-12-01T00:30:00+0700",
		"2026-12-01T24:00:00Z", "2026-13-01T00:00:00Z",
	}, zonedTimes...)
	server := map[string]bool{}
	for _, v := range values {
		rec := doJSON(app, "POST", "/zoned", `{"at":"`+v+`"}`)
		server[v] = rec.Code == 200
	}

	// Only the request schema: an output type would add TypeScript
	// interfaces, which node cannot run.
	inOnly := New()
	POST(inOnly, "/zoned", func(c *Ctx, in zonedIn) (struct{}, error) { return struct{}{}, nil })
	js := strings.Replace(inOnly.ZodSchemas(), `import { z } from "zod";`, `const { z } = await import("`+fileURL(filepath.Join(zodDir, "index.js"))+`");`, 1)
	js = strings.ReplaceAll(js, "export const", "const")
	vals, _ := json.Marshal(values)
	js += fmt.Sprintf("\nprocess.stdout.write(JSON.stringify(%s.map(v => postZonedBodySchema.safeParse({at: v}).success)));\n", vals)
	file := filepath.Join(t.TempDir(), "zoned.mjs")
	if err := os.WriteFile(file, []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, file)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v\n%.1500s", err, stderr.String())
	}
	var zod []bool
	if err := json.Unmarshal(out, &zod); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for i, v := range values {
		if zod[i] != server[v] {
			t.Errorf("%q: server accepts=%v, Zod accepts=%v", v, server[v], zod[i])
		}
	}
}
