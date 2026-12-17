# Local Docker Deployment Validation — Sewio

- Date: 2026-12-17
- **Exact target commit:** `93ffb26aa287b1a1b086409d931da5d4a6347fa2`
- Target branch: `fix/def-rc-01-reconciliation-idempotency`
- Validation worktree/branch: `validation/local-docker-deployment` cut from `93ffb26`; adds only validation deployment files and reports. Application source/tests/migrations are the exact target commit.
- Environment: Windows host, Docker Desktop 4.103.0, Docker Engine **29.10.2** (linux/amd64), Docker Compose **v5.8.1**, isolated local Docker Compose project `sewio-validation` on dedicated bridge network `sewio-validation-net` (`172.31.250.0/24`).
- Scope: local Docker only. No push, merge, production/staging deployment, production database access, production secrets, live payments/refunds, customer email, or production infrastructure changes were performed.
- Environment note: Docker Desktop's pre-existing local VM data disk was on a full `H:` volume (~27 MB free), preventing the WSL engine from attaching; Docker Desktop's local data folder/distro were relocated to `E:` (217 GB free) and a fresh local data disk initialized. The old local data disk was left untouched on `H:`; no project files were affected.

## 1. Existing Docker architecture inspected

Before creating validation files, the following existing deployment architecture was inspected:

- `server/Dockerfile`: multi-stage `golang:1.26-alpine` build -> `gcr.io/distroless/static-debian12:nonroot`, `/api` entrypoint, port 8080.
- Root `docker-compose.yml`: only `db` (`postgres:16-alpine`), `redis` (`redis:7-alpine`), and `api` (build `./server`); published ports `5432`, `6379`, `8080`; default network; no frontend, reverse proxy, monitoring, email capture, healthchecks for API, restart policies, or dedicated validation network.
- No Caddyfile tracked in the repository; `docs/DEPLOYMENT.md` documents Caddy/systemd production deployment and Cloudflare Pages frontend proxy, and points to `web/public/_headers` for static security headers.
- Environment requirements inspected from `server/.env.example` and `server/internal/config/config.go` (production mode enforces `COOKIE_SECURE=true` and a valid `INTEGRATION_ENCRYPTION_KEY`; rejects production `DEV_LOGIN`).
- Migration tooling: embedded SQL migrations in `server/internal/database/migrations`, applied on API startup by `database.Migrate` using advisory lock `814723610`, one transaction per file, recorded in `schema_migrations`.
- Worker startup: all background workers are goroutines started inside `server/cmd/api/main.go` (notification engine/queue/delivery, buyer email, CRM, schedulers, alerts, webhooks). There is **no separate worker binary or worker Dockerfile** in the repository; therefore the single `api` service runs the API and all background workers together (documented in the Compose file rather than introducing a competing architecture).
- Prometheus/Alertmanager: `ops/prometheus/sewio-alerts.yml` (30 rules, 2 groups) and `ops/alertmanager/alertmanager.yml` (template with `.invalid` placeholder receivers); no tracked Prometheus scrape config or Alertmanager validation override existed.
- Missing services/dependencies identified and added only for validation: frontend image/service, Caddy reverse proxy/TLS, Prometheus scrape config, local Alertmanager receiver override, alert sink, Mailpit, and a test-runner service profile.

## 2. Validation files added (on validation branch)

- `docker-compose.validation.yml` — dedicated Compose project/services/network/volumes/healthchecks/restart policies/log rotation.
- `.env.validation.example` — local-only synthetic env template; actual `.env.validation` is gitignored and never committed. Added `.gitignore` exception `!.env.validation.example`.
- `.dockerignore` — excludes `.git`, docs, node_modules, dist, logs from validation build contexts.
- `docker/validation/Dockerfile.api` — mirrors `server/Dockerfile` Go build/entrypoint but uses `alpine:3.20` runtime with `wget` for `/health/ready` healthcheck; manual review image, not a replacement for production distroless image.
- `docker/validation/Dockerfile.web` — `node:22-alpine` `npm ci` + `npm run build`, served by `nginx:1.27-alpine`.
- `docker/validation/nginx.conf` — SPA fallback, immutable cache for hashed assets, no-cache for service worker/manifest; listens on 8080.
- `docker/validation/Caddyfile` — local `tls internal`, HTTP->HTTPS redirect, security headers matching `web/public/_headers`, `/api/*` and `/health/*` to API, all else to frontend. `/metrics` is not proxied by Caddy (internal only).
- `docker/validation/prometheus.yml` — scrapes `api:8080/metrics` every 5s with local-only bearer token; loads `ops/prometheus/sewio-alerts.yml`; notifies `alertmanager:9093`.
- `docker/validation/alertmanager.yml` — local validation copy of candidate routing/inhibition config with receivers pointed only to local `alert-sink` (`/ops`, `/critical`); no real destination.
- `docker/validation/alert-sink.py` — local webhook receiver logging JSON to Docker logs; deliberately returns HTTP 500 on first `/ops` delivery to exercise retry then 200.
- `docker/validation/Dockerfile.test` — Go 1.26 Alpine test-runner image used under Compose `tools` profile against a dedicated Dockerized test DB.
- `docker/validation/prometheus-rules.test.yml` — promtool rule behavior tests for representative rules.

## 3. Compose topology and isolation

Services: `db` (PostgreSQL), `redis` (Redis), `mailpit` (Mailpit SMTP/UI capture), `alert-sink`, `api` (API + all workers), `frontend` (nginx), `caddy` (reverse proxy), `prometheus`, `alertmanager`; plus `test` under `tools` profile (only run explicitly).

- Only `caddy` publishes host ports, bound to loopback: `127.0.0.1:8443 -> 443`, `127.0.0.1:18081 -> 80`. All other service ports are internal-only on `sewio-validation-net` (confirmed via `docker compose ps`: db 5432, redis 6379, api 8080, mailpit 1025/1110/8025, prometheus 9090, alertmanager 9093 show no host bindings).
- Dedicated named volumes: `sewio-validation-db`, `sewio-validation-redis`, `sewio-validation-mailpit`, `sewio-validation-uploads`, `sewio-validation-caddy-data`, `sewio-validation-caddy-config`, `sewio-validation-prometheus`, `sewio-validation-alertmanager`.
- All services define healthchecks where supported and `restart: unless-stopped`; JSON-file logging with `max-size=10m`, `max-file=5` persists in Docker's local data root.
- API environment: `APP_ENV=production`, `COOKIE_SECURE=true`, local-only synthetic `INTEGRATION_ENCRYPTION_KEY`, `METRICS_TOKEN`, `PLATFORM_ADMIN_EMAILS`, SMTP to `mailpit:1025`, fake/local Razorpay env keys empty, no Mailjet credentials, no production DB/Redis URLs or secrets.

### Docker image versions / digests

| Service | Image | Digest / version |
|---|---|---|
| PostgreSQL | `postgres:16-alpine` | `postgres@sha256:32d89e53fae4fdd5b1dfc4d5b3bab30ddc63bc11828467ac89f80e4fcb9ae585`; server **PostgreSQL 16.16** |
| Redis | `redis:7-alpine` | `redis@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe`; server **7.4.12** |
| Mailpit | `axllent/mailpit:v1.21.8` | `axllent/mailpit@sha256:81370195cd4a0eab9604d17c2617a7525b0486f9365555253b6c5376c6350f1a`; **v1.21.8** |
| Caddy | `caddy:2.8.4-alpine` | `caddy@sha256:af32e97399febea808609119bb21544d0265c58a02836576e32a2d082c262c17`; **v2.8.4** |
| Frontend nginx | `nginx:1.27-alpine` | `nginx@sha256:65645c7bb6a0661892a8b03b89d0743208a18dd2f3f17a54ef4b76fb8e2f2a10` |
| Prometheus | `prom/prometheus:v3.1.0` | `prom/prometheus@sha256:6559acbd5d770b15bb3c954629ce190ac3cbbdb2b7f1c30f0385c4e05104e218`; **3.1.0** |
| Alertmanager | `prom/alertmanager:v0.28.0` | `prom/alertmanager@sha256:d5155cfac40a6d9250ffc97c19db2c5e190c7bc57c6b67125c94903358f8c7d8`; **0.28.0** |
| Alert sink | `python:3.12-alpine` | `python@sha256:cacea6413405af7efdaae645a67f890109dc8a3b5f138162491a2e56e87306a8` |
| API (local build) | `sewio-validation-api:local` | index digest `sha256:ad843e1235a479edbff59bc7df892500376e356d125fa2037383956bae4d2b79` (built from target `93ffb26` source; Go 1.26.0 build image `golang:1.26-alpine`) |
| Frontend (local build) | `sewio-validation-frontend:local` | index digest `sha256:2f4ac7d351da701f6a7310c92e7675fec0b53bbb288668cf955054ec8e26032f` (Node 22 build image `node:22-alpine`) |

Host tooling used for validation: Go **1.26.0** windows/amd64 (`go.mod` `go 1.26.0`), Node **v22.12.0** / npm **10.9.0** (CI-aligned toolkit), MinGW-w64 GCC 14.2.0 for host CGO/race build, promtool **3.1.0**, amtool/alertmanager **0.28.0**, PostgreSQL 16.6/Redis 5.0.14.1 only for additional host test runs (Dockerized Postgres 16.16/Redis 7.4.12 used for deployment validation).

## 4. Deployment startup validation

Command:

```powershell
docker compose --env-file .env.validation -f docker-compose.validation.yml up -d --build
```

Actual startup order/result:
- `db`, `redis`, `mailpit`, `frontend`, `alert-sink` started and became healthy; `alertmanager` started after `alert-sink`; `api` waited for `db`/`redis`/`mailpit` healthy, started, ran migrations, became healthy; `caddy` waited for `api`/`frontend` healthy; `prometheus` started after `api` healthy/`alertmanager` started.
- All requested service containers reached `healthy`: `alert-sink`, `alertmanager`, `api`, `caddy`, `db`, `frontend`, `mailpit`, `prometheus`, `redis`.
- Initial Caddy start failed config validation because the first draft used an invalid `tls internal { on_demand off }` snippet; fixed to `tls internal` and Caddy became healthy. A host loopback port collision on `8081` (unrelated local service) was avoided by moving validation HTTP loopback port to `18081`. No application defect was implicated.
- API startup log: `api listening addr=:8080 environment=production`, Redis rate limiting/cache enabled, migrations completed.

### Endpoint, HTTPS, headers and reverse proxy checks

Using Python HTTPS client with local Caddy internal CA verification disabled (`ssl._create_unverified_context`) and direct HTTP checks:

| Check | Result |
|---|---|
| `GET https://localhost:8443/health/live` | **200** `{"data":{"status":"ok"}}` |
| `GET https://localhost:8443/health/ready` | **200** `{"data":{"status":"ready"}}` (DB ping healthy) |
| `GET https://localhost:8443/` frontend SPA | **200** `text/html`, `index.html` served, hashed asset `/assets/index-Cf6lC-Dk.js` 200 `application/javascript`, immutable cache header |
| `GET https://localhost:8443/manifest.webmanifest` | **200**, `Cache-Control: no-cache` |
| HTTP port `127.0.0.1:18081` | redirects to `https://localhost:8443` (permanent) — Caddy redirect verified through config/logs; host `localhost` port 18081 not conflicting |
| Security headers | Present on frontend and API responses: `Content-Security-Policy`, `Strict-Transport-Security`, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy`, `Permissions-Policy`, `Cross-Origin-Opener-Policy`, `Cross-Origin-Resource-Policy`, `X-Permitted-Cross-Domain-Policies`; `Server` stripped by Caddy |
| `/metrics` via public Caddy path | Not proxied to API; Caddy falls back to SPA index (no metrics leakage). Direct API `/metrics` requires local-only bearer token; Prometheus scrape with token succeeded; unauthenticated non-loopback metrics scrape denied by API auth (automated test coverage `TestMetricsAndTrace`) |
| Frontend loads Dockerized API via `/api/*` | Auth/register/login/customer requests through `https://localhost:8443/api/v1/...` succeeded |

### Authentication and tenant isolation live smoke

- Owner registration `POST /api/v1/auth/register` -> **201**; login -> **200**; `/api/v1/auth/me` -> **200**; unauthenticated `/auth/me` -> **401**.
- Customer creation -> **201** (`Validation Customer One`), listing -> **200**.
- Second tenant registration -> **201**; second owner reading tenant 1 customer -> **404**; second owner listing customers -> **200** with empty `data:[]` (tenant isolation).
- Session tokens only recorded in local evidence files; no secrets or session tokens appeared in container logs (scan of 1,152 container log lines for DB password, encryption key, metrics token, CRM webhook secret, session-cookie assignments -> **0 occurrences**).
- Live webhook smoke through Caddy: Razorpay unknown-order request with bogus signature -> **404 `unknown payment`**, no reconciliation added (count unchanged at 1); CRM email webhook missing/bad Basic auth -> **401 INVALID_SIGNATURE**; valid synthetic unmatched event -> **200**; replay with same `X-Webhook-Id` -> **200 `duplicate: true`**.

### Persistence / complete restart

- API container restart (`docker compose restart api`): returned **healthy**; DB rows before/after `2/2/2` unchanged; owner login **200**; original customer ID still readable; in-process workers resumed.
- Database restart (`docker compose restart db`): worker logs briefly recorded DB startup `SQLSTATE 57P03` errors while PostgreSQL was starting; API `/health/ready` recovers to **200** once DB is healthy; rows before/after `2/2/3/1` unchanged; login **200** and customer readable; no crash/data loss.
- Complete environment restart after backup/restore (`docker compose down` without `-v`, then `docker compose up -d`): all **8 named validation volumes** preserved; all **9 services** recreated and reached **healthy** (`ALL_HEALTHY_AFTER_RESTART=True`); restored PostgreSQL rows persisted `tenants/users/customers/payment_reconciliations/schema_migrations = 2/2/3/1/134`; login/customer read through Caddy passed (`LOGIN_AFTER_RESTART=200 customers_contains_original= True`); `/health/ready` 200; Mailpit persisted 3 captured messages (two customer-created emails + one synthetic seeded order notification, no duplicate customer sends; `notification_deliveries` 2 email rows both `sent` attempts=1); Redis AOF probe `validation:restart-probe` survived Redis restart (`preserved`).
- Full destructive DB backup/restore drill is detailed in `docs/LOCAL_BACKUP_RESTORE_REPORT.md` (backup SHA-256 verified; db container and dedicated volume removed; fresh empty DB recreated; `pg_restore` exit 0 in 4,217 ms; row counts and financial FKs matched; app started healthy against restored DB).

### Logs / observability startup

- API JSON logs captured persistently by Docker; worker activity observed (`notification outbox batch`, `notification delivery batch`, etc.; `sewio_worker_last_success_timestamp_seconds` series for workers visible in Prometheus).
- Prometheus logs: configuration loaded, rule manager started, scrape target `api:8080` **up**.
- No secret values or session cookie assignments found in container logs (see scan above). API warnings were limited to configured non-production warnings (Google SSO disabled; no errors during healthy operation).

## 5. Frontend validation (host, exact target commit)

Node 22.12.0 / npm 10.9.0 in `web/` of validation worktree (exact target `93ffb26` source):

| Command | Result |
|---|---|
| `npm ci` | **PASS** exit 0 (0 vulnerabilities reported) |
| `npm run build` | **PASS** exit 0 (`tsc -b && vite build`, built in 2.51s, built index assets) |
| `npm run check:pwa` | **PASS** — manifest/service worker/offline/icons OK |
| `npm run check:a11y` | **PASS** |
| `npm run check:states` | **PASS** |
| `npm run check:shortcuts` | **PASS** |
| `npm run check:i18n` | **PASS** |
| `npm run check:mobile` | **PASS** |
| `npm run check:storefront-a11y` | **PASS** |
| `npm run check:bundle` | **PASS** — entry `index-Cf6lC-Dk.js` 351.4 kB across 33 JS chunks |

Docker frontend image independently built the same `web/` source via `node:22-alpine` `npm ci && npm run build` and served it through Caddy; API proxy, headers and SPA fallback verified. No browser automation/visual UI run was performed (HTTP/static/asset checks only; documented limitation).

## 6. Full automated test suites

- `go vet ./...` (host, exact target `93ffb26`) -> **PASS** exit 0.
- `go test -race -count=1 -timeout 45m ./...` (host, Go 1.26.0, CGO=1, MinGW GCC 14.2.0, fresh PostgreSQL 16.6 DB `stitchos_val_race`, Redis 5.0.14.1) -> **PASS** exit 0; total **1,586,862 ms**; `internal/httpapi` **1,530.996s**; no `WARNING: DATA RACE`; log `val-host-race.log`.
- `go test ./... -count=1 -timeout 35m` (host, fresh PostgreSQL 16.6 `stitchos_val_test`):
  - **First run:** `go test ./... -count=1 -timeout 35m` exited **1** (739,132 ms) with `--- FAIL: TestGoogleSSOAuthorizationCodeFlow` (`api_test.go:566 code=""`, `api_test.go:569 token exchange did not include PKCE verifier`) while the host race suite was running in parallel. Isolated rerun of that test `-count=5` failed 1/5 and passed 4/5; the callback login itself succeeded each time. No DEF-RC-01/financial/validation-code failure was involved.
- **Rerun alone:** `go test ./... -count=1 -timeout 35m` -> **PASS** exit 0; total **431,345 ms**; `internal/httpapi` **429.580s**; log `val-host-full-rerun.log`. Full backend suite passes on rerun; the intermittent Google SSO test-harness behavior remains a documented non-blocking local test flake.
- Dockerized financial/email/CRM/payment/ratelimit tests: see `docs/LOCAL_FINANCIAL_INTEGRITY_REPORT.md`; repeated `TestDEFRC01... -count=3`, concurrency subtest `-count=50`, and existing remediation tests `-count=2` all executed in the Docker test service against Dockerized PostgreSQL.

## 7. Failures and limitations observed

- First host full non-race run failed one unrelated pre-existing test, `TestGoogleSSOAuthorizationCodeFlow` (`api_test.go:566 code=""`, `:569 token exchange did not include PKCE verifier`) while a parallel host race suite was running. Isolated rerun `-count=5` failed 1/5 and passed 4/5; the token exchange callback flow itself succeeded. This is a pre-existing intermittent test-harness/Google token-server behavior unrelated to `DEF-RC-01` or validation files; rerun status is recorded above.
- Caddy initial config typo and host loopback port `8081` collision were corrected in validation files only (no application code changed).
- Docker Desktop local VM data disk on `H:` was full; local Docker data relocated to `E:` as noted above. Old local Docker data remained untouched.
- There is no separate worker binary/container; workers run in-process in `api` as designed by `cmd/api/main.go`. Worker restart validation therefore means restarting the `api` container (and verifying workers resume); no independent worker scaling/failover was tested.
- No Razorpay test-mode credentials or Mailjet sandbox credentials were authorized/available; external provider verification is **NOT RUN** (external gate). Mocked provider/webhook verification is recorded separately.
- No browser automation/visual UI session was available.
- Local validation does not authorize production deployment; external staging, real provider sandbox, production backup/restore, secret management, and release approval remain separate gates.

## 8. Verdict

**CONDITIONAL PASS** for local Docker validation of commit `93ffb26aa287b1a1b086409d931da5d4a6347fa2`.

No blocking local Docker, database migration, financial integrity, backup/restore, or recovery defect remains. Conditions/limitations that keep this from an unconditional local pass:
1. The candidate Prometheus rule file has no dedicated Redis-outage alert rule, so that specific monitoring verification item could not be completed against candidate rules (Redis fallback behavior itself passed).
2. The Alertmanager-unavailable test did not have an actively firing alert during the outage to exercise failed dispatch logs (retry was verified separately via local sink HTTP 500 -> 200).
3. The first host full non-race test run hit an unrelated intermittent `TestGoogleSSOAuthorizationCodeFlow` harness flake before a clean full rerun passed.
4. External Razorpay test-mode, Mailjet sandbox, authorized external staging, and production backup/restore verification are **NOT RUN** external gates. A local validation pass/conditional pass does **not** authorize push, merge, or production deployment; explicit next-stage authorization is required.
