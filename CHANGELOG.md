# Changelog

All notable changes to this project are documented here.

## [0.38.0] - 2026-12-30

Upgrading from v0.37.0 needs no change in your code. **Upgrade if your app takes uploads, or has handlers that can work for more than 15 seconds.**

### Security

- **A type that holds itself through a struct without a name no longer ends the program.** With `type Tree []struct { Name string; Children Tree }` in a route, or `type Node *struct { Next Node }`, the first request for `/openapi.json`, `client.ts` or `schemas.ts` ran out of stack, which Go cannot recover from: the whole server was gone. A struct with a name that holds itself was always fine.
- **The PostgreSQL driver `pgx` is 5.14.0** (was 5.13.0). It fixes three security issues; the first can matter to you: with `sslmode=verify-ca` and no root certificate it accepted the certificate of another server. The driver no longer supports PostgreSQL 14.

### Fixed

- **An upload over a slow connection gets its answer.** The write timeout of 15 seconds ran from the moment the headers of a request had arrived, so the time to receive the body and the work of the handler were in it. An upload that took 16 seconds was stored and logged as `200`, and the client saw a broken connection; people sent it again, and had it twice. The same happened to every handler that works longer than that, and `aemeath.Timeout(30 * time.Second)` never got to send its `504`. The timeout now counts only while the client does not read. A long download or export is no longer cut off after 15 seconds either.
- **`MaxBodySize` on a group replaces that of the app.** With `app.Use(aemeath.MaxBodySize(2 << 20))`, as the README has it, a larger one on an upload group did nothing.
- **`MaxBodySize` on a group also raises the limit of a typed upload.** A route with a `form` file was refused at 32 MiB (`SetMaxMultipartBytes`), whatever the group and `maxsize` said. A smaller or a negative value changes nothing here, and JSON keeps `SetMaxBodyBytes`.
- **The typed Go client does not send a parameter that has no text.** When `MarshalText` failed, for an invalid id for example, it sent what a log prints, such as `/items/{bad}`, and the server answered for that. It is an error now, as it is for a field of the body.
- **A `nil` that a handler returns as `any` is `null`**, and so is `c.JSON(200, nil)`. The answer said `application/json` and had no body, which `fetch(...).json()` and other readers refuse. A nil pointer was always `null`.
- **A list type with its own `UnmarshalText` works in a query and a form.** For `type IDs []int` that reads `?ids=1,2,3`, every request was a `400`, because the values were read one by one into the list. Several values (`?ids=1&ids=2`) are still read one by one.
- **The generated code knows that a type can be read as text and written as something else.** With only one of `MarshalText` and `UnmarshalText`, `schemas.ts` refused what the server takes.
- **`max`, `min` and `len` on a list of files, and `description` on a file**, are in OpenAPI, `client.ts` and `schemas.ts`. The server always applied them.
- **An optional query or form field with `json:",string"`** may be empty in the Zod schema, as it may on the server, and may no longer be the text `null`, which the server refuses.
- **`client.ts` describes types nested deeper than eight levels** instead of giving up with `unknown`, has the right type for a named pointer with `json:",string"`, and writes no interface that only a `json:"-"` field uses. Where such an interface was the reason for two names (`TaskIn` and `TaskOut`), there is now one (`Task`).
- **The typed Go client sends a body field whose JSON name is the Go name of a path field.** It was left out without a word.
- **`accept:"*/*"` accepts files.** It refused every one.
- **The `example` in OpenAPI is of the type the field has there** when a type has only one of `MarshalText` and `UnmarshalText`: a request could show `"red"` for a number.
- **`RateLimiter` never sends a negative `Retry-After` on a 32-bit system either.** The tests run on 32 bits too.

### Changed

- The code is 300 lines shorter: checks and branches that could never make a difference are gone. Nothing you can see changes with them.

### Docs

- The README said that the answer of a handler which ignores `Timeout` is thrown away. It is sent.
- `examples/basic` takes the 10 MB its upload route promises; it refused more than 2.
- The CLI pages describe CLI v0.21.0, which starts new projects on v0.38.0.

## [0.37.0] - 2026-12-28

Everything was attacked once more before 1.0. Upgrading from v0.36.0 needs no change in your code. **Upgrade if a route takes a list as its whole body, or if you use sessions**, above all if you keep roles or rights in them.

### Security

- **The `validate` rules of the items count when a whole JSON body is a list or a map.** A route with the input `[]CreateUser` or `map[string]CreateUser` accepted anything that decoded: `required`, `max` and all other rules were skipped, without a word. They answer `422` now, with names such as `[2].name`, and a rule that makes no sense stops the program at startup. **If you have such a route, check what it has stored.** A list inside a struct was always checked.
- **`null` as an item of a list or map of pointers is checked like `{}`.** With the input field `Items []*Item`, `{"items":[null]}` passed although `Item` has required fields, and a handler that read `in.Items[0].Name` panicked. The generated client and schemas never allowed it. Numbers and texts (`[]*float64`) may still be `null`.
- **What a request deletes from a session stays deleted.** When other requests of the same session finished in the same moment (polling, several tabs, `Sliding`), a role or a value that one of them had just taken away could come back, or a value just set could be lost. `Session.Destroy` was not affected. `MemoryStore` and the Redis store now take the changes of a request in one step, and `Renew`, `Login` and `LogoutOthers` carry over what is stored at that moment, not what the request had loaded.
- **A small JSON body can no longer take gigabytes.** `[{},{},...]` for a list of large structs took 380 MB for 1 MB sent, before a rule such as `max=100` could refuse it. Bodies that can grow that much are now decoded a few at a time. None is refused, and others do not wait.
- **A text that `max` or `len` refuses is no longer matched against its pattern.** With a costly pattern one request of 1 MB kept a core busy for 7 seconds. Texts up to 4 KB still get every error at once.
- **`/openapi.json` is built once**, not for every request.
- **`jwt` and `tracing`: a panic in your own `http.Client` no longer ends the whole server.** The signing keys are fetched, and the spans sent, on a goroutine where nothing caught it.
- **`metrics`: a call with the wrong number of label values no longer freezes the app.** `counter.Inc()` for a metric with one label panics, which is right, but the metric stayed locked: that one request got its `500`, and every later one that used the metric, and `/metrics`, waited for good. A `Store` of your own that panics inside `Session.LogoutOthers` held its request the same way.
- **`mailer` stops reading a server that never ends its answer.** Whoever stood between the app and the mail server before TLS began could fill the memory: 2 GB in four seconds.
- **`jobs`: a `WithBackoff` function that panics no longer ends the whole server.** A list of waits shorter than the retries was enough. The job waits as long as without the function, and the log says so.
- **`oauth2`: a provider that answers `null` or `{}` for the user logs nobody in.** `Complete` succeeded with an empty `Login.User`.
- **`ws`: `IdleTimeout: 1` no longer ends the whole server.** Someone who forgets `time.Second` writes one nanosecond, and the first connection was the last.

### Added

- **`session.Modifier`**, an optional interface for stores of your own, which gives them the first guarantee above.

### Fixed

- **A stream ends when its session cannot be saved**, for example because Redis is down. The client gets the `500` at once and `SSE` returns an error; the handler went on sending into nothing, and the client waited without an answer.
- **An error does not keep the headers of the answer that was meant.** A handler that had set `Content-Length` or `Content-Encoding` and then returned an error sent one that was cut off or could not be read, and with its `Cache-Control` a CDN kept a `500` for a year. On a `4xx` your `Cache-Control` stays. The same goes for the `500` of a session that cannot be saved, of a value that has no JSON, and of an error with an invalid status.
- **`mailer`: cancelling a `Send` on port 465 while TLS begins is safe.** The connection was closed and replaced at the same moment, a data race.
- **The typed Go client sends the value of a type that has `String` or `Error`.** It sent what a log prints: `time.Second` as `1s` and an enum as its name, which the server refused, and for a text such as `type Name string` another text than the one you gave. A list of pointers went out as memory addresses.
- **A typed Go client can call a route with the output `Handled`.** A CSV or a file with status `200` came back as an error.
- **`aetest` gives a request without a body an empty one**, as a server does. A handler that reads the body panicked in its test and worked in production.
- **`metrics` and `tracing` record the status the client got** when a handler flushes first and fails afterwards: `200`, not `500`.
- **An error after a flush or a hijack that the connection does not support reaches the client.** It got an empty `200`, for example from a hijack over HTTP/2, or from `c.SSE()` inside `http.TimeoutHandler`. The same goes for `Logger`, `Gzip`, `session`, `metrics` and `tracing`, which sent the status before they knew.
- **The TypeScript client, the Zod schemas and OpenAPI know a body that is a list or a map.** They said that the route takes none, so the client could not send it.
- **A `-` after `\w` in a pattern no longer breaks the Zod schemas.** Go reads `[\w-.]`, as in the best known pattern for e-mail addresses, `^[\w-\.]+@([\w-]+\.)+[\w-]{2,4}$`; JavaScript refuses it, and then the whole `schemas.ts` did not load. `pattern` in OpenAPI had it too. With `[[:]` (a `[` or a `:`) the generators ended in a panic.
- **Lists and maps that hold each other** (`type A []B` and `type B map[string]A`) no longer end the program at startup with a stack overflow.
- **A `CookieName` that no cookie can have is refused at startup**, for `session` and `csrf`. net/http left the cookie out without a word, so nobody could log in.
- **A struct tag whose quote is not closed is refused at startup.** ``json:"name validate:"required"`` made a field that was not required, without a word. If your program stops here after the upgrade, that rule was not checked until now.
- **A form field that is a list behind two pointers** (`**[]string`) no longer panics when it is sent.
- **A middleware that panics while it is put together says why on every request.** Only the first one did; the log then said `nil pointer dereference`.
- **`jobs`: `Stats().Queued` counts what `Enqueue` counts.** It could say 0 while `Enqueue` still answered that the queue is full, and it left out the jobs that wait for their next attempt.
- **`jobs`: `WithRetries(math.MaxInt)` tries for ever.** The job was given up after its first attempt.
- **Rules on a `float32` look at the number that was sent.** `max=0.1` refused `0.1`, and `oneof=0.1 0.2` refused everything.
- **`c.JSON(1001, ...)` is a `500`.** HTTP has no status above 999, and net/http panics; with `Recover` the client got an empty `200`. The panic is in the log.
- **The generated clients refuse `/` as a path value**, as they do `.` and `..`: the server takes it for the end of the address, and another route answered.
- **OpenAPI: `max=99999999999999999999` on a text or a list** is no longer a negative `maxLength`.
- **`RateLimiter` never sends a negative `Retry-After`**, which a window of centuries did.
- **Bounds beyond 2^53 are not refused at startup as impossible.** `gt=9007199254740992,max=9007199254740993` has one value that passes.

### Docs

- The page on DDoS says how much memory a multipart form can take, and how to lower it.
- The CLI pages describe CLI v0.20.0, which starts new projects on v0.37.0.

## [0.36.0] - 2026-12-27

The core and the CLI were broken on purpose in 4,200 places, one at a time, to see which breaks no test notices. **Upgrade if you have a middleware that wraps the response writer and use `Ctx.SSE`.**

### Fixed

- **Events of a stream arrive when a middleware of your own wraps the response.** With `Logger`, `Gzip`, a session, `metrics` or `tracing` inside a wrapper that has `Unwrap` but no `Flush`, the events of `Ctx.SSE` stayed in the server's buffer, and `Send` returned no error. A wrapper that has neither cannot stream: `SSE` returns an error for it now, with and without these middlewares.
- **`SSE.Send` and `Comment` return an error for the event that did not go out.** When a client stopped reading, `Send` returned nil for that event, and the error came with the next one.
- **`RealIP` trusts a proxy written as `::ffff:10.0.0.1` or `::ffff:10.0.0.0/104`.** It was accepted at startup and matched nothing, so every visitor had the address of the proxy.
- **`RateLimiter(math.MaxInt, ...)` does not limit IPv6 clients.** Their second request got a `429`.
- **`/readyz`: a check that ends its goroutine (`runtime.Goexit`) is "failed".** v0.35.0 said "ok".
- **`gt=5,min=5,max=5` is refused at startup**, like other rules that no value can pass together.

### Tests

- Behavior that no test guarded has one now, among it that `CORS` sends `Access-Control-Allow-Credentials` only when it is configured, and that uploaded files are never served as a page.

### Docs

- The CLI pages describe CLI v0.19.0, which starts new projects on v0.36.0.

## [0.35.0] - 2026-12-27

The whole code was read again, line by line, before 1.0. **Upgrade if the input of a route can contain itself**, such as a comment with replies or a menu with submenus.

### Security

- **A deeply nested body no longer fills the memory.** For an input type that contains itself, validation wrote out the name of every field on the way down: 8 requests of 71 KiB made the server take 2.8 GB. Earlier versions do this too.
- **A long key is not repeated in every error.** For an input with a map, one request of 1 MB was answered with 95 MB. The name of a field in an error has 1024 bytes at most now; the middle of a longer one is `...`.
- **`tracing`: the names of spans and attributes do not hold the long text they were cut from.** v0.34.0 did this for the values only.
- **A stream (`Ctx.SSE`) keeps `Connection: close`** for a request with a `Transfer-Encoding`, as every other answer does. It said `keep-alive`, which a proxy that reads such requests differently could be tricked with.

### Fixed

- **`jwt`: a login provider that hangs no longer holds up requests** whose key is in the cache. Once the cache was 15 minutes old, they waited up to 10 seconds, over and over. Now the first one waits a second at most, and the others not at all until the provider answers.
- **`/readyz`: every check has 5 seconds of its own**, as documented, and they run at the same time. They shared the 5 seconds, so a slow dependency made the healthy ones "failed" too.
- **`SetMaxBodyBytes(math.MaxInt64)` reads the body.** Every JSON body was taken for an empty one.
- **A shutdown hook that panics does not stop the others**, among them the one that closes the database. It is logged with its stack.
- **A handler that returns a nil `*HTTPError` as its error gets a `500`** and a line in the log. The client got no answer.
- **`Session.Delete` of a key a new visitor does not have makes no session.** The callback of `oidc` and `oauth2` did that for every request without a login in progress.
- **The access log has the status that was sent** when a handler fails after it has answered.

### Docs

- `OnError` decides how an error looks, not its status in the access log, metrics and traces.
- The CLI pages describe CLI v0.18.0, which starts new projects on v0.35.0.

## [0.34.0] - 2026-12-27

The sixth audit attacked what v0.32.0 and v0.33.0 changed. **Upgrade if your app uses sessions with `session.NewMemoryStore`.**

### Security

- **A long Cookie header no longer fills the memory through `session.NewMemoryStore`.** The store kept the whole header with the session id, up to 64 KiB for every session: 2,000 sessions held 125 MiB. Nobody had to log in when the app saves something for every visitor. v0.28.0 had the hole already.
- **`Session.Int` reads a number that does not fit as 0**, as documented. An id over 2^64, as a provider may send it, read as the largest int, so two users with such ids were the same user.
- **`tracing`: waiting spans hold only the text they send.** A long `traceparent` header of a future version was kept whole: 2,000 requests held 126 MiB while the collector was slow. The same went for an attribute cut from a long text.
- **The SQL log leaves values out of the error too.** MySQL and PostgreSQL put a value they refuse into the text (`Incorrect integer value: 'ana@example.com'`); it is written as `***` now, and the names of columns and tables stay.

### Fixed

- **`oidc` and `oauth2`: a login succeeds when the session of the login in progress is gone** by the time the provider answers, for example because a full store gave its place away. The visitor got a 401. Nothing of the ended session comes back.
- **`metrics`: a series does not hold the long text its label value was cut from.**

### Docs

- An error your handler returns is logged as a 500 with its whole text, which can hold a value the database refused ([Databases](docs/guide/database.md)).
- The CLI pages describe CLI v0.17.0, which starts new projects on v0.34.0.

## [0.33.0] - 2026-12-27

The fifth audit, second half: the database, background jobs, email, metrics and tracing.

### Security

- **`mailer` refuses an address that needs quotes.** The quotes were taken off, and SMTP read another recipient out of the rest: `"ann@evil.example> "@company.example` went to `ann@evil.example`. `validate:"email"` always refused such an address.
- **A long path or query no longer fills the memory through `tracing`.** Spans wait for the collector and kept the whole request line: 3,000 requests held 160 MiB while it was slow. A path is cut after 1024 bytes.
- **`tracing` does not send its headers to another host.** A redirect took the API key of a hosted backend along. Redirects are not followed now.

### Fixed

- **`jobs`: a job that waits for its next attempt takes room in the queue.** While everything failed, a queue of 10 took more than 10,000 jobs.
- **`jobs`: `runtime.Goexit` in a job no longer costs a worker** for good.
- **`metrics`: a label value that is not UTF-8** made Prometheus refuse the whole page.
- **`mailer`: `Send` returns when the server has taken the message.** A server that did not answer the goodbye held the caller for 30 seconds.
- **`sqlite.Open("")` is an error.** With an environment variable that was not set, it made a file called `?_txlock=immediate`.

### Changed

- **Failed and slow SQL statements go to the app's logger**, with the line of your code. They were written to stderr as text of two lines, which broke JSON logs.
- **`jobs` logs the stack of a job that panics.**

### Upgrading

- **Code made by `aemeath generate api --db` before CLI v0.16.0 can bring a deleted item back**, when somebody changes it at the same moment. In the `PUT` handler of each file in `handlers/`, replace the first read and the `Save` by an update and then the read:

  ```go
  var item models.Task
  if err := db.From(c).Model(&item).Where("id = ?", in.ID).Update("name", in.Name).Error; err != nil {
  	return item, err
  }
  if err := db.From(c).First(&item, in.ID).Error; err != nil {
  	return item, notFoundOrTask(err)
  }
  return item, nil
  ```

  With more fields: `Select("Name", "Done").Updates(models.Task{Name: in.Name, Done: in.Done})` instead of `Update`.
- **`jobs.Enqueue` answers `ErrQueueFull` sooner** while jobs keep failing. Raise `WithQueueSize` if that is too soon.
- **If the app stops at startup with "the file name is empty"**, name the SQLite file. Data written without a name is in a file called `?_txlock=immediate`: rename that file.

### Docs

- SQLite does not check foreign keys unless you ask, how to ask, and why it is off: with the check on, dropping a column of a table can delete the rows that point to it ([Databases](docs/guide/database.md)).
- A text from a request as GORM's condition (`First(&user, c.Param("id"))`) is SQL, and `Save` can bring a deleted row back.
- Redis for sessions needs `maxmemory-policy noeviction`.
- The CLI pages describe CLI v0.16.0, which starts new projects on v0.33.0.

## [0.32.0] - 2026-12-27

The fifth audit attacked sessions, tokens, logins and the core of the server. **Upgrade if your app takes uploads or uses sessions.**

### Security

- **Uploads could fill the disk.** Behind `RealIP`, `Timeout`, `jwt` or `tracing`, the temporary file of a form that `csrf` or a plain handler read was never deleted, also when the request was refused. Nobody had to log in for that. They are deleted with the request now.
- **A stolen session could survive a logout.** A request that was still running when its session ended could carry the login on with `Renew` or `LogoutOthers`, and in the second case log the owner out instead. Both return `session.ErrEnded` (a `401`) then.
- **Logging in as another user kept the first user's session data**, such as `role: admin`. `session.Login` drops it now. What a visitor stored before logging in, such as a cart, is still kept.
- **Ids over 2^53 (Snowflake ids, random 64-bit ids) changed on the way**, so one user could be read as another: in sessions (`s.Int`), JWT claims and `sub`, and the user info of `oauth2`. They come back exact, as an `int64`.
- **An uploaded `.xsd` or `.rng` ran scripts as a page of the site**, where the system calls them XML and the upload folder is served. `storage` appends `.txt` to every type a browser draws, and `Static` and `Ctx.File` send XML with `Content-Security-Policy: sandbox`.
- **100,000 requests for a CSRF token stopped every login for a day** with `MemoryStore`. When it is full, a session that holds only a token or a login in progress gives way.
- **The client secret could travel in the clear**: `oauth2` took `http` URLs, and `oauth2`, `oidc` and the JWKS of `jwt` followed a redirect from `https` to `http`.
- **RSA keys under 2048 bits are refused everywhere**, as the documentation said. `jwt.Config.PublicKey` and `jwt.Issue` took them.
- **A session belongs to its cookie.** Two apps that share a store took each other's sessions.
- **A JWT with a `crit` header is refused**, as RFC 7515 asks.
- **`RateLimiter`**: the clients of one IPv6 `/48` together get 100 times the limit. Its owner had 65,536 addresses to spread requests over.

### Fixed

- **Keys of a JWKS that share a `kid`, or have none, all work.** Only the last one did.
- **The redirects of the router** (`//x` to `/x`, `/x` to `/x/`) pass the middlewares: they are logged, limited and carry the security headers.

### Upgrading

- **`session.Renew` and `LogoutOthers` can return `session.ErrEnded`.** Return it from the handler as it is.
- **If the app panics at startup**, a login provider has an `http://` URL (only `localhost` may), or a public RSA key is too short. The message says which.
- **Whole numbers over 2^53 in sessions, claims and user info are `int64`**, not `float64`. Smaller ones are `float64` as before. A `session.Store` of your own should decode with `json.Decoder.UseNumber`.
- **`storage.Save` appends `.txt` to more names**: `.xsd`, `.rng`, `.rdf`, `.owl`, `.atom`, `.rss`, `.mml`, `.xul` and a few more.
- **An XML file from `Static` cannot run scripts.** Pages in XHTML and SVG are not touched.

### Docs

- A path parameter can hold `../` when the URL has `%2F`, and what to use instead of joining it to a folder ([Routing](docs/guide/routing.md)).
- When a JWT needs `Audience`, and who can still choose an address behind `RealIP(PrivateNetworks()...)`.
- The CLI pages describe CLI v0.15.0, which starts new projects on v0.32.0.

## [0.31.0] - 2026-12-26

A fourth audit compared the server with the generated files on thousands of random types. **Read "A zero is a value" first**: it is a hole in the validation of the server.

### Security

- **A zero is a value outside JSON too.** `?page=0` passed `validate:"min=1"`, and so did `qty=0` in a form, a header, a cookie and a path parameter: the server took a zero for "not sent" and skipped the rules. They get a `422` now, as `{"page": 0}` in a JSON body always did. An empty value (`?page=`) still counts as not sent.

### Fixed

- **`{}` passed for an embedded pointer** (`*Place`) with a struct in it that has required fields. It is refused, as the generated types say.
- **`openapi.json`**: no `nullable` on a field of any type, which kept ajv from loading the document; `null` for an optional `json:",string"` number; `minLength` and `maxLength` instead of `maxItems` for a `[]byte`.
- **`openapi.json`: `int` and `int64` have the format `int64`.** Kotlin and Java clients made from the document read an id into 32 bits without it.
- **`schemas.ts`**: the rules of a `[]byte` count bytes, not characters of base64, and the text must be base64; a required `*string` in a query, header or form is not `""`; an optional list of a form or query may be `[]`; the keys of a `map[int]...` are integers.
- **An array of structs with required fields** (`[2]Address`) is required, with all its elements, in every generated file. The server always checked them.
- **A list or map of a type made of itself** (`[]Menu`) is a list or map of `unknown`, with its rules, instead of `unknown` as a whole.

### Changed

- **These panic at startup now**, because they could not work: `validate:"required"` on a field with `json:"-"` (every request was refused); an embedded pointer to an unexported struct in an input (`*paging`: a parameter in it was a `500` on every request); a response with a map of values whose `MarshalText` or `MarshalJSON` has a pointer receiver (`map[string]Badge` was sent as the fields of the struct; use `map[string]*Badge`).
- **A struct with `json:"-"` in an input is not checked**, because nothing in a request fills it.

### Upgrading

- **If a client sends `0` to say "nothing"** for a query, form, header or path value that has a rule, it gets a `422` now. Leave the value out or empty, or allow the zero in the rule (`min=0`).
- **If the app panics at startup**, the message names the field and what to change.
- **Generate the TypeScript again**: `aemeath dev`, or `aemeath ts --out web/src/api`.
- **A Kotlin or Java client made from `openapi.json`** gets `Long` for `int` and `int64` fields when you generate it again.

### Tests

- `examples/tscheck/random` writes a program with random types and compares the server with `schemas.ts` and `openapi.json` on random values: the same types on every push, new ones every week.

### Docs

- The CLI pages describe CLI v0.14.0, which starts new projects on v0.31.0.

## [0.30.0] - 2026-12-26

A third audit read the generators (`client.ts`, `schemas.ts`, `hooks.ts`, `openapi.json`) line by line and compared what they say with what the server sends and accepts. **Generate the TypeScript again after the upgrade**; see Upgrading for what may need a change in yours.

### Fixed

- **A list or map of itself hung the server at startup**, without a word: `type Menu map[string]Menu`. It works now, and the generators call it `unknown`.
- **`json.RawMessage` with `validate:"required"` broke `schemas.ts`**: the file threw when it was imported, and every schema of the app was gone. So did a rule on a number that travels as text.
- **Types that travel as something else than described**, so the Zod schema refused what the server sends: a list of a byte type with `MarshalText` (`[]Color`) is a list, not a string; `json.Number` is a number; a type with `MarshalText` on its pointer is text in every response, also when the handler returns it by value.
- **A struct with a `path`, `query`, `header`, `cookie` or `form` tag, used inside a body**, is plain JSON there. The Zod schema wanted its `id` though the server did not, `{"id": 0}` passed `gt=0`, and errors named the parameter instead of the field.
- **An optional field of a form or query may be left empty** in the generated schemas, as on the server: `{ email: "" }` was refused.
- **`openapi.json`**: validators accept `null` where it is allowed. An enum lists it, and a pointer to a struct is an `anyOf`; ajv did not even load the schemas before.
- **`hooks.ts`**: the hook of a `GET` that answers `204` works (it gives `null`), and `listUsers` next to `ListUsers` compiles.
- **`client.ts`**: a route with output `aemeath.Handled` can answer a CSV or a file (the call failed with "Invalid JSON response"); a `content-type` header in lower case no longer goes out twice, which was a `415`; `{path...}` may be empty again, in the Go client too.

### Changed

- **A handler that returns a pointer gives `User | null`** in `client.ts` and `hooks.ts`, because a nil pointer is `null` in the response. `openapi.json` already said so.
- **Generic types have short names**: `Page[models.User]` is `PageUser` instead of `PagegithubcomyoushopmodelsUser`, in `openapi.json` too.
- **These panic at startup now**, because they could not work: two fields filled from the same parameter; a `required` JSON field in an input that is read from a form (every request was refused); the `string` option of a json tag on text (`json:"name,string"`, which wants `"\"x\""`). An optional JSON field next to `form` fields logs a warning.

### Upgrading

- **Generate the TypeScript again**: `aemeath dev`, or `aemeath ts --out web/src/api`. If TypeScript then reports "possibly null", the Go handler returns a pointer: return the struct itself if it always has one, or handle `null`.
- **If the app panics at startup**, the message names the field and what to change.
- **Names of generic types** changed in the generated files: rename them where your frontend imports them.
- **`schemas.ts` needs zod 4.5 or later.** Older versions count an emoji as two characters.
- **CLI**: use v0.13.0 or later with this version. The API summary of an older `aemeath dev` misses changes inside a field that is a pointer to a struct.

### Docs

- What each kind of call gives in TypeScript: pointers, answers without a body, files, `{path...}`.
- The CLI pages describe CLI v0.13.0, which starts new projects on v0.30.0.

## [0.29.0] - 2026-12-26

Two audits of the whole code before 1.0. The first fix matters for every app that uses `Gzip`; see Upgrading for what may need a change in yours.

### Security

- **A route could stay open because of the order of two lines.** `group.Options(aemeath.RequireAuth())` after a route, or `Options` or `Use` after a sub-group, did not reach what was registered already, and nothing said so. It panics at startup now.
- **`c.MarkAuthenticatedAs("")` logged everybody in.** Handing it the name from a session without checking it marked visitors who have none. An empty name is nobody now.
- **SQLite was from March 2023.** The driver now brings SQLite 3.53.3. The old one had CVE-2025-6965 (memory corruption), which needs an attacker who can run SQL of their own, so an app that passes values as parameters was not open to it.
- **OAuth2 logins use PKCE by default** (`aemeath/oauth2`), as `oidc` always did: a stolen login code is useless without it.
- **A JSON body needs its `Content-Type`.** A page of another site can send one without it, with the visitor's cookies and no CORS preflight. `session` already refused that; an app with a login cookie of its own was not protected.
- **The clients refuse `.`, `..` and an empty path parameter.** Browsers and proxies resolve those, so deleting the avatar of user `..` called `DELETE /avatar`.
- **A mistyped `REDIS_URL` or `DATABASE_URL` no longer prints the password** in the panic or error.
- **`session.LogoutUser` knows a user by `7` and by `"7"`.** With the other type than `Login` had, it ended no session and returned no error.

### Fixed

- **A panic behind `Gzip` reached browsers as `200 OK` with an empty body.** It is a `500` again. It happened with `Recover` before `Gzip`, the order of the guide and of new projects: the frontend took a crash for success. The log did say 500.
- **An email was sent up to three times** by a job when the mail server closed the connection right after taking the message.
- **Background jobs finish before the database closes.** With the job runner registered before the database, a job that was finishing at shutdown found it closed.
- **`errors.Is(err, oauth2.ErrLogin)`** and `oidc.ErrLogin` work; they were always false.
- **`Destroy` and then `Login` in one request logs in.** The login was lost without an error.
- **`storage.Save` stops when its context ends**, and removes the half-written file. It wrote on to the end.
- **Two plugin types without fields can both be registered.** The second was refused as "already registered".

### Added

- **The log says why a login failed**: a wrong client secret or token URL (`oauth2`, `oidc`), a refused ID token, or a JWT key endpoint that is down. The visitor still sees only that it failed.
- **`app.OnShutdownLast`**: a hook that runs after all of `OnShutdown`'s, for closing what they still need.

### Upgrading

- **`Content-Type`**: clients that send JSON without `Content-Type: application/json` get a `415`. The generated clients and `aetest` send it. Your own tests with `httptest.NewRequest` need `req.Header.Set("Content-Type", "application/json")`.
- **Groups**: if the app panics at startup with "call Options before" or "call Use before", move that line above the group's routes and sub-groups. The message names the group.
- **`oauth2.Config.PKCE` is gone**: delete the line. For a provider that refuses PKCE, set `DisablePKCE: true`.
- **Generate the TypeScript again** (`aemeath dev`, or `aemeath ts --out web/src/api`) to get the check on path parameters.
- **`LogoutUser`**: sessions whose `Login` value was a text of digits (`"7"`) and that started before the upgrade are not ended by it. They end at their usual time.

### Docs

- The compatibility promise covers the interfaces you implement, says what happens when a library in the API (GORM, go-redis, coder/websocket) makes a new major version, and lists every status code.
- Every fuzz target runs weekly in CI, and every GitHub Action is pinned to a commit.
- The CLI pages describe CLI v0.12.0, which starts new projects on v0.29.0.

## [0.28.0] - 2026-12-26

What a real app built on Aemeath ran into. Four small changes may need a change in yours; see Upgrading.

### Changed

- **A list without rows is `[]` in a response, not `null`**, and a map without entries is `{}`, however deep they are and in server-sent events too. A nil slice used to be `null`, so a frontend crashed on `.map` only when there was no data yet, and every list was typed `T[] | null`. Now the generated TypeScript, Zod schemas and OpenAPI document say `T[]`. A nil pointer stays `null`, and requests are read as before.
- **`RequireAuth` in a group's `Options` also protects its plain routes**: `Handle`, `EnableDocs` and `EnableClient`. They were left open without a word, for example a stream of server-sent events in a group that required a login.
- **`hooks.ts`: a query without input is cached under `["getTasks"]`**, also when the route has optional parameters. It was `["getTasks", undefined]` then, so the key changed when a route got its first optional parameter and `setQueryData` with the old key silently stopped working.

### Added

- **`c.Sent("due")` tells `{"due": null}` from `{}`.** Both left a pointer `nil`, so a `PATCH` could not clear a field. It reports whether the JSON body has the field, `null` included, and panics for a name the input type does not have.
- **`Handle` takes `RequireAuth`**: `app.Handle("GET", "/events", events, aemeath.RequireAuth())`. Before, each plain handler had to check the login itself. Any other option panics at startup: it describes a typed route.
- **`hooks.ts` exports `queryKeys`**, the cache key of each query hook: `queryClient.invalidateQueries({ queryKey: queryKeys.getTasks() })`. Before, you had to copy the key out of the generated code.
- **`app.SPA("/", "web/dist")` serves a React or Vue app**, so that reloading `/tasks/7` works: it gets `index.html`, where `Static` answers `404`. Missing scripts and API routes stay a `404`.
- **`aemeath/password` hashes passwords**: `password.Hash` and `password.Check`, PBKDF2-SHA256 from Go's standard library with 600,000 iterations. There was nothing for it, and it is easy to get wrong. `Check` does the same work for an account that does not exist, so the time of the answer does not tell which emails do.
- **`validate:"date"`**: a day that exists, as `YYYY-MM-DD`. A `pattern=` can check the digits, but lets 2026-02-30 through. The Zod schema and OpenAPI use the same check as the server, leap years included.

### Upgrading

- **Lists**: generate the TypeScript again (`aemeath dev`, or `aemeath ts --out web/src/api`). Code such as `(data.items ?? [])` keeps working; `data.items === null` is never true any more, so use `data.items.length === 0`. A client that needs the `null` gets it from a pointer: `*[]Item`. A server built with `GOEXPERIMENT=nojsonv2` still answers `null`, and its generated types say so.
- **Groups with `RequireAuth`**: if a plain route, `EnableDocs` or `EnableClient` in such a group was meant to be open, it now answers `401`. Register it on the app or on another group.
- **React Query keys**: if you wrote `["getTasks", undefined]` by hand, use `queryKeys.getTasks()`.
- **`Handle` has a new last parameter** (`...RouteOption`). Calls stay the same; an interface of your own that lists `Handle` needs the parameter too.
- **`Static` for a React app** keeps working. Change it to `SPA` to make reloading a page work.

### Dependencies

- `coder/websocket` 1.8.17 and `golang-jwt/jwt` 5.4.0.

### Docs

- The CLI pages describe CLI v0.11.0, which starts new projects on v0.28.0.

- **Reaching every open page** with server-sent events: a small hub to copy, which also ends the streams of a user who logs out ([Realtime](docs/guide/realtime.md)).
- **Three reasons a login fails while developing**, and what to do: `Secure` cookies over plain `http://`, the old CSRF token of a page that was open when the server restarted, and one login limit for everybody behind Vite's proxy ([Authentication](docs/guide/auth.md), [Middleware](docs/guide/middleware.md)).

## [0.27.0] - 2026-12-26

### Added

- **The logs can say who.** `c.MarkAuthenticatedAs(user)` does what `MarkAuthenticated` does and adds `user` to the access log and to everything logged through `c.Logger()`. Before, the log had the time and the address of a `DELETE`, but not who sent it. `c.AuthenticatedUser()` reads the name back.
- **Log a user out on every device.** `session.From(c).LogoutOthers(ctx)` ends every other session of the user, for a password change; `session.LogoutUser(ctx, store, key, value)` ends all of them, for a password reset or a blocked account. Before, changing the password left whoever stole a session logged in, and there was no way to find that user's other sessions. It works with every `session.Store`, yours included, for sessions started with `Login`. Found while building a real app on Aemeath.

### Upgrading

- Sessions started with `session.Login` do one more `Load` from the store per request, to notice that the user was logged out elsewhere. With Redis that is one more round trip.
- Use `Login` instead of `Set` after `oidc` and `oauth2` `Complete` too, as the docs now do: `LogoutOthers` only knows the user from `Login`.

### Docs

- The authentication guide explains how to check **whose row** a request asks for; `RequireAuth` only checks that somebody is logged in. The deploy checklist asks for it.
- The static files guide says that everything in the folder except dotfiles is public, backups included.
- The CLI pages describe CLI v0.10.0: `aemeath generate api` warns that its routes are open to anyone, and `--auth` closes them.

## [0.26.1] - 2026-12-25

### Fixed

- **SQLite: transactions that read and then write no longer fail with `database is locked`.** When two of them ran at the same moment, SQLite refused one at once, without waiting, and the request ended as a `500`. `sqlite.Open` now makes a transaction take the write lock when it starts, so they wait for each other, up to 5 seconds. Many writers at once on a slow disk can still use up those 5 seconds. Found by building an app with Aemeath: two people moving cards on a board.

### Security

- **CI builds with Go 1.27.5**, the version in the `toolchain` line of `go.mod`. Go 1.27.4 has 6 known vulnerabilities in `net/http`, `mime/multipart` and `encoding/json` that Aemeath's code reaches, most of them ways to waste a server's CPU or memory: [GO-2026-7037](https://pkg.go.dev/vuln/GO-2026-7037), [7038](https://pkg.go.dev/vuln/GO-2026-7038), [7039](https://pkg.go.dev/vuln/GO-2026-7039), [7049](https://pkg.go.dev/vuln/GO-2026-7049), [7051](https://pkg.go.dev/vuln/GO-2026-7051) and [7052](https://pkg.go.dev/vuln/GO-2026-7052). They are in Go, not in Aemeath, so **your own app is only fixed when you build it with Go 1.27.5 or later**. Found by `govulncheck` in CI.

### Upgrading

- Only for SQLite: a transaction that just reads now queues with the writers too. Pass `&sql.TxOptions{ReadOnly: true}` to keep it out of the queue, or put `_txlock=deferred` in the file name (`app.db?_txlock=deferred`) for the old behaviour.

### Docs

- **Compatibility promise** (`docs/guide/compatibility.md`): from 1.0 on there will be no v2, so the import path stays `github.com/naufalraism/aemeath`. Patch releases fix; minor releases add, and may remove an API only after it has been deprecated for at least a year (security fixes may change or remove one at once). It also says what the promise covers (the exported Go API, error JSON, OpenAPI and generated TypeScript, struct tags) and what it does not (new fields, message text, `internal/`), when the minimum Go version may rise, and what it means for code the CLI generates.
- The CLI pages name CLI v0.9.1, which starts new projects on v0.26.1.
- The CSRF guide says what a proxy in front has to do: pass the browser's `Host` on. With Vite's default proxy settings every login was refused as cross-origin.

## [0.26.0] - 2026-12-06

### Added

- **OWASP ZAP in CI.** A weekly job (also started by hand) runs ZAP's API scan, a third-party scanner, against `examples/basic` on the runner, through every endpoint of its `/openapi.json`. The job fails on any high-risk alert, lists every alert in the job summary and keeps the full report as an artifact.
- **`benchmarks/load spike`: a spike test.** 50 connections, then 1,600 at once for 10 seconds, then 50 again, for `net/http`, Aemeath and Gin, each on a server process of its own. It reports errors during the spike, the worst p99, how long until every second is back to normal (no errors, p99 within 1.5× the steady one), and the goroutines before and after, which must be equal. Failed requests are counted by kind (refused, reset, timeout, status), with the operating system's error number, so the cause of errors is visible. Only targets its own servers on 127.0.0.1.
- **`param` in validation errors.** Every entry of a `422` now carries the rule's value as written in the tag: `{"field":"name","rule":"max","param":"50","message":"must be at most 50 characters"}`. It is `"a b c"` for `oneof`, the expression for `pattern`, and the `maxsize` or `accept` value for file fields; a rule without a value (`required`, `email`, ...) has none and the key is left out. `FieldError.Param` in Go, `param?: string` in the generated TypeScript, and the `FieldError` schema in OpenAPI. A frontend can now write its own messages in its own language without repeating the number.

### Changed

- **`SecurityHeaders()` sends `Cross-Origin-Resource-Policy: same-origin`.** Found by the new OWASP ZAP scan. Other sites can no longer load your responses with `<img>`, `<script>`, `<video>` and the like; requests made with CORS (`fetch` from an allowed origin) are not affected. A route that serves files meant to be embedded elsewhere opts out with `c.W.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")`.

## [0.25.1] - 2026-12-02

### Changed

- **MySQL 8.0+ / MariaDB 10.11+.** The MySQL driver (`go-sql-driver/mysql`) is now v1.11.0, which supports MySQL 8.0 and MariaDB 10.11 and later; MySQL 5.7 is no longer supported by the driver. Nothing changes in Aemeath's own API.
- go-redis is now v9.24.1 (used by `cache`), in which a Redis server or proxy can no longer make the client allocate a large amount of memory up front by announcing a large reply. miniredis (tests only) is v2.41.0.

### Docs

- The CLI pages (`docs/cli/upgrade.md`, `docs/cli/inspect.md`) name Aemeath CLI v0.8.1, whose `aemeath new` writes this release.

## [0.25.0] - 2026-12-01

### Added

- **`AEMEATH_OPENAPI_OUT`: the OpenAPI document for the CLI.** When the CLI runs the program to write its TypeScript (`AEMEATH_TS_OUT`), it can also set `AEMEATH_OPENAPI_OUT` to a file path (`aemeath.EnvOpenAPIOut`); `Listen` then writes `app.OpenAPI` there as JSON, with the title given to `EnableDocs`. Aemeath CLI v0.8.0 uses it for the change summary of `aemeath dev` and for `aemeath routes`. Without the variable nothing changes, and `AEMEATH_TS_OUT=web/src/api go run .` still writes only the three TypeScript files.

## [0.24.0] - 2026-11-30

### Breaking changes

- **The `GroupGET` family is removed** (deprecated since v0.6.0). `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `Route` and `Register` take a group as well as the app:

  | Removed | Use |
  |---|---|
  | `GroupGET(g, path, fn)` | `GET(g, path, fn)` |
  | `GroupPOST`, `GroupPUT`, `GroupPATCH`, `GroupDELETE` | `POST`, `PUT`, `PATCH`, `DELETE` with the group |
  | `GroupRoute(g, method, path, fn)` | `Route(g, method, path, fn)` |
  | `RegisterGroup(g, e, fn)` | `Register(g, e, fn)` |
- **`FileLoggerPlugin` and `NewFileLogger` are removed** (deprecated since v0.6.0). `SlogLogger` logs the same and more (request ID, panics, log levels, JSON); point it at the file and close the file at shutdown:

  ```go
  f, err := os.OpenFile("access.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
  if err != nil {
      log.Fatal(err)
  }
  app.Use(aemeath.SlogLogger(slog.New(slog.NewJSONHandler(f, nil))))
  app.OnShutdown(func(context.Context) error { return f.Close() })
  ```
- **The four limit variables are removed** (deprecated since v0.6.0). Each app sets its own limits; an app that sets nothing gets the same defaults as before:

  | Removed | Use | Default |
  |---|---|---|
  | `DefaultMaxBodyBytes` | `app.SetMaxBodyBytes(n)` | 1 MiB |
  | `DefaultMaxMultipartBytes` | `app.SetMaxMultipartBytes(n)` | 32 MiB |
  | `DefaultMaxRequestBytes` | `app.SetMaxRequestBytes(n)` | the larger of the two |
  | `MaxValidationErrors` | `app.SetMaxValidationErrors(n)` | 100 |

## [0.23.0] - 2026-11-30

### Security

- **Made-up HTTP methods no longer name tracing spans.** On a path that matches no route, the span was named after whatever method the client sent (`M123 unmatched`), so anyone could create unlimited span names in the tracing backend, the class of problem fixed for metrics in v0.22.0. Such requests are now `_OTHER unmatched`, with the method in `http.request.method_original`, as OpenTelemetry recommends; registered and standard methods keep their names.
- **A NUL character or invalid UTF-8 in a string is a 400 at binding.** Path, query, header, cookie and form values and JSON strings passed them on to the handler; PostgreSQL refuses both ("invalid byte sequence"), so any client could turn requests into 500 errors and fill the error log (`?q=a%00b`, `{"title":"a\u0000b"}`, `?q=%FF`). `[]byte` fields (base64) still take any byte.
- **`storage.Local` neutralizes more PHP extensions.** `.phar`, `.pht`, `.phps` and `.php3` to `.php8` were stored as is, and Apache with mod_php runs (or shows the source of) files with those names. They now get `.txt` appended, like `.php`.
- **`RateLimiter` caps the clients it tracks.** A flood from many addresses (a botnet, or IPv6 clients spread over many /64 blocks) grew its map without bound: 300,000 clients cost 28 MB and a 52 ms pause for every request while the sweep held the lock. It now tracks at most 100,000 clients one by one (`RateLimitMaxClients(n)` to change it); past that, new clients share one bucket of `limit × 100` requests per window, clients already tracked keep their own limit, and a warning is logged once. The same flood now costs 8 MB and a 14 ms sweep.
- **A request with `Transfer-Encoding` closes its connection.** net/http serves a request that has both `Content-Length` and `Transfer-Encoding: chunked` by the chunked body and keeps the connection open, and the bytes after the chunked body were read as a second request. Behind a proxy that trusts the `Content-Length`, that is request smuggling; RFC 9112 says the server must close the connection. Every HTTP/1.x request with a `Transfer-Encoding` is now answered with `Connection: close`. Browsers never send chunked request bodies, and HTTP/2 is not affected.

### Added

- **Five more fuzz targets**, each against an independent reference: `FuzzTraceparent` (the W3C header shape), `FuzzHeaderAddr` (forwarding-header addresses, against `net/netip`), `FuzzZeroQuality` (`q=0` in `Accept-Encoding`, against the RFC 9110 grammar), `FuzzParseSize` (`MaxSize` tags, against exact big-integer arithmetic) and `FuzzSafeName` (multipart file names). `FuzzTraceparent` found the non-hex version fixed above; the others ran clean.
- **`internal/pentest`**: the attacks of this release's penetration test, kept as tests over real TCP. Oversized, deeply nested and malformed JSON, header floods, path traversal spellings, session fixation, ten CSRF variants, hostile upload names, NUL and invalid UTF-8 against PostgreSQL, and 1,000 slowloris connections while normal requests are served.
- **`internal/soak`**, a long-running load test: `go run ./internal/soak -duration 90m` serves sessions, CSRF, validation errors, gzip, panics, rate limiting, metrics, tracing, jobs, WebSockets and abandoned requests, pauses the load for a moment every minute to record the live heap, goroutines and open files to a CSV file, and ends with `RESULT: PASS` when they stay flat: no growth over 10% between the middle and last thirds, and no clear upward trend after the warm-up.
- **`RateLimitMaxClients(n)`**, an option for `RateLimiter` (which now takes options after `limit` and `window`), and `DefaultRateLimitMaxClients` (100,000).
- **Guide: [Protecting against DDoS](docs/guide/ddos.md)**: the limits the server applies to each connection and request, what was measured under a connection flood, what the framework does not do (no connection cap, a per-process rate limiter, nothing below HTTP), and what to put in front (a CDN, nginx `limit_conn`/`limit_req`, a firewall rule). The README and the guide also say that a stop during a slowloris flood can take up to 5 seconds longer, because net/http only treats a connection without a finished header as idle once it is 5 seconds old.

### Fixed

- **`tracing` ignores a `traceparent` whose version is not two lower-case hex digits** (`zz-…`, `0A-…`) and starts a new trace, as the W3C spec says. Such a header was read as a future version and its trace id trusted.
- **OpenAPI lists 413 and 415 for every route with a body.** A JSON or form body can be refused as too large (413) or sent with the wrong Content-Type (415), but the document only listed 400, 422 and 500, so generated clients did not expect them.
- **`storage.Local.Save` accepts long file names.** A client name of more than about 225 bytes made the stored name longer than the 255 bytes file systems allow, so every such upload failed with a 500. The original name is now shortened to 100 bytes, keeping its extension and whole characters (and `.txt` is still added to active types).
- **`session.MemoryStore` no longer creeps under a steady stream of new sessions.** A Go map never gives back the room of deleted entries: with visitors arriving and sessions expiring all the time, the store grew for hours although the number of live sessions stayed the same (60,000 sessions: 15.8 to 20.1 MiB in 200 minutes; a separate test levels off only after about 15 hours, at 1.7 times the needed size). The sweep now moves the live sessions to a new map once as many entries were deleted as are left. With 60,000 sessions that sweep takes about 20 ms instead of about 8 ms, about every second minute.

### Changed

- **CI runs on Node.js 24 actions.** `actions/checkout` v7, `actions/setup-node` v7, `actions/upload-pages-artifact` v5, `actions/deploy-pages` v5 and `golangci/golangci-lint-action` v9 replace the versions that ran on Node.js 20, which GitHub marks deprecated in every run.

## [0.22.0] - 2026-11-30

### Security

- **Made-up HTTP methods can no longer fill the `metrics` series limit.** Each method on an unmatched path got its own series, so about 2,000 requests with invented methods (`M1`, `M2`, ...) used up the limit, and from then on every new route, method or status was lumped into the `overflow` series: anyone could blind the request metrics. Unmatched requests with a non-standard method are now labelled `OTHER`; registered and standard methods keep their names.
- **A logout can no longer be undone by a request finishing at the same moment.** The session middleware reloads a session just before saving it, so a slow request does not bring back a session that was ended meanwhile; but a logout that landed between that reload and the save was still undone, and the old cookie (perhaps a stolen one) kept working. `MemoryStore` and the Redis `cache.SessionStore` now save a loaded session only if it is still stored, in one step (Redis `SET ... XX`). Stores of your own can do the same by implementing the new optional `session.Updater` interface.
- **`ws.Upgrade` on an HTTPS server refuses a page of the same host served over plain http.** Only the host was compared, so a page on `http://` (which anyone on its network can alter) could open a WebSocket with the user's cookies, a check `csrf` already made.

### Breaking changes

- **`metrics` refuses metric and label names Prometheus cannot read**, with a panic when the metric is created: `Counter("jobs total", ...)`, a label `user-id`, a label given twice, or a histogram label `le`. Such a name made Prometheus reject the whole `/metrics` response, so every metric was lost, not only the bad one.
- **A `path` field must name a wildcard of its route**, or the route panics when it is registered: `path:"id"` on `/users/{userId}` was accepted, the field was always empty, and the OpenAPI document listed a path parameter the URL does not have. A wildcard in a group prefix counts.
- **`oneof` refuses `Inf` and `NaN` among numbers** when the route is registered, as `min`, `max`, `gt` and `lt` already do. Neither can be written in JSON or in the TypeScript client.
- **A field whose `oneof` values all break one of its other rules is refused at registration**, now also for formats and patterns (`oneof=a b,email`), not only for bounds. No request could pass it.

### Added

- **`session.Updater`**, an optional `Store` method (`Update`) that saves a session only if it is still stored. `MemoryStore` and `cache.SessionStore` implement it.

### Fixed

- **`session` keeps the final status after 103 Early Hints.** The middleware took the 103 for the response: it saved the session there, so values set after the hint were lost and the session cookie was missing from the final response, and the handler's 201 arrived as 200. Informational statuses now go out at once; 101 Switching Protocols still counts as final, so a WebSocket upgrade carries the cookie.
- **`metrics` counts the final status after 103 Early Hints**, not the 103. 101 Switching Protocols (a WebSocket upgrade) still counts as 101.
- **`tracing` records the final status after 103 Early Hints**, not the 103. 101 Switching Protocols (a WebSocket upgrade) is still recorded as 101.
- **`metrics` counts requests whose handler panics.** With `Recover()` placed before the metrics middleware, a panic skipped the bookkeeping: the request was never counted and `http_requests_in_flight` stayed one higher for good, so in-flight alerts drifted. It is now recorded (as 500 when nothing was written yet) while the panic goes on to `Recover`.
- **`tracing` exports the span of a request whose handler panics.** With `Recover()` placed before the tracing middleware, the span was never ended, so the failing request, the one most worth looking at, was missing from the trace. It is now exported as failed (status 500 when nothing was written yet) while the panic goes on to `Recover`.
- **`client.ts` compiles with numeric `oneof` values written in any spelling.** They were copied as written: `oneof=007` produced the octal literal `007`, which TypeScript refuses, and `+5` is not a literal type. The union now holds plain decimals (`7 | 5`), and large integers exactly as validated.
- **OpenAPI, Zod and the TypeScript doc comments state large-integer bounds exactly**, as the server has checked them since v0.21.0: `max=9007199254740993` was documented as `9007199254740992`, and an `oneof` of large ids listed neighbouring numbers.
- **OpenAPI and the TypeScript doc comments show the tightest of several bounds on one side.** The last rule won: `gt=5,min=3` was documented as "more than 3" while the server refuses everything up to 5, and `len=5,min=3` as "3 to 5 characters" for a field that must have exactly 5.
- **`schemas.ts` compiles when `oneof` is combined with other rules**, and lists what the server accepts. `oneof=a bbbbbb,max=5` produced `z.enum([...]).max(5)` (a Zod enum has no `max`), rules written before `oneof` were dropped, and the client, Zod and OpenAPI listed values the other rules refuse. All three now list only the `oneof` values that pass every rule of the field.
- **A Go type named like a TypeScript global no longer breaks `client.ts` and `schemas.ts`.** A type called `Record` became `export interface Record`, which shadows TypeScript's `Record<K, V>` that the generated code uses for maps ("Type Record is not generic"), and likewise `Blob`, `Promise`, `Array`, `Error` and others. Such types are now numbered (`Record2`), as two Go types with the same name already were.
- **`schemas.ts` no longer declares one constant twice** when a custom `OperationID` meets a type name: operation `Foo` and a type `FooBody` both produced `FooBodySchema`. The operation's schemas are numbered instead (`Foo2BodySchema`).
- **`sqlite.Open(":memory:")` is one database.** SQLite gives every connection to memory a database of its own, and the pool opened several: the tables migrated on one connection were missing on the others, so concurrent requests (and parallel tests) failed with "no such table" (198 of 200 inserts in a test). An in-memory database now uses a single connection that stays open until `Close`.
- **`oidc` says when `session.Middleware` is missing**: `Begin` and `Complete` return an error that names it, as `oauth2` does, instead of panicking inside `session.From` (a 500 with only a stack trace in the log).
- **`jobs.Exponential(0)` retries at once.** A base of 0 (handy in tests) waited a full minute before every retry.
- **`mailer` checks a custom `TLSConfig` against `Host` when it has no `ServerName`.** A config that only added trusted roots (a company CA) could not connect at all ("either ServerName or InsecureSkipVerify must be specified").
- **A long plain-ASCII subject stays within SMTP's line limit.** Only non-ASCII subjects were split; one of 1,200 ASCII characters made a header line over 998 bytes, which servers refuse. Such a subject is now sent as encoded words, one per line; short subjects are unchanged.
- **`cache.New` with `TLS` and no `Addr` names the server**: the default address, `localhost:6379`, is now used for the TLS server name too. It stayed empty, and the TLS handshake refused to start.

### Changed

- **The session docs say when a session is saved**: when the response starts. A value set after the first write of a streamed response is not saved; set values before writing.
- **Every exported name has a doc comment for `go doc` and pkg.go.dev**: `jwt.Middleware` (its comment had slid onto an internal function), the `BadRequest`/`NotFound`/... helpers and `MemoryStore.Load`, `Save` and `Delete` had none. A test keeps it that way.
- **The `jwt.Issue` docs say which claims `Claims` can set.** They said `Claims` could not override `sub`, `iss` or `aud`, but those were kept when `Subject`, `Issuer` or `Audience` was empty, which is how to issue a token for several audiences. The docs now describe that; `exp` and `iat` are always Issue's, as before.
- **The `tracing` docs say that `SampleRatio: 0` means the default (every trace)**, not "sample nothing", which the old wording ("0..1") suggested. To record almost nothing, use a small ratio such as `0.001`.
- **The `tracing` docs describe what is dropped**: a span that finds the queue full (the docs said the oldest data was dropped), and the spans of a failed export, which `Dropped()` also counts.

## [0.21.0] - 2026-11-29

### Security

- **Large integers are validated exactly.** Numbers were compared as `float64`, which holds integers exactly only up to 2^53, so `max=9007199254740992` let `9007199254740993` through, `lt` refused a value just below its bound, and an `oneof` list of large ids accepted a neighbouring id. Integer fields are now compared exactly when the value or the bound is beyond 2^53; smaller numbers take the same fast path as before.

### Breaking changes

- **A `form` field of a type no text value can fill is refused when the route is registered** (a map, a struct without `UnmarshalText`, `[]byte`, a slice of slices), as path, query, header and cookie fields are since v0.20.0. Every request that sent such a field got 400 "invalid value". Strings, numbers, bools, types with `UnmarshalText`, pointers and slices of them, and `*multipart.FileHeader` files are accepted as before.
- **`validate` rules that no value can pass together are refused when the route is registered**: `min=10,max=5`, `gt=5,lt=5`, `len=8,max=5`, or `oneof` values that all break another rule (`oneof=1 2 3,min=10`). Such a field failed for every request that sent it.

### Fixed

- **`Gzip` keeps the final status after 103 Early Hints.** It took the 103 for the status: the handler's 201 was dropped and the client got 200. Informational statuses now go out at once.
- **`Gzip` reads the quality value of `Accept-Encoding`.** Any `q` starting with 0 (`gzip;q=0.8`) was read as a refusal and the response went out uncompressed; only `q=0` (or `0.0`, `0.00`, `0.000`) refuses gzip now.
- **A response compressed by `Gzip` no longer offers ranges.** It kept `Accept-Ranges: bytes`, but a `Range` request is answered uncompressed, so a client resuming a compressed download glued uncompressed bytes onto compressed ones: a corrupt file (text, CSV or JSON served by `Static` or `c.File`). The header is now removed, and a strong `ETag` set by the handler becomes weak, as it names the uncompressed bytes.
- **A `maxsize` too large for an int64 is refused at registration.** `maxsize:"9999999999GB"` wrapped around to a negative number, and a negative maximum meant no size limit at all: the check meant to limit uploads was off.
- **File names in upload validation messages lose invisible format characters**, as `storage` already does when it stores them: a right-to-left override made `evil‮gnp.exe` read `evilexe.png` in the message.

## [0.20.0] - 2026-11-29

### Breaking changes

- **CORS refuses an `AllowOrigins` entry no browser sends**, at startup, like the other configurations that cannot work: a trailing slash (`"https://app.example.com/"`, the usual slip), a path, a query, a user name, uppercase, the default port (`:443`, `:80`) or a wildcard (`"https://*.example.com"`). A browser sends `scheme://host[:port]` in lowercase, so such an entry never matched and CORS silently refused the frontend it was meant for. The panic names the entry and the reason.
- **A route whose method is not uppercase is refused when it is registered** (`Route(app, "get", ...)`, `Handle("Post", ...)`, an empty method). HTTP methods are case-sensitive, so such a route never matched a request: `GET` got 405.
- **A path, query, header or cookie field of a type no text value can fill is refused when the route is registered** (a map, a struct without `UnmarshalText`, `[]byte`, a slice outside a query parameter). It used to be accepted, and every request that sent the parameter got 400 "invalid value", a bug in the code reported as the client's fault. Strings, numbers, bools, types with `UnmarshalText` (such as `time.Time`), pointers to them and, for a query parameter, slices of them are accepted as before.

### Fixed

- **103 Early Hints no longer replace the final status when the access log is installed.** With `Logger()` or `SlogLogger`, a handler that sent 103 and then 201 answered 200 (the 201 was dropped) and the log recorded 103. Informational statuses now pass through, and the status that ends the header is the one sent and logged.
- **`Recover` lets `panic(http.ErrAbortHandler)` cut the connection.** That panic is how a handler (such as `httputil.ReverseProxy`) asks net/http to abort a response half-way, so the client sees it broken. `Recover` turned it into an ordinary error: a truncated stream ended cleanly and looked complete, and a stack trace was logged for something that is not a bug. It is now passed on to net/http, which aborts without logging.
- **An invalid status no longer leaves the client without a response.** An `HTTPError` with a status net/http cannot send (`NewError(0, ...)`, 1000) made it panic while writing the error, with or without `Recover`, and a 1xx answered 200 with the error as body. Such an error is now a 500, and the log names the invalid status. `Status(code)` outside 200–599, which broke every request of the route the same way, is refused when the route is registered.
- **CORS answers only real preflights itself.** Every `OPTIONS` request from an allowed origin was answered 204 by `CORS`, so an `OPTIONS` handler of the app never ran. Only a preflight (an `OPTIONS` request with `Access-Control-Request-Method`, which browsers always send) is answered now; a plain `OPTIONS` request reaches the app, with the CORS headers.
- **`RealIP` reads an address that carries a port** in `X-Forwarded-For` or `X-Real-IP` (`203.0.113.7:51234`, `[2001:db8::7]:443`), as Azure App Service, Front Door and IIS ARR send it. Such an entry was taken for garbage, so the proxy's address stayed: every client shared one rate limit and the logs showed only the proxy.
- **`Endpoint.Call` returns every response outside 2xx as `*HTTPError`**, as its documentation says. A 3xx the `http.Client` does not follow (a 304, or a redirect its `CheckRedirect` stops) counted as success with an empty result.
- **`Serve` serves HTTPS when the server has certificates.** A server whose `TLSConfig` has `Certificates`, `GetCertificate` (as autocert sets) or `GetConfigForClient` was started with `ListenAndServe`: plain HTTP on the port meant for HTTPS, without a word. It now uses `ListenAndServeTLS`.
- **A stop signal at startup no longer kills the process.** `Listen`, `ListenTLS` and `Serve` started the server before catching SIGINT and SIGTERM, so a signal that arrived in between (Kubernetes stopping a pod that had just started, a test sending it as soon as the server answered) ended the process at once: no graceful shutdown, no shutdown hooks. It made a shutdown test fail on CI on macOS. The signals are now caught first.

### Changed

- **`NewServer` (and so `Listen`) gives a request 60 seconds to arrive, body included**, instead of 15. The default multipart limit is 32 MiB, which needed at least 2.2 MB/s to arrive in 15 seconds: an upload from a phone on a weak network was cut off. Slow-header attacks still meet the 5 second `ReadHeaderTimeout`; a client that sends its body a byte at a time now holds its connection for up to 60 seconds instead of 15 (`internal/hostile` measures both).

## [0.19.1] - 2026-11-29

### Security

- **`Static` no longer serves dotfiles on Windows under their 8.3 short names.** Windows also knows each file by a short name without the dot (`.env` is `ENV~1`, `.git` is `GIT~1`), and `Static` refused `/public/.env` but served the same file as `/public/ENV~1`, and `.git/config` as `/public/GIT~1/config` (reproduced on Windows 11). On Windows the opened path is now turned back into its long names and refused when a segment starts with a dot; ordinary files are still served under either name. Linux and macOS have no short names and are not affected.

## [0.19.0] - 2026-11-29

### Security

- **`db.WithConfig` no longer brings back values in the SQL log.** A GORM configuration passed with `db.WithConfig` replaced Aemeath's logger with GORM's own, which writes a failed statement with its values (`VALUES ('ana@example.com')`), so v0.18.0's fix did not reach those apps. A configuration without a `Logger` now gets Aemeath's logger, which leaves the values out; a `Logger` the app sets is kept, and the configuration the app passed is not changed.

### Breaking changes

- **An `example` tag that is not a value of its field's type is refused when the route is registered**, like a wrong `validate` rule: a word for a number (`example:"abc"` on an `int`), a fraction for an integer, a number outside the type (`300` for a `uint8`), `NaN` or an infinity, or invalid JSON for a list or an object. It used to be written into `/openapi.json` as it was, so the document contradicted its own schema. The panic names the field and the example.

### Fixed

- **Every `operationId` in `/openapi.json` is unique**, as OpenAPI requires. An `OperationID` used on two routes, or two paths with the same generated id (`/users/{id}` and `/users/by-id` both gave `getUsersById`), produced the same `operationId` twice, which client generators such as openapi-generator reject or resolve by dropping a method. The first route keeps its id and the next ones get a number (`getUsersById2`), as the functions of `client.ts` already did.
- **The `example` of a field in `/openapi.json` has the type the field has on the wire.** A `json:",string"` number was shown as a number although it travels as a string, an `int64` example above 2^53 lost its last digits (`9007199254740993` became `…992`), and a list or an object (`example:"[1,2]"`) was shown as a string. Lists, objects and types with their own JSON are now decoded from the example's JSON.

### Changed

- **Every public function is now called by a test**, except the deprecated `GroupPATCH` (removed before v1.0): `Ctx.Param`, `Ctx.Authenticated`, the error helpers, `PATCH`, `OperationID`, `db.WithConfig`, `jwt.Verifier.Verify` and the WebSocket writer's `Unwrap` had none. Each new test was checked by breaking the code it covers. Statement coverage 92.9% → 93.6%.

## [0.18.0] - 2026-11-29

### Security

- **The database log no longer contains the values of a statement.** GORM logs failed and slow statements; with the values filled in, a sign-up with an e-mail address already taken wrote that address and the new password hash to stderr (reproduced against PostgreSQL). The SQL is now logged with its placeholders only (`VALUES ($1,$2)`). Apps that pass their own GORM configuration with `db.WithConfig` are not affected.

### Fixed

- **`benchmarks/load`: every row is measured on a server process of its own.** The tool used one process per server for all its rows, and the memory it reports (the runtime's `Sys`) never shrinks, so every `POST /users` row showed the peak of `GET /hello` at the highest number of connections (103 MiB at 50 connections in the November stress test). Each row now starts its own server on a free port, measures it and stops it; reproduced with `-c 50,800`, `POST /users` at 50 connections went from 46.0 to 16.8 MiB for `net/http` and from 41.9 to 12.6 MiB for Aemeath.

### Changed

- **Every Go example in the README and the docs is compiled by a test** (`internal/docclaims`), against the current API, so an example cannot keep a renamed or removed name. Fragments may use `app`, `c`, `ctx` and names you supply (`User`, `handler`); a wrong Aemeath name, field or argument fails the test. It found three examples that did not compile, now fixed: `session.Middleware(/* ... */)` in the CSRF section, the `ping` method of the plugin example, and the `json:"id,string"` field of the large-integer section.
- **The README Quick Start, the middleware example and `examples/basic` no longer call `aemeath.CORS()`**, which lets every origin read the answers; the CLI stopped generating it in v0.7.0. The middleware example shows CORS for one named origin, the middleware table says when CORS is not needed, and `examples/basic` puts `Logger` outside `Recover`, as the README advises. A test fails when an example enables CORS for every origin.
- **The `Every` examples in the README and the jobs guide check its error** (`jobs.ErrClosed` once the runner has stopped) instead of dropping it. A test fails when a docs example drops it again.
- **Getting Started explains who reads `.env`:** not the framework, but `aemeath dev` and `aemeath ts` from CLI v0.7.0 on; `godotenv` remains the way for `go run .` and debuggers. It used to say only that Aemeath does not read `.env`.
- **New docs section "What Aemeath logs"** (Logging, metrics and tracing): every message Aemeath writes and its fields, what is never logged (query string, bodies, headers, cookies), and how secrets still leak (a token in the path, the text of an error, a panic value). The README's middleware table lists the `remote` field it left out. A test checks the access log's fields.
- **The TypeScript guide says which file fits which frontend:** `client.ts` (no imports) and `schemas.ts` (Zod) work with Vue, Svelte, Angular, plain JS, Node and React Native; only `hooks.ts` is React. It also shows how to generate a Flutter, Kotlin or Swift client from `/openapi.json` with OpenAPI Generator. A test checks the imports of the generated files.
- **New docs page "Mobile apps":** the three ways an app calls the API (React Native with the generated TypeScript files, Flutter/Kotlin/Swift with a client generated from `/openapi.json`, plain HTTP), logging in with `jwt` and a Bearer token, and why CSRF and CORS are browser matters: `csrf.Middleware` answers `403` to a client without a session, so register it on the browser's group only.
- **CONTRIBUTING describes how changes are proven:** a test that fails first (red), then passes (green), then fails again when the change is undone or turned around on purpose (mutations). It also lists golangci-lint and the checks CI runs, and the "Where things live" table covers every package.
- **The CLI page of the docs covers CLI v0.7.0:** the framework version in new projects and the check in `generate`, CORS off by default, the paged list route, the SQLite volume in Docker, `.env` in `dev` and `ts`, and how `ts` writes its files.
- **Website:** the version badge no longer says v0.3.1 (it shows no version that can go stale); the example checks the error of `app.Listen` instead of `log.Fatal(app.Listen(...))`, which the README advises against; sessions renew their id at login with `Login`, not `Renew`; Google goes through `oidc` and `oauth2` is for OAuth2-only providers; the mailer requires TLS. A test compiles the website's example.
- The plugins page lists `jobs` and `storage`, and SECURITY.md and the README name `govulncheck` among the checks CI runs.
- **The comparison page was checked again** (November 2026): Huma still defaults to RFC 9457 errors and plugs into Chi, Gin, Fiber and the standard library, with CBOR added by importing a package; Fuego still validates with `go-playground/validator` and plugs into Gin and Echo. The page now says CBOR is optional in Huma.
- **README and website: benchmark numbers for v0.18.0 on Go 1.27.4**, measured on 29 November 2026 on mains power, with every load-test row on a server of its own. Under load Aemeath serves 96 to 98% of `net/http`'s requests per second, on a par with Gin, with 0 errors in about 50 million requests across the load and stress tests; in the microbenchmark it takes 1,880 ns and 12 allocations against 1,210 ns for `net/http` and 2,180 ns for Gin. The old table (2,120 ns, 13 allocations) came from an older release. A new test (`TestWebsiteBenchmarkMatchesTheReadme`) keeps the website's bars, p99 latencies and version in step with the README.

## [0.17.0] - 2026-11-26

### Security

- **`mailer` refuses to send without TLS to a server that does not offer STARTTLS.** It used to fall back to plain TCP, so the message (a password-reset link, say) crossed the network unencrypted, and with a server offering only CRAM-MD5 so did the login exchange; a man in the middle could force that by deleting the STARTTLS offer. `Send` now returns an error before logging in or sending anything. A server on localhost or a loopback address is still reached without TLS. *Breaking:* a relay without TLS on another host (a MailHog container, say) needs the new `Config.AllowPlaintext`.

### Breaking changes

- **`tracing.Config.HTTPClient` replaces `tracing.Config.Client`**, the name the same setting has in `oidc.Config` and `oauth2.Config`. It sends the exports; the default is still a client with a 5-second timeout.

### Fixed

- **`oauth2`: `Exchange` and `UserInfo` called directly use `Config.HTTPClient`**, as its documentation said, with its timeout (10 seconds by default). They used `http.DefaultClient`, which has no timeout, so a provider that stopped answering held the caller for ever. `Complete` already used the configured client.
- **`mailer` sends from a `From` with a non-ASCII display name** (`"Café Team <noreply@example.com>"`). gomail encoded the whole header and then could not parse it back, so every `Send` failed. A long subject is folded so no line passes SMTP's 998-byte limit, and every message now has a `Message-ID`.

### Changed

- **`mailer` no longer depends on `gopkg.in/gomail.v2`**, whose last change is from April 2016 (it also brought `gopkg.in/alexcesaro/quotedprintable.v3`, from 2015, into `go.mod`). The message is built with the standard library (`net/mail`, `mime`, `mime/quotedprintable`): addresses are parsed, so a line break in them is an error; the subject and display names are encoded when they are not plain ASCII; the body is quoted-printable. A `From` or recipient that is not one email address is now refused before connecting. The API is unchanged.

## [0.16.0] - 2026-11-26

### Security

- **`golang.org/x/text` v0.44.0** (was v0.29.0), pulled in by GORM through `db`: fixes [GO-2026-6629](https://pkg.go.dev/vuln/GO-2026-6629) (a panic on crafted input in `secure/precis`) and [GO-2026-5970](https://pkg.go.dev/vuln/GO-2026-5970) (an infinite loop on invalid input), which `govulncheck` found reachable from `db.New`. Go picks the highest version any module asks for, so projects using `db` get the fixed version with this release. `golang.org/x/sync` moves to v0.25.0 with it.

### Breaking changes

- **`aemeath.PrivateNetworks()` is a function that returns a new slice on every call; write `aemeath.RealIP(aemeath.PrivateNetworks()...)`.** It was an exported variable, so any package in the program could change it, for example to `0.0.0.0/0`, and make `RealIP` trust `X-Forwarded-For` from every client: addresses could be spoofed and `RateLimiter` bypassed.
- **`metrics.New(metrics.Config{DurationBuckets: ...})` sets the request-duration buckets; `metrics.DefaultBuckets()` is a function.** The buckets used to come from the package variable `metrics.DefaultBuckets`, which applied to every registry in the process and could be changed by any package. `New()` with no Config keeps the same defaults; `New` takes one Config at most and panics on a second.
- **`Client.BaseURL` is a method: `c.BaseURL()`.** It was the only exported field of `Client`; changing it while requests were running was a data race, which the client's other settings already avoid by being set once by `NewClient`. To call another server, create another `Client`.

### Fixed

- **`metrics` histograms refuse bounds the Prometheus format cannot hold.** A bound listed twice or a NaN produced a duplicate or `le="NaN"` bucket line, and listing `+Inf` printed the `+Inf` bucket twice, so the page was invalid. `Histogram` and `Config.DurationBuckets` now panic at startup on a repeated bound or a NaN, naming the histogram, and accept `+Inf` without writing it twice.

### Changed

- **The `aemeath` package has a doc comment**, so its pkg.go.dev page opens with an overview and a small example instead of an empty page; `examples/client` has one too. A test now fails when a public package has none.
- **CI builds with Go 1.27.4**, the version in the new `toolchain` line of `go.mod`, through `actions/setup-go@v6`, which reads that line. Go 1.27.0 has 13 known vulnerabilities in `net/http`, `crypto/tls`, `crypto/x509` and `os` that Aemeath's code reaches. The `go 1.27` line, the minimum for projects using Aemeath, is unchanged: the `toolchain` line applies only when building Aemeath itself, so it does not make your project download a newer Go. Build your own app with the latest patch release; SECURITY.md, the README and Getting Started now say so.
- **CI runs `govulncheck`** on every push and pull request. It fails when Aemeath's code reaches a known vulnerability in a dependency or in the standard library of the Go version CI builds with, so a new Go security release shows up as a red build until the `toolchain` line is raised.

## [0.15.0] - 2026-11-26

### Breaking changes

- **`ws` uses [`coder/websocket`](https://github.com/coder/websocket) instead of `gorilla/websocket`.** gorilla/websocket was archived in December 2022, revived by volunteers in 2023, and has had no release since June 2024; its type is part of `ws.Upgrade's result, so it could not be replaced after v1.0 without a v2. coder/websocket is maintained by Coder, has no dependencies, and takes a context on every call. `ws.Upgrade` keeps its signature and returns a `*websocket.Conn` of the new package: `conn.Read(ctx)` and `conn.Write(ctx, kind, data)` replace `ReadMessage` and `WriteMessage`, `conn.CloseNow()` (or `Close(code, reason)`) replaces `Close()`, and `errors.Is(err, websocket.ErrMessageTooBig)` replaces `websocket.ErrReadLimit`. A handler that only writes calls `conn.CloseRead(ctx)` once, so pings and the close handshake are still answered. Compression stays off. A refused origin returns `ws.ErrOriginNotAllowed` after answering 403. On shutdown the client still gets close code 1001; a client that does not answer within a second is disconnected.

## [0.14.0] - 2026-11-25

### Breaking changes

- **`storage.Storage` takes a context: `Save(ctx, filename, src)` and `Delete(ctx, filename)`.** A backend over the network (S3, a CDN) needs the request's context to stop when the client leaves or a deadline passes, and adding it to the interface after v1.0 would break every backend. `storage.Local` returns `ctx.Err()` before it writes or deletes. Pass `c.Context()`.
- **Removed the deprecated `aemeath.Storage`, `StoragePlugin`, `LocalStorage` and `NewLocalStorage`** (deprecated since v0.6.0): use `storage.Storage`, `storage.Local` and `storage.NewLocal`, provided with `aemeath.Provide[storage.Storage](app, storage.NewLocal("uploads"))`.
- **`cache.New` panics when `Config.URL` is set together with `Addr`, `Password` or `DB`.** The URL replaced them without a word, so a URL without a password next to `Password` connected without it. The message names the field, not its value.
- **`tracing.Span` exposes its identity through methods**: `TraceID()`, `SpanID()`, `ParentID()`, `Name()` and `Start()` replace the exported fields, which any code could overwrite halfway through a request and so break the exported trace. `Name()` is safe to call while the middleware names the span after its route.
- **`oauth2.New` takes one `oauth2.Config`** (`Name`, `OAuth2`, `UserInfoURL`, `PKCE`, `MaxLoginAge`, `HTTPClient`), like `oidc.Config`. The plugin's settings were exported fields read on every request, so changing one after the server started raced with logins; they are set once now. `New` panics when `Name`, `OAuth2` or `UserInfoURL` is missing. `p.Name()` returns the provider's name. The deprecated `GenerateState` is removed: `Begin` and `Complete` keep the state.
- **`ws.Upgrade(c, ws.Config{...})` replaces the package variables `ws.Upgrader`, `ws.DefaultReadLimit` and `ws.DefaultIdleTimeout`.** They applied to every app in the process, and changing one while a server ran was a data race. `Config` holds `TrustedOrigins` (full origins allowed besides the server's own, the same name as in `csrf` and `session`), `ReadLimit` and `IdleTimeout`; its zero value keeps the defaults, which are now constants. Upgrade takes one `Config` at most. Instead of `ws.Upgrader.CheckOrigin`, list the origins in `TrustedOrigins`.

## [0.13.0] - 2026-11-25

### Breaking changes

- **`aemeath.Logger()` writes the access log to the app's logger** (`app.SetLogger`), as one structured record per request (method, path, status, duration_ms, remote, request_id; 5xx at Error, 4xx at Warn), like `SlogLogger`. It used to print a plain-text line through the standard `log` package whatever `SetLogger` chose, so a JSON app logger still got a text access log. `SlogLogger(l)` keeps writing to another logger, for example a file of its own.
- **`CORS` refuses configurations that would allow nobody**, at startup: more than one `CORSConfig` (the second was ignored) and an empty `AllowOrigins` (no origin was allowed, without a word) now panic with a message saying what to write. A zero `MaxAge` takes the default (a day) like `AllowMethods` and `AllowHeaders` already did, instead of sending no header; a negative `MaxAge` sends none.
- **`Gzip` takes one minimum size**: `Gzip(512, 2048)` panics at startup instead of ignoring the second value.
- **`Ctx.State` is replaced by `c.Set(key, v)` and `c.Value(key)`.** The exported map was made on every request, even when nothing used it; the map behind `Set` is made only by the first `Set`, which saves one allocation per request (plain `GET` 16 → 15, validated JSON `POST` 32 → 31). `session` uses them. `tracing` no longer writes an unread `trace_id` there: `tracing.FromContext(c.Context())` returns the span.

### Fixed

- **`app.Stop()` also marks the app as shutting down**: `ShuttingDown()` reports true and `/readyz` answers 503, as when `Listen` receives a stop signal. A program running its own `http.Server` got a closed `Stopping` channel next to `ShuttingDown() == false` and a healthy `/readyz`. The documentation of `ShuttingDown` now says which signal to use: `Stopping` for ending long work.

### Changed

- **Docs: "Two choices made on purpose"** in the comparison guide: why errors keep their own JSON shape rather than RFC 9457 (and that only errors you create show their message), and why the OpenAPI document is 3.0.3 rather than 3.1.

## [0.12.0] - 2026-11-25

### Breaking changes

- **SQLite moved to its own package: `db.Open(file, models...)` is now `sqlite.Open(file, db.WithModels(models...))`** (`github.com/naufalraism/aemeath/db/sqlite`). `db` imported the SQLite driver, and `db/postgres` and `db/mysql` import `db`, so every PostgreSQL and MySQL project compiled SQLite too (about 1.9 MB of a 25.9 MB binary, measured on Windows). Now a project compiles only the driver it imports, and the three drivers take the same options (`db.WithModels`, `db.WithPool`, `db.WithConfig`). A test checks that `db`, `db/postgres` and `db/mysql` do not compile SQLite.
- **While only TypeScript is written, `db.New` keeps your dialector in GORM's dry-run mode** instead of swapping in an in-memory SQLite database. `sqlite.Open`, `postgres.Open` and `mysql.Open` open no connection then (MySQL no longer asks the server for its version). A dialector of your own given to `db.New` must not connect while it is initialized, or `aemeath ts` needs its server.

### Fixed

- **Docs: the "Two databases" example opened PostgreSQL URLs with `db.Open`**, the SQLite opener, which would have created a file named after the URL instead of connecting. It uses `postgres.Open` now, and a test checks that no example passes a URL from the environment to the SQLite opener.

## [0.11.0] - 2026-11-25

### Security

- **The CSRF token is different in every response.** `csrf.Token` (and the `XSRF-TOKEN` cookie) returned the session's secret itself, the same string every time. In a compressed page that also shows back what a visitor typed, an attacker who can measure response sizes could recover it byte by byte (BREACH). The token is now 32 random bytes followed by the secret XOR those bytes, as in Django and Rails; every such token, and a token in the old format, stays valid until the secret changes at login. Tokens are longer (86 characters instead of 43).

### Changed

- **Docs: "Compression and secrets (BREACH)"** in the authentication guide, with a note in the README middleware table and on `Gzip`: do not compress pages that hold a secret next to what a visitor typed; register `Gzip()` on a group instead. A test checks both claims (CSRF tokens differ in compressed pages; responses under 1024 bytes are not compressed).

## [0.10.1] - 2026-11-25

### Fixed

- **A project that imports `db/postgres` no longer downloads the MySQL driver, and one that imports `cache` no longer downloads miniredis.** `go mod tidy` also records the modules that the tests of imported packages need, and a test of `db` used every driver, a test of `cache` an in-memory Redis. Those tests moved under `internal/`; a test checks that the tests of every public package need no module the package does not.

## [0.10.0] - 2026-11-25

### Added

- **`group.EnableDocs(info)` and `group.EnableClient()`** register `/docs`, `/openapi.json`, `/client.ts`, `/schemas.ts` and `/hooks.ts` under the group's prefix, behind its middlewares: for example API docs that only signed-in admins can open (`/admin/docs`). The document and the client still cover the whole app. `app.EnableDocs` and `app.EnableClient` are unchanged and stay public.

### Fixed

- **`/docs` loads its OpenAPI document by a relative URL** (`openapi.json`). Behind a reverse proxy that mounts the app under a prefix (`/api/docs` outside, `/docs` inside), the page asked for `/openapi.json` at the root of the host, outside the app, and showed nothing.

### Changed

- **Docs: "API docs in production"** in the authentication guide: why `/docs` is public by default, why hiding it is not a protection by itself, and how to put it behind a login (`group.EnableDocs`) or turn it off in production. The README and the TypeScript guide link to it.

## [0.9.0] - 2026-11-25

### Breaking changes

- **`RegisterPlugin` refuses the same plugin twice** with an error. Before, `Apply` ran again and added a second readiness check and shutdown hook (closing the same database twice). Two different plugins of the same type are still two plugins.

### Fixed

- **`Provide` warns when it replaces a value of the same type.** With a main and an analytics database registered in that order, every handler silently read the analytics one. The warning, through the app's logger, names the type and suggests a type of its own for each (`type AnalyticsDB struct{ *gorm.DB }`).
- **`/readyz` shows every readiness check**, numbering checks that share a name (`database`, `database (2)`). Two checks with one name shared one entry, which could read `"ok"` next to a 503.

### Changed

- **Docs check the error of every `RegisterPlugin`**, and the database guide shows how to use two databases (a type of its own for the second).

## [0.8.0] - 2026-11-25

### Added

- **`app.SetLogger(*slog.Logger)`, `app.Logger()` and `c.Logger()`.** The framework's own messages (the cause of a 500, panics, failed readiness checks, the server starting and stopping, warnings at startup) go to one logger you choose, for example JSON for a log collector, instead of the standard `log` package, which only `log.SetOutput` could redirect, for the whole program. Default: `slog.Default()`. `c.Logger()` adds the request's method, path and `request_id`, for a handler's own messages.
- **`session` and `tracing` log through the app's logger.** Session save failures and the "memory store is full" warning carry the request; a tracer registered with `RegisterPlugin` logs export failures through `App.Logger()`, and `tracing.Config.Logger` sets one for a tracer used only as middleware.

### Fixed

- **The cause of a 500 is logged once, with its request.** `AsHTTPError` logged it every time it was called, so `SlogLogger`, `metrics`, `tracing` and an `OnError` handler each added an identical line, and none of them carried the request id or path. The error responder now logs it once, with `request_id`, method and path; `AsHTTPError` logs nothing.

### Changed

- **The framework's log lines are `slog` lines.** Without `SetLogger` they still go through the standard log package, but read like `ERROR aemeath: internal error method=GET path=/x error="..."` instead of `aemeath: internal error: ...`. A search for an exact old line needs updating. `Logger()` (the plain request log middleware) is unchanged.
- **Docs: a Logging section** in "Logging, metrics and tracing" (`SetLogger`, the one-line 500, `c.Logger()`).

## [0.7.0] - 2026-11-25

### Security

- **Session fixation is much harder.** An attacker who planted a real session id in a victim's browser (from a sibling subdomain or a plain-http page) shared the victim's session after a login that did not call `Renew`; nothing warned about the missing call. Over HTTPS the session cookie is now named `__Host-aemeath_session`, which a browser accepts only from the site itself over HTTPS, so the id cannot be planted. New `s.Login(ctx, key, value)` renews the id and sets the value in one call.
- **`oidc.Complete` and `oauth2.Complete` renew the session id on success.** A successful `Complete` is a login, so the app no longer has to remember `Renew`: the id from before the login (which may have been planted) stops working. Calling `Renew` yourself as well is harmless.

### Breaking changes

- **The session cookie is named `__Host-aemeath_session` over HTTPS** (Secure, Path `/`, no `Domain`), instead of `aemeath_session`. **Users who are logged in when you upgrade log in once more.** With `Insecure`, a `Domain` or another `Path` the name stays `aemeath_session`; a `CookieName` you set is kept. A `__Host-` or `__Secure-` `CookieName` that browsers would refuse now panics at startup.

### Changed

- **Docs and examples log in with `s.Login(...)`**, and no longer call `Renew` after `oidc`/`oauth2` `Complete`, which renews the id itself. The auth guide explains the `__Host-` cookie.

## [0.6.1] - 2026-11-24

### Fixed

- **A `bool` parameter accepts `on` and `off`** (any case), in the query, path, headers, cookies and forms. An HTML checkbox without a `value` attribute submits `on` when ticked, which was refused with 400, so a login form with "remember me" failed as soon as the box was ticked. Other values are still refused.
- **`session.MemoryStore` keeps values as JSON, like the Redis store.** On the next request `s.Get("count").(int)` worked with `MemoryStore` and failed on Redis, which returns `float64`: code that passed on a laptop broke in production. Every store now returns numbers as `float64`, structs as `map[string]any` and slices as `[]any`, and refuses a value JSON cannot encode when saving. **If you type-assert session numbers with `MemoryStore`, use `s.Int(key)`.**
- **`Session.Int` reads every integer type.** It understood only `int` and `float64`, so `s.Int("uid")` of a `uint` (a GORM primary key) gave `0` with `MemoryStore`. It now reads `int8`…`int64`, `uint`…`uint64` and a whole `float64`, and gives `0` for a fraction (it used to round `2.5` down to `2`) or a number that does not fit in an `int`.

## [0.6.0] - 2026-11-24

### Security

- **Upgrade if you use `oauth2` login or MySQL.**
  - `oauth2` now has `Begin` and `Complete`, which keep the login `state` in the server-side session and check it. Before, every app had to create, store and compare the state itself, and an app that skipped a step accepted a forged callback (login CSRF). Move to `Begin`/`Complete` (see Added); `GenerateState` is deprecated.
  - `github.com/go-sql-driver/mysql` is upgraded from 1.10.1 to 1.10.2, which fixes a panic on a truncated handshake packet from the server (GHSA-9qjq-77h9-895w) and the reuse of a connection after a failed `LOAD DATA LOCAL INFILE` (GHSA-4v5x-9mc8-gr98). Aemeath does not use the other changed features (`interpolateParams`, `BeforeConnect`).
- **Two apps in one process no longer share their limits.** The body and validation limits were package variables; one app configuring itself while another served was a data race (see Added).

### Upgrading from 0.5

- The four **Breaking changes** below each need a one-line change where you use them: `jwt.Claims` (a map), `mailer.New` and `cache.New` (a `Config`), and `Client` options instead of fields.
- Everything listed under **Deprecated** still works, so the rest of your code keeps building; your editor (gopls) and staticcheck mark the calls to move. They will be removed before v1.0.
- The CLI that generates `aemeath.GET(group, …)` needs this version: update the framework (`go get github.com/naufalraism/aemeath@v0.6.0`) before the CLI.

### Breaking changes

- **`jwt.Claims`, `Verifier.Verify` and `Verifier.VerifyContext` return `map[string]any`** instead of golang-jwt's `MapClaims`, so the public API no longer depends on that library. Reading a claim is unchanged (`claims["role"].(string)`); only code calling `MapClaims` methods such as `GetSubject` needs to read the map instead (or use `jwt.UserID`).
- **`mailer.New` takes a `mailer.Config`**: `mailer.New(mailer.Config{Host: "smtp.gmail.com", Port: 587, Username: …, Password: …, From: …})`. The plugin's fields (`Dialer`, a gomail type, `From`, `Timeout`) are no longer exported; `Config` holds them, plus `SSL` and `TLSConfig`, which were only reachable through the gomail dialer. Port 465 still means TLS from the start.
- **`cache.New` takes a `cache.Config`**, and can now connect over TLS, which managed Redis services such as Upstash or Redis Cloud require (the old `cache.New(addr, password, db)` could not). `cache.New(cache.Config{URL: os.Getenv("REDIS_URL")})` accepts the `redis://` or `rediss://` URL such services hand out; `Addr`, `Password`, `DB` and `TLS` set them one by one. A malformed URL panics at startup. Migrate with `cache.New(cache.Config{Addr: addr, Password: password, DB: db})`.
- **`Client.HTTP` and `Client.Header` are no longer exported.** Code could change the header map while requests read it, a data race (the race detector reported it). Set them once with `NewClient(url, aemeath.WithHTTPClient(h), aemeath.WithHeader(k, v))`; a `Client` is then safe for concurrent use. `BaseURL` stays exported.

### Added

- **Round-trip tests for the Go client**: every parameter source and the body through one shared `Endpoint`, values that need escaping, nil versus zero pointers, a time with nanoseconds and a zone; parameter fields kept out of the body; and the error paths (422 with field errors, a non-JSON error page, 204, a 200 that is not JSON, a response over 32 MiB, an empty path parameter, a cancelled context, an unreachable server).
- **More shutdown tests on a real process**: an open Server-Sent Events stream is ended by the server and the process exits at once instead of waiting out the grace time, and a job that is running when the signal arrives finishes before the process exits.
- **`Route`, `GET`, `POST`, `PUT`, `PATCH`, `DELETE` and `Register` accept a `Group` as well as an `App`**, through the new `Router` interface: `aemeath.GET(api, "/users/{id}", getUser)`. Inside a group the path is relative to its prefix, and its middlewares and options apply, exactly as with the `GroupGET` family. Code that passes an `*App` is unchanged.
- **Limits per app: `App.SetMaxBodyBytes`, `SetMaxMultipartBytes`, `SetMaxRequestBytes` and `SetMaxValidationErrors`.** They were package variables, so two apps in one process (two parallel tests, say) could not have different limits, and one configuring itself while the other served was a data race (the race detector reported it). Call them before the server starts; they panic afterwards. `Ctx.BodyLimits` gives middleware that reads a form itself the same limits; `csrf` uses it.
- **Package `storage`**: `storage.Storage` and `storage.Local` (`storage.NewLocal`), the file storage that was in the core package, unchanged in behaviour. Register it with `aemeath.Provide[storage.Storage](app, storage.NewLocal("uploads"))`. The package uses only the standard library. Its errors start with `storage:` instead of `aemeath:`.
- **`oauth2.Plugin.Begin` and `Complete`**: a login that keeps the state in the server-side session and checks it (constant time, once, within `MaxLoginAge`), like `oidc`. `Complete` returns the token and the user info. Optional `PKCE`; `HTTPClient` (10-second timeout by default) for the exchange and user info. Before, each app created, stored and compared the state itself, and forgetting a step left the login open to CSRF.

### Deprecated

- **`GroupRoute`, `GroupGET`, `GroupPOST`, `GroupPUT`, `GroupPATCH`, `GroupDELETE` and `RegisterGroup`**: use `Route`, `GET`, `POST`, `PUT`, `PATCH`, `DELETE` and `Register` with the group. They still work and will be removed before v1.0.
- **`DefaultMaxBodyBytes`, `DefaultMaxMultipartBytes`, `DefaultMaxRequestBytes` and `MaxValidationErrors`**: use the `App.SetMax…` methods. An app that does not call them still reads these variables, even when they change after `New`, so existing code behaves as before. They will be removed before v1.0.
- **`Storage`, `StoragePlugin`, `LocalStorage` and `NewLocalStorage`**: use the `storage` package. `aemeath.Storage` is an alias of `storage.Storage`, so a storage provided under one name is found under the other, and `LocalStorage` now calls `storage.Local`. They will be removed before v1.0.
- **`FileLoggerPlugin` and `NewFileLogger`**: `SlogLogger` does the same and more (request ID, panics, levels, JSON). Write to a file with `app.Use(aemeath.SlogLogger(slog.New(slog.NewJSONHandler(f, nil))))` and close it with `app.OnShutdown`. They will be removed before v1.0.
- **`oauth2.GenerateState`**: `Begin` and `Complete` handle the state. It will be removed before v1.0.

### Fixed

- **The Go client no longer alters cookie values silently.** A cookie parameter holding `;`, `"`, `\`, a control character or non-ASCII text was sent with those bytes dropped (net/http only logs it), so the server got `ab` for `a;b` and an empty value for `é` while the call succeeded. `Call` now returns an error naming the cookie and sends nothing.

### Changed

- **Docs, README and examples register group routes with `GET(group, …)`** instead of the deprecated `GroupGET`.
- **Docs and README set limits with `app.SetMax…`** instead of the deprecated package variables.
- **Docs, README, SECURITY.md and examples use the `storage` package and `SlogLogger` to a file** instead of the deprecated `LocalStorage`, `StoragePlugin` and `FileLogger`.
- **`examples/basic` logs in to Google with `oidc` and to GitHub with `oauth2` `Begin`/`Complete`**, instead of Google through plain OAuth2 with a hand-made state cookie; `.env.example` has `GOOGLE_REDIRECT_URL` (was `OAUTH_REDIRECT_URL`) and the GitHub variables. The auth guide, README and plugin list describe the new flow.

## [0.5.0] - 2026-11-23

### Security

- **Upgrade if you use sessions or JWT.** Four fixes, each with a test that failed before:
  - a slow request that finished after a logout logged the user back in (below);
  - application code writing `c.State["user_id"]` changed what `jwt.UserID` reported (see Breaking changes);
  - with `session.Middleware` but without `csrf.Middleware`, a `POST` from another site was served (see Breaking changes);
  - `?price=NaN` passed `validate:"gte=0,lte=100"` (see Fixed).
- **Overlapping requests of one session no longer erase each other, and a logout stays a logout.** Each request saved the whole session it had loaded, so a slow request erased what a faster one saved under another key, and a slow request that finished after a logout stored the session again: the user was logged back in, with a fresh cookie. A request now saves only the keys it changed, on top of what the store holds when it finishes, and does not store a session that was ended meanwhile (`Destroy`, `Renew`, expiry). Two requests changing the same key: the last one still wins. Works with any `session.Store`; costs one extra `Load` on requests that change the session.

### Breaking changes

- **Removed `App.WriteTypeScriptClient`**, an older duplicate of `WriteTypeScript` that wrote only client.ts and not atomically (an interrupted write could leave half a file). Use `app.WriteTypeScript(dir)`, which writes client.ts, schemas.ts and hooks.ts.
- **Removed `cache.Plugin.Set` and `Get`**, one-line wrappers over the Redis client. Handlers already get the client from `cache.From(c)`; use `client.Set(ctx, key, value, ttl).Err()` and `client.Get(ctx, key).Result()`.
- **`metrics.RouteOf` and `tracing.ParseTraceparent` are no longer exported.** They were helpers of the metrics and tracing middleware; keeping them public would have made their behaviour a promise.
- **`Plugin` no longer has `Name()`**, and the built-in plugins no longer have the method. It was never read: `RegisterPlugin` only calls `Apply`. Your own plugins keep compiling (an extra `Name` method is allowed) and can drop it; only code that called `Name()` on a built-in plugin breaks.
- **Float parameters are plain decimal numbers.** A float from the path, query, a header, a cookie or a form no longer accepts digit separators (`1_000`) or hexadecimal floats (`0x1p4`): they get 400, as they already did for int fields and in JSON bodies. `+5`, `.5`, `5.`, `1e3` and leading zeros are still accepted.
- **The verified identity no longer lives in `c.State`.** `jwt.Middleware` stored the token's subject under `c.State["user_id"]` and its claims under `"jwt_claims"`, and `RequestID` the id under `"request_id"`. Application code could overwrite them: a middleware keeping `c.State["user_id"]` for an audit log, filled from the query, made `jwt.UserID` report `"admin"` for alice's token. They are now kept where only their package can write them; read them with `jwt.UserID(c)`, `jwt.Claims(c)` and `c.RequestID()` as before. Removed: `jwt.StateClaims`, `jwt.StateUserID`, `aemeath.StateRequestID`.
- **`tracing.Span` no longer exports the fields that change** (`Attrs`, `Error`, `EndTime`, `Sampled`). Writing `span.Attrs[k]` directly skipped the lock and raced with the exporter (caught by the race detector). Use `SetAttr`, `SetError` and `End` as before; read the sampling decision with `span.Sampled()`. `TraceID`, `SpanID`, `ParentID`, `Name` and `Start` stay exported, to be read only.
- **`session.Middleware` refuses cross-origin writes (403).** Cookies are sent with requests a hostile page triggers; with only the session middleware installed, a `POST` from another site was served. It now applies `net/http.CrossOriginProtection` (by `Sec-Fetch-Site`, or `Origin` on browsers without it) to `POST`, `PUT`, `PATCH` and `DELETE`. Same-origin pages, reads, curl, mobile apps and webhooks are unaffected. A front end on another origin (including another subdomain) must be listed in the new `session.Config.TrustedOrigins`, also when it is already in `csrf.Config.TrustedOrigins`; `AllowCrossOrigin: true` turns the check off.

### Added

- **A list of the public API** in `testdata/api.txt`, checked by `go test`: every exported function and method with its signature, type, field, constant and variable. A change to the public API now shows up in the diff of that file instead of slipping in by accident (`go test -run TestPublicAPI -update-api .` after an intended change).
- **Server limit tests.** `NewServer`'s documented timeouts and header limit are checked, and so is their effect on a real port: a header past 64 KiB is answered 431, and a client that sends its headers a byte at a time (slowloris) is cut off by `ReadHeaderTimeout`. `ListenTLS` is tested end to end with a self-signed certificate (HTTPS answered, plain HTTP refused, a clean stop on a signal, an error for a missing certificate).
- **Shutdown tests on a real process.** The test binary starts itself again as a server and is stopped the way Docker, Kubernetes or a terminal does it (SIGTERM on Unix, Ctrl+Break on Windows): an in-flight request finishes, the hooks run, the port closes and the process exits with status 0; with a short grace time the process gives up on a stuck request and still exits.
- **One contract for every `session.Store`.** `internal/storetest` checks loading a missing id, the round trip, that a save replaces the whole session, empty sessions, delete, expiry, that saving again restarts the TTL, that callers cannot change what is stored through the maps they pass or get back, and concurrent use. `MemoryStore` and the Redis `cache.SessionStore` both pass it; a store that keeps the caller's map and ignores the TTL fails two of its cases.
- **Fuzz targets for `RealIP` and `Static`.** `FuzzRealIP` checks that an untrusted peer can never change its address, that the address handlers see is always a valid `host:port` taken from the headers, and that the right-most untrusted hop wins; `FuzzStaticPaths` checks that no path (`../`, `%2e%2e`, `..\`, dotfiles, ...) ever serves a file outside the folder or a dotfile, and that none answers 500. About 1.5 million inputs each found nothing beyond the zone bug fixed above.
- **Golden files for the generators.** `examples/tscheck/testdata/golden` holds the `client.ts`, `schemas.ts`, `hooks.ts` and `openapi.json` generated for the example app, and `go test ./...` fails when the output changes, showing the first line that differs; `go test ./examples/tscheck -update` rewrites them after an intended change. A second test checks that two runs give the same bytes.
- **`jwt.Verifier.VerifyContext(ctx, token)`**, used by `oidc` for the ID token: with a JWKS the key lookup stops waiting when `ctx` ends. `Verify` is `VerifyContext` with `context.Background()`.
- **`benchmarks/load`: a load test over real TCP.** It starts `net/http`, Aemeath and Gin as separate processes with the same two routes (`GET /hello`, and `POST /users` with validation), checks that each one refuses bad input, then measures requests per second, p50/p95/p99 latency, errors and process memory. `go run ./load all` from `benchmarks/`.

### Fixed

- **`NaN` and infinities no longer slip through binding and validation.** NaN compares false with everything, so `?price=NaN` passed `validate:"gte=0,lte=100"` and reached the handler (a response echoing it then failed with 500); infinities passed any rule without the matching bound. A float from the path, query, a header or a cookie that is not a finite number is now refused with 400, and `min`, `max`, `gt`, `gte`, `lt` and `lte` refuse NaN with 422 wherever it comes from (a float read with `json:",string"` can be `"NaN"`).
- **`RealIP` ignores addresses with an IPv6 zone** in `X-Forwarded-For` and `X-Real-IP`. A zone (`fe80::1%eth0`) only names an interface of the machine that wrote it, and any text was accepted as one: `::%[` became the `RemoteAddr` `[::%[]:4000`, which `net.SplitHostPort` rejects. Found by the new `FuzzRealIP`.
- **JWT with a JWKS: the key lookup follows the request.** It used `context.Background()`, so a request whose client had left still waited for a slow JWKS endpoint until the HTTP client's timeout (3 s in the test, 10 s by default); it now stops with the request. The fetch itself is shared and now runs detached from the request that started it, bounded by the client's timeout: before, when that request went away, every other request waiting for the same key failed with `context deadline exceeded`.

### Changed

- **`LocalStorage.IsAllowedFile` is deprecated** and will be removed in v1.0. It trusts the extension the client chose: an HTML page named `photo.png` passed it. Use the `accept` tag on a `*multipart.FileHeader` field, which checks the file's bytes (that file gets 422). `examples/basic` now uploads this way.
- **README links the website, the documentation and the CLI**, and the website's CLI section lists `aemeath ts` and `aemeath help`; its terminal example shows the `💡 All commands: aemeath help` line that `aemeath new` prints since CLI v0.4.2.
- **README and website: load-test and stress-test results.** Under load over TCP Aemeath serves 96 to 99% of plain `net/http`'s requests per second, on a par with Gin, with 0 errors in about 21 million requests; up to 1,600 connections none of the three servers returned an error. The microbenchmark stays in the README, now labelled as such.

## [0.4.2] - 2026-11-22

### Security

- **`Static` no longer follows a symbolic link out of its folder.** A link such as `public/link.txt -> ../secret.txt` (or a link to a directory such as `/etc`) served the file it pointed to with `200`. Files are now opened with `os.OpenInRoot`, so a link that resolves outside the folder is a `404`; links that stay inside, and a folder that is itself a link, still work.
- **The OIDC token exchange has a time limit.** Without `Config.HTTPClient` it used `http.DefaultClient`, which has none (discovery already used a 10-second client), and x/oauth2 may try a second request, so a slow provider held the login callback for 2 × its delay (30 s against a 15 s token endpoint). The exchange now uses the same client as discovery and one time limit for the whole exchange: the client's timeout, or 10 seconds.
- **`tracing.Config.IgnoreIncomingSampling`** (new, off by default): a service that faces the internet can make the sampling decision itself, so a client cannot send `traceparent: ...-01` to have every request traced and exported despite a low `SampleRatio`. The trace ID still continues. Off by default, because behind your own services a trace sampled upstream should stay complete.
- **A crawler following the OIDC login link no longer fills the session store for a day.** Every `GET` of the login page (`oidc.Provider.Begin`) created a session that lasted the session TTL (24 hours); 150 such requests filled a store capped at 100, so real users got no session and could not log in until they expired. For a visitor without a session, `Begin` now saves it for `MaxLoginAge` (10 minutes); after the login it is saved with the usual TTL. New: `session.Session.IsNew` and `ExpireIn`.
- **`LocalStorage.Save` replaces the characters Windows refuses in a file name** (`<>:"|?*`) with `_`, on every OS. On NTFS a colon names a stream: an upload called `x.html::$DATA` was stored as the page `x.html`, past the `.html` → `.html.txt` rename, and `a.png:evil.html` wrote a hidden stream. Names with `?` or `*` also failed to save on Windows.
- **The Zod schema of an optional `json:",string"` field accepts the string `"null"`**, which encoding/json reads as "not sent", like JSON `null`; a required one still refuses it. (Floats with `,string` remain stricter in Zod than on the server, which also takes forms such as `"NaN"`, `"0x1p4"` and `"1_000"`.)

## [0.4.1] - 2026-11-18

### Fixed

- **A struct tag Go cannot read is refused at startup.** `validate:"required,pattern=^\d{5}$"`, the form the validation guide showed, is not a valid Go string (`\d` is not an escape), so `reflect` returned no `validate` tag and the field lost every rule, `required` included, on the server, in the Zod schemas and in OpenAPI, without a word (only `go vet` warned). Registration now panics and names the field; the guide shows `\\d`.
- **`null` for an optional field of a JSON body** is accepted by the generated Zod schemas, TypeScript types (`note?: string | null`) and OpenAPI, as it is by the server, which reads `null` as "not sent" for any type. Zod used to refuse `{"note": null}` for a non-pointer field that the server accepted. A required field, or a non-pointer struct with a required field, still refuses `null` everywhere.
- **`json:",string"` integers in the Zod schemas** are checked against the range of their Go type and accept a leading `+` where encoding/json does (Go 1.27). `"9223372036854775808"` for an `int64` passed the schema and the server answered `400 invalid JSON body` without naming the field; `"+5"` was refused by the schema and accepted by the server.
- **The generated TypeScript compiles with `exactOptionalPropertyTypes`** (and the other "strictest" options): optional properties are typed `T | undefined`, which is what Zod's `.optional()` produces, and the client passes `body: null` instead of `undefined` to `fetch`. Three errors before; CI now type-checks with those options too.

## [0.4.0] - 2026-11-18

### Fixed

- **A full `session.MemoryStore`** gives new visitors no session, as documented, instead of answering `500`: the handler's response is sent without a session cookie, and one line a minute is logged instead of one per request. Under a flood of one-time visitors, the `500` made clients retry requests whose work (a queued job, a database write) was already done.
- **`pattern` in the generated schemas** matches the same strings as on the server. The JavaScript regular expressions had no `u` flag, so a pattern with a range of emoji (`[😀-😂]`) made schemas.ts throw a SyntaxError when imported, breaking every schema, and `.`, `[^a]`, `\s`, `\S`, `(?m)` and `(?i)` matched other strings than Go (`"\r"`, an emoji, U+3000, the Kelvin sign...). Patterns are now translated for u-mode JavaScript, including `\pL`, `\p{Greek}`, POSIX classes, `\Q...\E`, octal and `\x{...}` escapes, escaped punctuation and literal braces; the few without a faithful translation are left to the server.
- **Number ranges in the generated schemas**: Zod and OpenAPI now carry the range of `int8`, `int16`, `int32`, the unsigned types and `float32`, which encoding/json enforces. `128` for an `int8` or `-1` for a `uint` passed the Zod schema and came back 400.
- **`required` in the generated schemas** now means what it means on the server: a non-empty string, list or map (`.min(1)` in Zod, `minLength`/`minItems`/`minProperties: 1` in OpenAPI). Zod accepted `""`, `[]` and `{}`, which the server refuses with 422. `min`, `max` and `len` on maps are now checked by Zod too.
- **JSON names follow encoding/json exactly** in OpenAPI, the TypeScript client, the Zod schemas and validation errors. A json tag name with a character encoding/json refuses (`json:"price€"`, a quote, a backslash, an emoji) used to be documented while encoding/json sends the Go field name; `json:"-,"` (a field named `-`) was left out; an embedded struct tagged `json:",omitempty"` was described as one field instead of being flattened, and one tagged `json:"-"` was described although encoding/json leaves it out (its path and query fields are still bound).
- **Two fields with the same JSON name at the same depth** (both tagged or both untagged, for example through two embedded structs) are refused when the route is registered: encoding/json sends and reads neither, while the generators documented one.
- **TypeScript and Zod** string literals are written as JavaScript, not Go: `strconv.Quote` wrote characters above U+FFFF that are not printable as `\U000e0067`, which JavaScript reads as `U000e0067`. A `oneof` with a subdivision flag emoji (🏴󠁧󠁢󠁳󠁣󠁴󠁿) was refused by the generated schema while the server accepted it.
- **Groups** collapse repeated slashes in the prefix and in route paths: `app.Group("/api//")` registered its `"/"` route as the catch-all `/api/`, and `Group("//")` panicked. `"//x"` now joins as `/x`.
- **The request target `*`** (as in `OPTIONS *`) is answered `400`, like `net/http.ServeMux`, instead of `404` or `405`.
- **A client that leaves before the response** is recorded as `499` (`aemeath.StatusClientClosedRequest`), not as a `500` with "internal error: context canceled" in the log: a handler that returns an error wrapping `context.Canceled` is no longer counted as a server error by the Logger, metrics and tracing. `context.DeadlineExceeded` stays a `500`.
- **JSON names on Go 1.27:** encoding/json now runs on encoding/json/v2 by default and reads names in json tags differently (`json:"price€"` is used as is; `json:"we\"ird"` is `we`). The TypeScript client, the Zod schemas, OpenAPI and validation errors follow the rule of the Go version in use (`GOEXPERIMENT=nojsonv2` keeps the old one).
- **Tests on Windows:** the Node tests import zod by `file://` URL, and the `0600` file-mode check of `LocalStorage` runs on Linux and macOS only.
- **CI and the README** fuzz exactly `FuzzBind` (`-fuzz '^FuzzBind$'`); the old pattern also matched `FuzzBindMatchesEncodingJSON`, and `go test` refuses to fuzz two targets.

### Security

- **`LocalStorage.Save`** replaces control characters and invisible formatting characters (newline, tab, NUL, right-to-left override, zero-width space) in the stored name with `_`. `evil\u202Egnp.exe` displayed as `evilexe.png`, and a newline in a name forged lines in logs that print it. Ordinary letters in any script are kept.
- **`CORS`** sends `Vary: Origin` on every response unless `*` is the only allowed origin, also on responses to origins it does not allow and to requests without an Origin header. A shared cache could store one of those and serve it, without CORS headers, to the allowed front end.
- **`ws.Upgrade`** pings every 30 seconds and closes a connection whose client has not answered for 60 (`ws.DefaultIdleTimeout`, `0` to turn it off). net/http's timeouts end when a WebSocket takes the connection over, so a silent client used to hold a connection and a goroutine forever. Browsers answer pings by themselves; if you set your own `PongHandler`, extend the read deadline in it.
- **`csrf.Middleware`** refuses an unsafe request from a visitor that was never given a token before reading the body. It used to parse a form body of up to 32 MiB (spilling to temporary files) first, on any POST route, for any client.
- **Validating a map** turns each key into text once instead of twice per comparison while sorting: a 1 MiB body with 100,000 keys took 615 ms and 118 MB, now 116 ms and 25 MB. Keys that implement `encoding.TextMarshaler` are now named in error paths the way JSON writes them.
- **Validation** stops after `aemeath.MaxValidationErrors` errors (100 by default, `0` for no limit). A 1 MiB JSON body of empty objects used to produce 349,517 errors and a 25 MB response.
- **`Static` and `Ctx.File`** send `X-Content-Type-Options: nosniff` on every file, and a file whose extension has no known type ("note", "report.dat") as `application/octet-stream` instead of a type guessed from its content. An uploaded file that started with `<!doctype html>` used to be served as `text/html` (stored XSS) even though `LocalStorage` renames `.html`, `.svg` and `.js` uploads.
- **Server-Sent Events** get a write timeout per event (`aemeath.DefaultSSEWriteTimeout`, 10 seconds; `SSE.SetWriteTimeout` changes it, `0` turns it off). A client that stopped reading but kept the connection open used to block the handler in `Send` forever.
- **Request bodies are capped by default (breaking):** every body, including one a handler reads itself from `c.R.Body`, stops at `aemeath.DefaultMaxRequestBytes` (by default the larger of the JSON and multipart limits, 32 MiB), and returning the read error answers `413`. A raw handler used to read any amount (300 MB in the test). For larger uploads put `MaxBodySize(n)` on the group; it now replaces the default cap instead of nesting inside it, and `MaxBodySize(-1)` removes it.
- **Request headers are limited to 64 KiB (breaking)** by `NewServer` (`aemeath.DefaultMaxHeaderBytes`; net/http's default is 1 MiB). Larger headers get `431`. 200 clients sending 1000 KB of headers each took the heap from 51-86 MB down to 7-15 MB.

### Documentation

- The README's performance section now separates the one-machine timings from the allocation counts, which are measured by `BenchmarkHelloRoute` and `BenchmarkValidatedJSONPost` (16 and 32 allocations with Go 1.27, the version in `go.mod`; the test that checks them is skipped on other Go versions, whose counts differ).
- Corrected: the OpenAPI `<Type>Input` components (an operation's own input struct is inlined), the TypeScript types of nil slices and maps, the per-hook shutdown limit, what `jwt.Middleware` and `RateLimiter` actually enforce in `SECURITY.md`, and the comparison page, which still said there was no job runner and no metrics or tracing.
- The README has a section on behaviour under pressure (shutdown, slow clients, no connection limit, `Timeout` and handlers that ignore their context), each point tested in `internal/hostile`.
- `internal/docclaims` tests the statements made in the README and `docs/` against the running framework, so a claim that stops being true fails the build.

### Performance

- A JSON body is decoded a second time (to learn which keys were sent) only when a validated value is empty, instead of on every request with validation rules. A body whose validated values are filled in costs 35 allocations instead of 46 for two fields (measured with Go 1.24), and a 200-item list about 40% less time and memory. Validation results are unchanged; a test and a fuzz target compare both ways.

### Added

- `App.SetShutdownTimeout(d)`: how long requests in flight get to finish after SIGINT/SIGTERM (`aemeath.DefaultShutdownTimeout`, 10 seconds, which used to be fixed). When it runs out their connections are closed and their clients get no response.

### Changed

- **Validation (breaking):** `email`, `url` and `uuid` are now defined once and used by the server, the Zod schemas and OpenAPI alike. `email` requires a dot in the domain (`a@b` and `a@[127.0.0.1]` are refused; non-ASCII addresses are still accepted). The Zod schemas no longer accept non-http(s) URLs such as `javascript:` or `ftp:`.
- **Validation (breaking):** in a JSON body, a key that is present is now validated even when its value is empty. `{"website": ""}` fails `url`, `{"tags": []}` fails `min=1` and `{"kind": 0}` fails `oneof=1 2`; before, rules were skipped for every empty value. Leave the key out or send `null` for "no value". Forms and query strings are unchanged (an empty value is not sent). This matches the generated Zod schemas.

## [0.3.1] - 2026-11-14

### Fixed

- **`session.MemoryStore`** no longer grows without bound: expired sessions are swept automatically and live sessions are capped at 100,000 (`WithMaxSessions` changes it). When full, new visitors get no session until older ones expire; existing sessions are unaffected.
- **`/docs`** now loads the Scalar viewer from a pinned version instead of the latest release.

## [0.3.0] - 2026-11-12

### Added (authentication, databases, forms, observability)

- **`aemeath/db/postgres` and `aemeath/db/mysql`**: PostgreSQL and MySQL/MariaDB for the `db` plugin through `db.New(dialector, opts...)`, with `db.WithModels`, `db.WithPool` (default 25 open / 5 idle / 30 minutes) and `db.WithConfig`. Errors are translated across databases (`TranslateError`), `db.Translate` maps them to 404/409, and MySQL always scans times into `time.Time`. The same test suite runs against SQLite, PostgreSQL and MySQL. **Your `go.mod` needs `gorm.io/driver/postgres`, `gorm.io/driver/mysql` and `github.com/go-sql-driver/mysql`: run `go mod tidy`.**
- **`aemeath/session`**: server-side sessions with random 43-character ids in an `HttpOnly`, `Secure`, `SameSite=Lax` cookie. Unknown ids are never adopted, `Renew` deletes the old session (fixation defence), `Destroy` for logout, sliding expiry, `MemoryStore`; **`cache.NewSessionStore`** keeps them in Redis.
- **`aemeath/csrf`**: token stored in the session, `X-CSRF-Token` header, Origin check with `TrustedOrigins`, optional readable cookie for front-end libraries.
- **`aemeath/jwt`**: public-key verification (`PublicKey`: RS*/PS*/ES*/EdDSA), `JWKSURL`/`JWKS` with caching, rotation handling and rate-limited refresh (https only; RSA keys under 2048 bits rejected), `Issuer`, `Audience`, `Leeway`, algorithm-confusion defence, `jwt.Issue`, and `jwt.NewVerifier` for use outside middleware.
- **`aemeath/oidc`**: OpenID Connect login (discovery that must match the issuer exactly, PKCE S256, nonce, single-use state, ID-token verification through JWKS, `azp` check), built on the session.
- **Forms and uploads** in the core: the `form:` tag (urlencoded and multipart), `*multipart.FileHeader` and `[]*multipart.FileHeader` fields, `accept` (checked against the file's bytes) and `maxsize` tags, `DefaultMaxMultipartBytes` (32 MiB), temporary files removed after the handler, form values never read from the URL. OpenAPI documents them as `multipart/form-data` or urlencoded bodies; the TypeScript client sends `FormData`; Zod schemas use `z.instanceof(Blob)`.
- **`aemeath/metrics`**: Prometheus text exposition with counters, gauges and histograms, an HTTP middleware labelled by route pattern (never the raw path; unmatched requests share one series), a cap on label combinations.
- **`aemeath/tracing`**: W3C `traceparent` propagation, server and child spans, and an OTLP/HTTP (JSON) exporter with a bounded queue that never blocks a request. Not the OpenTelemetry SDK.
- **CI** now runs the framework tests on Linux, Windows and macOS, runs the database tests against real PostgreSQL and MySQL services, and builds the documentation site (deployed to GitHub Pages from `main`).
- **Documentation**: guides for authentication, databases, forms, metrics and tracing, and a tutorial whose finished code is `examples/notes` (tested in CI).

### Changed

- The `db` plugin's default GORM logger no longer logs "record not found" as an error, and logs only warnings and above. Pass `db.WithConfig` to restore the old behaviour.

## [0.2.0] - 2026-11-03

### Breaking changes

- **Plugins moved to their own packages**, so the core has no third-party dependencies and `go get` no longer pulls gorm, redis, gomail or oauth2 into every project. Services are now provided and read with typed getters instead of `c.State`. See the table in the README ("Upgrading from the first versions"): `aemeath/jwt`, `aemeath/db`, `aemeath/cache`, `aemeath/mailer`, `aemeath/oauth2`, `aemeath/ws`. `NewDBPlugin`/`OpenDB` and the example `User` model were removed from the core.
- **Validation failures are `422`** with `{"error":"validation failed","errors":[{field, rule, message}]}` (they were `400` with one message). All failures are reported together.
- Validation errors name path/query/header/cookie fields by their parameter name, not the Go field name.
- Embedded structs in input types are now supported (they used to panic).
- The OpenAPI document uses `components.schemas` with `$ref` (input types are named `<Type>Input`), so a consumer that expected inline schemas must follow the references.
- Generated TypeScript: required pointers are no longer `| null`, required non-pointer structs are no longer optional, nil slices/maps in responses are `| null`.

### Fixed (late)

- **`log.Fatal(app.Listen(...))` exited with status 1** after every clean shutdown (`log.Fatal(nil)` prints `<nil>` and exits 1), so Docker, Kubernetes and CI saw a crash. The README, docs, example and CLI template now check the error instead, and a test keeps the idiom out of the docs.

### Added (jobs, shutdown, database)

- **`aemeath/jobs`**: background jobs with a bounded queue, a worker pool, retries with exponential backoff, periodic jobs (`Every`, never piling up behind a slow run), panic recovery, `Stats()`, and a clean shutdown. In-memory only: waiting jobs are lost if the process crashes.
- **`App.OnShutdown`**: hooks that run when the server stops, in reverse order, within 10 seconds; a failing hook does not stop the others. They do not run when the program only writes TypeScript (`AEMEATH_TS_OUT`).
- The `db` and `cache` plugins now close their connection at shutdown (`db.Plugin.Close`, `cache.Plugin.Close`).
- Tests for the `db` package against a real SQLite database (they close it, because Windows cannot delete an open database file), and for shutdown hooks.

### Added

- **`AEMEATH_TS_OUT`**: when set, `app.Listen`/`Serve`/`ListenTLS` write the TypeScript files there and return without serving. It is what `aemeath ts` and `aemeath dev --ts-out` use. `WriteTypeScript` now skips unchanged files and writes atomically.
- **Validation rules**: `min`, `max`, `len`, `gt`, `gte`, `lt`, `lte`, `oneof`, `email`, `url`, `uuid`, `pattern`, with nested paths (`items[1].qty`), startup panics for invalid rules, and `aemeath.ValidationError` for handler-side checks.
- **OpenAPI**: reusable components and `$ref` (recursive types work), validation constraints, `description`/`example` tags, `400`/`401`/`422`/`500` responses, Bearer security scheme (`RequireAuth`), header and cookie parameters, `nullable`, `Description`, `Deprecated`, `Group.Options`.
- **TypeScript**: `schemas.ts` (Zod schemas that apply the server's rules) and `hooks.ts` (TanStack Query v5), `ApiError.errors`, header parameters, `oneof` literal unions, JSDoc constraints, `WriteTypeScript(dir)`. `EnableClient` now serves `/client.ts`, `/schemas.ts` and `/hooks.ts`.
- **Binding**: `header:` and `cookie:` sources, `encoding.TextUnmarshaler` types (`time.Time`, UUIDs), embedded structs.
- **Typed dependencies**: `Provide`, `Get`, `MustGet`, `Lookup`.
- **Responses**: `Handled` output type, `Ctx.Redirect`, `File`, `Text`, `SetCookie`, `Ctx.SSE()` (Server-Sent Events), `App.OnError`, `AsHTTPError`.
- **Operations**: `RequestID`, `SlogLogger`, `Gzip`, `Timeout`, `EnableHealth` (`/healthz`, `/readyz`) with `AddReadyCheck` (the database and cache plugins register their own).
- **Testing**: `aetest.NewClient` (typed in-process client), a binding fuzz test, and tests for the JWT, WebSocket, cache (miniredis) and OAuth2 packages.
- `jwt.Claims`, `jwt.UserID`, `oauth2.From`, `oauth2.GenerateState`, `ws.Upgrader`.
- Process: `SECURITY.md`, `CONTRIBUTING.md`, issue and pull request templates, a comparison page, and CI that also checks the core stays dependency-free, fuzzes the binder briefly and type-checks the generated TypeScript.

### Fixed

- **Crash:** registering a recursive input/output type (for example a tree with `Children []*Node`) overflowed the stack at startup.
- **405 Method Not Allowed** was reported as 404. It is now a proper 405 with an `Allow` header.
- 404 and 405 responses (and plain `OPTIONS`) now pass through the global middlewares, so they are logged, rate limited, and carry CORS and security headers.
- **Sibling groups shared middlewares:** `Group.Group` could overwrite a sibling's middleware through slice aliasing.
- `GroupGET(g, "/", ...)` registered a catch-all subtree (`/admin/` matched `/admin/anything`). It is now an exact match on the prefix.
- `Group.Use` called after routes were registered had no effect; it now applies like `App.Use`.
- **Rate limiter** window was anchored to the last request instead of the first, so a slow client could be blocked forever. Its cleanup goroutine (which could never be stopped) is gone, and `429` responses now carry `Retry-After`.
- Go client dropped pointers to zero values (`*int` pointing to `0`, `*bool` pointing to `false`) from the query string.
- `validate:"required"` is now allowed on slices and maps (it used to panic at startup).
- Validation errors for `path`/`query` fields now use the parameter name instead of the Go field name.
- Responses with status 204/304 no longer try to write a body.
- `Logger()` hid `http.Flusher`, which broke streaming responses (SSE).
- Oversized request bodies return **413** instead of 400; non-JSON bodies return **415** instead of a confusing "invalid JSON".
- `LocalStorage` could overwrite a file uploaded with the same name within the same second; stored names now contain a random component.
- TypeScript/OpenAPI generation now flattens embedded structs like `encoding/json` does, and marks nil-able slices and maps as nullable.
- The generated TypeScript runtime no longer throws a `SyntaxError` on non-JSON error bodies.
- GCS and S3 provider templates: GCS upload errors on `Close` were ignored; names could collide.

### Security

- `LocalStorage` now creates uploaded files with mode `0600` in a `0750` directory (it was `0644`/`0755`, readable by every user on the server). If another program must read them (a reverse proxy serving `/uploads`, for example), set `FileMode` and `DirMode`.
- `Static` no longer lists directory contents.
- `JWTMiddleware` panics on an empty `SecretKey`, only accepts HS256/384/512, and requires an `exp` claim unless `JWTConfig.AllowNoExpiry` is set.
- WebSocket upgrades are same-origin by default (was: any origin). Configure `WebSocketUpgrader.CheckOrigin` to allow others.
- `CORS` panics if `AllowCredentials` is combined with the `*` origin; a partial `CORSConfig` keeps the default methods and headers.
- `SecurityHeaders` sends `X-XSS-Protection: 0`, `Referrer-Policy`, and HSTS (TLS only).
- The access logs escape the request path, so crafted URLs cannot forge log lines.
- OAuth2 example now uses a random `state` checked in the callback.

### Added (smaller items)

- Query parameters can be slices (`?tag=a&tag=b`) in the server, Go client, and TypeScript client.
- `App.NewServer`, `App.Serve`, `App.ListenTLS` for custom timeouts and TLS.
- `Group.Handle`, `Ctx.Context`, `OpenDB`, `OAuthFrom`, `GenerateState`, `CachePlugin.Close`, `WebSocketUpgrader`, `StateJWTClaims`, `StateUserID`.
- Error helpers: `PayloadTooLarge`, `UnsupportedMediaType`, `TooManyRequests`, `Conflict`, `Forbidden`, `MethodNotAllowed`.
- A startup warning when a `GET`/`DELETE` input has a `json`-tagged field that can never be bound.

### Changed

- All code comments, messages, docs and examples are now in English (error messages such as `"... wajib diisi"` are now `"... is required"`).
- `Static` now goes through global middlewares.
- `OAuthPlugin` stores itself under `oauth_<provider>` (the old `oauth` key remains, last registered wins).
- `NewDBPlugin` is deprecated in favor of `OpenDB`.
- `RateLimiter` panics on non-positive arguments.
- Repository: line endings normalized to LF, `statis_test.go` renamed `static_test.go`, benchmark no longer reuses one `ResponseRecorder`, README benchmark claims softened, unsourced benchmark figures and testimonials removed from the landing page.
