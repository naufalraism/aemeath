# Security Policy

## Security status

Aemeath has **not been independently audited**. It is tested (race detector, fuzzing, a pentest suite against its own server (`internal/pentest`), static analysis and `govulncheck` run in CI, and every week all fuzz targets run and the third-party scanner OWASP ZAP attacks the example app through every endpoint of its OpenAPI document) and aims to be secure by default, but it comes with no warranty (see the MIT licence), and secure configuration and deployment remain the responsibility of the application developer.

## Supported versions

Aemeath is pre-1.0. Security fixes are made on the latest release only.

Build and deploy with the latest patch release of your Go version (1.27.5 rather than 1.27.0, for example). Fixes to `net/http`, `crypto/tls` and the rest of the standard library ship in those releases, and no library can pull them into your build for you. Aemeath's own CI builds with the version in the `toolchain` line of `go.mod`.

## Reporting a vulnerability

**Please do not open a public issue for a security problem.**

Report it privately through GitHub: *Security* tab → *Report a vulnerability* (private vulnerability reporting) on https://github.com/naufalraism/aemeath. Include:

- what you found and which version or commit it affects,
- steps or a minimal program that reproduces it,
- the impact you expect.

You will get an acknowledgement as soon as the maintainer can, and we will keep you informed while a fix is prepared. Once a fix is released you are welcome to be credited in the changelog.

## Scope

In scope: the Aemeath packages in this repository (request binding and validation, middleware, the JWT/WebSocket/static-file/storage code, the OpenAPI and TypeScript generators) and the code the CLI generates.

Out of scope: vulnerabilities in third-party dependencies (report those upstream; tell us if an upgrade is needed), and issues that need an already-compromised server.

## Secure defaults worth knowing

- `jwt.Middleware` needs exactly one key source and rejects a missing secret, a secret under 32 bytes, any algorithm that does not match the configured key (so an RSA public key cannot be used as an HMAC secret, and `alg: none` is refused), RSA keys under 2048 bits, and tokens without `exp` unless `AllowNoExpiry` is set.
- WebSockets accept same-origin browser connections only.
- Static files never list directories. `storage.Local` strips directory parts from file names and creates files readable only by the server's user (mode 0600), but it does **not** validate file types: do that yourself.
- `RateLimiter` keys on the connection address (IPv6 addresses are grouped by /64, and the clients of one /48 together get 100 times the limit). Behind a reverse proxy every request carries the proxy's address, so put `aemeath.RealIP(aemeath.PrivateNetworks()...)` in front of it, or limit at the proxy.
- `CORS` refuses to combine credentials with the `*` origin.
- `mailer` sends over TLS: implicit TLS with `SSL` (port 465), otherwise STARTTLS, and it refuses a server that does not offer STARTTLS unless the server is on localhost or `AllowPlaintext` is set.
