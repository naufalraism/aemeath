# Routing

## Typed routes

A typed route takes an input struct and returns an output value. Aemeath binds and validates the input, and serializes the output as JSON.

```go
type GetUserIn struct {
	ID int `path:"id"`
}

type User struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

aemeath.GET(app, "/users/{id}", func(c *aemeath.Ctx, in GetUserIn) (User, error) {
	return User{ID: in.ID, Name: "Aemeath"}, nil
})
```

Route paths use the Go 1.22 syntax: `/users/{id}`, not `/users/:id`.

## Where input comes from

| Tag | Source | Methods |
| :--- | :--- | :--- |
| `path:"name"` | URL path parameter: the route must have `{name}` (or `{name...}`) | all |
| `query:"name"` | query string (slices use repeated keys: `?tag=a&tag=b`) | all |
| `header:"X-Name"` | request header | all |
| `cookie:"name"` | request cookie | all |
| `json:"name"` | JSON request body | `POST`, `PUT`, `PATCH` |

Types implementing `encoding.TextUnmarshaler` (`time.Time`, UUIDs, ...) can be used as parameters. A `time.Time` is RFC 3339 with an offset (`2026-12-01T00:30:00+07:00` or `...Z`); it keeps that offset, so the handler and the response see the client's zone, not the server's. In a query string the `+` of an offset must be sent as `%2B` (a bare `+` means a space, and the value is refused with a 400); the generated clients do that. Embedded structs are flattened, so a shared `Pagination` struct can carry `query` tags.

A `json`-tagged field on a `GET` or `DELETE` route is never bound, because those requests have no body. Use `query:"..."` instead.

The input can also be a list or a map: `func(c *aemeath.Ctx, in []CreateUser)` takes the whole JSON body, and the rules of `CreateUser` apply to every item (`[2].name`). Such an input has no place for `path` or `query` tags; read those with `c.Param` and `c.Query`, or put the list in a struct, where `validate:"max=100"` can limit it too.

A plain handler registered with `app.Handle` has no input struct; it reads a path parameter with `c.Param("id")` and everything else from `c.R`.

> **A path parameter can hold a slash.** `{name}` matches one segment of the URL as it was sent, and its value is decoded: `GET /files/..%2F..%2Fetc%2Fpasswd` gives `../../etc/passwd`. Never join a parameter to a folder. Open files with `os.OpenInRoot(dir, name)`, which refuses to leave the folder, serve them with `app.Static`, or accept only names you expect: `path:"name" validate:"pattern=^[a-z0-9-]+$"`.

## Changing some fields (PATCH)

A `PATCH` has three cases for a field: not sent (leave it alone), `null` (clear it) and a value. The first two both leave a pointer `nil`, so ask `c.Sent` whether the field was in the body:

```go
type PatchTask struct {
	ID    int     `path:"id"`
	Title *string `json:"title" validate:"min=1,max=120"`
	Due   *string `json:"due"`
}

aemeath.PATCH(app, "/tasks/{id}", func(c *aemeath.Ctx, in PatchTask) (Task, error) {
	task := find(in.ID)
	if in.Title != nil {
		task.Title = *in.Title // a task always has a title: null changes nothing
	}
	if c.Sent("due") {
		task.Due = in.Due // {"due": null} clears it, {} does not get here
	}
	return save(task)
})
```

The name is the JSON name of a field of the input type; any other name panics, so a typing error does not become "never sent". The generated client already accepts `null` for such a field.

## Errors and status codes

```go
aemeath.POST(app, "/users", handler, aemeath.Status(201))

// inside a handler
return User{}, aemeath.NotFound("user not found")
```

Errors are sent as `{"error": "message"}`. Any error that is not an `*aemeath.HTTPError` becomes a generic `500`; its cause is logged once through the app's logger (see [Logging](/guide/observability#logging)), with the request id, method and path, and never sent to the client. The exception is an error that wraps `context.Canceled`, which a handler gets (for example from a database call) when the client went away before the response was ready: it is recorded as `499` (`aemeath.StatusClientClosedRequest`), is not logged as an internal error, and is counted as a 4xx by the Logger, metrics and tracing. `context.DeadlineExceeded` is a server-side timeout and stays a `500`. Validation failures are `422`, see [Validation](/guide/validation).

## Groups

```go
admin := app.Group("/admin", authMiddleware)
admin.Options(aemeath.Tags("admin"), aemeath.RequireAuth()) // 401 unless authMiddleware authenticated the caller

aemeath.GET(admin, "/dashboard", func(c *aemeath.Ctx, _ struct{}) (map[string]string, error) {
	return map[string]string{"status": "ok"}, nil
})
```

`GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `Route` and `Register` take a group as well as the app. Inside a group the path is relative to its prefix (`/dashboard` above serves `/admin/dashboard`), and the group's middlewares and options apply.

A plain route takes `RequireAuth` too, and gets it from its group: `app.Handle("GET", "/events", events, aemeath.RequireAuth())`. The other options describe a typed route in the API docs, so `Handle` refuses them.

Set a group's options before its routes, and its middlewares and options before its sub-groups. The other way round panics at startup: the earlier routes would silently miss them, a login check included.
