package aemeath_test

import (
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

// Operations listUsers and ListUsers both got the hook useListUsers, so
// hooks.ts did not compile.
func TestHookNamesAreUnique(t *testing.T) {
	app := aemeath.New()
	ok := func(*aemeath.Ctx, struct{}) (int, error) { return 0, nil }
	aemeath.GET(app, "/a", ok, aemeath.OperationID("listUsers"))
	aemeath.GET(app, "/b", ok, aemeath.OperationID("ListUsers"))
	hooks := app.ReactQueryHooks()
	if n := strings.Count(hooks, " useListUsers: "); n != 1 {
		t.Errorf("useListUsers is there %d times:\n%s", n, hooks)
	}
	contains(t, "hooks.ts", hooks, "useListUsers2: ", "client.ListUsers2()")
	contains(t, "client.ts", app.TypeScriptClient(), "    listUsers: () =>", "    ListUsers2: () =>")
}
