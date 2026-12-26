# Contributing to Aemeath

Thanks for helping! This guide keeps changes easy to review.

## Setup

```bash
git clone https://github.com/naufalraism/aemeath
cd aemeath
go test -race ./...
```

You need the Go version in `go.mod`. To check the generated TypeScript you also need Node 22 (see "Changing a generator").

## Ground rules

- **The core package (`github.com/naufalraism/aemeath`) must not import third-party modules.** A feature that needs one belongs in its own sub-package (like `jwt`, `db`, `cache`).
- Every behavior change comes with a test. A bug fix comes with a test that fails without the fix.
- Run `gofmt -l .` (it must print nothing), `go vet ./...`, `go test -race ./...` and [golangci-lint](https://golangci-lint.run) (`golangci-lint run`). CI also runs `govulncheck ./...`, fuzzing, the PostgreSQL and MySQL tests, and the tests of the load tool (`cd benchmarks && go test ./load`).
- Add an entry under **Unreleased** in `CHANGELOG.md`, and mark breaking changes clearly.
- `benchmarks/` is a separate module that uses this one through a `replace`. When a dependency update changes a module both share (often `golang.org/x/sys`), the **Benchmarks module** check fails on `go mod tidy -diff`: run `cd benchmarks && go mod tidy` and commit the result to the same branch (Dependabot's too).
- Keep comments, messages and docs in English.
- Misusing the API (an invalid `validate` rule, a `required` scalar without a pointer) should `panic` at startup with a clear message, never fail silently at runtime.

## Red, then green

A test that has never failed proves nothing: it may not reach the code it is meant to check. So every fix and every new rule is shown both ways:

1. **Red.** Write the test first and run it against the code as it is. It must fail, and for the reason you expect (read the message).
2. **Green.** Make the change. The test passes, and so does everything else.
3. **Break it on purpose** (a mutation). Undo one part of your change at a time, or turn a condition around, and run the test again: it must fail each time. A test that still passes is too weak; make it stricter. A mutation that does not compile proves nothing, so write it in a form that does.

Mention in the pull request what the test said when it was red, and which mutations you tried.

## Where things live

| Path | What |
| :--- | :--- |
| `route.go`, `validate.go`, `fields.go` | typed routes, input binding, the validation engine |
| `openapi.go`, `typescript.go`, `zod.go` | the generators; they must stay in agreement with the server's rules |
| `ops.go`, `middleware.go`, `cors.go`, `ratelimit.go`, ... | middleware and operations |
| `jwt/`, `session/`, `csrf/`, `oidc/`, `oauth2/` | authentication, one package each |
| `db/` (`db/sqlite`, `db/postgres`, `db/mysql`), `cache/`, `mailer/`, `storage/` | data plugins |
| `metrics/`, `tracing/`, `jobs/`, `ws/` | operations and realtime |
| `aetest/` | in-process test client |
| `internal/docclaims` | tests for what the README and the docs claim, and a build of every Go example in them |
| `internal/depcheck` | which packages may depend on what |
| `internal/hostile`, `internal/securityaudit*`, `internal/pentest`, `internal/streamtest` | the server under attack, slow clients, streams; `internal/pentest` keeps the v0.23.0 penetration test (set `AEMEATH_TEST_POSTGRES_DSN` for its PostgreSQL case), and `go run ./internal/soak -duration 90m` runs a long mixed load and checks the heap and goroutines stay flat |
| `examples/` | runnable programs; `examples/tscheck` checks the generated TypeScript |
| `benchmarks/` | comparison with other frameworks (separate module) |
| `docs/` | the documentation site (VitePress) |

## Changing a generator

The generated TypeScript must compile under `tsc --strict`, and the generated Zod schemas must accept and reject exactly what the server does. When you change `typescript.go` or `zod.go`, run the server of a small example, fetch `/client.ts`, `/schemas.ts` and `/hooks.ts`, and type-check them. CI does exactly that in the "TypeScript generators" job, which you can run locally:

```bash
go run ./examples/tscheck -write examples/tscheck/generated
cd examples/tscheck && npm install && npm run typecheck
go run . &        # then, from examples/tscheck: npm run verify
bash random/run.sh 7 200 60   # random types: seed, types, values per type
```

The generated `client.ts`, `schemas.ts`, `hooks.ts` and `openapi.json` of that example are also kept in `examples/tscheck/testdata/golden`, and `go test ./...` fails when they change. After an intended change, regenerate them and commit them with the change, so the review shows what users' frontends will receive:

```bash
go test ./examples/tscheck -update
```

Every exported name (functions and methods with their signatures, types, fields, constants, variables) is listed in `testdata/api.txt`, and `go test .` fails when the list changes. After v1.0 an exported name cannot change without a v2, so a change to it must be on purpose: update the list and commit it with the change, so the review shows it.

```bash
go test -run TestPublicAPI -update-api .
```

## Pull requests

1. Open an issue first for anything larger than a bug fix, so we can agree on the design.
2. Keep a pull request to one change.
3. Fill in the template, including the checklist.

## Security

Do not report vulnerabilities in public issues; see [SECURITY.md](SECURITY.md).

## Code of conduct

Everyone taking part is expected to follow the [code of conduct](CODE_OF_CONDUCT.md).
