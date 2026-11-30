# Development server & TypeScript

## `aemeath dev`

```bash
aemeath dev                              # run the server, rebuild on every change
aemeath dev --ts-out web/src/api         # also rewrite the TypeScript files after each build
```

`dev` builds the program, runs it, and rebuilds and restarts it when a
Go file changes. A build error is printed and the last good server keeps
running.

| Flag | Meaning |
| :--- | :--- |
| `--ts-out <dir>` | after every successful build, rewrite `client.ts`, `schemas.ts` and `hooks.ts` in `<dir>` |
| `--pkg <path>` | the package to build and run (default `.`), for example `./cmd/server` |
| `--delay <d>` | wait this long after the last change before rebuilding (default `300ms`) |

## `aemeath ts`

```bash
aemeath ts --out web/src/api
```

Builds the program and asks it to write the three files (it does not
serve; see `aemeath.GeneratingTypeScript`). Only the files whose content
changed are copied to `--out`, so a bundler watching that folder does not
reload for nothing.

| Flag | Meaning |
| :--- | :--- |
| `-o, --out <dir>` | where the files go (default `api-client`) |
| `--pkg <path>` | the package to build and run (default `.`) |

What the files contain and how to use them: [TypeScript, Zod & hooks](../guide/typescript.md).

## `.env`

`dev` and `ts` read `.env` in the project folder (copy `.env.example`)
and pass its variables to the program. A variable already set in your
shell wins, and editing `.env` restarts the server. `.env` is in
`.gitignore`; never commit it. In production, set the variables on your
platform instead.
