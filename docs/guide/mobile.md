# Mobile apps

An Aemeath server is an HTTP API that speaks JSON, so a mobile app talks to it like any other client. There are three ways to call it.

| App | How | What you get |
| :--- | :--- | :--- |
| React Native | the generated `client.ts`, `schemas.ts` and `hooks.ts`, as they are | the same typed client, Zod schemas and React Query hooks as a web app |
| Flutter, Android (Kotlin), iOS (Swift) | a client generated from `/openapi.json` with [OpenAPI Generator](https://openapi-generator.tech) | typed models and calls in the app's language ([how](./typescript.md#which-file-for-which-frontend)) |
| Anything else | plain HTTP and JSON | errors are `{"error": "..."}`, and a `422` lists the fields in `"errors"` |

Run the generator again whenever the API changes, the way the CLI rewrites `client.ts`.

## Logging in: tokens, not cookies

A browser keeps the session cookie for you and protects it; a mobile app does not need cookies at all. Give it a token and let it send `Authorization: Bearer <token>`:

```go
// The login route checks the password, then issues a short-lived token.
aemeath.POST(app, "/api/login", func(c *aemeath.Ctx, in LoginIn) (TokenOut, error) {
	userID, err := checkPassword(c.Context(), in.Email, in.Password)
	if err != nil {
		return TokenOut{}, aemeath.Unauthorized("wrong e-mail or password")
	}
	token, err := jwt.Issue("HS256", []byte(os.Getenv("JWT_SECRET")), jwt.IssueOptions{Subject: userID, TTL: 15 * time.Minute})
	if err != nil {
		return TokenOut{}, err
	}
	return TokenOut{Token: token}, nil
})

// Every other route of the app requires a valid token.
mobile := app.Group("/api/m", jwt.Middleware(jwt.Config{SecretKey: os.Getenv("JWT_SECRET")}))
mobile.Options(aemeath.RequireAuth())
```

Store the token in the platform's secure storage (Keychain on iOS, Keystore through `EncryptedSharedPreferences` or `flutter_secure_storage` on Android), never in plain preferences.

## CSRF is a browser problem

CSRF works because a browser attaches cookies to a request that another site triggers. A mobile app that sends a Bearer token is not exposed to it:

- `session.Middleware` refuses cross-origin writes using headers that only browsers send (`Sec-Fetch-Site`, `Origin`), so an app's requests are not affected.
- `csrf.Middleware` asks every `POST`, `PUT`, `PATCH` and `DELETE` for a token kept in the session, and a client with no session gets `403`. Register it on the group that serves the browser, not on the routes the app calls:

```go
web := app.Group("", session.Middleware(session.Config{Store: store}), csrf.Middleware(csrf.Config{}))
api := app.Group("/api/m", jwt.Middleware(jwt.Config{SecretKey: os.Getenv("JWT_SECRET")}))
```

CORS does not apply either: it is a browser rule about which pages may read an answer, so a native app needs no `CORS` middleware.
