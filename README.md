# Sewio

Sewio is a multi-tenant SaaS for garment, textile, knitting, winding and stitching businesses. It replaces disconnected spreadsheets and paper records with one operational system for customers, orders, production, inventory, procurement, workforce, machines, quality, dispatch and billing.

This repository currently contains the **operational core** of the product described in [`docs/`](docs/): authentication (email/password + Google SSO), tenant provisioning, RBAC, onboarding, customer CRM, quotations with order conversion, sales orders with calendar-based received/promised delivery dates, partial dispatch/delivery tracking, invoicing with tax and round-off, customer receipts with invoice allocation, expenses, receivables ageing, product/material catalogue, inventory ledger, procurement and supplier bills/payments, production routes/work orders/daily output, stage handoffs, WIP ageing, capacity planning, outsourced operations, BOM/MRP planning, workforce and attendance, machines and maintenance, QC/defects/rework/customer returns, outbox-driven notifications, reports/audit, subscription plans/team invitations, attachments, CSV import/export, PDF documents, password reset/email verification/MFA and a platform-admin console. Production, inventory, procurement and other modules from the full specification are still being built.

- Detailed status: [`docs/IMPLEMENTATION_STATUS.md`](docs/IMPLEMENTATION_STATUS.md)
- Product requirements: [`docs/PRD.md`](docs/PRD.md)
- Architecture: [`docs/SAD.md`](docs/SAD.md)
- API contract baseline: [`docs/API_SPECIFICATION.md`](docs/API_SPECIFICATION.md)
- Implemented OpenAPI contract: [`docs/openapi.yaml`](docs/openapi.yaml)
- Database design: [`docs/DATABASE_SCHEMA_SPECIFICATION.md`](docs/DATABASE_SCHEMA_SPECIFICATION.md)

## Stack

| Layer | Choice |
|---|---|
| API | Go modular monolith (`net/http`, Go 1.26) |
| Database | PostgreSQL 16, embedded versioned SQL migrations |
| Auth | Opaque server-side sessions (HttpOnly cookie or Bearer), bcrypt passwords, Google OIDC + PKCE |
| Web | React 19 + TypeScript + Vite |
| Testing | Go unit tests + PostgreSQL-backed HTTP integration tests |

## Quick start

Prerequisites: Go 1.26+, Node 20+, PostgreSQL 16+.

```bash
make db db-test                 # create local databases
cp server/.env.example server/.env
make api                        # http://localhost:8080 (runs migrations)
```

In a second terminal:

```bash
make web                        # http://localhost:5173
```

Open http://localhost:5173, create a workspace with email/password, then complete onboarding. The Vite dev server proxies `/api` to the Go API.

### Docker

```bash
docker compose up --build
```

The API is exposed on `:8080`; run the web client separately with `make web`. Set `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` in the shell or a `.env` file before `docker compose up` to enable SSO.

## Google SSO setup

Google sign-in is implemented as an OIDC authorization-code flow with PKCE, server-side single-use state, JWKS signature verification, issuer/audience/expiry checks and verified-email enforcement.

1. In **Google Cloud Console → APIs & Services → OAuth consent screen**, configure an External app with scopes `openid`, `email`, `profile`.
2. Under **Credentials → Create credentials → OAuth client ID → Web application**, add the authorized redirect URI:
   - Local: `http://localhost:8080/api/v1/auth/google/callback`
   - Production: `https://auth-sewio.your-domain.com/api/v1/auth/google/callback`
3. Set the following in `server/.env` (or the deployment environment):

```dotenv
GOOGLE_CLIENT_ID=....apps.googleusercontent.com
GOOGLE_CLIENT_SECRET=...
GOOGLE_REDIRECT_URL=http://localhost:8080/api/v1/auth/google/callback
FRONTEND_URL=http://localhost:5173
```

4. Restart the API. `GET /api/v1/auth/config` will report `google_sso_enabled: true` and the sign-in screen will show **Continue with Google**.

Behaviour:

- New Google users get a workspace named after the optional `business_name` query parameter, or `<name> Workspace`. They receive the Owner role and initial onboarding state.
- If a Google email matches an existing verified account, the Google identity is linked to that account instead of creating a duplicate user.
- Unverified Google emails are rejected.
- Callback state is single-use and expires after 10 minutes.
- The browser receives the same HttpOnly `stitchos_session` cookie as email/password sign-in; API clients can use the returned `session_token` as a Bearer token.

## Email delivery (Mailjet)

Transactional email (verification, password reset, invitations, buyer notices and dunning) is sent through the [Mailjet Email API v3.1](https://dev.mailjet.com/docs/email-api/email-api-overview/authentication) using HTTP Basic auth: the API key is the username and the API secret is the password. Configure it in `server/.env` (or the process environment):

```dotenv
MAILJET_API_KEY=your-api-key
MAILJET_API_SECRET=your-api-secret
MAILJET_FROM_EMAIL=no-reply@your-domain.com
MAILJET_FROM_NAME=Sewio
# Optional
MAILJET_SANDBOX_MODE=false
MAILJET_API_URL=https://api.mailjet.com/v3.1/send
```

- `MAILJET_FROM_EMAIL` must be a verified sender or domain in Mailjet.
- Placeholder values from the template (`your-api-key`, `your-api-secret`, `no-reply@your-verified-domain.com`) are treated as unset, so copying `.env.example` does not enable sending.
- When the key, secret and from address are all set, Mailjet is used for the `email` channel; otherwise the API falls back to SMTP (`SMTP_HOST` + `SMTP_FROM`).
- If no email provider is configured, email delivery is disabled: the API logs `email delivery disabled`, does not start the buyer email worker, and never attempts to send.
- With `MAILJET_SANDBOX_MODE=true` Mailjet accepts the request but does not deliver mail, which is useful for testing.
- Without either Mailjet or SMTP configured, emails are queued and fail with `provider_not_configured`; use `EXPOSE_DEV_TOKENS=true` locally to retrieve verification/reset tokens from API responses.

## Implemented HTTP API

Business endpoints are under `/api/v1`; infrastructure endpoints `/health/live`, `/health/ready` and `/metrics` live at the server root. Responses use `{ "data": ..., "meta": ... }`; errors use `{ "error": { "code", "message", "details", "correlation_id" } }`.

| Method | Path | Notes |
|---|---|---|
| `GET` | `/health/live`, `/health/ready` | Liveness and database readiness |
| `GET` | `/auth/config` | Public SSO/signup capability flags |
| `POST` | `/auth/register` | Email/password signup + tenant provisioning |
| `POST` | `/auth/login` | Email/password login |
| `POST` | `/auth/logout` | Revoke session |
| `POST` | `/auth/refresh` | Rotate session token |
| `GET` | `/auth/me` | User, memberships, active tenant, permissions |
| `POST` | `/auth/select-tenant` | Switch active membership |
| `GET` | `/auth/google/start` | Start Google OIDC flow (PKCE) |
| `GET` | `/auth/google/callback` | Google redirect handler |
| `GET` | `/onboarding/status` | Checklist and completion |
| `PUT` | `/onboarding/business-profile` | Save business identity/tax/address |
| `POST` | `/onboarding/complete` | Activate workspace |
| `GET` | `/settings/business` | Read business profile |
| `GET`/`POST` | `/locations` | List/create locations |
| `GET`/`POST` | `/customers` | Search (cursor pagination) / create |
| `GET`/`PATCH` | `/customers/{id}` | Read / optimistic-concurrency update |
| `GET`/`POST` | `/orders` | Order list with filters / create from customer + lines |
| `GET` | `/orders/{id}` | Order detail with line delivery progress |
| `POST` | `/orders/{id}/reschedule` | Move promised delivery date (audited) |
| `POST` | `/orders/{id}/cancel` | Cancel an order with reason |
| `GET` | `/calendar/events?from=&to=` | Received, delivery-due and delivery events |
| `GET`/`POST` | `/deliveries` | List / plan full or partial delivery |
| `POST` | `/deliveries/{id}/dispatch`, `/deliver` | Advance delivery status |
| `GET`/`POST` | `/invoices` | Invoice list / create from order or manual lines |
| `GET` | `/invoices/{id}` | Invoice with lines, totals, amount in words |
| `POST` | `/invoices/{id}/issue`, `/void` | Issue or void a draft invoice |
| `GET`/`POST` | `/customer-receipts` | Receipt list / record payment with allocations |
| `GET` | `/customer-receipts/{id}` | Receipt with invoice allocations |
| `GET`/`POST` | `/quotations` | Quotation list / create |
| `GET` | `/quotations/{id}` | Quotation detail with lines |
| `POST` | `/quotations/{id}/send`, `/accept`, `/reject` | Quotation lifecycle |
| `POST` | `/quotations/{id}/convert` | Convert accepted quote to a confirmed order |
| `GET`/`POST` | `/expenses` | Expense list / submit expense |
| `POST` | `/expenses/{id}/approve`, `/reject`, `/post` | Expense approval and posting |
| `GET` | `/finance/receivables-aging` | Ageing buckets by customer |
| `GET` | `/dashboard/summary` | Live order, receivables and customer KPIs |
| `GET`/`POST` | `/units`, `/products`, `/materials`, `/warehouses` | Catalogue, units and warehouse setup |
| `GET` | `/inventory/balances`, `/inventory/ledger`, `/inventory/low-stock` | Stock positions and movement history |
| `POST` | `/inventory/receipts`, `/issues`, `/transfers`, `/adjustments` | Append-only stock movements |
| `POST`/`GET` | `/inventory/reservations`, `/inventory/stock-counts` | Reservations and physical counts |
| `GET`/`POST` | `/suppliers` | Supplier records |
| `GET`/`POST` | `/purchase-orders` | Purchase order list / create |
| `POST` | `/purchase-orders/{id}/submit`, `/approve`, `/send` | Purchase order lifecycle |
| `GET`/`POST` | `/goods-receipts` | Goods receipts / stock receiving |
| `POST` | `/goods-receipts/{id}/inspect`, `/post` | Inspect and post a receipt to inventory |
| `GET`/`POST` | `/supplier-bills`, `/supplier-payments` | Supplier bills and payment allocations |
| `GET`/`POST` | `/production/routes`, `/work-orders`, `/production-entries` | Routes, work orders and daily production |
| `POST` | `/work-orders/{id}/stage-handoffs` | Move output to the next stage |
| `GET` | `/production/wip-ageing`, `/production/capacity` | WIP ageing and work-center capacity |
| `GET`/`POST` | `/work-centers` | Capacity planning masters |
| `POST` | `/work-orders/{id}/outsourced-operations`, `/outsourced-operations/{id}/returns` | Outsourced operations and partial returns |
| `GET`/`POST` | `/workers`, `/attendance`, `/machines` | Workforce, attendance and machine registry |
| `POST` | `/machines/{id}/downtime`, `/maintenance-records` | Breakdowns and maintenance |
| `GET`/`POST` | `/qc/templates`, `/qc/inspections`, `/defects`, `/rework-orders` | Quality control and rework |
| `GET`/`POST` | `/customer-returns` | Return receipt, inspection and disposition |
| `GET` | `/notifications`, `/notification-preferences`, `/notification-rules` | Outbox-driven in-app notifications |
| `GET` | `/reports/sales-summary`, `/stock-valuation`, `/production`, `/material-consumption`, `/procurement`, `/quality`, `/dispatch`, `/labour`, `/profitability`, `/audit-logs` | Report catalogue and audit visibility |
| `GET` | `/payroll/runs/{id}/export` | Statutory payroll CSV (PF/ESI/PT/net pay) |
| `GET`/`POST` | `/payroll/runs` | Payroll calculation, approval and posting |
| `POST` | `/imports/{type}` | Supplier/product/material/opening-stock/order/invoice/goods-receipt imports |
| `GET` | `/settings/subscription`, `/plans` | Plan, usage and entitlements |
| `GET`/`POST` | `/invitations` | Team invitations and acceptance |
| `POST`/`GET` | `/attachments` | Upload, list, download and delete private record files |
| `POST` | `/imports/customers`, `/imports/{id}/confirm` | CSV/XLSX import with validation preview |
| `POST` | `/exports`, `/exports/{id}/download` | CSV/XLSX export jobs |
| `GET`/`POST` | `/scheduled-exports` | Scheduled daily/weekly/monthly exports |
| `GET` | `/invoices/{id}/pdf`, `/quotations/{id}/pdf`, `/deliveries/{id}/challan` | Generated PDF documents |
| `POST` | `/auth/forgot-password`, `/auth/reset-password` | Password recovery |
| `POST` | `/auth/verify-email`, `/auth/verify-email/request` | Email verification |
| `POST` | `/auth/mfa/setup`, `/enable`, `/disable` | TOTP multi-factor authentication |
| `GET`/`PATCH` | `/platform/tenants` | Platform-admin tenant lifecycle |

## Sales & CRM (Super Admin)

The Super Admin console includes a platform-scoped **Sales & CRM** module for
prospect workbook import (XLSX/CSV with column mapping, validation and duplicate
review), lead pipeline and discovery qualification, lead scoring, feature
request grouping, customised offers, meetings, follow-ups, configurable email
templates and background follow-up sequences, suppression/unsubscribe handling,
conversion links to real tenants, dashboards, exports and audit logs. See
[`docs/CRM_MODULE.md`](docs/CRM_MODULE.md) for architecture, schema, endpoints,
background worker schedule, provider configuration and deployment notes.

CRM routes live under `/api/v1/platform/crm/*` and require a platform admin
(`PLATFORM_ADMIN_EMAILS`). Campaign and reminder emails reuse the Mailjet/SMTP
configuration described below.

The CRM also includes email delivery/open/click tracking, signup attribution
with first/last-touch and opaque tokens, coupon campaigns with shared/unique
codes and redemption tracking, engagement scoring and campaign analytics. See
[`docs/CRM_ENGAGEMENT_COUPONS.md`](docs/CRM_ENGAGEMENT_COUPONS.md) for the
extension architecture, `CRM_EMAIL_WEBHOOK_SECRET` webhook configuration,
coupon APIs and deployment steps.

## Notification Management

Super Admin → Notification Management and Organization Settings → Notifications provide a centralized, policy-driven engine for in-app and rich HTML email notifications. Super Admin owns the event registry, mandatory/global policies, versioned responsive HTML templates, provider credentials/branding, limits, delivery monitoring and suppressions. Organization Admins own organization event settings, role-based and individual recipients, independent customer-notification settings and permitted template customization within their tenant. Business modules only emit `outbox_events`; retries, exponential backoff, idempotency, dead-letter handling and delivery audit happen in background workers. See [`docs/NOTIFICATION_MANAGEMENT.md`](docs/NOTIFICATION_MANAGEMENT.md) for schema, endpoints, event registry, precedence rules, security boundaries, tests and known limitations.

## Security and tenancy baseline

- Tenant ID is derived from the authenticated session's active membership, never from request input. Every tenant query includes `tenant_id`.
- Roles and permissions are seeded per tenant (`owner`, `manager`, `sales`, `accountant`, `storekeeper`, `production`, `quality`, `dispatch`, `worker`). Authorization is enforced server-side on every route.
- Sessions are opaque 256-bit tokens; only SHA-256 hashes are stored. Cookies are HttpOnly and SameSite=Lax; `Secure` is on in production.
- Login/register/SSO start are rate-limited. When `REDIS_URL` is set, a Redis fixed-window limiter is shared across API instances; if Redis is unset or unreachable the service falls back to an in-process limiter.
- Expensive read aggregates (dashboard summary and platform metrics) use a Redis response cache (`CACHE_TTL_SECONDS`, default 20s) with an in-process fallback and `X-Cache` headers. See `docs/PRODUCTION_READINESS.md`.
- Request correlation IDs, W3C trace IDs and structured JSON logs are emitted without secrets.
- Auth and business-critical mutations write append-only `audit_logs`; domain events use the transactional `outbox_events` table.
- Passwords are bcrypt (cost 12); password hashes are never returned.
- Tenant isolation, RBAC denial, duplicate-warning, pagination and optimistic concurrency are covered by integration tests.
- PostgreSQL RLS policies exist for all tenant-owned tables (`app.tenant_id` transaction context). Production should connect using a non-owner API role so RLS is enforced; the local owner role bypasses RLS.
- Cookie-authenticated mutations require a double-submit `X-CSRF-Token` header matching the non-HttpOnly `stitchos_csrf` cookie. Bearer clients are exempt.
- `/metrics` exposes Prometheus request counters/histograms. W3C `traceparent` is propagated and every response includes `X-Trace-ID`; logs include `trace_id`.
- `make openapi-check` verifies every implemented route is present in `docs/openapi.yaml` and that no documented operation lacks a route.
- GitHub Actions CI runs gofmt, `go mod tidy -diff`, `go vet`, race tests, the OpenAPI drift check, the frontend build and a Docker image build.

## Tests

```bash
make test
```

Integration tests require `TEST_DATABASE_URL` (default `postgres://localhost:5432/stitchos_test?sslmode=disable`). They run migrations and truncate the test database between tests. Without the variable they skip.

Covered:

- Password hashing/validation and RFC 7636 PKCE vector.
- Order creation, line totals, date validation, calendar events and rescheduling.
- Partial/full delivery and over-delivery protection.
- Invoice from order, tax, round-off, amount in words, duplicate-invoice protection.
- Partial and full receipt allocation, over-allocation rejection and invoice status.
- Dashboard aggregates and cross-tenant order/invoice isolation.
- Quotation send/accept/convert-to-order lifecycle and conversion idempotency.
- Expense submit → approve → post lifecycle.
- Receivables ageing buckets and customer totals.
- Product/material catalogue, units, warehouses and stock ledger posting.
- Over-issue protection, transfers, reservations, adjustments and stock counts.
- Purchase orders, partial goods receipts and automated PO receipt status.
- Cross-tenant catalogue isolation.
- Production routes/work orders, production entries and daily output.
- Workforce attendance, machine downtime and maintenance.
- QC inspections, defects, rework and customer return lifecycle.
- Notification worker draining outbox events with rules and user preferences.
- Sales/stock reports, audit log, subscription plans and invitation acceptance.
- Google ID-token verification against a local RSA/JWKS server, including audience, expiry and unverified-email failures.
- Register/login/logout/refresh, `/auth/me`, onboarding and activation, locations.
- Customer creation, numbering, duplicate warnings, cursor pagination and version conflicts.
- Cross-tenant access returning 404 and worker-role RBAC returning 403.
- Full Google SSO authorization-code flow with a fake token endpoint and verifier, including single-use state replay rejection.

## Repository layout

```
docs/                            product, architecture and API specifications
server/
  cmd/api/                       API entrypoint
  internal/auth/                 passwords, session tokens, Google OIDC/JWKS
  internal/identity/             users, tenants, memberships, roles, sessions
  internal/httpapi/              router, middleware, handlers, integration tests
  internal/database/             pool, migration runner, SQL migrations
  internal/audit/                append-only audit helper
  internal/numbering/            tenant document sequences
  internal/config/               environment configuration
web/
  src/                           React auth, onboarding, customers, settings
```

## Next implementation slices

Following the release plan in `docs/SAD.md`:

1. **Release A completion:** invitations and email verification, password reset, subscription/plan entitlements, user/role management screens, platform admin, tenant settings, import/export jobs, notification inbox.
2. **Release B remaining:** configurable invoice templates/PDF rendering, credit/debit notes, formal delivery challans and richer receivables reporting.
3. **Release C remaining:** BOM/MRP, supplier bills/payments, purchase requisitions and richer valuation reporting.
4. **Release D remaining:** stage handoffs, WIP ageing, capacity planning and outsourced operations.
5. **Releases E–F:** workforce, machines/maintenance, QC/rework, dispatch returns, advanced analytics.

Every slice is expected to add migrations, server-enforced permissions, audit/outbox events, integration tests and permission-aware UI. See the status document for the exact gaps.
