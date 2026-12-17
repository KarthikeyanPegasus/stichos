# Phase 1–3 Remediation Report

Date: 2026-12-16
Local remediation branch: `remediation/phases-1-3`
Base audited branch/commit: `stabilization/phase2-3` @ `7a6b163`
Remediation code commits: `8e082c76b93e2e5906ca8d7dd926347fd1f14f37` (initial remediation) and `a84b7183cf1d7d7501a1bb288dd4cbb77c3ef760` (independent re-audit fixes; docs reports follow on the same local branch)
Production branch `main` / `origin/main` remains at `e47cf35`; the isolated remediation worktree is `C:\Users\User\AppData\Local\Temp\opencode\sewio-p23`.

**No push, merge, production migration, production deploy, provider reconfiguration, real payment/coupon use, or secret access was performed.** The dirty `main` worktree at `H:\Projects\stichos` was not modified.

## 1. Scope and policy decisions

This remediation addresses every blocking finding from the Phases 1–3 NO-GO audit. The key policy change is late/obsolete payment handling:

- Expiring an abandoned coupon reservation expires its pending checkout and pending provider attempts in the same transaction.
- A paid event for a checkout that is no longer payable (expired, failed, cancelled, superseded, or already reconciliation-required) is **never silently activated**. It is recorded deterministically as `reconciliation_required` with an open `payment_reconciliations` row and audit events, leaving coupon quota, invoices, and newer subscriptions untouched. Operators reconcile/refund the provider payment.
- When one checkout activates, other pending checkouts for the tenant are superseded/cancelled and their reservations released. A previously paid superseded checkout is moved to reconciliation rather than creating a second invoice/activation.
- Failed/cancelled/expired provider events or provider configuration/order/timeout failures close pending checkouts, cancel pending attempts, release coupon reservations, and — where a remote order may exist — create an open `provider_order_unresolved` reconciliation record without assuming remote creation succeeded.
- Duplicate paid callbacks are idempotent; the `0132` unique partial index enforces at most one subscription invoice per checkout. Completed financial rows are preserved.

## 2. Blocking findings and remediation

| Finding | Remediation | Key files |
|---|---|---|
| Late payment after expiry / same-customer reapply allowed two paid checkouts, exceeded max coupons, duplicated invoices and overwrote subscription | Transactional tenant lifecycle advisory lock + row locking; strict coupon reservation validation/release; supersede other pending checkouts; obsolete paid checkout becomes reconciliation-only; duplicate paid idempotent; one invoice per checkout | `server/internal/httpapi/subscription_lifecycle_remediation.go`, `subscription_checkout_handlers.go`, `subscription_razorpay_handlers.go`, `integration_actions_handlers.go` |
| Failed webhook left attempt/checkout pending and held coupon quota | Explicit `failed`/`cancelled`/`expired`/`paid`/`superseded`/`reconciliation_required` transitions; failed/cancelled/expired event closes pending checkout, cancels pending attempts, releases reservation and writes audit; delayed failure on paid/reconciled attempt cannot regress it; wrong/unknown checkout events fail without mutation | Same files, `server/internal/crm/coupon_expiry.go` |
| Provider config/order/timeout failures left orphan pending reservations | Compensation helper closes pending checkout/attempts, releases coupon reservation; order error/timeout and pending-checkout persistence failures create open `provider_order_unresolved` reconciliation with receipt checkout ID (timeout marked); if checkout state changed concurrently after provider order creation, a committed `provider_order_created_checkout_not_pending` reconciliation preserves the order reference | `subscription_checkout_handlers.go`, `subscription_razorpay_handlers.go`, `subscription_lifecycle_remediation.go` |
| Forward migration needed for explicit states/reconciliation/invoice uniqueness | Added forward-only `0132_financial_lifecycle_remediation.sql`: extends checkout status check/type, adds `updated_at`/`status_reason`, unique `subscription_invoices_checkout_uq`, creates `payment_reconciliations` with idempotency key/indexes/trigger. Historical `0128`/`0130`/`0131` untouched | `server/internal/database/migrations/0132_financial_lifecycle_remediation.sql` |
| Pre-auth webhook `provider` metric label unbounded | Strict provider allowlist normalization (`mailjet`, `email`, `gateway`, `unknown`) before all CRM webhook metric/log labels; unauthenticated arbitrary/oversized values produce bounded series | `server/internal/httpapi/crm_tracking_handlers.go`, `crm_security_remediation_test.go` |
| Unbounded in-memory rate limiter / fallback log flood | Bounded LRU memory limiter (default 10,000 keys, SHA-256 key hashing, expiry pruning, capacity eviction, mutex-safe), bounded-label metrics, gauges; Redis fallback uses bounded memory limiter and rate-limited fallback warnings (1/min with suppressed count); stable limiter names `auth`, `tracking_ip`, `tracking_token` | `server/internal/ratelimit/ratelimit.go`, `ratelimit_test.go`, `cmd/api/main.go`, `internal/httpapi/api.go` |
| Marketing/observability gaps: worker liveness, dead-letter alerts, no Alertmanager template | Instrumented `partner_commission` and `usage_meter` with `WorkerContext`/`RecordWorkerRun`/correlated error logs; added CRM internal-notification dead-letter and worker-error alerts; added explicit per-worker absent-series liveness rules with interval-aware `for` thresholds/startup grace; added placeholder-only Alertmanager routing/inhibition template + README | `server/internal/scheduler/partner_commission.go`, `usage_meter.go`, `ops/prometheus/sewio-alerts.yml`, `ops/alertmanager/` |
| Unique coupon blank-email fail-open binding | Fail-closed unique coupon identity using immutable `assigned_to_email` snapshot; missing/mismatched input fails; mutable lead email never rebinds; blank snapshot requires explicit lead→tenant conversion link | `server/internal/httpapi/crm_coupon_helpers.go`, `crm_unique_coupon_remediation_test.go`, `crm_engagement_test.go` |
| Documentation claims contradicted remediation policy / incomplete verification claims | Updated `docs/PHASE3_RELIABILITY_OBSERVABILITY.md`, `docs/CRM_ENGAGEMENT_COUPONS.md`, `docs/FINAL_PRODUCTION_READINESS_REPORT.md`; added this report and the financial/security/observability reports; explicitly label unvalidated tool/real-delivery items | `docs/` |

## 3. Migration and data-preservation summary

- New migration: `0132_financial_lifecycle_remediation.sql` (sha256 `1D6218E6E7FC0C4607D4E3875ABED5E6B7ECFCB8E2F868CACC8E69EF4BAD16E5`).
- Existing migrations unchanged relative to `7a6b163`:
  - `0128_crm_engagement_coupons.sql` sha256 `B031E75C76D0C5F2C7AB698C20E60D4CCBF26035D7064E1B1D4FAD983E05F311`
  - `0130_notification_admin_permissions.sql` sha256 `E0E3E5E6F7F2214D1226EA34AD15DADD97051447A311B8FDEAB1B3F6295D096B`
  - `0131_delivery_reliability_observability.sql` sha256 `3C65FE0FF95DC25DBBF62CDF4A5AC3792558E39DF8AE574716ABC2684132D4C2`
- Fresh PostgreSQL 16 migration drills passed for both production release order (`0129` baseline → `0130` → `0128` → `0131`) and branch filename order (`0128` → `0130` → `0131`). After seeding financial rows (paid/pending checkouts, attempts, paid invoice) and applying `0132`: row counts and status hashes were unchanged, `updated_at`/`status_reason` present, unique index present, new `reconciliation_required` status accepted, and a second invoice for the same checkout was rejected by `subscription_invoices_checkout_uq`.
- No duplicate-checkout-invoice rows existed in the drill; if any exist in a real database, `0132`'s unique index will fail until an operator reconciles them (intentional fail-safe noted in the migration comment). Production backup/restore and migration remain gated.

## 4. Verification summary

All verification was local only, PostgreSQL 16 container `sewio-remediation-pg` (`127.0.0.1:15433`), test database `stitchos_test`.

| Check | Result |
|---|---|
| `go test ./... -count=1` (full backend, initial `8e082c7`) | **PASS** - all packages; `internal/httpapi` 383.064s |
| `go test ./... -count=1` (final follow-up `a84b718`) | **PASS** (all packages; `internal/httpapi` 366.914s) |
| `go vet ./...` | **PASS** (no findings) |
| Targeted remediation financial late-payment A–J + failed lifecycle 1–11 + unique coupon identity + security tests | **PASS** (also included in full suite) |
| `go test ./internal/ratelimit -count=20` | **PASS** (bounded memory/cardinality/expiry/eviction/log-dedupe concurrency stress) |
| `go test -race` attempts | **NOT RUNNABLE in this environment**: `CGO_ENABLED=0` and available clang rejects `-mthreads` / lacks usable Windows cgo toolchain. Concurrency tests were run non-race (`-count=20`/concurrent scenario tests). |
| Frontend `npm run build` + 8 checks (`check:pwa`, `check:a11y`, `check:states`, `check:shortcuts`, `check:i18n`, `check:mobile`, `check:storefront-a11y`, `check:bundle`) | **PASS** (build exit 0, all checks exit 0) |
| Prometheus/Alertmanager YAML syntax/schema parse | **PASS** (Go yaml.v3: 2 groups, 30 rules; Alertmanager 2 receivers, 1 inhibit rule). `promtool` and `amtool` are **not installed**; Prometheus/Alertmanager semantic validation and real notification delivery were **not** performed. |
| Migration drills baseline→0129 and Phase 1–3 schema with financial rows | **PASS** (see section 3) |
| Documentation corrections and residual classification | **DONE** (see section 5 and final report) |

An independent read-only adversarial re-audit was performed against commit `8e082c7`; it found and the follow-up commit `a84b718` fixed two edge-case defects (see section 6 and the final report).

## 5. Residual items classification

**Blocking findings in remediation scope:** resolved and covered by automated tests (financial lifecycle, failed/provider compensation, metric label cardinality, bounded limiter fallback, alerting/liveness gaps, unique coupon blank-email fail-open, migration safety, documentation corrections).

**Explicit residual limitations / conditions (not hidden):**
1. **Mailjet delivered confirmation limitation (P1-2, open)**: Mailjet has no distinct delivered webhook/event; `delivered` states only come from providers/gateways emitting confirmed delivery events. A Mailjet API poller or alternate provider is out of scope.
2. **Recurring coupon renewal billing (P1-4, intentionally disabled)**: recurring campaigns rejected with `RECURRING_NOT_SUPPORTED`; renewal-invoice integration/tests remain prerequisites.
3. **Distributed rate limiting without Redis**: memory fallback is now bounded per process (10k keys, hashed, LRU/expiry eviction) but not globally coordinated across instances; configure `REDIS_URL` for production distributed limits. Redis fallback warning is deduped to one/minute.
4. **Alertmanager production receiver configuration is a placeholder template**: `.invalid` endpoints must be replaced/injected with secrets, and `promtool`/`amtool` + staging delivery/routing tests must be run by operators before relying on paging. Local tool absence is explicitly reported.
5. **Race detector toolchain unavailable locally**: non-race concurrency/stress tests passed; run `go test -race ./...` in CI/with a working C toolchain before production rollout.
6. **Other pre-existing audit items outside this remediation**: legacy scheduler/dunning direct notification inserts, customer self-service unsubscribe/preferences, inbound reply ingestion, customer SMS/WhatsApp/Push delivery, full HTML sanitizer, RLS defense-in-depth, no automatic down migrations (forward-fix/backup restore), and the migration 0132 precheck for duplicate checkout invoices. See `docs/FINAL_PRODUCTION_READINESS_REPORT.md`.
7. **No production deployment/migration/secret/provider change**; production rollout remains blocked pending explicit written approval and the gate checklist in the final report.

## 6. Independent adversarial re-audit

Independent read-only re-audit against remediation commit `8e082c7` (separate session, fresh PostgreSQL 16, adversarial reproductions) found items 1, 3, 4, 5, 6, 7 and 8 PASS, item 2 PARTIAL and two newly discovered medium/high edge-case defects:

1. **Orphan provider-order reconciliation rolled back when checkout changed state during provider call.** In both hosted-checkout and Razorpay order handlers, `database.WithTx` returned a validation error after inserting `provider_order_created_checkout_not_pending`, rolling the reconciliation back; `compensatePendingCheckout` then no-opped because status != pending. Remote order was untracked (later paid webhook 404).
2. **Reused signup coupon redemption kept stale `applied_at`.** Reusing an unbound applied redemption for a new checkout did not refresh `applied_at`, so a fresh checkout could be expired immediately by the next CRM expiry worker cycle.

Both defects were fixed in follow-up local commit `a84b7183cf1d7d7501a1bb288dd4cbb77c3ef760`:
- Checkout handlers set a `checkoutStateChanged` sentinel after recording reconciliation and return nil from the transaction so the reconciliation/audit commit before returning HTTP 422 `CHECKOUT_STATE_CHANGED`; `compensatePendingCheckout` also records a committed reconciliation for non-pending checkouts when `enqueueReconciliation` is true, without mutating current checkout/attempt/reservation state.
- Reused redemption UPDATE sets `applied_at=$now` (`$14`), refreshing reservation TTL when bound to a new checkout.
- Added regression tests `TestRemediationProviderOrderCreatedAfterCheckoutStateChanged` (HostedCheckout and RazorpayOrder) and `TestRemediationReusedCouponRedemptionRefreshesAppliedAt` in `server/internal/httpapi/subscription_remediation_followup_test.go`.

Follow-up independent re-audit confirmation (same separate read-only auditor, fresh PostgreSQL 16): both original scenarios were independently reproduced and confirmed fixed (hosted + Razorpay concurrent checkout-state change yields committed open `provider_order_created_checkout_not_pending` reconciliation, zero attempts and preserved checkout/redemption state; reused redemption refreshes `applied_at`, keeps quota count unchanged and survives a normal expiry worker cycle). Targeted late-payment/failed-lifecycle/unique-coupon/ratelimit suites passed. Only a low non-blocking note remains: repeated non-pending compensation calls can append duplicate `payment.checkout_compensated` audit rows while the reconciliation row stays single/idempotent; no implementer-only assumption is used for the final verdict. The audit's documentation notes (retention does run at startup; six-hour absent alert latency ~6h25m; compensation wording) were corrected in the docs/README.

## 7. DEF-RC-01 Corrective Resolution (2026-12-17)

- Corrective branch `fix/def-rc-01-reconciliation-idempotency` based on frozen candidate `5fb77da521b0cb1b4f555a18752042999d7eeb91`; frozen candidate branch/worktree preserved unchanged.
- **Corrective code commit: `b9f0d687f77fce9da9440bdbc6aad2ba06a84f73` (plus test-only race fix commit `85ead7c0487dd47a5d51e0d3e666728104cc852f`)** (docs update commit follows on the corrective branch).
- Root cause: pending vs non-pending compensation used different reconciliation idempotency-key formats (`provider_unresolved:<reason>` vs `unbound_order:<orderID>`), and non-pending compensation emitted audit even when reconciliation already existed. Repeated compensation across checkout state transition created two open `payment_reconciliations` rows; repeated non-pending compensation created duplicate `payment.checkout_compensated` audit rows.
- Fix: `compensationReconciliationIdentity` defines one durable identity per checkout/provider-order pair (trimmed order ID; checkout-scoped key when order ID empty/blank; reason/state independent). `recordCompensationReconciliationTx` reuses legacy empty-order rows (`provider_order_id IS NULL`, old `checkout:<id>:provider_unresolved:%` key) under row lock to preserve ID/reason and avoid upgrade duplicates. Non-pending branch returns without audit when existing (no state change); pending branch retains the genuine state transition and audits once with reconciliation ID in top-level/details; reconciliation errors still propagate/rollback. Hosted/Razorpay handler state-change paths use the same identity helper. No schema change; transaction/lock boundaries unchanged.
- Regression coverage: new `subscription_reconciliation_idempotency_test.go` covers pending, repeated pending, pending-to-non-pending, repeated non-pending, same order/different reasons, whitespace identity, empty order, different orders, 50 concurrency iterations, transaction rollback, retry from new API instance/durable DB, late-payment/failed-lifecycle regression, legacy empty-order row reuse, and identity unit cases. Base frozen code failed scenarios 2/3/4/5/7 before patch; final code passes all.
- Verification: `go vet ./...` PASS; targeted `TestDEFRC01` PASS; full backend `go test ./... -count=1` PASS (475.235s total; httpapi 467.333s); repeated suite **PASS** (`-count=3`, exit 0; log `def-rc-01-final-repeat3.log`) / **PASS** (`-count=50`, 2,500 concurrent compensation iterations total across 50 runs of the 50-iteration test, exit 0; log `def-rc-01-final-concurrency50x.log`) / **PASS** (`-count=2`, exit 0; log `def-rc-01-final-existing-repeat2.log`); full race **PASS** (exit 0; total 1695.655s; `internal/httpapi` 1691.272s; no DATA RACE; log `def-rc-01-final-race2.log`). Independent read-only reviewer approved final diff after two conditions (legacy reuse, handler trim) were addressed/re-reviewed; no new defects.
- Remaining limitations: empty-order followed by populated order intentionally yields separate pair identities; multiple pre-existing legacy empty-order duplicates reuse oldest; local-only validation needs fresh staging/CI/backup gates and explicit production approval. Frozen candidate remains unchanged and NO-GO/historical; corrective branch is ready for next authorization stage only.
