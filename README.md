# Tavola

Modular, multi-tenant, AI-powered hospitality platform for restaurants **and** bars.

A venue signs up, creates its profile, and runs its floor — menu, tables, orders,
kitchen/bar stations, waiters, invoices, reviews, staff, loyalty, and an AI assistant —
from one system. Everything beyond the core is a module the venue turns on or off. Sold
as a subscription, available as a shared pool or a dedicated isolated instance.

> Product & architecture vision: [`docs/TAVOLA_V1.md`](docs/TAVOLA_V1.md)
> Backend blueprint: [`GOLANG_BACKEND_TEMPLATE_PROMPT.md`](GOLANG_BACKEND_TEMPLATE_PROMPT.md)

## Stack

Go 1.25 · gin · pgx/pgxpool (raw SQL, no ORM) · golang-migrate · zerolog · JWT · bcrypt ·
go-redis (feature-flagged) · validator · Swagger.

## Architecture (layered, dependencies point inward)

```
handler (gin) → service → repository (interface) → postgres (impl) → DB
         └──────────── domain (entities/errors) imported by all ────────┘
```

- `domain` imports nothing from the app.
- `service` depends on repository **interfaces**, never on `postgres`.
- `postgres` is wired only in `cmd/api/main.go` (the composition root).

## Quick start

```bash
cp .env.example .env         # defaults boot the API without Postgres/Redis
make run                     # or: go run ./cmd/api
curl localhost:8080/health   # -> {"success":true,"data":{"status":"ok",...}}
```

The API boots standalone: `DB_ENABLED` and `REDIS_ENABLED` default to `false`, so `/health`
works before any database exists. Flip them to `true` in `.env` once Postgres/Redis are up.

## Layout

```
cmd/api        HTTP entrypoint (composition root)
cmd/worker     background processor (outbox, reminders, loyalty jobs)
config         typed config loaded from env/.env
internal/
  domain       entities, enums, sentinel errors (framework-free)
  repository   data-access interfaces + postgres/ implementations
  service      business logic
  handler      gin layer: bind → validate → service → respond
  middleware    recovery, headers, CORS, logging, auth, rate limit, ... (see below)
  server       http.Server wrapper + graceful shutdown
  worker/seed/email
pkg            response, validator, jwt, hash, logger, redis
migrations     NNNNNN_name.up.sql / .down.sql pairs
```

## Make targets

`make help` lists them: `run`, `worker`, `dev` (air), `build`, `test`, `test-coverage`,
`tidy`, `migrate-up`, `migrate-down`, `swag`, `docker-up/down`.

## Status

Phase 0 complete: skeleton + `/health` wired end-to-end with graceful shutdown. See the
roadmap in [`docs/TAVOLA_V1.md`](docs/TAVOLA_V1.md#9-build-roadmap-phases).
