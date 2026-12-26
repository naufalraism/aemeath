# Checking a project

Three commands look at a project and change nothing: `routes` lists its
API, `doctor` checks it, and `info` shows the versions for a bug report.

## `aemeath routes`

```bash
aemeath routes          # the table
aemeath routes --json   # the OpenAPI document
```

<!-- aemeath-cli: out routes -->
```text
METHOD  PATH         LOGIN  SUMMARY
GET     /users              List users
POST    /users              Create a user
GET     /users/{id}  yes    Get a user

3 routes, 1 requires login (RequireAuth).
```

It builds the project and asks it for its OpenAPI document, like
`aemeath ts` asks for the TypeScript (framework v0.25.0 or later). The
routes registered with `aemeath.GET`, `POST`, `PUT`, `PATCH`, `DELETE` or
`Route` are listed; routes registered with `app.Handle` (static files,
`/healthz`) are not in the document. `LOGIN` is `yes` for routes with
`aemeath.RequireAuth()`.

| Flag | Meaning |
| :--- | :--- |
| `--json` | print the OpenAPI document instead of the table |
| `--pkg <path>` | the package to build and run (default `.`) |

## `aemeath doctor`

```bash
aemeath doctor
aemeath doctor --online   # also looks up the newest framework and CLI
```

It starts with the facts of `aemeath info`, then checks, and for each
problem says what to do:

```text
✅ framework v0.29.0, the version this CLI is tested with
⚠️  .env lacks DATABASE_URL from .env.example
   👉 add them to .env (the app may use their defaults)
❌ .env is not in .gitignore: its secrets would be committed
   👉 add a line .env to .gitignore
```

| Check | Fails or warns when |
| :--- | :--- |
| Go | `go` is not in `PATH` |
| framework | the version in `go.mod` is older than `generate` accepts, older than the CLI is tested with, or newer than it knows |
| `go.mod` | `go mod tidy` would change it (checked without the network) |
| `.env` | it is missing next to `.env.example`, lacks some of its variables, cannot be read, or holds a secret (`SECRET`, `KEY`, `PASSWORD`, `TOKEN`) shorter than 32 characters |
| git | `.env` is not ignored, so its secrets would be committed |
| port | the port the server would use is taken: `PORT` from your terminal, else from `.env`, else the default in `main.go` |
| `main.go` | the `// aemeath:plugins` or `// aemeath:handlers` marker that `generate` uses is gone |
| `Dockerfile` | its `golang` image is older than the `go` line in `go.mod` |
| database | the PostgreSQL or MySQL server in `DATABASE_URL` does not answer within 3 seconds |
| frontend (`web/`) | Node or npm is missing, packages are not installed, or `web/src/api` no longer matches the Go routes |

Without `--online` it uses no internet. A value from `.env` is never
printed. The exit status is 1 when a check fails (❌), so it can run in
CI.

## `aemeath info`

```bash
aemeath info
```

```text
Aemeath CLI    v0.12.0
  tested with  framework v0.29.0 (accepts v0.19.0 and later)
Go             go1.27.4 windows/amd64
Project        shop
  framework    v0.29.0
  template     fullstack (sqlite), guessed from the files
  TypeScript   web/src/api (client.ts, schemas.ts, hooks.ts)
Node / npm     v22.11.0 / 10.9.0
```

Facts only: nothing is checked, changed or fetched. Paste it into a bug
report. `aemeath version` (also `--version` and `-v`) prints the CLI
version alone.
