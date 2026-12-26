package aemeath_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
)

// React Query takes undefined for a mistake ("data is undefined"), so the hook
// of a GET that answers 204 always failed. Such a hook gives null.
func TestQueryHooksOfAnswersWithoutABody(t *testing.T) {
	app := aemeath.New()
	ok := func(*aemeath.Ctx, struct{}) (found, error) { return found{}, nil }
	aemeath.GET(app, "/alive", ok, aemeath.Status(204))
	aemeath.Route(app, "HEAD", "/exists", ok)
	aemeath.GET(app, "/file", func(*aemeath.Ctx, struct{}) (aemeath.Handled, error) { return aemeath.Handled{}, nil })
	aemeath.GET(app, "/found", ok)

	contains(t, "client.ts", app.TypeScriptClient(), `request<void>(opts, "GET", "/alive"`, `request<void>(opts, "HEAD", "/exists"`, `request<unknown>(opts, "GET", "/file"`)
	contains(t, "hooks.ts", app.ReactQueryHooks(),
		`UseQueryOptions<null, ApiError>`,
		`useQuery<null, ApiError>({ queryKey: queryKeys.getAlive(), queryFn: () => client.getAlive().then(() => null), ...options })`,
		`queryFn: () => client.headExists().then(() => null)`,
		`useQuery<Output<"getFile">, ApiError>({ queryKey: queryKeys.getFile(), queryFn: () => client.getFile().then((d) => d ?? null)`,
		`queryFn: () => client.getFound(), ...options`)
}
