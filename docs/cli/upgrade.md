# Upgrading the framework

The CLI and the framework are released separately. Each CLI release
knows two framework versions:

| | CLI v0.7.2 | What it decides |
| :--- | :--- | :--- |
| Written by `aemeath new` | v0.24.0 | the version a new project starts on |
| Oldest accepted by `aemeath generate` | v0.19.0 | older projects get the `go get` command instead of code that would not compile |

## Upgrade a project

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
aemeath --version
```

A newer CLI keeps working with projects that are on any framework
version it accepts; you do not have to upgrade both at once.
