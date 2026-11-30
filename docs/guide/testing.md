# Testing

An Aemeath app is an `http.Handler`, so it can be tested in-process: no
port, no network, and fast enough to run on every save.

## Typed calls with `aetest`

`aetest.NewClient` calls your app in-process through the same typed
endpoints the TypeScript and Go clients use:

```go
func TestCreateUser(t *testing.T) {
	app := newApp() // your constructor
	client := aetest.NewClient(app)

	user, err := api.CreateUser.Call(context.Background(), client, api.CreateUserIn{Name: "Ana", Email: "ana@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if user.Name != "Ana" {
		t.Fatalf("name = %q", user.Name)
	}

	_, err = api.CreateUser.Call(context.Background(), client, api.CreateUserIn{})
	var he *aemeath.HTTPError
	if !errors.As(err, &he) || he.Code != 422 {
		t.Fatalf("want a 422, got %v", err)
	}
}
```

The same endpoint contract is used in production and in tests, so a
renamed field or a changed route breaks the test at compile time. A
header for every request, for example a token, is an option:

```go
client := aetest.NewClient(app, aemeath.WithHeader("Authorization", "Bearer "+token))
```

## Raw requests

For anything that is not a typed route (static files, health checks, a
wrong content type), send a request to `ServeHTTP`:

```go
req := httptest.NewRequest("POST", "/users", strings.NewReader(`{"name":""}`))
req.Header.Set("Content-Type", "application/json")
rec := httptest.NewRecorder()
app.ServeHTTP(rec, req)

if rec.Code != http.StatusUnprocessableEntity {
	t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
}
```

## With a database

Give each test its own SQLite database. A file in `t.TempDir()` is
removed after the test:

```go
func newTestApp(t *testing.T) *aemeath.App {
	t.Helper()
	database, err := sqlite.Open(filepath.Join(t.TempDir(), "test.db"), db.WithModels(&User{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() }) // Windows cannot delete an open file

	app := aemeath.New()
	if err := app.RegisterPlugin(database); err != nil {
		t.Fatal(err)
	}
	registerRoutes(app)
	return app
}
```

`sqlite.Open(":memory:")` works too and needs no file. To run the same
tests against the database you use in production, open `postgres` or
`mysql` with a test database's URL when one is set, as the CLI's
generated tests do with `TEST_DATABASE_URL`.

## Sessions and cookies

A login sets a cookie that later requests must send back. Serve the app
on a local test server and use a client with a cookie jar:

```go
srv := httptest.NewServer(app)
defer srv.Close()

jar, _ := cookiejar.New(nil)
browser := &http.Client{Jar: jar}

res, err := browser.PostForm(srv.URL+"/login", url.Values{"user": {"ana"}, "password": {"secret"}})
if err != nil {
	t.Fatal(err)
}
res.Body.Close()

res, err = browser.Get(srv.URL + "/me") // sends the session cookie
```

With `csrf.Middleware`, read the token from the page or endpoint that
gives it to the browser and send it back in the `X-CSRF-Token` header,
as a real frontend does.

## Generated tests

The CLI writes CRUD tests next to the handlers it generates:

```bash
aemeath generate api Product --db
aemeath generate test Product --db   # only the tests, for handlers you already have
```

They create, list, read, update and delete through the real routes and
database, and check the `404` and `422` answers.

## Fuzzing

Go's fuzzer finds inputs that crash a handler or break an assumption.
Feed it whole request bodies:

```go
func FuzzCreateUser(f *testing.F) {
	app := newApp()
	f.Add(`{"name":"Ana","email":"ana@example.com"}`)
	f.Fuzz(func(t *testing.T, body string) {
		req := httptest.NewRequest("POST", "/users", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code >= 500 {
			t.Fatalf("%q: status %d", body, rec.Code)
		}
	})
}
```

```bash
go test -run '^$' -fuzz '^FuzzCreateUser$' -fuzztime 30s .
```

A `5xx` for a client's input is almost always a bug: invalid input should
be a `4xx`. The framework fuzzes its own binder, validation and parsers
the same way (`FuzzBind` and others in the repository).

## Run with the race detector

```bash
go test -race ./...
```

Handlers run concurrently, so a shared map or counter without a lock is
a bug the race detector usually finds in the first test run.
