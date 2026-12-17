# Staging Validation Report

- Release-candidate source commit: `5fb77da521b0cb1b4f555a18752042999d7eeb91` (exact SHA; validated from `git archive` snapshot)
- Date: 2026-12-17
- Environment: **local ephemeral staging simulation** on an isolated Windows host (no external staging infrastructure existed/provisioned; no paid services, no production access)
- Status: Local staging-simulation smoke validation performed; **external authorized staging deployment and real provider sandbox validation remain OPEN/not performed.**

## 1. Infrastructure inspection and staging existence

Repository/environment inspection found:
- No staging endpoints, staging env files, staging credentials, or staging deployment configuration in the candidate repository (`docs/DEPLOYMENT.md` describes production VPS/Caddy/Cloudflare Pages only).
- No staging-related environment variables present in the shell environment.
- Available local infrastructure: Windows host, Docker Desktop (unavailable/degraded during validation; not used for final tests), host Go 1.26.0 toolchain, Node 22.12.0, local portable PostgreSQL 16.6, Redis, Caddy, Mailpit, Prometheus/Alertmanager tools downloaded/extracted solely for local validation. No existing authorized external staging was found.

Because no external staging exists, no paid infrastructure was provisioned and no external staging deployment was performed. The validation below used an **isolated local staging simulation** running the exact candidate build on `localhost` with synthetic accounts/test data, local Mailpit (no external email), no real payment credentials, and a local HTTP sink for Alertmanager. Any report item requiring an actual external staging host/provider sandbox is explicitly left OPEN in `docs/FINAL_PRODUCTION_APPROVAL_CHECKLIST.md`.

### Local staging topology and configuration (simulation)

| Component | Local simulation configuration |
|---|---|
| Staging API endpoint | `https://localhost:18443` via Caddy `/api/*` proxy; direct local API `http://127.0.0.1:18080` (and second instance `:18081` for shared-limiter test) |
| Staging frontend endpoint | `https://localhost:18443/` (Caddy 2.8.4 serving built `web/dist`, internal TLS, static security headers matching `web/public/_headers`) |
| Database | PostgreSQL 16.6 local isolated instance (`127.0.0.1:15441`, DB `stitchos_staging`); migrations auto-applied by candidate API startup |
| Redis | Redis 5.0.14.1 local Windows build (`127.0.0.1:16380`); note production target is Redis 7/managed Redis, see limitations |
| Reverse proxy / TLS | Caddy 2.8.4 local config (`rc-staging-Caddyfile`); API received `TRUSTED_PROXY_CIDRS=127.0.0.1/32`; root CA install failed (no keytool) but served TLS and curl `-k` verified headers/behavior |
| Worker processes | Candidate API binary starts all 17 workers in-process (notification engine/queue/delivery/buyer email/CRM/schedulers/alerts/webhooks); logs recorded `worker`/`correlation_id`; no external worker nodes |
| Prometheus / Alertmanager | No external Prometheus/Alertmanager; promtool/amtool + local Alertmanager/sink simulation recorded in `docs/ALERTING_VALIDATION_REPORT.md` |
| Razorpay configuration | No authorized Razorpay test-mode credentials were available; local platform provider configured with fake non-production values `rzp_test_staging_fake`/`staging-fake-secret`/`staging-webhook-secret` only to exercise webhook route/unknown-order behavior. **No live payment/order was created.** |
| Mailjet configuration | No Mailjet sandbox credentials available; local staging used SMTP to local Mailpit (`127.0.0.1:1025`, HTTP `:18025`) and synthetic Mailjet-compatible Basic-auth webhook requests. **No external Mailjet send/webhook delivery was performed.** |
| Required env names (values not disclosed) | `APP_ENV=production` (strict config checks, strong test encryption key, secure cookies), `PORT`, `DATABASE_URL`, `REDIS_URL`, `FRONTEND_URL`, `STOREFRONT_URL`, `CORS_ALLOWED_ORIGINS`, `COOKIE_SECURE`, `TRUSTED_PROXY_CIDRS`, `INTEGRATION_ENCRYPTION_KEY` (isolated test value), `METRICS_TOKEN`, `PLATFORM_ADMIN_EMAILS`, `UPLOAD_DIR`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_FROM`, `CRM_EMAIL_WEBHOOK_USER`, `CRM_EMAIL_WEBHOOK_SECRET`, `ALLOW_SIGNUP`, `CACHE_TTL_SECONDS`; names only, no production secrets accessed |

Candidate build used for local staging: Windows API binary from exact snapshot commit, SHA-256 `42CF8378269CF781A564702292CF99B2F650C21EBC274A938363F887E1210CA8` (Linux build SHA-256 `2E67CE8142C9274CB4BDD9C29FA530CEFBB5EE17312693DCE89716F9352DB7CF`). Frontend build `web/dist` from exact snapshot commit using Node 22.12.0/npm 10.9.0.

## 2. Local staging smoke checks (actual results)

All requests below were sent to the local staging simulation only; synthetic test accounts/data used. No real customer data, live payments, or external customer communications were triggered.

### 2.1 Authentication, RBAC, tenant isolation, logout/session

- `POST /api/v1/auth/register` for synthetic owner, second tenant owner, and platform-admin test accounts -> **201** each; owner/tenant IDs captured.
- Synthetic manager and sales memberships/roles added to isolated staging DB fixture (password hash copied from isolated test account for login) -> `POST /api/v1/auth/login` returned **200** for both (short-lived test sessions).
- Owner `GET /api/v1/settings/notifications` -> **200**; Manager `GET /api/v1/settings/notifications` -> **200**.
- Restricted Sales `GET /api/v1/settings/notifications` -> **403 FORBIDDEN**.
- Sales `PATCH /api/v1/notification-preferences` with personal preference (`event_group=order`, `in_app=true`, `email=false`, `digest=false`) -> **200**; Sales `GET /api/v1/notifications` personal inbox -> **200**.
- Non-platform-admin owner `GET /api/v1/platform/crm/leads` -> **403 "Platform administrator access is required."**; platform-admin synthetic account -> **200**.
- Owner `POST /api/v1/customers` -> **201** (customer id captured); other tenant owner `GET /api/v1/customers/{id}` -> **404 Resource not found**; other tenant owner `GET /api/v1/customers` -> **200 with empty `data:[]`** (tenant isolation).
- Candidate full backend suite verifies login/session refresh/revoke and logout (`POST /api/v1/auth/logout` -> 204; `/auth/me` -> 401 after logout). Live local staging used bearer sessions for smoke requests; frontend/API proxy health verified through Caddy as below.

### 2.2 Notifications (local SMTP capture)

- Creating `customer.created` outbox event via customer creation was processed by `notification_engine` (`notification outbox batch` log with correlation ID); in-app notifications created (3 then 4 rows) with no duplicate per recipient/event/entity.
- After setting owner personal preference `event_group=customer,email=true,in_app=true` and organization event settings `customer.created` channels `["email","in_app"]`, creating `Staging Customer Three` produced exactly one `notification_deliveries` row (`status=sent`), one `notification_delivery_attempts` row, zero duplicate `(notification_id,channel)` deliveries, and one captured message in local Mailpit from `no-reply@staging.test` to `owner@staging.test` with subject `Customer created - Staging Customer Three` and HTML/text body.
- Automated candidate tests cover queue/delivery retries, permanent/exhausted dead-letter handling, rate limits not consuming attempts, retention preservation of delivery history and legal-hold pause, customer queue/template/suppression, and no duplicate notification records; all passed in full backend suite (`go test ./... -count=1`). Local staging did not force a live SMTP outage dead-letter cycle; that remains covered by automated simulations, not by an external SMTP failure test.

### 2.3 CRM, coupons, tracking

- Platform-admin `POST /api/v1/platform/crm/leads` (synthetic `lead@staging.test`, company `Staging Lead Mills`) -> **201** lead with activities.
- Platform-admin `POST /api/v1/platform/crm/coupon-campaigns` (`shared`, `STAGE10`, 10% one-time, active, max 2 / per-customer 1) -> **201**; duplicate campaign create -> **422** validation.
- Public `POST /api/v1/public/crm/coupons/validate` with `stage10`/`starter` -> **200 valid** with server-calculated pricing.
- Public tracking endpoint `GET /api/v1/public/crm/track/open/<token>.gif` returned **200** with `image/gif` (unknown token safely returns pixel; no 500); rate-limit pressure test with same tracking token: **120 × 200 + 3 × 429** (token limiter enforced); Redis key with TTL observed (`58s` remaining).
- CRM email webhook (staging API instance configured with `CRM_EMAIL_WEBHOOK_USER`/`CRM_EMAIL_WEBHOOK_SECRET`):
  - Invalid Basic auth -> **401**; metrics recorded `sewio_crm_webhook_auth_failures_total{provider="mailjet",reason="invalid_basic_auth"} 1`.
  - Valid Basic auth synthetic `delivered` event with unknown provider message ID -> **200** `{"data":{"duplicates":0,"ignored":0,"processed":0,"received":true,"unmatched":1}}`.
  - Same `X-Webhook-Id` replay -> **200** `{"data":{"duplicate":true,...}}`; metrics `requests_total{provider="mailjet",result="ok"} 2`, `events_total{provider="mailjet",result="unmatched"} 1`.
  - Candidate API instance without webhook secret returned **503** for webhook (fail closed/unconfigured).
- Full matched Mailjet event lifecycle (delivered/bounce/unsubscribe/delayed out-of-order/duplicate event ID in different body) and unique-coupon binding/expiry are covered by passing automated integration tests in full suite; local staging did not receive an actual external Mailjet callback.

### 2.4 Coupons/payments and Razorpay test-mode

- Capability/limitations: **No authorized Razorpay test-mode keys/account or real staging provider access were available.** No real payment/refund/order was triggered. Platform provider was configured in isolated staging DB with synthetic test values only; `POST /api/v1/webhooks/payments/razorpay` with unknown order returned **404 unknown payment** with no mutation (observed for both wrong-signature and signed unknown-order synthetic requests; known-order signature verification and full provider lifecycle are covered by passing automated mocked/adversarial tests, not by a real Razorpay sandbox lifecycle).
- The full automated financial matrix against fresh PostgreSQL 16 (late payment, expired/reapply, duplicate/concurrent paid webhooks, concurrent checkout creation, failed/cancelled/expired, provider error/timeout, provider order after state change, reused coupon applied_at, expiry/webhook races, unknown/wrong checkout, reconciliation retry) passed; see `docs/FINANCIAL_INTEGRITY_TEST_REPORT.md` and `docs/CI_RACE_TEST_REPORT.md`.
- **Outstanding gate:** actual Razorpay test-mode staging lifecycle (create test order/payment, test webhook delivery from Razorpay, signature verification, failed/late-payment/reconciliation in authorized staging) is **NOT RUN** and remains unchecked in the approval checklist.

### 2.5 Frontend / proxy / security headers

- Local Caddy serving built `web/dist` over HTTPS returned **200** for `/` with `Content-Security-Policy`, `Strict-Transport-Security`, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy`, `Permissions-Policy`, `Cross-Origin-Opener-Policy`, `Cross-Origin-Resource-Policy`, `X-Permitted-Cross-Domain-Policies` matching `web/public/_headers`.
- `/health/ready` through Caddy proxy -> **200 `{"data":{"status":"ready"}}`**; `/api/v1/public/plans` through Caddy -> **200** with plans/entitlements JSON. API responses also carried correlation/trace headers and security headers.
- Frontend `npm ci`, `npm run build`, and all 8 checks (`check:pwa`, `check:a11y`, `check:states`, `check:shortcuts`, `check:i18n`, `check:mobile`, `check:storefront-a11y`, `check:bundle`) passed on Node 22.12.0/npm 10.9.0 (and initially on host Node 24.7.0/npm 11.5.1).
- **Limitations:** no browser automation/real browser console session was available in this environment; static bundle checks, build, served index/headers, and API proxy/login flows were verified via HTTP/tooling, but full visual/mobile/manual console walkthrough of CRM Engagement/Coupon/Notification/Customer screens was not performed. This is a staging/manual UI verification gap.

### 2.6 Redis verification (local real Redis protocol tests)

| Test | Procedure | Actual result |
|---|---|---|
| Redis healthy | `redis-cli ping`, API startup log | `PONG`; API logged `redis rate limiting enabled` and `redis response cache enabled` |
| Redis unavailable at startup | API4 with `REDIS_URL=redis://127.0.0.1:16399/0` (dead port) | API started `production` mode; logged `redis rate limiter unavailable; using in-process limiter` and `redis cache unavailable; using in-process cache`; `/health/ready` **200**; login request **401** (no 5xx); no secret values in log |
| Redis becomes unavailable after startup | API3 with dedicated Redis `16382`; verified healthy request/keys, then stopped Redis process, sent 10 login requests | All 10 responses **401** (fallback served; no 5xx); `sewio_ratelimit_fallback_total{limiter="auth"} 20`; bounded memory keys gauge `2`; only **one** `redis rate limiter unavailable; using local fallback` warning across 10 failed Redis calls (log dedupe) |
| Redis reconnects | Restarted Redis on `16382`; sent login request | Request served via Redis again; fallback counter stayed at 20 (not incremented); Redis key present again after request |
| Multiple API instances shared limits | Two API instances (`:18080`,`:18081`) same Redis DB; flush staging Redis DB; 21 alternating login POSTs | **20 × 401 then 1 × 429** alternating across instances (global shared Redis limiter verified; 2 Redis rate-limit keys present) |
| Tracking token/IP pressure | 123 requests same tracking token on `:18080` | **120 × 200, 3 × 429**, GIF content-type, Redis key TTL observed |
| LRU eviction / expiration / capacity / warning dedupe | Automated `internal/ratelimit` tests with fake clock, cap=2, huge keys, concurrent access, Redis outage warning capture | All passed (`go test ./internal/ratelimit -race -count=1` passed; non-race `-count=20` passed; keys capped, expiry removed, capacity eviction metric, log dedupe with suppressed count) |

Limitation: local Redis was Windows Redis 5.0.14.1, not production Redis 7/managed Redis; protocol/distributed-limit behavior verified, but production Redis 7 topology, eviction policy, persistence and auth/TLS must be validated in authorized staging. Redis outage mode is per-process bounded fallback (not globally coordinated) and this limitation remains documented.

## 3. Staging provisioning plan (requires approval before paid/external infrastructure)

If an external authorized staging environment is desired, proposed plan (no paid service created):
1. Provision isolated staging PostgreSQL 16 (managed or dedicated VPS instance, separate credentials/network from production) and isolated Redis 7 with persistence/TLS/auth.
2. Provision staging API host/container with exact candidate commit, systemd/Docker service, `APP_ENV=production`-equivalent staging config (`COOKIE_SECURE=true`, strong `INTEGRATION_ENCRYPTION_KEY`, `TRUSTED_PROXY_CIDRS`, `METRICS_TOKEN`), reverse proxy/Caddy TLS, isolated upload storage.
3. Staging frontend hosting (Cloudflare Pages preview branch or static server/Caddy) with API proxy pointing only to staging API.
4. Dedicated staging DNS names/TLS certificates and firewall restricted to operator IPs; no production database/Redis/payment/email credentials.
5. Authorized Razorpay **test-mode** account/keys/webhook endpoint and Mailjet **sandbox** account/from domain/webhook endpoint, supplied via staging secret manager.
6. Prometheus/Alertmanager staging instance with scrape target staging API, candidate rule file, Alertmanager staging routing to approved test receiver; `promtool`/`amtool` and synthetic delivery tests.
7. Staging backup schedule/snapshot storage and operator-approved retention; synthetic/test data only.
8. Approval needed before creating any paid resources or external DNS/provider configuration; until approved, all external staging gates remain unchecked.

## 4. Outstanding staging actions / limitations

- External staging deployment not performed (no existing authorized staging; paid infrastructure not provisioned without approval).
- Razorpay test-mode real lifecycle NOT RUN; Mailjet sandbox external webhook/send verification NOT RUN.
- Browser/manual UI walkthrough/browser console/mobile screenshots NOT RUN (static/build/proxy/headers checked).
- Local Redis was Redis 5.0.14.1, not production Redis 7; local Mailpit capture is not Mailjet.
- Local staging used isolated synthetic data and fake provider test values; no production secrets/data touched.
- Migration `0132` preflight and fresh/baseline/Phase1-3 migration drills were **NOT RUN** on the frozen candidate in this pass: validation stopped after discovering blocking financial idempotency defect `DEF-RC-01`, and no authorized external staging database exists. They must be run on authorized staging/after corrective commit; see `docs/FINAL_PRODUCTION_APPROVAL_CHECKLIST.md`.
