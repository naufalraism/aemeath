# Upgrading the framework

The CLI and the framework are released separately. Each CLI release
knows two framework versions:

| | CLI v0.13.0 | What it decides |
| :--- | :--- | :--- |
| Written by `aemeath new` | v0.30.0 | the version a new project starts on |
| Oldest accepted by `aemeath generate` | v0.19.0 | older projects get the `go get` command instead of code that would not compile |

## Upgrade a project

```bash
aemeath upgrade           # shows; changes nothing (--check is the same)
aemeath upgrade --apply   # upgrades
```

Without `--apply` it asks the Go module proxy for the newest framework
and CLI (as `go get` does, so `GOPROXY` applies) and shows the
"Breaking changes", "Security", "Upgrading" and "Deprecated" notes of the
framework releases between your version and the one `--apply` would install:

```text
Framework  v0.22.0 in this project; newest v0.30.0; this CLI is tested with v0.30.0
CLI        v0.13.0; newest v0.13.0

Read before upgrading from v0.22.0 to v0.30.0 (from the framework's CHANGELOG):

## v0.24.0: Breaking changes
- **The `GroupGET` family is removed** ...

## v0.23.0: Security
- **Made-up HTTP methods no longer name tracing spans.** ...

Run 'aemeath upgrade --apply' to upgrade the framework to v0.30.0.
```

`--apply` installs the version the CLI is tested with (`--to vX.Y.Z` for
another; it never downgrades), then runs `go mod tidy`, builds, rewrites
`web/src/api` when the project has it, and runs the tests. Commit first:
git is the undo. A framework replaced by a local checkout in `go.mod` is
left alone.

The same by hand:

```bash
go get github.com/naufalraism/aemeath@latest
go mod tidy
go test ./...
```

Read the [CHANGELOG](https://github.com/naufalraism/aemeath/blob/main/CHANGELOG.md)
for the releases in between: before v1.0 a minor release (v0.24.0) may
change or remove an API, and its "Breaking changes" section has a
migration table. The
[README](https://github.com/naufalraism/aemeath#-upgrading-from-the-first-versions)
collects the older ones.

## Upgrade the CLI

```bash
go install github.com/naufalraism/aemeath-cli/cmd/aemeath@latest
aemeath version
```

A newer CLI keeps working with projects that are on any framework
version it accepts; you do not have to upgrade both at once.
