# TypeScript client, Zod schemas and React hooks

```go
app.EnableClient()                   // serves /client.ts, /schemas.ts, /hooks.ts
app.WriteTypeScript("web/src/api")   // or write the files to disk
```

`admin.EnableClient()` on a group serves the same files under the group's prefix, behind its middlewares (see [API docs in production](./auth.md#api-docs-in-production)).

## Which file for which frontend

| File | Imports | Works with |
| :--- | :--- | :--- |
| `client.ts` | nothing (the platform's `fetch`) | any TypeScript or JavaScript code: React, Vue, Svelte, Angular, Solid, plain JS, Node 18+, Deno, Bun, React Native |
| `schemas.ts` | `zod` 4.5 or later | the same; any form library that takes a Zod schema |
| `hooks.ts` | `@tanstack/react-query` | React and React Native only |

So with Vue or Svelte, use `client.ts` (and `schemas.ts` for forms) and leave `hooks.ts` out.

For a client in another language (a Flutter, Kotlin or Swift app, another backend), generate it from `/openapi.json` with [OpenAPI Generator](https://openapi-generator.tech), which reads OpenAPI 3.0.3:

```bash
npx @openapitools/openapi-generator-cli generate -i http://localhost:3000/openapi.json -g dart-dio -o client   # Flutter
# -g kotlin (Android), -g swift5 (iOS), and many more
```

## With the CLI

```bash
aemeath ts --out web/src/api        # build, write the three files, exit
aemeath dev --ts-out web/src/api    # hot reload that also rewrites them after every successful build
```

The CLI builds your program and runs it with `AEMEATH_TS_OUT=<dir>`. `app.Listen` notices the variable, writes the files and returns without starting the server, so `main.go` needs no change. Code that runs before `Listen` does run, but the database plugin notices the variable too: `sqlite.Open`, `postgres.Open` and `mysql.Open` then put GORM in dry-run mode without connecting, so no database server is needed, your SQLite file is not touched and no migration runs. For other startup work that talks to the outside world, check `aemeath.GeneratingTypeScript()` and skip it. When the CLI also sets `AEMEATH_OPENAPI_OUT=<file>`, `Listen` writes the OpenAPI document there too; `aemeath dev` compares it between builds and `aemeath routes` lists it. Unchanged files are not rewritten, so Vite and webpack do not reload for nothing. If a build fails, `dev` keeps the previous files and the previous server.

Do not write `log.Fatal(app.Listen(...))`: when `Listen` returns `nil`, `log.Fatal(nil)` exits with status 1. Use `if err := app.Listen(addr); err != nil { log.Fatal(err) }`.

## client.ts

```ts
import { createClient, ApiError } from "./client";
const api = createClient({ baseUrl: "http://localhost:3000" });

try {
  await api.postUsers({ body: { name: "Ana", email: "ana@example.com" } });
} catch (e) {
  if (e instanceof ApiError && e.status === 422) console.log(e.errors); // [{ field, rule, message }]
}
```

## schemas.ts (needs `zod` 4.5 or later)

Older versions count an emoji as two characters, so `max=5` refuses four of them while the server accepts five.

One schema per type, plus one per operation input: `postUsersBodySchema`, `getUsersQuerySchema`, `getUsersByIdPathSchema`, `...HeadersSchema`.

```ts
const result = postUsersBodySchema.safeParse(formValues);
```

## hooks.ts (needs `@tanstack/react-query` v5)

```ts
const { useGetUsers, usePostUsers } = createHooks(api);

const users = useGetUsers({ query: { limit: 20 } });   // useQuery
const create = usePostUsers();                         // useMutation
create.mutate({ body: { name: "Ana", email: "ana@example.com" } });
```

`queryKeys` gives the cache key of every query hook, so you never write one by hand:

```ts
import { createHooks, queryKeys } from "./api/hooks";

const create = usePostUsers({
  onSuccess: () => queryClient.invalidateQueries({ queryKey: queryKeys.getUsers() }), // every input of getUsers
});
queryClient.setQueryData(queryKeys.getUsersById({ path: { id: 7 } }), user);
```

## Typing rules

- **Input**: a field is optional unless it has `validate:"required"` (or is a non-pointer struct containing a required field). An optional field of a JSON body also accepts `null` (`note?: string | null`), because the server reads `null` as "not sent", unless the handler asks [`c.Sent`](./routing.md#changing-some-fields-patch).
- A path parameter that is missing, empty, `.` or `..` is refused with an `ApiError` of status `0` before anything is sent: browsers resolve those, so `/users/../avatar` would call `/avatar`, another route.
- `{path...}` takes the rest of the address, which may be empty: `getFilesByRest({ path: { rest: "" } })` calls `/files/`.
- An optional `query`, `header` or `form` text may be `""`, which the server reads as "not sent": an HTML form submits its empty inputs.
- **Output**: a field is required unless it has `json:",omitempty"`.
- A handler that returns a pointer (`*User`) can answer `null`, so the call gives `User | null`. Return `User` when there is always one.
- A route that answers without a body (status `204`, `HEAD`) gives `void`; its query hook gives `null`.
- A route that writes its own answer (output type `aemeath.Handled`) gives `unknown`: JSON as its value, other text as a string (a CSV), anything else as a `Blob` (a PDF, an image). Check it before use: `if (file instanceof Blob) ...`.
- `unknown` also stands for a type with its own `MarshalJSON`, `json.RawMessage`, and a list or map of itself (`type Menu map[string]Menu`).
- A list or map without a value is `[]` or `{}` in a response, never `null`, so its type is plain `T[]` and `.map` always works. (`encoding/json` writes `null` for a nil slice; Aemeath does not, at any depth. A type with its own `MarshalJSON` decides for itself.) A nil pointer is `null`: `T | null`.
- `oneof` becomes a literal union (`"admin" | "user"`) of the values that also pass the field's other rules: `oneof=a bbbbbb,max=5` gives `"a"`.
- Cookie parameters are not part of the browser client.

## Large integers

A JavaScript number is exact only up to 2^53 (about 9 × 10^15). An `int64` or `uint64` above that, such as a snowflake id, silently changes in the browser. The generated types carry a note on such fields.

On a 64-bit server `int` and `uint` are 64 bits too, and the same limit applies, but they get no note: they usually hold counts, prices and auto-increment ids, which never come near 2^53, and a note on every `int` would soon be ignored. Declare a field `int64` or `uint64` when its values can be that large, so the note shows where it matters. On a 32-bit server (`GOARCH=arm` or `386`) they hold up to 2147483647; the generated code does not say so, and the server answers `400` to a larger one. Use `int64` there.

If a field can hold values that large, send it as a string:

```go
type Order struct {
	ID uint64 `json:"id,string"`
}
```

The client, the Zod schemas and OpenAPI then type it as a string.
