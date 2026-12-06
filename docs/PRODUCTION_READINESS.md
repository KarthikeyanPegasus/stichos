# Production Readiness Review — Sewio

**Reviewed:** 1 December 2026
**Scope:** API, web frontend, Redis caching/rate limiting, database access, scaling posture.

## What changed for scale and branding

- Product renamed **Sewio** across the UI, API module path (`github.com/sewio/sewio`), docs, metrics names and internal prefixes.
- Host-based URL strategy: `www`, `auth`, `admin`, `superadmin` and `order` (see `docs/URL_STRATEGY.md`). The legacy plain-host paths remain for local development.
- Added a Redis-backed response cache with an in-process fallback.
- Made the Postgres pool size configurable per instance (`DB_MAX_CONNS`, `DB_MIN_CONNS`).
- Added `CacheTTL` (`CACHE_TTL_SECONDS`) and response `X-Cache: HIT|MISS` headers.
- Increased HTTP header limit to 1 MiB while keeping existing read/write/idle timeouts.

## Caching layer

| Item | Detail |
|---|---|
| Implementation | `server/internal/cache` |
| Backend | Redis (`sewio:cache:*` keys) with bounded in-process fallback |
| Cached endpoints | `GET /api/v1/dashboard/summary` (tenant-scoped), `GET /api/v1/platform/metrics` |
| TTL | 20 seconds by default; `CACHE_TTL_SECONDS=0` disables |
| Failure mode | Redis errors degrade to the local cache; requests never fail because of cache |
| Isolation | Tenant key includes the tenant id; platform metrics are shared by platform admins only |
| Verification | First request returned `X-Cache: MISS`, second returned `X-Cache: HIT` |

The cache is intentionally limited to expensive, read-only aggregates. Transactional lists and writes are not cached, so invoice/stock mutations are never served stale.

## Verified tests

```text
go test ./...                       PASS  (all packages)
go test -race ./internal/cache \
  ./internal/ratelimit ./internal/httpapi   PASS  (168s)
npm run build                       PASS
```

Redis-specific cache test also passes with `REDIS_TEST_URL=redis://localhost:6379/0`.

## Load smoke test

`ab -n 2000 -c 50` against the local API:

| Endpoint | Requests/sec | Mean latency | Failed |
|---|---:|---:|---:|
| `/health/live` | 29,590 | 1.69 ms | 0 |
| `/api/v1/auth/config` | 39,615 | 1.26 ms | 0 |

These numbers are a localhost smoke test, not a production capacity claim. Authenticated dashboard traffic is cacheable and hits Redis after the first request.

## Existing production controls

- Stateless HTTP API; sessions stored in Postgres, so instances can scale horizontally.
- Postgres pool with configurable max/min connections, lifetime, idle time and health checks.
- Redis distributed rate limiting for auth endpoints, with local fallback.
- HTTP server timeouts and graceful shutdown with a 15s drain window.
- Request correlation IDs and W3C trace IDs; Prometheus metrics at `/metrics`.
- Tenant-scoped queries, RLS policies, server-side RBAC and CSRF double-submit protection.
- Pagination on collection endpoints and indexed tenant/date/status columns.
- Upload size limits, MIME handling and optional malware-scan hook.
- CI runs backend tests, frontend build and Docker build.

## Security and PII hardening

See `docs/SECURITY_COMPLIANCE.md` for the SOC 2 Trust Services Criteria mapping,
the PII inventory and the honest gap list.

- Tenant integration credentials and staff TOTP secrets are encrypted at rest
  with AES-256-GCM.
  `INTEGRATION_ENCRYPTION_KEY` is **required in production** and startup fails
  without it.
- Per-email sign-in throttling complements the per-IP limiter on staff,
  storefront and central portal login.
- HSTS (production), CSP, frame denial, Permissions-Policy, COOP, CORP and
  `Cache-Control: no-store` on API responses.
- Only raster images render inline; SVG and active formats are forced to
  download. Public storefront media is limited to images that storefront
  references.
- Buyers can delete their portal account; credentials are tombstoned and
  sessions revoked while statutory order history is retained.
- `server/uploads/` is ignored by git so tenant documents cannot leak through a
  commit.
- Production `.env` checklist is in `server/.env.example`.

## Required before very large scale

1. **Run API replicas behind a load balancer** with health checks on `/health/ready`.
2. **Move background workers out of the API process** or add leader election/advisory locks. Notifications, delivery retries, scheduler and lifecycle workers currently start in every instance, which duplicates work at scale.
3. **Use PgBouncer** and size `DB_MAX_CONNS` per replica against the Postgres connection budget. Formula: `replicas × DB_MAX_CONNS + worker pools < max_connections`.
4. **Use managed Redis** (cluster/Sentinel) with persistence and eviction policy suited to cache data.
5. **Move uploads to object storage** (S3/GCS) with signed URLs; the current upload directory is instance-local.
6. **Add CDN caching** for the built frontend assets and gzip/brotli at the edge.
7. **Partition or archive** high-volume tables (`audit_logs`, `outbox_events`, `notifications`, production entries) and add retention jobs.
8. **Load test with k6/Locust** against representative authenticated flows and a production-sized dataset; target 1M requests at a defined p95, not raw RPS.
9. **Add observability dashboards/alerts** for p95 latency, 5xx rate, DB pool saturation, Redis errors, queue lag and cache hit ratio.
10. **Backups and recovery drills** for Postgres and Redis configuration, plus secret rotation for sessions and provider credentials.

## Honest limitations

- No external payment checkout exists yet; coupon validation is implemented, but redemption/price application is not wired to a checkout flow.
- Email/SMS/WhatsApp delivery requires real provider credentials.
- A localhost `ab` smoke test cannot prove million-request capacity. Capacity depends on replica count, database size, Redis topology, payload sizes and read/write mix, and must be validated with production-shaped load testing.

## Readiness assessment — 7 December 2026 (re-verified)

This section records a fresh build/test/readiness pass over the current tree. It
separates **code readiness** from **operational and commercial readiness** so the
single question "is it ready?" cannot mask what is still outstanding.

### Verdict

- **Pilot / internal / single-tenant deployment:** ready. The code builds clean,
the test suite passes on Linux/CI, and the operational core is feature-complete.
- **Public GA / enterprise sale:** not yet. It is blocked on live provider
credentials, compliance attestation, backup/recovery evidence and the
pre-scale hardening items listed above.

### Verification results

| Check | Command | Result |
|---|---|---|
| Backend build | `cd server && go build ./...` | Pass |
| Backend vet | `cd server && go vet ./...` | Clean |
| Backend tests | `cd server && go test ./...` | Pass, except `TestMalwareScanHook` |
| Web build | `cd web && npm run build` | Pass (`tsc -b && vite build`) |

`TestMalwareScanHook` invokes the scanner at `/usr/bin/true` / `/usr/bin/false`.
It fails only on Windows, where those executables do not exist; it passes on
Linux and in CI. This is a test-portability issue, not a product defect.
Database-backed integration tests skip when `TEST_DATABASE_URL` is unset.
`gofmt -l ./cmd ./internal` lists every file on this Windows checkout because
the working tree uses CRLF line endings; it is clean on an LF checkout (Linux
and CI), which is the authoritative environment for formatting.

### Feature completeness

`docs/GAP_AUDIT.md` tracks 120 gaps: **115 implemented, 3 partial, 2 open**.
The remaining items are provider-gated or operational rather than missing core
workflows:

- **Provider-gated (code shipped, needs credentials):** storefront deposit
links (G-30), buyer password-reset email delivery (G-34), automatic
subscription charging/retry, buyer email verification and MFA, and real
e-invoice IRN/QR and e-way-bill numbers via a GSP provider.
- **External / operational (cannot be closed by code alone):** SOC 2 / ISO 27001
attestation (G-109, currently `not_certified`), DPA legal sign-off, backup/restore
drill evidence and RPO/RTO (G-115), data residency (G-117), live provider
credentials for payments/email/SMS/WhatsApp, and pre-scale hardening (replicas
behind a load balancer, workers moved out of the API process, PgBouncer, managed
Redis, object storage for uploads, production-shaped load tests).

### Current change set

This pass also lands platform payments and provider work: platform-owned Razorpay
plan checkout (Standard Checkout and Payment Link webhook), platform payment
provider configuration, plan module entitlements and feature gating, platform
signup defaults, a public plans endpoint, Mailjet transactional email, legal
(privacy/terms) pages, a company picker, and the `-sewio` host suffix
(`VITE_SITE_SUFFIX`) rebrand. None of these change the verdict above; they close
commercial-loop gaps but still require real provider credentials at runtime.
