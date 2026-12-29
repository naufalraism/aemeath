# Generating code

```bash
aemeath generate api Product            # CRUD handlers and their tests, registered in main.go
aemeath generate api Product --db       # the same, backed by the database
aemeath generate api Product --auth     # the same, only for logged-in users
aemeath generate job SendWelcome        # a background job and the job runner
aemeath generate model Product          # a GORM model
aemeath generate middleware Audit       # a middleware
aemeath generate test Product           # tests for handlers you already have
aemeath generate docker                 # Dockerfile, docker-compose.yml, .dockerignore
```

## Rules for every kind

- **Never overwrites.** If one of the files exists, nothing is written;
  `-f, --force` overwrites.
- **Needs a project.** In a folder without a `go.mod` nothing is written.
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
| `--database` | with `--db`: `sqlite`, `postgres` or `mysql` (default: what `main.go` already uses, else `sqlite`). Another one than `main.go` opens is refused: an app has one database |
| `--auth` | every route needs a login (`aemeath.RequireAuth()`), with a test that each one answers `401` without it |
| `--prefix` | URL prefix, for example `/api` |
| `--no-test` | skip the test file |
| `--no-wire` | do not edit `main.go` |

Without `--db` the handlers keep their data in memory, so they work at
once and are easy to replace.

In a `fullstack` project, always give `--prefix /api`: while developing,
the React app reaches only the paths that `web/vite.config.ts` forwards to
the Go server. The command says so when you forget it.

::: warning Without `--auth` anyone can use the routes
Whoever can reach the server can read, change and delete the data. That
is handy on your own computer and dangerous on the internet, so the
command says it each time.
:::

With `--auth`, `aemeath generate api Product` prints

<!-- aemeath-cli: out generate api Product --auth -->
```text
✨ handlers/product.go created
✨ handlers/product_test.go created
✨ main.go: registered handlers.ProductHandler(app)
🔒 /products answers 401 until a middleware calls c.MarkAuthenticated(): https://naufalraism.github.io/aemeath/guide/auth
```

Your own middleware checks the login and calls `c.MarkAuthenticated()`
(see [Authentication](../guide/auth.md)). `RequireAuth` lets every
logged-in user change every item; to keep people to their own, add
[a check of the owner](../guide/auth.md#who-may-see-which-row).

In a new `api` project, `aemeath generate api Product` prints

<!-- aemeath-cli: out generate api Product -->
```text
✨ handlers/product.go created
✨ handlers/product_test.go created
✨ main.go: registered handlers.ProductHandler(app)
⚠️  /products has no login check: anyone who can reach the server can read, change and delete its data.
     Before the app is public, add aemeath.RequireAuth() to its routes, or generate with --auth.
```

::: details handlers/product.go
<!-- aemeath-cli: file generate api Product: handlers/product.go -->
```go
package handlers

import (
	"sort"
	"sync"

	"github.com/naufalraism/aemeath"
)

// Product is the resource exposed by this API.
//
// The in-memory store below is a placeholder so the routes work out of the
// box. Replace it with your database.
type Product struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// ListProductIn pages through the list: ?limit= (1 to 100, default 50)
// and ?offset= (how many items to skip).
type ListProductIn struct {
	Limit  int `query:"limit" validate:"gte=0,lte=100"`
	Offset int `query:"offset" validate:"gte=0"`
}

// pageSize is the limit when the request gives none.
func (in ListProductIn) pageSize() int {
	if in.Limit == 0 {
		return 50
	}
	return in.Limit
}

// CreateProductIn is the request body of POST /products.
type CreateProductIn struct {
	Name string `json:"name" validate:"required,min=1,max=100"`
}

// ProductByIDIn selects one Product through the {id} path parameter.
type ProductByIDIn struct {
	ID int `path:"id"`
}

// UpdateProductIn is the request of PUT /products/{id}.
type UpdateProductIn struct {
	ID   int    `path:"id"`
	Name string `json:"name" validate:"required,min=1,max=100"`
}

type productStore struct {
	mu     sync.RWMutex
	nextID int
	items  map[int]Product
}

func newProductStore() *productStore {
	return &productStore{nextID: 1, items: map[int]Product{}}
}

// ProductHandler registers the CRUD routes for Product under /products.
//
// There is no login check yet: anyone who can reach the server can read, change
// and delete these items. Before the app is public, add aemeath.RequireAuth()
// to the routes below, or generate them with --auth.
func ProductHandler(app *aemeath.App) {
	store := newProductStore()
	group := app.Group("/products")

	// GET /products
	aemeath.GET(group, "/", func(c *aemeath.Ctx, in ListProductIn) ([]Product, error) {
		store.mu.RLock()
		defer store.mu.RUnlock()
		all := make([]Product, 0, len(store.items))
		for _, item := range store.items {
			all = append(all, item)
		}
		sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
		start := min(in.Offset, len(all))
		return all[start:min(start+in.pageSize(), len(all))], nil
	}, aemeath.Summary("List Product items"), aemeath.Tags("Product"))

	// POST /products
	aemeath.POST(group, "/", func(c *aemeath.Ctx, in CreateProductIn) (Product, error) {
		store.mu.Lock()
		defer store.mu.Unlock()
		item := Product{ID: store.nextID, Name: in.Name}
		store.items[item.ID] = item
		store.nextID++
		return item, nil
	}, aemeath.Summary("Create a Product"), aemeath.Tags("Product"), aemeath.Status(201))

	// GET /products/{id}
	aemeath.GET(group, "/{id}", func(c *aemeath.Ctx, in ProductByIDIn) (Product, error) {
		store.mu.RLock()
		defer store.mu.RUnlock()
		item, ok := store.items[in.ID]
		if !ok {
			return Product{}, aemeath.NotFound("Product not found")
		}
		return item, nil
	}, aemeath.Summary("Get a Product"), aemeath.Tags("Product"))

	// PUT /products/{id}
	aemeath.PUT(group, "/{id}", func(c *aemeath.Ctx, in UpdateProductIn) (Product, error) {
		store.mu.Lock()
		defer store.mu.Unlock()
		item, ok := store.items[in.ID]
		if !ok {
			return Product{}, aemeath.NotFound("Product not found")
		}
		item.Name = in.Name
		store.items[in.ID] = item
		return item, nil
	}, aemeath.Summary("Update a Product"), aemeath.Tags("Product"))

	// DELETE /products/{id}
	aemeath.DELETE(group, "/{id}", func(c *aemeath.Ctx, in ProductByIDIn) (struct{}, error) {
		store.mu.Lock()
		defer store.mu.Unlock()
		if _, ok := store.items[in.ID]; !ok {
			return struct{}{}, aemeath.NotFound("Product not found")
		}
		delete(store.items, in.ID)
		return struct{}{}, nil
	}, aemeath.Summary("Delete a Product"), aemeath.Tags("Product"), aemeath.Status(204))
}
```
:::

In a new `db` project, `aemeath generate api Product --db` prints

<!-- aemeath-cli: out generate api Product --db -->
```text
✨ handlers/product.go created
✨ handlers/product_test.go created
✨ models/product.go created
ℹ️  main.go already registers the database plugin
✨ main.go: registered handlers.ProductHandler(app)
⚠️  /products has no login check: anyone who can reach the server can read, change and delete its data.
     Before the app is public, add aemeath.RequireAuth() to its routes, or generate with --auth.
```

::: details handlers/product.go with --db
<!-- aemeath-cli: file generate api Product --db: handlers/product.go -->
```go
package handlers

import (
	"errors"

	"gorm.io/gorm"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/db"

	"my-app/models"
)

// ListProductIn pages through the list: ?limit= (1 to 100, default 50)
// and ?offset= (how many items to skip).
type ListProductIn struct {
	Limit  int `query:"limit" validate:"gte=0,lte=100"`
	Offset int `query:"offset" validate:"gte=0"`
}

// pageSize is the limit when the request gives none.
func (in ListProductIn) pageSize() int {
	if in.Limit == 0 {
		return 50
	}
	return in.Limit
}

// CreateProductIn is the request body of POST /products.
type CreateProductIn struct {
	Name string `json:"name" validate:"required,min=1,max=100"`
}

// ProductByIDIn selects one Product through the {id} path parameter.
type ProductByIDIn struct {
	ID int64 `path:"id"`
}

// UpdateProductIn is the request of PUT /products/{id}.
type UpdateProductIn struct {
	ID   int64  `path:"id"`
	Name string `json:"name" validate:"required,min=1,max=100"`
}

// ProductHandler registers the CRUD routes for Product under /products.
//
// It needs the database plugin to be registered first (sqlite.Open, postgres.Open or mysql.Open, then app.RegisterPlugin)
// and creates its own table when it is registered.
//
// There is no login check yet: anyone who can reach the server can read, change
// and delete these items. Before the app is public, add aemeath.RequireAuth()
// to the routes below, or generate them with --auth.
func ProductHandler(app *aemeath.App) {
	database, ok := aemeath.Lookup[*gorm.DB](app)
	if !ok {
		panic("handlers.ProductHandler: register the database plugin before the handlers (sqlite.Open and app.RegisterPlugin)")
	}
	if err := database.AutoMigrate(&models.Product{}); err != nil {
		panic("handlers.ProductHandler: migrating the Product table: " + err.Error())
	}
	group := app.Group("/products")

	// GET /products
	aemeath.GET(group, "/", func(c *aemeath.Ctx, in ListProductIn) ([]models.Product, error) {
		items := []models.Product{}
		if err := db.From(c).Order("id").Limit(in.pageSize()).Offset(in.Offset).Find(&items).Error; err != nil {
			return nil, err
		}
		return items, nil
	}, aemeath.Summary("List Product items"), aemeath.Tags("Product"))

	// POST /products
	aemeath.POST(group, "/", func(c *aemeath.Ctx, in CreateProductIn) (models.Product, error) {
		item := models.Product{Name: in.Name}
		if err := db.From(c).Create(&item).Error; err != nil {
			return models.Product{}, err
		}
		return item, nil
	}, aemeath.Summary("Create a Product"), aemeath.Tags("Product"), aemeath.Status(201))

	// GET /products/{id}
	aemeath.GET(group, "/{id}", func(c *aemeath.Ctx, in ProductByIDIn) (models.Product, error) {
		var item models.Product
		if err := db.From(c).First(&item, in.ID).Error; err != nil {
			return item, notFoundOrProduct(err)
		}
		return item, nil
	}, aemeath.Summary("Get a Product"), aemeath.Tags("Product"))

	// PUT /products/{id}
	aemeath.PUT(group, "/{id}", func(c *aemeath.Ctx, in UpdateProductIn) (models.Product, error) {
		// Not Save: it would insert the item again when somebody has just
		// deleted it. This changes nothing then, and First answers 404.
		var item models.Product
		if err := db.From(c).Model(&item).Where("id = ?", in.ID).Update("name", in.Name).Error; err != nil {
			return item, err
		}
		if err := db.From(c).First(&item, in.ID).Error; err != nil {
			return item, notFoundOrProduct(err)
		}
		return item, nil
	}, aemeath.Summary("Update a Product"), aemeath.Tags("Product"))

	// DELETE /products/{id}
	aemeath.DELETE(group, "/{id}", func(c *aemeath.Ctx, in ProductByIDIn) (struct{}, error) {
		result := db.From(c).Delete(&models.Product{}, in.ID)
		if result.Error != nil {
			return struct{}{}, result.Error
		}
		if result.RowsAffected == 0 {
			return struct{}{}, aemeath.NotFound("Product not found")
		}
		return struct{}{}, nil
	}, aemeath.Summary("Delete a Product"), aemeath.Tags("Product"), aemeath.Status(204))
}

// notFoundOrProduct turns "no such row" into a 404 and leaves any other error alone
// (it becomes a generic 500 that is only logged, never shown to the client).
func notFoundOrProduct(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return aemeath.NotFound("Product not found")
	}
	return err
}
```
:::

## `job`

Writes `jobs/<name>.go` with a job type, registers the job runner in
`main.go` and prints how to enqueue it from a handler. See
[Background jobs](../guide/jobs.md).

`aemeath generate job SendWelcome` prints

<!-- aemeath-cli: out generate job SendWelcome -->
```text
✨ jobs/sendwelcome.go created
✨ main.go: registered the job runner (aejobs.New)
👉 Enqueue it from a handler: aejobs.From(c).Enqueue(&jobs.SendWelcomeJob{})
```

and writes

<!-- aemeath-cli: file generate job SendWelcome: jobs/sendwelcome.go -->
```go
package jobs

import (
	"context"
	"log"
	"time"
)

// SendWelcomeJob is a background job. Its fields are the data the job needs.
type SendWelcomeJob struct {
	// TODO: add the fields the job needs.
	// Example: UserID int
	// Example: Email  string
}

// Run does the work. ctx is cancelled when the time limit below is over or the
// server is forced to stop, so pass it to database and HTTP calls and return
// when it is done. Returning an error makes the runner retry the job
// (3 attempts by default, with exponential backoff).
func (j *SendWelcomeJob) Run(ctx context.Context) error {
	log.Println("running job: SendWelcome")

	// TODO: implement the job here (send an email, resize an image, ...).
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	return nil
}

// Timeout is the time limit of one attempt. Without a limit, a job that hangs
// keeps its worker forever.
func (j *SendWelcomeJob) Timeout() time.Duration { return 5 * time.Minute }

// Enqueue it from a handler (the runner is registered in main.go):
//
//	import aejobs "github.com/naufalraism/aemeath/jobs"
//
//	if err := aejobs.From(c).Enqueue(&jobs.SendWelcomeJob{}); err != nil {
//		return err
//	}
//
// or run it on a schedule at startup:
//
//	runner, ok := aemeath.Lookup[*aejobs.Runner](app)
//	if !ok {
//		log.Fatal("register the job runner before this")
//	}
//	if err := runner.Every(time.Hour, &jobs.SendWelcomeJob{}); err != nil {
//		log.Fatal(err)
//	}
//
// The queue lives in memory: jobs that are queued when the process crashes are
// lost. For work that must never be lost, use a durable queue.
```

## `model`

Writes `models/<name>.go`, a GORM model that `generate api <Name> --db`
then uses.

`aemeath generate model Product` prints

<!-- aemeath-cli: out generate model Product -->
```text
✨ models/product.go created
👉 Run 'go mod tidy' to add gorm.io/gorm. aemeath generate api Product --db uses this model.
```

and writes

<!-- aemeath-cli: file generate model Product: models/product.go -->
```go
package models

import (
	"time"

	"gorm.io/gorm"
)

// Product is the database model (GORM) of the Product entity.
type Product struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	Name      string         `json:"name"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}
```

## `middleware`

Writes `middleware/<name>.go` and prints the `import` and `app.Use` lines
to add. See [Middleware & security](../guide/middleware.md#writing-your-own).

`aemeath generate middleware Audit` prints

<!-- aemeath-cli: out generate middleware Audit -->
```text
✨ middleware/audit.go created
👉 Use it in main.go (the order of middlewares matters, so this is not done for you):
     import "my-app/middleware"
     app.Use(middleware.AuditMiddleware())
```

and writes

<!-- aemeath-cli: file generate middleware Audit: middleware/audit.go -->
```go
package middleware

import (
	"github.com/naufalraism/aemeath"
)

// AuditMiddleware is a custom middleware.
func AuditMiddleware() aemeath.Middleware {
	return func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error {
			// TODO: add your logic before the handler runs.
			// Example: c.W.Header().Set("X-Custom", "value")

			return next(c)
		}
	}
}
```

## `test`

Writes the tests `generate api` would have written, for handlers you
already have. Use the same `--db`, `--auth` and `--prefix` you used for `api`. With
`--db`, the tests use SQLite in a temporary folder, or the database in
`TEST_DATABASE_URL` when it is set. See [Testing](../guide/testing.md).

After `aemeath generate api Product --no-test`, `aemeath generate test Product` prints

<!-- aemeath-cli: out generate test Product -->
```text
✨ handlers/product_test.go created
👉 It needs handlers/product.go (aemeath generate api Product). Run: go test ./...
```

## `docker`

Writes a multi-stage `Dockerfile` (a static binary built with
`CGO_ENABLED=0`, run as a non-root user on Alpine; with `web/`, the React
build too), a `docker-compose.yml` with the database of the project, and
`.dockerignore`. A SQLite project keeps its file in a volume
(`DATABASE_PATH=/app/data/app.db`), so it survives
`docker compose up --build`. See [Deploy & production](../guide/deploy.md).

In a new `api` project, `aemeath generate docker` prints

<!-- aemeath-cli: out generate docker -->
```text
✨ Dockerfile created
✨ docker-compose.yml created
✨ .dockerignore created
👉 Run: docker compose up --build
```

::: details Dockerfile
<!-- aemeath-cli: file generate docker: Dockerfile -->
```dockerfile
# syntax=docker/dockerfile:1

# Stage 1: build the Go server
FROM golang:1.27-alpine AS builder
WORKDIR /src

# Download dependencies first so Docker can cache this layer.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/app .

# Stage 2: run
FROM alpine:3
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S app && adduser -S -G app app
WORKDIR /app
COPY --from=builder /out/app .

# Do not run as root, but let that user write here and in data/, where
# docker-compose.yml mounts the volume that keeps a SQLite file.
RUN mkdir -p /app/data && chown -R app:app /app
USER app

# Adjust if your app listens on a different port (the PORT variable).
EXPOSE 3000
ENTRYPOINT ["./app"]
```
:::

::: details docker-compose.yml
<!-- aemeath-cli: file generate docker: docker-compose.yml -->
```yaml
services:
  app:
    build: .
    ports:
      - "3000:3000"
    environment:
      PORT: "3000"
    # Put secrets (JWT_SECRET, ...) in a .env file and uncomment:
    # env_file: .env
    restart: unless-stopped
    # "docker compose ps" shows the app as healthy once it can serve requests.
    healthcheck:
      test: ["CMD", "wget", "-q", "-O", "/dev/null", "http://127.0.0.1:3000/readyz"]
      interval: 10s
      timeout: 3s
      retries: 5
```
:::
