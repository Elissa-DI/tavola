# Go Backend Starter Template — AI Build Prompt

> **How to use this document:** Give this file to an AI coding assistant as the specification
> for scaffolding a **new** Go (Golang) REST API backend. It describes a proven, production-grade
> project structure, the packages to use, the layered architecture and request flow, the full
> middleware stack, naming conventions, and the security/quality bar to meet.
>
> This is a **generic blueprint**, not a description of any specific business. Do **not** invent
> or assume domain features. Build only the skeleton plus whatever domain entities the user names
> when they hand you this prompt. Where a file is listed under "files to create as-is," assume the
> user will paste the real implementation — create the package/folder and a matching stub signature,
> and wire it into the app exactly as described here, but do not rewrite its internals unless asked.

---

## 1. Tech Stack & Packages

Target **Go 1.25+**. Use Go modules. Module path format: `github.com/<owner>/<project>`.

### Core dependencies

| Concern | Package | Notes |
|---|---|---|
| HTTP framework | `github.com/gin-gonic/gin` | Router, context, binding. |
| CORS | `github.com/gin-contrib/cors` | Used inside the CORS middleware. |
| Validation | `github.com/go-playground/validator/v10` | Struct-tag validation, wrapped in `pkg/validator`. |
| JWT | `github.com/golang-jwt/jwt/v5` | Access/refresh tokens, wrapped in `pkg/jwt`. |
| DB driver + pool | `github.com/jackc/pgx/v5` (+ `pgxpool`) | PostgreSQL. No ORM — raw SQL with parameterized queries. |
| Migrations | `github.com/golang-migrate/migrate/v4` | Versioned `.up.sql`/`.down.sql` files + programmatic runner. |
| UUIDs | `github.com/google/uuid` | Primary keys are UUIDs. |
| Env/config | `github.com/joho/godotenv` | Load `.env`, fall back to real env vars. |
| Redis | `github.com/redis/go-redis/v9` | Rate limiting, sessions, idempotency, caching. Feature-flagged. |
| Logging | `github.com/rs/zerolog` | Structured JSON logging, wrapped in `pkg/logger`. |
| Password hashing | `golang.org/x/crypto` (bcrypt) | Wrapped in `pkg/hash`. |
| API docs | `github.com/swaggo/swag` + `gin-swagger` + `files` | Swagger generated from godoc-style annotations. |

**Rules for dependencies**
- Prefer the standard library; add a dependency only when it clearly earns its place.
- Do **not** add an ORM. Repositories own hand-written SQL.
- Keep `go.mod` tidy (`go mod tidy`); pin versions; review transitive deps.

---

## 2. Folder Structure

Create exactly this layout. Empty domain-specific files are placeholders — generate them only for the entities the user actually requests.

```
.
├── cmd/
│   ├── api/
│   │   └── main.go            # API entrypoint: load config, wire deps, start server
│   └── worker/
│       └── main.go            # Background worker entrypoint (outbox/queue processor)
│
├── config/
│   └── config.go              # Typed config structs + Load() from env/.env
│
├── internal/                  # Private application code (not importable externally)
│   ├── domain/                # Entities, enums, domain errors. NO framework/DB imports.
│   │   ├── base_entity.go     # Shared fields (ID, timestamps, soft-delete)
│   │   ├── errors.go          # Sentinel errors (var Err... = errors.New(...))
│   │   └── <entity>.go        # One file per aggregate; *_enums.go for its enums
│   │
│   ├── repository/            # Data-access INTERFACES (ports) + filter structs
│   │   ├── <entity>_repository.go   # interface only, lives in package `repository`
│   │   └── postgres/          # Postgres IMPLEMENTATIONS (adapters) + DB plumbing
│   │       ├── db.go          # pgxpool.Connect with retry + pool tuning
│   │       ├── migrate.go     # Programmatic migration runner
│   │       └── <entity>_repository.go
│   │
│   ├── service/               # Business logic. Depends on repository interfaces only.
│   │   └── <feature>_service.go
│   │
│   ├── handler/               # HTTP layer (gin). Bind → validate → call service → respond.
│   │   ├── handlers.go        # Handlers struct aggregating all handler pointers
│   │   ├── router.go          # SetupRoutes: route groups, per-route middleware
│   │   └── <feature>_handler.go
│   │
│   ├── middleware/            # All gin middleware (see §5)
│   │
│   ├── server/
│   │   └── server.go          # http.Server wrapper: timeouts + graceful shutdown
│   │
│   ├── worker/                # Background processors (outbox, indexers, schedulers)
│   ├── email/                 # Email sender interface + SMTP/log impls + templates renderer
│   └── seed/                  # Idempotent seeders (admin user, reference data)
│
├── pkg/                       # Reusable, project-agnostic helpers (safe to import widely)
│   ├── response/response.go   # Standard JSON envelope + helpers (OK, Created, BadRequest...)
│   ├── validator/validator.go # Validate(struct) -> friendly field errors
│   ├── jwt/jwt.go             # Generate/Validate tokens, typed claims
│   ├── hash/hash.go           # bcrypt hash/compare
│   ├── logger/logger.go       # zerolog init
│   └── redis/redis.go         # Redis client connect
│
├── migrations/                # NNNNNN_name.up.sql / .down.sql pairs, sequential
├── templates/email/           # HTML email templates (base + per-message)
├── docs/                      # swag-generated: docs.go, swagger.json, swagger.yaml
│
├── .air.toml                  # Hot reload config (air)
├── .env.example               # Documented sample env (NEVER commit real .env)
├── .gitignore
├── Makefile                   # run/build/dev/test/migrate targets
├── go.mod
└── README.md
```

### Layering rule (strict, enforce it)
```
handler  →  service  →  repository (interface)  →  postgres (impl)  →  DB
   │            │                                        
   └── domain ──┴────────── domain (entities/errors) is imported by all, imports none
```
- **Dependencies point inward.** `domain` imports nothing from the app. `service` imports `domain` + repository *interfaces* (never `postgres`). `handler` imports `service`, `domain`, `middleware`, `pkg`.
- The `postgres` package is wired in only at `cmd/api/main.go` (composition root). Services receive interfaces, enabling mock-based testing.

---

## 3. Major Request Flow

1. **`cmd/api/main.go` (composition root)** runs in this order:
   1. `config.Load()` — read env/.env into typed structs.
   2. `logger.Init(env)` — configure zerolog.
   3. `postgres.Connect(cfg)` → `postgres.Migrate(db, cfg)` — connect pool, run migrations.
   4. Optionally `redis.Connect(cfg)` when `Redis.Enabled`.
   5. `server.New(cfg)` — build the `http.Server` wrapper.
   6. **Manual dependency injection:** construct every `postgres.NewXRepository(db)`, then every `service.NewXService(...repos...)`, then assemble the `handler.Handlers{}` struct.
   7. Run seeders (`seed.Admin`, etc.) — must be idempotent.
   8. `handler.SetupRoutes(router, h, cfg, rdb)`.
   9. `srv.Start()` — listen with graceful shutdown.

2. **Per request:**
   `global middleware stack` → `route-group middleware (auth/role)` → `per-route middleware (rate limit, idempotency)` → **handler** (bind JSON/query → `validator.Validate` → call service) → **service** (business rules, orchestration, transactions) → **repository interface** → **postgres impl** (parameterized SQL) → map rows to `domain` entities → bubble back up → `pkg/response` writes a uniform JSON envelope.

3. **Error mapping convention:** services return sentinel errors from `domain/errors.go`; handlers translate them to HTTP via `errors.Is` checks and the `response.*` helpers (e.g. `ErrNotFound` → `response.NotFound`, `ErrConflict` → `response.Conflict`). Never leak raw DB errors to clients.

4. **Background flow (`cmd/worker/main.go`):** shares config/DB/migrations, then runs long-lived processors (e.g. a transactional **outbox** worker that reads pending events and dispatches them, or a search indexer) under a `signal.NotifyContext` so SIGINT/SIGTERM shut it down cleanly.

---

## 4. Response Envelope (standardize everything)

All endpoints return one shape via `pkg/response`:

```go
type Response struct {
    Success bool        `json:"success"`
    Message string      `json:"message,omitempty"`
    Data    interface{} `json:"data,omitempty"`
    Error   interface{} `json:"error,omitempty"`
}
```
Plus a `PaginatedResponse{ Success, Data, Pagination{Total,Page,PerPage,Pages} }` for lists.
Helpers to provide: `OK`, `Created`, `Paginated`, `BadRequest`, `Unauthorized`, `Forbidden`,
`NotFound`, `Conflict`, `UnprocessableEntity`, `InternalError`, `TooManyRequests`.
Handlers must **never** call `c.JSON` directly — always go through these helpers.

---

## 5. Middleware Stack

All middleware lives in `internal/middleware/`. The files below are the **standard set** — the
user will supply their real contents, so create the package and reference them exactly by these
names and exported symbols; wire them as shown rather than reimplementing them.

### Middleware files to create as-is (copied in by the user)

| File | Exported entry point(s) | Role |
|---|---|---|
| `recovery.go` | `Recovery()` | Catch panics, return 500 safely, log stack. **P0** |
| `security_headers.go` | `SecurityHeaders()` | HSTS, X-Content-Type-Options, X-Frame-Options, CSP, etc. **P0** |
| `cors.go` | `CORS(cfg)` | Allowed origins/methods/headers from config. **P0** |
| `logger_middleware.go` | `Logger()` | Structured request logging (method, path, status, latency). **P0** |
| `validation.go` | `BodySizeLimit(n)` | Cap request body size (e.g. 2 MiB). **P0** |
| `auth_middleware.go` | `Auth(cfg)`, `RequireRole(roles...)` | JWT validation; set `user_id`/`user_role` in context; RBAC gate. **P1** |
| `session.go` | `NewSessionManager(rdb, cfg)`, `EnhancedAuth(cfg, sm)` | JWT **plus** server-side session validation (revocation) via Redis. **P1** |
| `ratelimit.go` | `RateLimit(rdb, limiter)` + named limiters (`LoginLimiter`, `SearchLimiter`, …) | Redis sliding-window per IP/user. **P2** |
| `idempotency.go` | `NewIdempotencyStore(...)`, `Idempotency(cfg)` | Dedup mutations via `Idempotency-Key`. **P2** |
| `sqli_protection.go` | `SQLInjection(cfg)` | Heuristic SQLi scanning (block in prod, log in dev). **P3** |
| `audit.go` | `AuditLogger(cfg)`, `DefaultAuditConfig()` | Persist an audit trail of sensitive actions. **P1** |
| `performance.go` | `DevelopmentPreset`, `ProductionPreset`, `MinimalPreset`, `SelectPreset(env)`, `SecureGroup`, `ReadOptimizedGroup` | Compose the above into env-tuned presets; return a `SessionManager`. |

> **Priority tiers:** P0 = always on, negligible cost. P1 = auth/audit. P2 = abuse protection (needs Redis). P3 = deep inspection (heavier). Presets select tiers per environment.

### How the stack is wired (in `router.go`)
```go
func SetupRoutes(router *gin.Engine, h *Handlers, cfg *config.Config, rdb *redis.Client) {
    // 1. Apply the env-appropriate preset globally. Returns a SessionManager.
    sm := middleware.ProductionPreset(router, cfg, rdb) // or SelectPreset(cfg.App.Env)(...)

    router.GET("/health", HealthCheck)
    router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

    v1 := router.Group("/api/v1")
    {
        // Public group: no auth. Add per-route rate limits on hot/abuse-prone routes.
        auth := v1.Group("/auth")
        auth.POST("/login", middleware.RateLimit(rdb, middleware.LoginLimiter), h.Auth.Login)

        // Authenticated group: attach Auth (or EnhancedAuth + sm for session revocation).
        users := v1.Group("/users")
        users.Use(middleware.EnhancedAuth(cfg, sm))
        // ...

        // Role-gated group: Auth + RequireRole.
        admin := v1.Group("/admin")
        admin.Use(middleware.Auth(cfg), middleware.RequireRole(domain.RoleAdmin))
        // ...
    }
}
```

**Middleware ordering (outermost → innermost):** `Recovery` → `BodySizeLimit` → `SecurityHeaders`
→ `Logger` → `CORS` → `SQLInjection` → `AuditLogger` → (per-group) `Auth`/`EnhancedAuth` →
`RequireRole` → (per-route) `RateLimit` / `Idempotency`. Recovery must be first so it wraps
everything; auth must run before role checks; rate limiting on auth routes runs before the handler.

**Fail-open vs fail-closed:** middleware that depends on Redis (rate limit, sessions, idempotency)
should **degrade gracefully** (fail-open) if Redis is down, so the API stays up — but auth itself
must **fail-closed**. Make this behavior explicit and deliberate per middleware.

---

## 6. Naming & Code Conventions

- **Packages:** short, lowercase, no underscores (`handler`, not `handlers_pkg`). One concept per package.
- **Files:** `snake_case.go`, named by feature/entity (`job_handler.go`, `user_repository.go`).
- **Constructors:** `NewXxx(deps...) *Xxx`. Every struct with dependencies gets one.
- **Interfaces** live with the **consumer** (`repository` package defines the interface; `postgres` implements it). Name them by role (`UserRepository`), not `IUser`.
- **Request/response DTOs** are unexported structs declared next to the handler that uses them (`createBusinessRequest`), with `json:"..."` + `validate:"..."` tags. Keep domain entities out of the transport layer.
- **Context:** every repository/service method takes `ctx context.Context` first. Pass `c.Request.Context()` down from handlers. Never store a context in a struct.
- **Errors:** define sentinel errors in `domain/errors.go`; wrap with `fmt.Errorf("...: %w", err)`; compare with `errors.Is`. Group errors by domain area with comments.
- **IDs:** `uuid.UUID`. Read the authenticated user id from the gin context key (`middleware.UserIDKey`) via a small `actorUserID(c)` helper per handler.
- **Enums:** typed string constants in `*_enums.go` (`type UserRole string`); validate with `oneof` tags where they cross the wire.
- **Config:** nested typed structs; `getEnv(key, fallback)` / `getEnvInt(...)` helpers; build derived values (like a DSN) in `Load()`.
- **Logging:** structured zerolog with fields (`log.Info().Str("db", name).Msg(...)`), never `fmt.Println`. Never log secrets, tokens, passwords, OTPs, or full request bodies in prod (mask them — see `maskDSN`).
- **SQL:** always parameterized (`$1, $2`), never string-concatenated. Keep SQL in the `postgres` repo files.

---

## 7. Database & Migrations

- **Pool:** build with `pgxpool.ParseConfig(dsn)`; set `MaxConns`, `MinConns`, `MaxConnLifetime`,
  `MaxConnIdleTime`, `HealthCheckPeriod`; **retry the initial connect** (containers boot slowly);
  `Ping` to verify; `log.Fatal` only after retries exhaust.
- **Migrations:** sequential `NNNNNN_description.up.sql` + matching `.down.sql`. Every `up` has a
  real `down`. Run programmatically at startup (`postgres.Migrate`) and expose `migrate-up`/`migrate-down`
  Make targets for manual control. Never edit a migration that has shipped — add a new one.
- **Soft deletes:** prefer `deleted_at` + a `SoftDelete` repo method over hard deletes for user data.
- **Transactions:** when a service mutation spans multiple tables, run it in a transaction; use the
  **outbox pattern** (write the event in the same tx, dispatch asynchronously from the worker) for
  anything that must reach an external system exactly once.
- **Time:** store UTC (`timestamptz`); convert at the edges.

---

## 8. Security & OWASP — Mandatory Bar

Treat this as a checklist the finished skeleton must satisfy. Map to **OWASP Top 10 / API Security Top 10**.

**Authentication & session**
- JWT access + refresh tokens; short-lived access tokens; refresh rotation.
- Server-side session store (Redis) so tokens can be **revoked** (logout, password change, admin kill) — this is what `EnhancedAuth` + `SessionManager` provide.
- Passwords hashed with **bcrypt** (`pkg/hash`), never stored or logged in plaintext. Enforce a strong minimum length.
- Account lockout / failed-login throttling; rate-limit login, refresh, forgot-password, OTP endpoints.
- OTP/email verification: short expiry, limited attempts, single-use, constant-time comparison.

**Authorization (OWASP API #1 BOLA / #5 BFLA)**
- Enforce RBAC with `RequireRole`, **and** object-level ownership checks in services (never trust the client's claimed id — verify the actor owns/【may access the resource).
- Default-deny: new routes are unauthenticated only by explicit, reviewed decision.

**Input handling (Injection / XSS)**
- Bind to typed DTOs; run `validator.Validate` on every write. Reject unknown/oversized payloads (`BodySizeLimit`).
- **Parameterized SQL only.** The `SQLInjection` middleware is defense-in-depth, not the primary control.
- Escape/encode output; set a strict CSP via `SecurityHeaders`.

**Transport & headers**
- Force HTTPS in prod; HSTS; secure, `HttpOnly`, `SameSite` cookies if cookies are used.
- Lock down CORS to known origins in prod (`*` is dev-only).

**Secrets & config (OWASP Misconfiguration)**
- All secrets via env; `.env` git-ignored; ship a documented `.env.example`.
- **No default production secret** — refuse to boot in prod if `JWT_SECRET`/DB creds are the dev defaults.
- SSL mode `require`/`verify-full` for the DB in prod.

**Abuse & availability**
- Redis sliding-window rate limits per IP and per user on sensitive/expensive routes.
- `Idempotency-Key` on mutations (payments, orders) to prevent double-submit.
- Request timeouts (`ReadTimeout`/`WriteTimeout`/`IdleTimeout`) and body size caps.

**Observability & integrity**
- Audit log for sensitive actions (who/what/when) via `AuditLogger`.
- Structured logs with correlation; **never** log secrets, tokens, OTPs, card data, or full bodies in prod.
- `Recovery` middleware converts panics to clean 500s without leaking stack traces to clients.

**Data exposure (OWASP API #3)**
- Response DTOs omit sensitive fields (password hash, internal flags). Never serialize domain entities that carry secrets directly.
- Uniform error messages — don't reveal whether an email exists, internal paths, or SQL.

---

## 9. What to Pay Extra Attention To (review focus)

When generating or reviewing code, scrutinize these first — they are the usual failure points:

1. **Layer leaks:** `service` importing `postgres`, or `domain` importing gin/pgx. Keep the arrows inward.
2. **Ownership checks:** every "get/update/delete by id" in a service must verify the actor is allowed to touch *that* object, not just that they're authenticated (BOLA).
3. **Context propagation:** `ctx` threaded end-to-end; no `context.Background()` inside request handling except at true roots.
4. **Error translation:** services return domain sentinels; handlers map them; no raw pgx errors or `err.Error()` with internals reaching clients (except controlled `InternalError`).
5. **SQL:** parameterized everywhere; no `fmt.Sprintf` into queries; `LIKE`/search inputs escaped.
6. **Nil / fail-open correctness:** when Redis is disabled or down, dependent middleware degrades the way you intend (auth fails closed, rate limit fails open).
7. **Migrations:** every `up` reversible; startup migration idempotent; no destructive change without a considered `down`.
8. **Secrets:** nothing hard-coded; prod refuses dev defaults; logs masked.
9. **Pagination:** list endpoints bounded (`per_page` capped) so a client can't request everything.
10. **Graceful shutdown:** server and worker drain in-flight work on SIGINT/SIGTERM with a timeout.
11. **Validation coverage:** every inbound DTO validated; enums checked with `oneof`.
12. **Concurrency:** no shared mutable state without synchronization; no context stored in structs; goroutines in workers tied to the shutdown context.

---

## 10. Tooling & DX

- **`Makefile`** targets: `dev` (air hot reload), `build`, `run`, `test`, `test-coverage`, `tidy`, `migrate-up`, `migrate-down`, optional `docker-up/down`.
- **`.air.toml`** for live reload during development (builds `./cmd/api`).
- **Swagger:** annotate handlers with `godoc`-style `@Summary/@Tags/@Param/@Success/@Router`; generate into `docs/`; serve at `/swagger/*any`. Keep a global API header block above `main()`.
- **Health check:** `GET /health` returning `{"status":"ok"}`, outside auth.
- **Tests:** table-driven; mock repository interfaces (e.g. with `go.uber.org/mock`) to test services without a DB; keep handlers thin so most logic is unit-testable.
- **Formatting/linting:** `gofmt`/`goimports` clean; run `go vet` and a linter (golangci-lint) in CI.

---

## 11. Build Order for the AI

When scaffolding from scratch, create in this sequence so each layer compiles against the previous:

1. `go.mod`, `config/config.go`, `pkg/*` (logger, response, validator, jwt, hash, redis).
2. `internal/domain/` base entity + `errors.go` (+ entities the user names).
3. `internal/repository/` interfaces + `internal/repository/postgres/` (`db.go`, `migrate.go`, impls).
4. `migrations/` for the requested entities.
5. `internal/service/` for the requested features.
6. `internal/middleware/` (create the standard files from §5 — stubs the user will fill).
7. `internal/handler/` (`handlers.go`, feature handlers, `router.go`).
8. `internal/server/server.go`, `internal/worker/`, `internal/seed/`, `internal/email/`.
9. `cmd/api/main.go` (wire everything) and `cmd/worker/main.go`.
10. `Makefile`, `.air.toml`, `.env.example`, `.gitignore`, `README.md`, Swagger annotations.

Keep the first commit compiling and runnable (`make run`) with just `/health` + one sample entity
wired end-to-end, then grow outward.
