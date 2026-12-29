# Development server & TypeScript

## `aemeath dev`

```bash
aemeath dev                              # run the server, rebuild on every change
aemeath dev --ts-out web/src/api         # also rewrite the TypeScript files after each build
aemeath dev --ts-out web/src/api --no-zod  # the same without schemas.ts
```

`dev` builds the program, runs it, and rebuilds and restarts it when a
Go file changes. A build error is printed and the last good server keeps
running.

Files that Go puts into the program with `//go:embed` (templates, SQL) are
not watched: save a Go file after changing one.

| Flag | Meaning |
| :--- | :--- |
| `--ts-out <dir>` | after every successful build, rewrite `client.ts`, `schemas.ts` and `hooks.ts` in `<dir>` |
| `--pkg <path>` | the package to build and run (default `.`), for example `./cmd/server` |
| `--delay <d>` | wait this long after the last change before rebuilding (default `300ms`) |
| `--no-zod` | with `--ts-out`: leave `schemas.ts` out (a frontend without the `zod` package) |
| `--no-summary` | do not print what changed in the API |

### What changed in the API

After each rebuild `dev` compares the app's OpenAPI document with the
previous build's and prints what changed, most serious first. Nothing is
printed when the API did not change.

<!-- aemeath-cli: out dev summary -->
```text
📋 API changes since the last build:
   🔓 POST /users: no longer requires login (RequireAuth was removed)
   ❌ POST /users: new required request field "phone": requests without it get 422
   ➕ GET /stats: new endpoint
   (1 security, 1 breaking, 1 new or relaxed)
```

| Mark | Meaning |
| :--- | :--- |
| 🔓 | security: a route no longer requires login |
| ❌ | breaking: requests that worked now fail (a new required field, a stricter rule, a changed type), or clients get something they do not expect (a removed field or endpoint, a field that may now be null) |
| ⚠️ | to check: a request field the server now ignores, an optional response field removed, an enum value a client may not know |
| ➕ | new or relaxed: a new endpoint or optional field, a looser rule |

It needs framework v0.25.0 or later, which writes the document for the
CLI (`AEMEATH_OPENAPI_OUT`); with an older one `dev` says so once. Only
routes with `RequireAuth` are known to require login: a group behind
`jwt.Middleware` without `RequireAuth`, or a session check inside a
handler, does not show in the document.

## `aemeath ts`

```bash
aemeath ts --out web/src/api
```

Builds the program and asks it to write the three files (it does not
serve; see `aemeath.GeneratingTypeScript`). Only the files whose content
changed are copied to `--out`, so a bundler watching that folder does not
reload for nothing.

| Flag | Meaning |
| :--- | :--- |
| `-o, --out <dir>` | where the files go (default `api-client`) |
| `--pkg <path>` | the package to build and run (default `.`) |
| `--no-zod` | leave `schemas.ts` out: `client.ts` needs nothing, `hooks.ts` needs React Query |

What the files contain and how to use them: [TypeScript, Zod & hooks](../guide/typescript.md).

## `.env`

`dev` and `ts` read `.env` in the project folder (copy `.env.example`)
and pass its variables to the program. A variable already set in your
shell wins, and editing `.env` restarts the server. `.env` is in
`.gitignore`; never commit it. In production, set the variables on your
platform instead.
