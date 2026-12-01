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
