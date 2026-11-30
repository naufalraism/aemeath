# Generating code

```bash
aemeath generate api Product            # CRUD handlers and their tests, registered in main.go
aemeath generate api Product --db       # the same, backed by the database
aemeath generate job SendWelcome        # a background job and the job runner
aemeath generate model Product          # a GORM model
aemeath generate middleware Audit       # a middleware
aemeath generate test Product           # tests for handlers you already have
aemeath generate docker                 # Dockerfile, docker-compose.yml, .dockerignore
```

## Rules for every kind

- **Never overwrites.** If one of the files exists, nothing is written;
  `-f, --force` overwrites.
- **Edits `main.go` only safely**: at the `// aemeath:plugins` and
  `// aemeath:handlers` comments (or before `app.Listen`), only by
  inserting lines, and only when the file parses. Otherwise it leaves
  `main.go` alone and prints the lines to add. `--no-wire` skips the edit.
- **Checks the framework version** in `go.mod`: on a release too old for
  the generated code it writes nothing and prints the `go get` command
  (see [Upgrading the framework](./upgrade.md)).

## `api`

Writes `handlers/<name>.go` with five routes and `handlers/<name>_test.go`:

| Route | Answer |
| :--- | :--- |
| `GET /products` | the list, paged with `?limit=` (1 to 100, default 50) and `?offset=` |
| `POST /products` | `201` with the new item, or `422` |
| `GET /products/{id}` | the item, or `404` |
| `PUT /products/{id}` | the updated item, `404` or `422` |
| `DELETE /products/{id}` | `204`, or `404` |

| Flag | Meaning |
| :--- | :--- |
| `--db` | keep the data in the database with GORM: writes `models/<name>.go`, registers the database plugin, creates the table at startup |
| `--database` | with `--db`: `sqlite`, `postgres` or `mysql` (default: what `main.go` already uses, else `sqlite`) |
| `--prefix` | URL prefix, for example `/api` |
| `--no-test` | skip the test file |
| `--no-wire` | do not edit `main.go` |

Without `--db` the handlers keep their data in memory, so they work at
once and are easy to replace.

## `job`

Writes `jobs/<name>.go` with a job type, registers the job runner in
`main.go` and prints how to enqueue it from a handler. See
[Background jobs](../guide/jobs.md).

## `model`

Writes `models/<name>.go`, a GORM model that `generate api <Name> --db`
then uses.

## `middleware`

Writes `middleware/<name>.go` and prints the `import` and `app.Use` lines
to add. See [Middleware & security](../guide/middleware.md#writing-your-own).

## `test`

Writes the tests `generate api` would have written, for handlers you
already have. Use the same `--db` and `--prefix` you used for `api`. With
`--db`, the tests use SQLite in a temporary folder, or the database in
`TEST_DATABASE_URL` when it is set. See [Testing](../guide/testing.md).

## `docker`

Writes a multi-stage `Dockerfile` (a static binary built with
`CGO_ENABLED=0`, run as a non-root user on Alpine; with `web/`, the React
build too), a `docker-compose.yml` with the database of the project, and
`.dockerignore`. A SQLite project keeps its file in a volume
(`DATABASE_PATH=/app/data/app.db`), so it survives
`docker compose up --build`. See [Deploy & production](../guide/deploy.md).
