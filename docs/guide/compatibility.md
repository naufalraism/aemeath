# Compatibility promise

Aemeath follows [semantic versioning](https://semver.org). This page says
what that means in practice: what an upgrade may and may not change in
your application.

## Before 1.0 (now)

Every minor release (v0.26.0 → v0.27.0) may still change the API. Every
change that can break a program that compiled before is listed in the
CHANGELOG under **Breaking changes**, with what to do instead, and
`aemeath upgrade` shows those notes before it upgrades a project.

## From 1.0 on

Within 1.x, a program that compiles and works with v1.N keeps compiling
and working with every later v1.x release.

| Release | May contain | Example |
| :--- | :--- | :--- |
| Patch (v1.2.0 → v1.2.1) | bug fixes, security fixes, documentation | a validation rule that accepted a value it should have refused |
| Minor (v1.2 → v1.3) | everything a patch may contain, plus new API | a new function, option, middleware or package, a new field in a struct |
| Major (v1 → v2) | changes to existing API | a function renamed or removed, a parameter added, a JSON field renamed |

A v2 would live at the import path `github.com/naufalraism/aemeath/v2`,
so a project upgrades when it chooses to, not by accident.

## What the promise covers

- **The exported Go API** of `github.com/naufalraism/aemeath` and of its
  public packages (`db`, `cache`, `jwt`, `session`, `jobs`, `mailer`,
  `ws`, `aetest` and the others): names, signatures and documented behaviour.
- **The JSON your clients read**: the shape of error responses (`error`,
  `errors[].field`, `rule`, `param`, `message`) and the status codes the
  framework chooses itself (400, 401, 403, 404, 405, 413, 415, 422, 429,
  500).
- **The OpenAPI document and the generated TypeScript**: a type or
  function the generator writes today keeps its name and shape.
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
- **Packages under `internal/`**, and the code in `examples/`,
  `benchmarks/` and `website/`.
- **Performance.** Releases aim to be at least as fast, but speed and
  memory use are not part of the API.

## Deprecation

An API that is replaced in 1.x is marked `// Deprecated:` in its Go
documentation, names its replacement, and is listed in the CHANGELOG. It
keeps working until v2.0, where it may be removed.

## Go versions

Aemeath needs the Go version in the `go` line of its `go.mod` (now 1.27).
A minor release may raise it to a newer Go release, and says so in the
CHANGELOG under **Upgrading**; a patch release never does.

## The CLI

The CLI is versioned on its own. Each release names the framework version
`aemeath new` writes and the oldest one `aemeath generate` accepts (see
[Upgrading the framework](/cli/upgrade)). From framework 1.0 on, code that
`aemeath generate` writes for a 1.x project keeps compiling with every
later 1.x framework release.
