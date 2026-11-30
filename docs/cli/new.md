# Creating a project

```bash
aemeath new my-app                              # a minimal API
aemeath new my-app --template db                # + SQLite and a Task CRUD resource
aemeath new my-app -t db --database postgres    # or mysql
aemeath new my-app --template fullstack         # + a React + TypeScript app in web/
```

`new` writes the files, runs `go mod tidy`, and prints the next steps.

## Templates

| Template | What you get |
| :--- | :--- |
| `api` (default) | `main.go` with a hello route, OpenAPI docs at `/docs`, health checks and graceful shutdown, plus `main_test.go` |
| `db` | the `api` template plus a database, a `Task` model in `models/` and CRUD handlers with tests in `handlers/` |
| `fullstack` | the `db` template plus a Vite + React + TypeScript app in `web/`, already using the generated client, Zod schemas and React Query hooks in `web/src/api` |

A `db` project looks like this:

```text
my-app/
├── main.go            # app setup; generate adds lines at "// aemeath:plugins" and "// aemeath:handlers"
├── main_test.go
├── handlers/
│   ├── task.go        # list, create, get, update, delete
│   └── task_test.go
├── models/
│   └── task.go
├── .env.example       # copy to .env for development
├── .gitignore
├── README.md
└── go.mod
```

## Databases

`--database` picks the database of the `db` and `fullstack` templates:

| Value | Connection | Local server |
| :--- | :--- | :--- |
| `sqlite` (default) | the file in `DATABASE_PATH` (default `app.db`) | none needed; pure Go, no cgo |
| `postgres` | `DATABASE_URL` | `aemeath generate docker`, then `docker compose up` starts PostgreSQL 16 |
| `mysql` | `DATABASE_URL` | `docker compose up` starts MySQL 8 |

`.env.example` lists the variables; copy it to `.env`, which `aemeath dev`
reads and git ignores.

## Flags

| Flag | Meaning |
| :--- | :--- |
| `-t, --template` | `api`, `db` or `fullstack` (default `api`) |
| `--database` | `sqlite`, `postgres` or `mysql` (default `sqlite`) |
| `--module` | the Go module path, for example `github.com/you/my-app` (default: the project name) |
| `--no-tidy` | skip `go mod tidy`, for example offline |
| `--replace` | use a local checkout of the framework instead of the published module (for framework development) |

## What is not turned on

CORS is off: no generated project needs it, because the `fullstack` dev
server proxies `/api` to the Go server. `main.go` shows how to allow one
origin if a frontend elsewhere calls the API (see
[Middleware & security](../guide/middleware.md#cors)).
