---
layout: home

hero:
  name: "Aemeath"
  text: "Write your API once in Go. Get the docs, the TypeScript client and the Zod schemas."
  tagline: Type-safe routing, auto OpenAPI, and seamless TypeScript client generation.
  actions:
    - theme: brand
      text: Get Started
      link: /guide/getting-started
    - theme: alt
      text: View on GitHub
      link: https://github.com/naufalraism/aemeath

features:
  - title: Typed routes
    details: Describe a route with an input and an output struct. Aemeath binds the path, query, headers, cookies, JSON and forms, and answers a 422 with every failing field.
    link: /guide/routing
  - title: OpenAPI, TypeScript and Zod
    details: The same structs produce the OpenAPI document, a typed TypeScript client, Zod schemas and React Query hooks, all following the rules the server enforces.
    link: /guide/typescript
  - title: Plain net/http
    details: Handlers are plain Go and the core has no third-party dependency. Packages for sessions, JWT, OIDC, databases, Redis, jobs, metrics and tracing are only compiled in when you import them.
    link: /guide/plugins
  - title: Safe defaults
    details: Strict JWT, sessions that never adopt an unknown id, same-origin WebSockets, body and header limits, and graceful shutdown, each covered by tests, a penetration test and fuzzing.
    link: /guide/middleware
  - title: From empty folder to deploy
    details: The CLI creates a project, scaffolds CRUD handlers with tests, jobs and a Dockerfile, and rebuilds the server when files change.
    link: /cli/overview
  - title: Ready for production
    details: Health checks, graceful shutdown, structured logs, Prometheus metrics and OpenTelemetry-compatible tracing, with a guide to deploying and to protecting a public app.
    link: /guide/deploy
---