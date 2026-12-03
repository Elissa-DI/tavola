# Tavola Backend API

<div align="center">

**An AI-powered, modular, multi-tenant hospitality platform for restaurants and bars.**

[![Go Version](https://img.shields.io/badge/Go-1.26-00ADD8?style=flat&logo=go)](https://golang.org/)
[![Gin](https://img.shields.io/badge/Gin-1.10-00ADD8?style=flat)](https://gin-gonic.com/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-15-336791?style=flat&logo=postgresql)](https://www.postgresql.org/)
[![Redis](https://img.shields.io/badge/Redis-7-DC382D?style=flat&logo=redis&logoColor=white)](https://redis.io/)
[![License](https://img.shields.io/badge/License-Proprietary-red?style=flat)]()

</div>

---

## Overview

Tavola is a **hospitality operations platform** for restaurants and bars, built multi-tenant
from the ground up: every venue runs on the same application with its data strictly isolated,
and each venue turns on only the feature modules it needs.

The platform is designed around a few core ideas:

- **Admin-provisioned venues.** A platform operator creates each venue and its owner account;
  there is no public self-registration, which keeps the tenant pool clean and trusted.
- **Toggleable modules.** Menu, tables, orders, invoices, loyalty, reviews, AI assistant and
  more can be enabled per venue. Core operations stay on; everything else is opt-in.
- **Role & permission based.** Each venue gets a set of default roles and can define custom
  ones from a shared permission catalog.
- **Secure by default.** Hardened authentication, server-side session revocation, account
  lockout, bot defence, and a full audit trail.
- **AI-ready.** Menu chat, suggestions and an assistant bot are first-class future modules.

---

## Table of Contents

- [Architecture](#architecture)
- [Project Structure](#project-structure)
- [Tech Stack](#tech-stack)
- [Key Features](#key-features)
- [API Overview](#api-overview)
- [Getting Started](#getting-started)
- [Environment Variables](#environment-variables)
- [Database](#database)
- [Authentication](#authentication)
- [API Documentation](#api-documentation)
- [Development Workflow](#development-workflow)
- [Roadmap](#roadmap)

---

## Architecture

Tavola follows a **clean layered architecture** with a strict separation of concerns:

```
HTTP Request
     │
     ▼
┌─────────────┐
│   Handler   │  ← Binds & validates input, calls the service, shapes the response
└──────┬──────┘
       │
       ▼
┌─────────────┐
│   Service   │  ← Business logic, orchestration, transactions
└──────┬──────┘
       │
       ▼
┌─────────────┐
│ Repository  │  ← Data access (interfaces) with hand-written SQL (pgx)
└──────┬──────┘
       │
       ▼
┌─────────────┐
│  Database   │  ← PostgreSQL (+ Redis for rate limiting / abuse counters)
└─────────────┘
```

The `domain` package defines all core entities, enums and errors — it has **zero external
dependencies**, making it the stable centre of the codebase. Dependencies are wired by hand in
a single composition root (`cmd/api/main.go`).

---

## Project Structure

```
tavola/
├── cmd/
│   └── api/
│       └── main.go                  # Entry point — loads config, wires deps, serves
│
├── config/
│   └── config.go                    # Typed, env-based configuration loader
│
├── internal/
│   ├── domain/                      # Core entities, enums, domain errors (no framework/DB)
│   ├── repository/                  # Data-access ports
│   │   ├── postgres/                # pgx implementations (tenant-scoped SQL)
│   │   └── repository.go            # Repository interfaces
│   ├── service/                     # Business logic (auth, venues, users, notifications...)
│   ├── handler/                     # HTTP handlers + router + Swagger wiring
│   ├── middleware/                  # Auth, RBAC, rate limit, security headers, audit...
│   ├── email/                       # Email senders + reusable branded email layout
│   ├── sms/                         # SMS sender abstraction
│   ├── notification/                # Channel-agnostic dispatcher (email / SMS / in-app)
│   ├── captcha/                     # Captcha verifier abstraction
│   ├── security/                    # Failed-attempt tracking / captcha gating
│   ├── scheduler/                   # Lightweight in-process recurring jobs
│   ├── seed/                        # Idempotent startup seeders
│   ├── server/                      # HTTP server + graceful shutdown
│   └── docs/                        # Generated Swagger spec (do not edit by hand)
│
├── pkg/                             # Reusable, app-agnostic utilities
│   ├── hash/                        # bcrypt password hashing
│   ├── jwt/                         # Token generation & validation
│   ├── logger/                      # zerolog setup
│   ├── response/                    # Standardized JSON responses
│   ├── validator/                   # Struct validation + friendly errors
│   ├── redis/                       # Redis client wrapper (feature-flagged)
│   └── secret/                      # Secure random tokens / passwords
│
├── migrations/                      # SQL migration files (*.up.sql / *.down.sql)
├── docs/                            # Project docs (design, auth, reusable prompts)
├── .air.toml                        # Hot reload config
├── .env.example                     # Environment variable template
├── .gitignore
├── go.mod
├── go.sum
└── Makefile
```

---

## Tech Stack

| Layer | Technology | Purpose |
|---|---|---|
| Language | Go 1.26 | Core backend language |
| Framework | Gin | HTTP routing & middleware |
| Database | PostgreSQL 15 | Primary data store |
| DB Driver | pgx/v5 | Fast, idiomatic PostgreSQL driver (no ORM) |
| Cache / limits | Redis 7 | Rate limiting & abuse counters (feature-flagged) |
| Auth | JWT (golang-jwt/jwt) | Access & refresh tokens |
| Password | bcrypt | Secure password hashing |
| Logging | zerolog | Structured JSON logging |
| Validation | go-playground/validator | Request struct validation |
| Migrations | golang-migrate | SQL-based schema migrations |
| API Docs | swaggo (swag + gin-swagger) | Swagger / OpenAPI from annotations |
| Hot Reload | Air | Live reload in development |
| Email | net/smtp + reusable layout | Transactional branded emails |

---

## Key Features

### Multi-Tenancy & Modules
- Every venue is an isolated tenant; all records are tenant-scoped.
- Per-venue **feature module toggles** (menu, tables, orders, invoices, loyalty, reviews, AI...).
- Optional **dedicated/isolated deployments** per venue on the same application image.

### Platform Provisioning
- A **platform super-admin tier** (operator staff) above the tenant boundary, with its own
  credentials and sessions.
- Platform admins create venues + owner accounts; owners create their own staff.

### Authentication & Account Security
- JWT access + refresh tokens with **refresh rotation** and **reuse detection**.
- **Server-side session revocation** (logout, password change, admin kill take effect fast).
- **Account lockout** after repeated failures and **CAPTCHA gating** by IP + device fingerprint.
- **Constant-time login** (no account-enumeration via timing).
- Set-password invites, forgot/reset, forced password change, and reminders — **no temporary
  passwords are ever emailed**.

### RBAC
- Shared permission catalog with per-venue roles.
- Default roles seeded per venue; custom roles composable from permissions.
- Route-level `RequirePermission` / `RequireRole` enforcement.

### Notifications
- Channel-agnostic dispatcher fanning out to **email, SMS and in-app**, failing soft per channel.
- Reusable, **prop-driven branded email layout** (configurable header/footer, buttons) — no
  per-email template files.
- Durable delivery log for every attempt.

### Auditing
- Every mutation is recorded (who / what / when / status) asynchronously.

---

## API Overview

All endpoints are prefixed with `/api/v1`.

### Platform (operator staff)
```
POST   /platform/auth/login
POST   /platform/auth/refresh
POST   /platform/auth/logout
POST   /platform/auth/change-password
POST   /platform/venues
GET    /platform/venues
PATCH  /platform/venues/:id/status
```

### Public (venue)
```
POST   /auth/login
POST   /auth/refresh
POST   /auth/forgot-password
POST   /auth/reset-password
```

### Authenticated (venue)
```
GET    /auth/me
POST   /auth/logout
POST   /auth/change-password
GET    /account/sessions
DELETE /account/sessions
DELETE /account/sessions/:id
DELETE /account
GET    /roles
POST   /roles
GET    /users
POST   /users
PATCH  /users/:id/status
DELETE /users/:id
GET    /me/notifications
POST   /me/notifications/:id/read
```

Full, interactive documentation is available via Swagger — see [API Documentation](#api-documentation).

---

## Getting Started

### Prerequisites

- Go 1.26+
- PostgreSQL 15+
- Redis 7+ (optional; features degrade gracefully when disabled)
- [Air](https://github.com/air-verse/air) for hot reload (optional)
- [swag](https://github.com/swaggo/swag) CLI to regenerate API docs (optional)

### Installation

```bash
# Clone the repository
git clone https://github.com/Elissa-DI/tavola.git
cd tavola

# Install dependencies
go mod download

# Copy and configure environment variables
cp .env.example .env
# Edit .env — set DB/Redis, JWT_SECRET, PLATFORM_ADMIN_*, email/brand values

# Start the development server (migrations run automatically on boot)
make run        # or: make dev   (hot reload with Air)
```

The server listens on `http://localhost:8080`. The first platform admin is created on boot
from `PLATFORM_ADMIN_EMAIL` / `PLATFORM_ADMIN_PASSWORD` (must change password on first login).

### Build for Production

```bash
make build
./bin/api
```

---

## Environment Variables

Key settings (see `.env.example` for the full list with comments):

```env
# App & Server
APP_ENV=development            # development | staging | production
SERVER_PORT=8080
APP_BASE_URL=http://localhost:8080

# Database
DB_ENABLED=true
DB_HOST=localhost
DB_PORT=5432
DB_USER=postgres
DB_PASSWORD=yourpassword
DB_NAME=tavola
DB_SSLMODE=disable

# Redis (rate limiting / abuse counters)
REDIS_ENABLED=true
REDIS_HOST=localhost
REDIS_PORT=6379

# JWT
JWT_SECRET=change-this-in-production
JWT_ACCESS_TTL=15m
JWT_REFRESH_TTL=168h

# Platform bootstrap admin
PLATFORM_ADMIN_EMAIL=admin@example.com
PLATFORM_ADMIN_PASSWORD=
PLATFORM_ADMIN_NAME=Platform Admin

# Auth hardening
AUTH_MAX_FAILED_LOGINS=5
AUTH_LOCK_DURATION=15m
AUTH_CAPTCHA_AFTER=2

# Email + branding
EMAIL_USE_SMTP=false
EMAIL_FROM=no-reply@example.com
BRAND_NAME=Tavola
SUPPORT_EMAIL=support@example.com
BRAND_LOCATION=Kigali, Rwanda
BRAND_WEBSITE=https://example.com
```

---

## Database

Tavola uses **PostgreSQL** with raw SQL migrations managed by `golang-migrate`. Migrations are
applied automatically when the API starts (and can also be run via the CLI).

### Core Tables

| Table | Description |
|---|---|
| `venues` | Tenants (restaurants/bars) with per-venue module toggles |
| `users` | Staff users, scoped to a venue |
| `roles`, `permissions`, `role_permissions`, `user_roles` | RBAC |
| `sessions` | Refresh sessions for revocation |
| `password_reset_tokens` | Single-use, hashed set/reset tokens |
| `platform_admins`, `platform_sessions` | Platform super-admin tier (isolated) |
| `audit_logs` | Mutation audit trail |
| `notifications`, `in_app_notifications` | Delivery log + in-app feed |

### Migration Commands

```bash
make migrate-up     # Apply all pending migrations (requires migrate CLI)
make migrate-down   # Roll back the last migration
```

---

## Authentication

Tavola uses **JWT-based authentication** with two isolated tiers (platform operators and venue
users), access and refresh tokens, and server-side session revocation.

| Token | Expiry | Purpose |
|---|---|---|
| Access Token | 15 minutes | Authorize API requests (carries roles & permissions) |
| Refresh Token | 7 days | Rotated on each use; obtains new access tokens |

Tokens are sent in the `Authorization` header:
```
Authorization: Bearer <access_token>
```

Authorization is enforced per route via `RequireRole()` and `RequirePermission()`. Accounts are
admin-provisioned and set their own password through an emailed link. The full auth model —
including the captcha / device-fingerprint contract for the frontend — is documented in
[`docs/AUTH.md`](docs/AUTH.md).

---

## API Documentation

Interactive Swagger UI is served while the app is running:

```
http://localhost:8080/swagger/index.html
```

Regenerate the spec after changing endpoint annotations:

```bash
make swag
```

---

## Development Workflow

```bash
make run            # Run the API
make dev            # Run with Air (hot reload)
make build          # Build binaries into ./bin
make test           # Run all tests
make test-coverage  # Run tests with an HTML coverage report
make tidy           # go mod tidy
make migrate-up     # Apply migrations
make migrate-down   # Roll back one migration
make swag           # Regenerate Swagger docs
```

### Code Conventions

- All files use `snake_case` naming: `user_service.go`, `auth_handler.go`.
- One responsibility per file — no catch-all `utils.go` files.
- Handlers validate input before calling the service layer.
- Services return typed domain errors — never raw strings.
- Logging uses `zerolog` structured logging throughout.
- `domain` imports nothing internal; the database driver never leaks past the repository layer.

---

## Roadmap

Phases are tracked in detail in [`docs/TAVOLA_V1.md`](docs/TAVOLA_V1.md).

- **Phase 1 — Tenancy & identity** ✅ Venues, users, RBAC, auth, notifications, audit.
- **Phase 2 — Auth hardening, account lifecycle & platform provisioning** ✅ Lockout, captcha,
  reuse detection, invites, sessions, Swagger.
- **Phase 3 — MFA & third-party sign-in** TOTP + OTP + recovery codes; Google & Apple.
- **Phase 4 — Menu & tables** Structured menu, QR, tables, service stations.
- **Phase 5 — Orders engine** Station fan-out, prep tracking, waiter dispatch; dine-in + takeaway.
- **Phase 6 — Invoices & payments** Bills, splits, tips, idempotent payments; remote prepay + ETA.
- **Phase 7 — Loyalty & guest lifecycle** Treats, appetizer codes, birthdays, reminders, rewards.
- **Phase 8 — AI** Menu chat assistant, suggestions, the bot.
- **Phase 9 — Subscriptions & control plane** Plans, billing, dedicated-instance provisioning.
- **Phase 10 — Reporting & polish.**

---

## Contributing

This is a proprietary project. Contributions are by invitation only. Please follow the code
conventions above and ensure all tests pass before submitting a pull request.

## 👥 Contributors
- **Elissa DUSABE IRADUKUNDA**
  - **LinkedIn**: [https://www.linkedin.com/in/elissa-dusabe-415161256/](https://www.linkedin.com/in/elissa-dusabe-415161256/)
  - **GitHub**: [https://github.com/Elissa-DI](https://github.com/Elissa-DI)

---

## License

This project is proprietary software. All rights reserved.

---

<div align="center">

Built with ❤️ for Rwanda 🇷🇼

</div>
