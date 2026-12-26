package aemeath_test

import (
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// The key a hook caches under was only visible in the generated code, and it
// changed from ["getTasks"] to ["getTasks", undefined] when the route got its
// first optional query parameter: setQueryData with the old key then wrote
// where nobody read. queryKeys gives the key, and a call without input keeps
// the short one.
func TestHooksExportTheirQueryKeys(t *testing.T) {
	type page struct {
		Page int `query:"page"`
	}
	type id struct {
		ID int `path:"id"`
	}
	app := aemeath.New()
	aemeath.GET(app, "/me", func(*aemeath.Ctx, struct{}) (string, error) { return "", nil })
	aemeath.GET(app, "/tasks", func(*aemeath.Ctx, page) (string, error) { return "", nil })
	aemeath.GET(app, "/tasks/{id}", func(*aemeath.Ctx, id) (string, error) { return "", nil })
	aemeath.POST(app, "/tasks", func(*aemeath.Ctx, struct{}) (string, error) { return "", nil })
	hooks := app.ReactQueryHooks()
	for _, want := range []string{
		`export const queryKeys = {`,
		`  getMe: () => ["getMe"] as const,`,
		`  getTasks: (input?: Input<"getTasks">) => (input === undefined ? (["getTasks"] as const) : (["getTasks", input] as const)),`,
		`  getTasksById: (input: Input<"getTasksById">) => ["getTasksById", input] as const,`,
		`queryKey: queryKeys.getMe(), queryFn`,
		`queryKey: queryKeys.getTasks(input), queryFn`,
		`queryKey: queryKeys.getTasksById(input), queryFn`,
	} {
		if !strings.Contains(hooks, want) {
			t.Errorf("hooks.ts lacks %s\n%s", want, hooks)
		}
	}
	if strings.Contains(hooks, "postTasks: (") {
		t.Error("a mutation has no query key")
	}
	// An app without GET routes still gives a file that compiles.
	if none := aemeath.New().ReactQueryHooks(); !strings.Contains(none, "export const queryKeys = {\n};") {
		t.Errorf("without routes:\n%s", none)
	}
}
