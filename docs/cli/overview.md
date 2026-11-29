---
title: Aemeath CLI
---
# Aemeath CLI

The official command line interface: it creates projects, generates code and runs a hot-reload development server.

## Installation

```bash
go install github.com/naufalraism/aemeath-cli/cmd/aemeath@latest
```

This installs a command named `aemeath`. Make sure `$(go env GOPATH)/bin` is in your `PATH`. Without Go installed, download a binary for Windows, macOS or Linux from the [Releases page](https://github.com/naufalraism/aemeath-cli/releases).

## Commands

### `aemeath new`

```bash
aemeath new my-app                       # a minimal API
aemeath new my-app --template db         # + SQLite and a Task CRUD resource
aemeath new my-app -t db --database postgres   # or mysql; docker compose starts the server
aemeath new my-app --template fullstack  # + a React + TypeScript app in web/
```

The fullstack template generates the typed client, the Zod schemas and the React Query hooks into `web/src/api`, so `npm run dev` works right away.

The new project's `go.mod` requires the framework release the CLI was tested with (v0.19.0 for CLI v0.7.1) instead of the newest one; upgrade later with `go get github.com/naufalraism/aemeath@latest`. CORS is not enabled: no generated project needs it, and `main.go` shows how to allow one origin if a frontend elsewhere calls the API.

### `aemeath generate`

```bash
aemeath generate api Product            # CRUD handlers + tests, registered in main.go
aemeath generate api Product --db       # backed by GORM (the database main.go already uses)
aemeath generate api Product --prefix /api
aemeath generate job SendEmail          # a background job; registers the job runner
aemeath generate model|middleware|test|docker
```

`generate` registers what it creates in `main.go` right after the `// aemeath:plugins` and `// aemeath:handlers` comments. It edits `main.go` only when it parses and only by inserting lines, and otherwise leaves it alone and prints what to add. It never overwrites a file without `--force`, and it writes nothing at all if one of the files already exists.

It also checks the framework version in `go.mod`: on a release older than the one the CLI was tested with, it writes nothing and prints the `go get` command to run. The list route of `generate api` is paged: `?limit=` (1 to 100, default 50) and `?offset=`.

`generate docker` writes a `Dockerfile`, `docker-compose.yml` and `.dockerignore`. A SQLite project keeps its file in a volume (`DATABASE_PATH=/app/data/app.db`), so it survives `docker compose up --build`.

### `aemeath ts`

```bash
aemeath ts --out web/src/api
```

It builds the program and runs it so it writes the three files into an empty folder; only the files whose content changed are copied to `--out`.

### `aemeath dev`

```bash
aemeath dev                              # hot reload
aemeath dev --ts-out web/src/api         # also rewrites the TypeScript files after every successful build
```

`dev` and `ts` read `.env` in the project folder (copy `.env.example`) and pass its variables to the program; a variable already set in your shell wins, and editing `.env` restarts the server. In production, set the variables on your platform.
