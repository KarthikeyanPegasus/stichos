# Phase 2 — CRM Engagement, Coupons & Provider Delivery Report

Scope: CRM engagement tracking, signup attribution, coupon campaigns and provider webhook/delivery state hardening on top of Phase 1 (`6fcbb74`). Migration: `0128_crm_engagement_coupons.sql` (additive, ordering-compatible with already-applied `0129` and `0130`). No production deployment, migration execution, provider configuration, push or merge was performed.

## 1. Implemented

- CRM engagement/coupon module ported intact from the reviewed working tree onto `stabilization/phase2-3`.
- Delivery state machine separated from send API acceptance:
  - New log rows start `queued`; worker marks `sending`, failed sends `failed`, and provider API acceptance only `accepted` (never `delivered`).
  - `delivered` is set only by a provider-confirmed `delivered` webhook event and records `delivered_at`.
  - Legacy rows are backfilled in `0128`: pre-existing `sent` -> `accepted` (not delivered), `failed` -> `failed`, `sending` -> `sending`, otherwise `queued`.
  - `delivery_status` check includes `queued`/`sending`/`accepted`/`delivered`/`deferred`/`bounced`/`complained`/`failed`.
- Webhook idempotency and out-of-order safety (`crm_tracking_handlers.go`):
  - Request-level replay protection remains keyed by `X-Webhook-Id` or `provider:sha256(raw body)` in `crm_webhook_receipts`.
  - Added per-event deduplication via unique index `crm_email_events(email_log_id, event_type, provider_event_id) WHERE provider_event_id <> ''`; a repeated provider event in a different request body is counted under `duplicates` without mutating delivery state, activities or counters.
  - Mailjet direct Basic auth (`CRM_EMAIL_WEBHOOK_USER`/`CRM_EMAIL_WEBHOOK_SECRET`) and optional `X-Sewio-Signature` gateway HMAC retained; missing/invalid credentials 401, unset secret 503, stale timestamp 401.
  - Mailjet `hard_bounce`, `error`, `MessageUUID`, and `unsub` handling retained; `unsub` sets log `unsubscribed`, suppresses/opts out lead and stops active recipients.
  - `sent` webhook events are ignored (acceptance was already recorded; not a delivery confirmation).
  - Late/out-of-order `deferred` or `bounce` callbacks never regress `delivered`/`complained` delivery state; `complained` dominates; bounce details/suppression/timeline still recorded without corrupting delivered history.
- Campaign worker distinguishes terminal/stopped log statuses (`bounced`, `unsubscribed`, `suppressed`, `skipped`) and retries only `failed`/`queued` logs within max attempts.
- Migration/compatibility:
  - `0128` applies cleanly after `0129` and `0130` on a database where both are already recorded in `schema_migrations`.
  - Tested production-like drill: all migrations except `0128` applied (including `0129` and `0130`), seeded tenant plus legacy `sent` and `failed` email logs, then ran the real embedded runner. `0128` applied once; tenant preserved; legacy `sent` backfilled to `accepted` and `failed` to `failed`; CRM tables/indexes created.
- Documentation updated (`docs/CRM_ENGAGEMENT_COUPONS.md`, `docs/CRM_MODULE.md`, `docs/openapi.yaml`): delivery semantics, per-event dedupe, backfill default, Mailjet limitation, endpoints/UI.

## 2. Provider-confirmed delivery limitation (explicit)

Mailjet's documented webhook events are `open`, `click`, `bounce`, `spam`, `blocked`, `unsub` and `sent`; there is **no `delivered` event**. Mailjet `messagehistory` event types and `messageinformation`/message metadata also do not expose a delivered confirmation distinct from acceptance. Mailjet `sent` is relay acceptance only.

Therefore:
- With Mailjet, logs remain `accepted` until a later bounce/complaint/open/click or provider signal; the system does not fabricate `delivered`.
- `delivered` + `delivered_at` and delivered-based analytics/automation are only populated when a provider (or signing gateway translating a provider-confirmed delivery event) posts a `delivered` event. Supporting delivered confirmation for Mailjet specifically would require a separate provider API poller or a provider that emits delivery receipts; this is not implemented in Phase 2.

Other residual limitations remain as documented in `CRM_ENGAGEMENT_COUPONS.md` (recurring coupon discounts not applied on renewal billing; attribution/automation scope; etc.).

## 3. Verification (all local)

- Fresh PostgreSQL 16 container (`127.0.0.1:15432`), fresh schema.
- `go test ./... -count=1`: **all packages pass** (`internal/httpapi` full suite 302.316s; `internal/crm`, `internal/database`, `internal/notifications`, `internal/notify`, etc. pass).
- `go vet ./...`: pass (no findings).
- Targeted Phase 2/CRM/notification/retention/OpenAPI tests: all pass:
  - `TestCRMPhase2DeliveryStateMachineAndWebhookEventIdempotency` (new): accepted-not-delivered after send; delivered event sets delivered/delivered_at; duplicate event ID across different bodies leaves event/activity counts at 1; late deferred/bounce cannot regress delivered; Mailjet `sent` ignored; accepted -> deferred -> delivered progression; duplicate open event does not inflate opens.
  - `TestCRMPhase2SendFailureDeliveryState` (new): SMTP send failure records `failed`/`failed`.
  - Existing `TestCRMWebhookMailjetBasicAuthBounceUnsubAndReplay`, `TestCRMEmailEngagementTrackingAndWebhook`, `TestCRMCouponsSignupAttributionAndCampaignAnalytics`, `TestCRMCouponAssignmentFailurePreventsSend`, `TestOpenAPIDrift`, `TestOrganizationNotificationAdministrationRequiresManagePermission`, `TestRetentionPreservesDeliveryHistoryAndCleansOnlyOldCRMAuditRows`: pass.
- Migration ordering/backfill drill: pass (see section 1).
- Frontend: `npm run build` pass; all 8 checks pass (`check:pwa`, `check:a11y`, `check:states`, `check:shortcuts`, `check:i18n`, `check:mobile`, `check:storefront-a11y`, `check:bundle`).

## 4. Commit / deployment status

- Phase 2 committed separately on `stabilization/phase2-3`.
- Not pushed, merged, deployed, or migrated in production; no provider/env changes made.
- Phase 3 started only after Phase 2 acceptance tests passed (see Phase 3/final report).
