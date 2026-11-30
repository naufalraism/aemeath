---
title: Aemeath CLI
---
# Aemeath CLI

The command line companion of the framework: it creates projects,
generates code with its tests, writes the TypeScript client and runs a
development server that rebuilds on every change.

## Installation

```bash
go install github.com/naufalraism/aemeath-cli/cmd/aemeath@latest
aemeath --version
```

This installs a command named `aemeath`. Make sure `$(go env GOPATH)/bin`
is in your `PATH`. Without Go installed, download a binary for Windows,
macOS or Linux from the
[Releases page](https://github.com/naufalraism/aemeath-cli/releases).

## Commands

| Command | What it does | Page |
| :--- | :--- | :--- |
| `aemeath new <name>` | a new project from the `api`, `db` or `fullstack` template | [Creating a project](./new.md) |
| `aemeath generate <kind> <Name>` | CRUD handlers with tests, jobs, models, middleware, tests, Docker files | [Generating code](./generate.md) |
| `aemeath dev` | runs the server and rebuilds it when a Go file changes | [Development server & TypeScript](./dev.md) |
| `aemeath ts` | writes `client.ts`, `schemas.ts` and `hooks.ts` for the frontend | [Development server & TypeScript](./dev.md) |
| `aemeath completion <shell>` | tab completion for bash, zsh, fish or PowerShell | below |

A five-minute start:

```bash
aemeath new shop -t db          # SQLite and a Task resource with tests
cd shop
aemeath generate api Product --db
aemeath dev                     # http://localhost:3000/docs
```

## Help and tab completion

`aemeath help` lists every command, and `aemeath <command> --help` (also
`aemeath generate api --help`) shows its flags with examples.

```bash
aemeath completion powershell | Out-String | Invoke-Expression   # PowerShell, this session
source <(aemeath completion bash)                                 # bash, this session
```

`aemeath completion <shell> --help` shows how to load it in every new
shell.

## Versions

Each CLI release writes a framework version it was tested with into new
projects, and `generate` refuses projects on a framework too old for the
code it writes. See [Upgrading the framework](./upgrade.md).
