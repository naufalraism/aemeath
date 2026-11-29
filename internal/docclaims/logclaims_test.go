package docclaims

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/csrf"
	"github.com/naufalraism/aemeath/session"
)

// "What Aemeath logs": the access log has exactly these fields, and neither
// the query string, the body, the headers nor the cookies.
func TestWhatTheAccessLogHolds(t *testing.T) {
	var buf bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewJSONHandler(&buf, nil)))
	app.Use(aemeath.RequestID(), aemeath.Logger())
	type in struct {
		Note string `json:"note"`
	}
	aemeath.POST(app, "/notes", func(c *aemeath.Ctx, _ in) (struct{}, error) { return struct{}{}, nil })
	aemeath.GET(app, "/boom", func(c *aemeath.Ctx, _ struct{}) (struct{}, error) {
		return struct{}{}, errors.New("db refused user-secret-in-error")
	})

	req := httptest.NewRequest("POST", "/notes?token=query-secret", strings.NewReader(`{"note":"body-secret"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer header-secret")
	req.Header.Set("Cookie", "sid=cookie-secret")
	app.ServeHTTP(httptest.NewRecorder(), req)

	line := strings.TrimSpace(buf.String())
	for _, secret := range []string{"query-secret", "body-secret", "header-secret", "cookie-secret"} {
		if strings.Contains(line, secret) {
			t.Errorf("the access log holds %s: %s", secret, line)
		}
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(line), &rec); err != nil {
		t.Fatalf("one JSON record expected: %v\n%s", err, line)
	}
	var keys []string
	for k := range rec {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if want := []string{"duration_ms", "level", "method", "msg", "path", "remote", "request_id", "status", "time"}; !slices.Equal(keys, want) {
		t.Errorf("access log fields = %v, want %v", keys, want)
	}

	// The cause of a 500 is logged with its text: the guide warns about that.
	buf.Reset()
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/boom", nil))
	if !strings.Contains(buf.String(), "user-secret-in-error") {
		t.Errorf("the 500's error text is not logged, so the guide's warning is wrong:\n%s", buf.String())
	}
}

// The TypeScript guide says client.ts needs nothing and schemas.ts needs only
// zod, so both work outside React; only hooks.ts imports React Query.
func TestOnlyTheHooksNeedReact(t *testing.T) {
	for file, allowed := range map[string][]string{
		"client.ts":  nil,
		"schemas.ts": {`"zod"`},
		"hooks.ts":   {`"@tanstack/react-query"`, `"./client"`},
	} {
		b, err := os.ReadFile(filepath.Join("../../examples/tscheck/testdata/golden", file))
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			if !strings.HasPrefix(line, "import ") {
				continue
			}
			ok := false
			for _, a := range allowed {
				ok = ok || strings.Contains(line, a)
			}
			if !ok {
				t.Errorf("%s: %s", file, line)
			}
		}
	}
}

// "Mobile apps": csrf.Middleware answers 403 to an app that sends a Bearer
// token and no session, and session.Middleware alone lets it through.
func TestMobileClaimsAboutCSRF(t *testing.T) {
	post := func(mws ...aemeath.Middleware) int {
		app := aemeath.New()
		app.Use(mws...)
		aemeath.POST(app, "/api/m/notes", func(c *aemeath.Ctx, _ struct{}) (struct{}, error) { return struct{}{}, nil })
		req := httptest.NewRequest("POST", "/api/m/notes", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer token")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec.Code
	}
	sess := session.Middleware(session.Config{Store: session.NewMemoryStore()})
	if code := post(sess); code != 200 {
		t.Errorf("session.Middleware alone: %d, want 200", code)
	}
	if code := post(sess, csrf.Middleware(csrf.Config{})); code != 403 {
		t.Errorf("with csrf.Middleware: %d, want 403", code)
	}
}
