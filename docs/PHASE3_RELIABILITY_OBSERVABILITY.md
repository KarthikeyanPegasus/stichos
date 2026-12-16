# Phase 3 — Delivery Reliability, Unified Sending Limits & Observability Report

Scope: Phase 3 reliability/observability work on top of Phase 1 (`6fcbb74`) and Phase 2 (`f062f28`, report `36723da`). Migration: `0131_delivery_reliability_observability.sql`. No push, merge, production migration, binary/frontend deployment, provider reconfiguration or production env change was performed.

## 1. Implemented

### 1.1 Unified email sending limits
- New `internal/sendlimit` package and DB table `notification_send_windows` (one atomic row per DB minute window) enforce `notification_global_settings.delivery.rate_limit_per_minute` (default 60) across every email-producing worker:
  - customer notification queue (`notifications.QueueWorker`),
  - staff notification deliveries (`notify.DeliveryWorker`),
  - buyer transactional email (`notify.BuyerEmailWorker`),
  - CRM campaign emails, CRM reminder emails and CRM internal notifications (`crm.Worker`).
- The pre-existing customer-queue-only per-minute count was replaced by this shared limiter.
- Rate-limited jobs do not fail or consume a retry attempt: they are rescheduled to the next minute (`attempts` decremented back), preserve idempotency/no-duplicate-send behavior, and increment `sewio_send_limit_rejections_total{worker}`.

### 1.2 CRM internal notification retry/dead-letter
- Migration `0131` adds `attempts`, `max_attempts`, `next_attempt_at`, `locked_at`, `provider`, `provider_message_id`, `dead_letter_at`, `updated_at` to `crm_internal_notifications` and extends status check with `processing`/`dead_letter`.
- `ProcessInternalNotificationsOnce` now claims due rows with `FOR UPDATE SKIP LOCKED`, records attempts, retries transient/provider failures with policy exponential backoff (`notification_global_settings.delivery`), dead-letters permanent failures and exhausted attempts (`dead_letter_at` set), and records provider IDs on success.
- Retention cleanup includes `dead_letter` rows; list API remains compatible.

### 1.3 Pending coupon redemption expiry & quota release
- New configurable `crm_settings.coupon_pending_redemption_ttl_minutes` (default 1440; validated 1-525600 minutes in CRM Settings API/UI).
- `crm.Worker.ProcessCouponExpiryOnce` runs in the CRM worker cycle, locks abandoned `applied`/`pending` redemptions older than TTL, marks them `expired` with metadata, and atomically decrements `crm_coupons.redemption_count` (idempotent; never negative).
- Paid/completed redemptions are never selected. **Corrected by remediation `remediation/phases-1-3`:** expiry also closes the associated pending checkout (`expired`, reason `coupon_reservation_expired`) and expires pending provider attempts; a late successful payment for an expired/obsolete checkout is never activated and never consumes coupon quota. It transitions the checkout/attempt to `reconciliation_required` and records an open `payment_reconciliations` row for operator refund/reconciliation, leaving invoices/subscription/counters unchanged. See `docs/PHASE_REMEDIATION_REPORT.md` and `docs/FINANCIAL_INTEGRITY_TEST_REPORT.md`.

### 1.4 Public tracking rate limits
- Dedicated per-IP (default 600/min) and per-token (default 120/min) limiters protect `GET /api/v1/public/crm/track/open/{token}` and `GET /api/v1/public/crm/track/click/{token}`.
- Uses Redis-backed limiters when `REDIS_URL` is configured (memory fallback otherwise), is independent of auth limits, returns 429 on rejection, and increments `sewio_tracking_rate_limited_total{scope}`.

### 1.5 Prometheus metrics and alerts
- `observability.Metrics` now shares a process-wide `Default` registry between the HTTP API and background workers, with labelled counters/gauges and request histograms.
- Added metrics:
  - `sewio_notification_queue_depth{channel,status}` (gauge)
  - `sewio_notification_delivery_depth{channel,status}` (gauge)
  - `sewio_notification_queue_attempts_total{channel,status,error_code}`
  - `sewio_notification_deliveries_total{channel,provider,status,error_code}`
  - `sewio_buyer_emails_total{status}`
  - `sewio_crm_internal_notifications_total{status,error_code}`
  - `sewio_send_limit_rejections_total{worker}`
  - `sewio_tracking_rate_limited_total{scope}`
  - `sewio_crm_webhook_auth_failures_total{provider,reason}`
  - `sewio_crm_webhook_processing_failures_total{provider}`
  - `sewio_crm_webhook_events_total{provider,result}`
  - `sewio_crm_webhook_requests_total{provider,result}`
  - `sewio_crm_coupon_redemptions_expired_total`
  - `sewio_worker_runs_total{worker,status}`, `sewio_worker_last_success_timestamp_seconds{worker}`
- Labels are bounded (no tenant/user/email identifiers). **Corrected by remediation:** CRM webhook `provider` labels are normalized to a strict allowlist (`mailjet`, `email`, `gateway`, `unknown`) before use in every metric/log field; unauthenticated provider strings cannot create new series. See `docs/SECURITY_REMEDIATION_REPORT.md`.
- `ops/prometheus/sewio-alerts.yml` provides alert rules for queue backlog, dead letters, staff delivery failure rate, CRM webhook auth/processing failures, send-limit saturation, stale workers and tracking abuse; YAML validated. **Corrected by remediation:** added explicit absent-series per-worker liveness rules with interval-aware `for` windows/startup grace, CRM internal-notification dead-letter alert, per-error worker alert, and `ops/alertmanager/alertmanager.yml` placeholder routing template. `promtool`/`amtool` were not available locally; only YAML syntax/schema validation and alert simulations were performed. See `docs/OBSERVABILITY_READINESS_REPORT.md`.

### 1.6 Worker correlation IDs
- `observability.WorkerContext` / `WorkerLogger` / `RecordWorkerRun` provide cycle/job correlation IDs and worker liveness metrics.
- Correlation IDs are generated/preserved in notification engine/queue, delivery, buyer email, CRM (including internal notifications/campaign sends/expiry), scheduler workers, alerts and webhooks; structured logs include `worker` and `correlation_id`. HTTP correlation middleware now also propagates IDs through the shared observability context.

### 1.7 Recurring coupon discounts remain disabled
- Campaign create/update rejects `discount_duration=recurring` with `RECURRING_NOT_SUPPORTED`.
- Coupon validation also fails closed if a legacy recurring row exists; UI offers only one-time duration with explanatory text.
- Recurring billing integration and renewal-invoice tests are still prerequisites before re-enabling.

## 2. Cross-system scenarios A–E (automated)

All in `server/internal/httpapi/crm_phase3_test.go`:

- **Scenario A** — `TestCRMPhase3ScenarioA_LifecycleRetryWebhookAndInternalNotification`: CRM campaign transient send failure -> retry -> provider acceptance (`accepted`, not delivered) -> authenticated webhook provider-confirmed `delivered` -> open pixel -> demo click -> internal rep notification transient failure -> retry -> sent.
- **Scenario B** — `TestCRMPhase3ScenarioB_UnifiedSendingLimit`: one shared per-minute slot across CRM campaign, CRM internal notification, customer queue, staff delivery and buyer email workers; excess jobs defer to next minute without attempt loss or duplicate sends.
- **Scenario C** — `TestCRMPhase3ScenarioC_WebhookSecurityIdempotencyAndMetrics`: bad Basic auth rejected, valid delivered event processed, same event ID in a different body deduped, delayed bounce cannot regress delivered, webhook metrics exposed at `/metrics`.
- **Scenario D** — `TestCRMPhase3ScenarioD_CouponPendingExpiryReleasesQuota`: max-redemption coupon exhausted by abandoned application -> expiry releases quota -> another customer applies -> expired row/count idempotent -> paid redemption survives later expiry.
- **Scenario E** — `TestCRMPhase3ScenarioE_TrackingRateLimitMetricsAndWorkerCorrelation`: tracking open pixel per-IP and per-token limits return 429, limit metrics exposed, queue worker JSON logs carry `correlation_id`/worker fields, queue depth/attempt metrics exposed.
- Additional feature tests: `TestCRMPhase3RecurringCouponDisabled`, `TestCRMPhase3InternalNotificationRetryAndDeadLetter`.

## 3. Verification (all local)

- Fresh PostgreSQL 16 container (`127.0.0.1:15432`).
- `go test ./... -count=1`: **all packages pass** (`internal/httpapi` full suite 317.870s; `internal/crm`, `internal/database`, `internal/notifications`, `internal/notify`, `internal/observability`, `internal/sendlimit`, etc.).
- `go vet ./...`: pass.
- Targeted Phase 3 tests: all pass (see section 2).
- Phase 2/CRM/notification/retention/OpenAPI regression tests: all pass.
- Frontend: `npm run build` pass; all 8 checks pass (`check:pwa`, `check:a11y`, `check:states`, `check:shortcuts`, `check:i18n`, `check:mobile`, `check:storefront-a11y`, `check:bundle`).
- Migration drill: all migrations through `0130` applied (including Phase 2 `0128` and Phase 1 `0130`), seeded legacy CRM internal notification and pending redemption, then `0131` applied through the embedded runner. Legacy rows preserved; new columns/defaults and status constraint present; TTL setting seeded `1440`; `notification_send_windows` created.
- `ops/prometheus/sewio-alerts.yml` parsed successfully.

## 4. Deployment / approval status

- Phase 3 committed separately on `stabilization/phase2-3`; not pushed, merged, deployed or production-migrated.
- No provider/env changes required; optional existing `REDIS_URL` enables distributed tracking limiters.
- Production deployment remains gated by explicit approval (see `docs/FINAL_PRODUCTION_READINESS_REPORT.md`).
