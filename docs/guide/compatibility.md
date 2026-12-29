# Compatibility promise

Aemeath numbers its releases like [semantic versioning](https://semver.org),
with one difference: from 1.0 on there is no major release. An API that
has been deprecated for at least a year may be removed in a minor
release instead, so the import path never needs a `/v2`. This page says
what an upgrade may and may not change in your application.

## Before 1.0 (now)

Every minor release (v0.28.0 → v0.29.0) may still change the API. Every
change that can break a program that compiled before is listed in the
CHANGELOG under **Breaking changes** or **Upgrading**, with what to do
instead, and `aemeath upgrade` shows those notes before it upgrades a
project.

## From 1.0 on

**There will be no v2.** Aemeath grows by adding, like Go itself, and the
import path stays `github.com/naufalraism/aemeath` for good.

| Release | May contain | Example |
| :--- | :--- | :--- |
| Patch (v1.2.0 → v1.2.1) | bug fixes, security fixes, documentation | a validation rule that accepted a value it should have refused |
| Minor (v1.2 → v1.3) | everything a patch may contain, new API, and the removal of API that has been deprecated for at least a year | a new function, option, middleware or package, a new field in a struct |

A program that compiles and works with v1.N keeps compiling and working
with every later 1.x release, as long as it does not use anything marked
deprecated.

## What the promise covers

- **The exported Go API** of `github.com/naufalraism/aemeath` and of its
  public packages (`db`, `cache`, `jwt`, `session`, `jobs`, `mailer`,
  `ws`, `aetest` and the others): names, signatures and documented behaviour.
- **The JSON your clients read**: the shape of error responses (`error`,
  `errors[].field`, `rule`, `param`, `message`) and the status codes the
  framework chooses itself (400, 401, 403, 404, 405, 409, 413, 415, 422,
  429, 499, 500, 503, 504).
- **The OpenAPI document and the generated TypeScript**: a type or
  function the generator writes today keeps its name and shape.
- **The interfaces you implement**: `session.Store`, `storage.Storage`,
  `jobs.Job` and `Plugin` get no new methods, so your own implementation
  keeps compiling. What a later release adds is an optional interface, as
  `session.Modifier` is today.
- **Struct tags**: `validate`, `query`, `path`, `header`, `form`, `json`,
  `maxsize`, `accept` and their rules keep their meaning.

## What it does not cover

- **New fields and headers.** A minor release may add a field to a JSON
  response or a struct, or a header to a response. Clients should ignore
  fields they do not know.
- **Message text.** The English text of `message` in errors and of log
  lines may be improved in any release. Match on `rule` and `param`, not
  on `message`.
- **Security fixes.** When the only safe fix changes behaviour, it ships
  in a patch release anyway, under **Security** in the CHANGELOG with what
  changed. A request that used to be accepted may then be refused.
- **Deprecated API**, which may be removed a year after it was deprecated
  (see below).
- **Types of other libraries.** `db.From(c)` is a `*gorm.DB`, `cache.From(c)`
  a go-redis client, `ws.Upgrade` returns a `*websocket.Conn` of
  coder/websocket, and `oauth2` and `oidc` use `golang.org/x/oauth2`. Their
  updates follow their own promises. When one of them makes a new major
  version, Aemeath keeps the package you use on the old one, and support for
  the new one comes as a new package next to it.
- **Packages under `internal/`**, and the code in `examples/`,
  `benchmarks/` and `website/`.
- **Performance.** Releases aim to be at least as fast, but speed and
  memory use are not part of the API.

## Deprecation and removal

When an API is replaced, the old one keeps working and is marked
`// Deprecated:` in its Go documentation, naming its replacement. The
CHANGELOG lists it under **Deprecated** with the date. Editors show
deprecated calls struck through, and `staticcheck` (or `golangci-lint`)
reports them (check SA1019).

A deprecated API is removed only after **at least a year**, in a minor
release, under **Breaking changes** in the CHANGELOG with what to use
instead; `aemeath upgrade` shows that note before it upgrades a project.
Most deprecated APIs are never removed: keeping a one-line wrapper around
the replacement costs nothing.

The one exception is security: when a vulnerability cannot be fixed any
other way, a 1.x release may change or remove an API at once, under
**Security** in the CHANGELOG with what to use instead.

## Go versions

Aemeath needs the Go version in the `go` line of its `go.mod` (now 1.27).
A minor release may raise it to a newer Go release, and says so in the
CHANGELOG under **Upgrading**; a patch release never does.

## The CLI

The CLI is versioned on its own. Each release names the framework version
`aemeath new` writes and the oldest one `aemeath generate` accepts (see
[Upgrading the framework](/cli/upgrade)). From framework 1.0 on, code that
`aemeath generate` writes for a 1.x project keeps compiling with
later 1.x framework releases under the same rules as your own code, and
the CLI never writes API that is already deprecated.
