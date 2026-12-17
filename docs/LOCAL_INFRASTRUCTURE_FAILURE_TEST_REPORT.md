# Local Infrastructure & Operational Failure Test Report — Sewio

- Date: 2026-12-17
- **Exact target commit:** `93ffb26aa287b1a1b086409d931da5d4a6347fa2` (branch `fix/def-rc-01-reconciliation-idempotency`; validation branch `validation/local-docker-deployment` adds validation files/reports only)
- Environment: isolated local Docker Compose stack `sewio-validation` (PostgreSQL 16.16, Redis 7.4.12, API from exact target image, Mailpit v1.21.8, Caddy 2.8.4, Prometheus 3.1.0, Alertmanager 0.28.0, local alert sink). No production/staging infrastructure or external alerts were touched.
- Objective: verify safe failure, recovery, and no silent loss of financial/notification state under operational failures.

## 1. Summary of operational failure tests

| Test | Injection | Observed result | Verdict |
|---|---|---|---|
| PostgreSQL unavailable at startup | API container with `DATABASE_URL` pointing to `db:6399` (closed port) | Process exited **1** before listening; log `ERROR open database ... dial tcp ... connection refused`; no panic, no partial state | **PASS (fail safe)** |
| Redis unavailable at startup | API container with `REDIS_URL=redis://redis:6399/0` | API started in fallback mode; logs `redis rate limiter unavailable; using in-process limiter` and `redis cache unavailable; using in-process cache`; container **healthy**; `/health/ready` **200** | **PASS (graceful degradation)** |
| Redis disconnect during operation | `docker compose stop redis` while API running; 10 login attempts via Caddy | All **10** returned **401** (no 5xx); API healthy; `sewio_ratelimit_fallback_total{limiter="auth"}` = **20**; `sewio_ratelimit_memory_keys{limiter="auth"}` = **2**; limiter fallback warning count increased by exactly **1** (warning deduped) | **PASS** |
| Redis reconnection | `docker compose start redis` then another login probe | Redis `PONG`; next login **401**; fallback counter stayed **20** (no increment); `sewio:ratelimit:*` keys present again; API healthy | **PASS** |
| API container restart | `docker compose restart api` | API returned to **healthy**; DB rows before/after `2/2/2` unchanged; owner login **200**; original customer ID present; workers (in-process) resumed | **PASS** |
| Worker container restart | No separate worker binary/container exists; workers run inside `api` (`cmd/api/main.go`). Restarting `api` restarts all workers | All in-process workers resumed; Prometheus kept scraping `sewio_worker_last_success_timestamp_seconds` series; notification outbox/delivery cycles observed after restart | **PASS (in-process architecture; no independent worker scaling tested)** |
| Database restart during operation | `docker compose restart db` while API running | During DB startup workers logged `FATAL: the database system is starting up/not yet accepting connections (SQLSTATE 57P03)` and API readiness would be 503 while DB unreachable; after DB healthy API `/health/ready` returned **200**; rows before/after `2/2/3/1` unchanged; login **200** and customer readable; no crash/data loss | **PASS** |
| Failed migration (`0132` duplicate preflight) | Disposable DB `sewio_migration_dup` upgraded to `0131`, seeded duplicate `subscription_invoices.checkout_id` rows; started exact API image | Preflight found `89798d27-6da1-4627-b963-e71f0c546949 count=2`; API exited **1** with `apply migration 0132 ... could not create unique index "subscription_invoices_checkout_uq" (SQLSTATE 23505)`; `schema_migrations` remained 133 max `0131`; `payment_reconciliations` absent; unique index absent; both duplicate rows preserved (no silent repair/deletion) | **PASS (fail safe / transaction rollback)** |
| Invalid environment configuration | API image with `APP_ENV=production COOKIE_SECURE=false`; separately with empty `INTEGRATION_ENCRYPTION_KEY` | Both exited **1** before serving: `load config: COOKIE_SECURE cannot be disabled in production`; `load config: INTEGRATION_ENCRYPTION_KEY is required in production`; no secret values logged | **PASS** |
| Alertmanager unavailable | `docker compose stop alertmanager`; API health check; restart Alertmanager | API `/health/ready` remained **200**; Prometheus stayed healthy and running; Alertmanager restarted **healthy**; no API failure | **PASS with limitation** — Prometheus static `activeAlertmanagers` config still lists the target during outage, and no alert was actively firing during this window to exercise failed dispatch/retry logs (retry itself verified separately against local sink with HTTP 500 -> retry 200) |
| Mailpit unavailable during operation | Stop Mailpit, create customer -> notification generated; wait; restart Mailpit; manual delivery retry | API `/health/ready` remained **200**; delivery row transitioned `queued -> processing(attempt 1) -> queued` with `error_code=delivery_retry` (not lost); no worker crash; after Mailpit healthy, manual retry `POST /api/v1/notification-deliveries/{id}/retry` -> **200**; row became `sent` attempts=1; Mailpit message count increased **1 -> 2** and captured `Customer created - Validation Customer Outage` | **PASS** |
| Complete stack restart | `docker compose down` (no `-v`) then `up -d` | All **8** named volumes preserved; all **9** services recreated and became healthy; restored DB rows persisted `2/2/3/1/134`; login/customer check passed; Mailpit persisted messages; Redis AOF persisted `validation:restart-probe=preserved` across Redis restart | **PASS** |

## 2. Key evidence excerpts

- PostgreSQL startup failure: `DB_UNAVAILABLE_EXIT=1`; `ERROR open database error="ping database: failed to connect ... connect: connection refused"`.
- Redis startup unavailability: `NOREDIS_HEALTH=healthy`; warning lines for in-process limiter/cache; `/health/ready` returned `{"data":{"status":"ready"}}`.
- Redis outage/reconnect: alternating login probes during outage `[401 × 10]`; warning delta `=1`; reconnect probe `[401]`; fallback counter `20 -> 20`.
- API restart: `ROWS_BEFORE_RESTART=2/2/2`, `ROWS_AFTER_RESTART=2/2/2`; `LOGIN_AFTER_RESTART=200 customers_contains_original= True`.
- DB restart: `DB_ROWS_BEFORE_RESTART=2/2/3/1`, `DB_ROWS_AFTER_RESTART=2/2/3/1`, ready status eventually **200**, login **200**; worker warnings during restart show safe retry behavior (same DB pool reconnects).
- Failed migration post-state: `133|0131_delivery_reliability_observability.sql`, `f|f` (payment_reconciliations table / unique index absent), duplicate invoice rows still `2`.
- Mailpit outage: delivery row `...|queued|1|delivery_retry`; after restart+retry `sent|1|` and Mailpit total `2`.
- Full restart: `ALL_HEALTHY_AFTER_RESTART=True`; DB `2/2/3/1/134`; Redis probe `preserved`; login check passed.

## 3. Evidence files (local evidence store)

`failure-db-unavailable-startup.log`, `failure-redis-unavailable-startup.log`, `redis-shared-limit.log`, `redis-outage-probe.log`, `redis-metrics-before.txt`, `redis-metrics-during.txt`, `redis-metrics-after-reconnect.txt`, `failure-api-restart-check.log`, `failure-db-restart-login.log`, `invalid-env-cookie.log`, `invalid-env-key.log`, `migration-dup-api.log`, `migration-dup-preflight.txt`, `migration-dup-postfail.txt`, `failure-mailpit-outage.log`, `backup-restore-app-check.log`, `restart-full-app-check.log`.

## 4. Failures / limitations

- Database restart briefly produces worker error logs (schema startup not accepting connections) — safe retry behavior, no data loss; API readiness correctly depends on DB ping.
- No independent worker container exists, so independent worker process crash/restart/scaling could not be tested; API restart covers all workers collectively.
- Alertmanager outage test did not include an actively firing alert during the outage; only API/Prometheus availability and Alertmanager recovery were verified, while retry was verified separately with local sink HTTP 500.
- Redis fallback rate limiting is per-process and not globally coordinated during outage; cache fallback warning is not deduplicated like limiter warning.
- No Redis-outage-specific Prometheus alert rule exists in the candidate rule file (monitoring gap noted in `docs/LOCAL_FINANCIAL_INTEGRITY_REPORT.md`).
- All tests used synthetic local data; no production failure/recovery or real alert delivery was exercised.

## 5. Outstanding external verification gates

- External Razorpay test-mode payment/webhook lifecycle: **NOT RUN** (no authorized credentials).
- Mailjet sandbox send/webhook verification: **NOT RUN** (local Mailpit is not Mailjet delivery).
- Authorized external staging deployment, production backup/restore drill, production RPO/RTO, production secrets/TLS/Redis/managed-Postgres failover, real Alertmanager receiver delivery, and dedicated Redis outage alerting remain separate operator gates and require explicit written authorization.

