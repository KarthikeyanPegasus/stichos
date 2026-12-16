# Financial Integrity Test Report

Date: 2026-12-16
Branch: `remediation/phases-1-3`
Remediation commits under test: `8e082c76b93e2e5906ca8d7dd926347fd1f14f37` (initial remediation) and `a84b7183cf1d7d7501a1bb288dd4cbb77c3ef760` (independent re-audit fixes)
Base audited commit: `stabilization/phase2-3` @ `7a6b163`
Environment: isolated local worktree, fresh PostgreSQL 16 (`sewio-remediation-pg`, `127.0.0.1:15433`, `stitchos_test`), no production access, no real payments/coupons, no deployment.

## 1. Why these tests exist (audit reproductions)

The independent Phase 1–3 NO-GO audit reproduced two critical financial defects on the audited baseline:

- **Late payment after expiry + same-tenant reapply** with `max_redemptions=1` allowed two successful paid checkouts and produced `{coupon_redemption_count:2, coupon_redeemed_count:2, paid_checkouts:2, paid_invoices:2, tenant_completed_redemptions:2}`, violating the coupon quota and overwriting the subscription period/plan state.
- **Failed webhook** left `payment_attempts.status=pending`, `subscription_checkouts.status=pending`, coupon redemption `applied`/`payment_status=pending`, and held the coupon quota; the checkout could still be paid or block future applications.

The remediation replaces scattered activation/update paths with one transaction-serialized lifecycle processor and adds adversarial integration tests that assert exact checkout, attempt, redemption, quota counter, invoice, subscription, audit and reconciliation states.

## 2. Implemented financial controls

Files:
- `server/internal/httpapi/subscription_lifecycle_remediation.go`
- `server/internal/httpapi/subscription_checkout_handlers.go`
- `server/internal/httpapi/subscription_razorpay_handlers.go`
- `server/internal/httpapi/integration_actions_handlers.go`
- `server/internal/httpapi/crm_coupon_helpers.go`
- `server/internal/crm/coupon_expiry.go`
- `server/internal/database/migrations/0132_financial_lifecycle_remediation.sql`

Controls:
1. Per-tenant transaction advisory lock (`subscription-lifecycle`) plus row locks (`FOR UPDATE`) around checkout creation/activation, coupon redemption, expiry, payment-event application, supersede and compensation.
2. Checkout statuses: `pending`, `paid`, `cancelled`, `expired`, `failed`, `superseded`, `reconciliation_required`; `status_reason` records deterministic reason.
3. One paid activation per checkout; `subscription_invoices_checkout_uq` enforces at most one invoice per checkout at the database layer.
4. Activation validates the attached CRM coupon reservation is still `applied`/`pending` and bound to this checkout; `markCRMCouponPaymentTx` only completes valid pending reservations (idempotent for already completed) and never increments total redemption count on activation (the reservation already holds the quota).
5. Activation supersedes other pending tenant checkouts: cancels pending attempts, releases their coupon reservations; if another superseded checkout already had a paid attempt it becomes `reconciliation_required` with a reconciliation record rather than a second activation/invoice.
6. Deal with paid events for non-pending/obsolete checkouts: `expired`/`failed`/`cancelled`/`superseded`/`reconciliation_required` paid events are recorded as `reconciliation_required` with an idempotency-keyed open `payment_reconciliations` row and audit event; quota, invoices, subscription and completed records are untouched.
7. Duplicate paid callbacks on a paid checkout/attempt merge raw provider data and return duplicate without changing state/invoices/quota; duplicate paid callbacks on a reconciliation checkout are idempotent.
8. Failed/cancelled/expired events close a pending checkout, cancel sibling pending attempts, release coupon quota, write an audit event; delayed failure on paid/reconciled attempt only records raw data and never regresses settled payments; unknown payment order returns non-200 with no mutation; mismatched checkout/attempt fails with no mutation.
9. Provider failures: configuration failure closes checkout as `cancelled`; hosted/Razorpay order error or timeout closes checkout as `failed`, cancels pending attempts, releases coupon reservation, and when remote creation may have happened records `provider_order_unresolved` with checkout receipt ID, timeout flag, idempotency key for operator follow-up. If order persistence fails while the checkout is still pending, compensation does the same with provider order ID; if the checkout changed state concurrently after the provider created an order, the handler commits a `provider_order_created_checkout_not_pending` reconciliation (and non-pending compensation can also record a preserved-order reconciliation) without mutating the new checkout state/attempts/reservation.
10. Expiry worker: TTL expiry locks each candidate, skips paid checkouts, expires pending checkout and pending attempts, marks redemption `expired`/`not_applicable` with metadata, decrements `crm_coupons.redemption_count` once (GREATEST 0), audits expired checkout. Already completed/paid rows are never touched.
11. Unique coupon identity binding is fail-closed: immutable `assigned_to_email` snapshot; missing input → `COUPON_IDENTITY_REQUIRED`; mismatch or mutable lead email → `ASSIGNED_TO_ANOTHER_CUSTOMER`; blank snapshot requires explicit `crm_conversions` or `crm_leads.conversion_tenant_id` link; blank lead email never matches arbitrary customer.

## 3. Late-payment adversarial scenarios A–J

File: `server/internal/httpapi/subscription_remediation_test.go` — `TestRemediationLatePaymentScenarios`.

All subtests passed against PostgreSQL 16. Exact state assertions cover rows/counters/audit/reconciliation:

| Scenario | Test | Key asserted outcomes |
|---|---|---|
| A — old expires, same customer reapplies, old checkout paid later | `A_OldExpiresSameCustomerReappliesOldPays` | Expiry -> old checkout `expired`, old attempt `expired`, old redemption `expired`, quota 0. Reapply -> pending checkout + applied redemption, quota 1. Late paid old event -> old checkout/attempt `reconciliation_required`, old redemption stays `expired`, new pending checkout/attempt unchanged, quota 1, redeemed count 0, 0 paid invoices, 0 activation events, 1 open reconciliation, payment audit events >0, subscription not active. |
| B — old expires, new checkout created, both payments succeed | `B_OldExpiresNewCheckoutBothPaymentsSucceed` | Old becomes `reconciliation_required` with no invoice/activation; new becomes `paid` with attempt `paid`, redemption `payment_completed`/`paid`, quota 1/redeemed 1/active 1, exactly 1 paid invoice on new checkout, 1 activation event, 1 reconciliation, subscription active. |
| C — old paid after newer subscription already paid | `C_OldPaymentAfterNewerSubscriptionPaid` | Old `reconciliation_required`; subscription status/plan/period/provider ID and invoice/activation/quota counters identical before/after; exactly 1 reconciliation. |
| D — duplicate paid webhook for old obsolete checkout | `D_DuplicatePaidWebhookForOldCheckout` | Two paid callbacks both 200; old stays `reconciliation_required`; quota 0, redeemed 0, 0 invoices, 0 activation events, exactly 1 reconciliation (idempotent). |
| E — duplicate paid webhook for new paid checkout | `E_DuplicatePaidWebhookForNewCheckout` | Full snapshot identical before/after duplicate; checkout `paid`, attempt `paid`, redemption `payment_completed`, quota/redeemed 1, 1 invoice, 1 activation, no reconciliations. |
| F — two pending checkouts race to activate | `F_TwoPendingCheckoutsRaceToActivate` | Concurrent paid callbacks both 200; exactly 1 `paid` checkout and 1 `reconciliation_required`; attempt statuses `paid` + `reconciliation_required`; exactly 1 invoice, 1 activation, quota 1/redeemed 1/active 1, 1 reconciliation, subscription active. |
| G — two concurrent late paid webhooks after expiry | `G_TwoConcurrentLatePaymentWebhooks` | Both obsolete checkouts `reconciliation_required`, both attempts `reconciliation_required`, quota/redeemed/active 0, 0 invoices, 0 activations, 2 open reconciliations. |
| H — quota 1, expired redemption released, another customer applies and both pay | `H_QuotaOneExpiredRedemptionThenAnotherApplication` | Old customer checkout expired/redemption expired/quota released; old late payment becomes reconciliation only with no invoice/activation/quota; second customer pays successfully with quota 1/redeemed 1/active 1, 1 invoice, 1 activation, subscription active; old customer has 1 open reconciliation. |
| I — per-customer limit 1 across reapply | `I_PerCustomerLimitOne` | Pending application blocks second reapply with validation code `CUSTOMER_REDEMPTION_LIMIT_REACHED`; after expiry reapply allowed once and again blocked; old late payment becomes reconciliation, new payment activates with quota 1/redeemed 1/active 1, 1 invoice, 1 activation. |
| J — late payment after independent subscription purchase | `J_LatePaymentAfterIndependentSubscriptionChange` | Independent checkout activation changes subscription; old late payment becomes `reconciliation_required`, no extra invoice/activation, subscription fields identical before/after, exactly 1 reconciliation. |

## 4. Failed/provider lifecycle scenarios 1–11

File: `server/internal/httpapi/subscription_remediation_test.go` — `TestRemediationFailedPaymentLifecycle`.

| # | Test | Key asserted outcomes |
|---|---|---|
| 1 | `1_SignedFailedWebhook` | `payment_link.failed` -> checkout `failed`, attempt `failed`, redemption `cancelled`/`failed`, quota/redeemed/active 0, 0 invoices/activations/reconciliations, subscription not active. |
| 2 | `2_DuplicateFailedWebhook` | Second failed callback 200 and state identical/idempotent; quota released, no invoices/activations/reconciliations. |
| 3 | `3_FailedThenSuccessfulPayment` | Failed closes reservation; later paid event on failed checkout -> checkout/attempt `reconciliation_required`, redemption stays `cancelled`, quota 0, 0 invoices/activations, 1 open reconciliation. |
| 4 | `4_SuccessfulThenDelayedFailed` | Paid first -> paid state snapshot; delayed failed callback leaves full snapshot identical (checkout paid, attempt paid, redemption completed, quota/redeemed 1, 1 invoice/activation, no reconciliation). |
| 5 | `5_CancelledPayment` | `payment_link.cancelled` -> checkout `cancelled`, attempt `cancelled`, redemption `cancelled`/`not_applicable`, quota 0, no invoice/activation/reconciliation. |
| 6 | `6_ProviderOrderCreationError` | Mock provider error on hosted checkout -> HTTP 422, checkout `failed` (no pending), attempt cancelled, quota 0, no invoice/activation, 1 open `provider_order_unresolved` reconciliation with checkout receipt ID. |
| 7 | `7_ProviderOrderCreationTimeout` | Mock Razorpay timeout (`context.DeadlineExceeded`) -> HTTP 500, checkout compensated/released, quota 0, no invoice/activation, 1 open `provider_order_unresolved` reconciliation with `timeout:true` in details. |
| 8 | `8_WebhookUnknownPayment` | Unknown provider order paid webhook -> non-200 (404); full snapshot unchanged; pending checkout/attempt remain pending/created. |
| 9 | `9_WebhookWrongCheckout` | Attempt moved to another tenant's checkout; paid webhook returns non-200, original tenant snapshot unchanged, other checkout/attempt unchanged pending/created. |
| 10 | `10_ConcurrentFailedAndSuccessfulEvents` | Concurrent failed + paid callbacks both 200; state is a consistent either paid-won (paid/completed, quota 1/redeemed 1, 1 invoice/activation, 0 reconciliation) or failed-won-then-reconciliation (reconciliation_required/cancelled, quota 0, 0 invoice/activation, 1 reconciliation); no mixed over-count state. |
| 11 | `11_ExpiryWorkerRacesPaymentWebhook` | Expiry worker with future clock races paid webhook; both return success; consistent either paid-won (quota 1, paid invoice, 1 activation, 0 reconciliation) or expired-first-then-reconciliation (quota 0, no invoice/activation, 1 reconciliation); never both paid and expired/over-quota. |

### Follow-up regression tests from independent re-audit (commit `a84b718`)

File: `server/internal/httpapi/subscription_remediation_followup_test.go`.

- `TestRemediationProviderOrderCreatedAfterCheckoutStateChanged/HostedCheckout`: mock provider simulates concurrent checkout `superseded` update before returning a created order; response is HTTP 422 `CHECKOUT_STATE_CHANGED`, checkout stays `superseded`, and a committed open `payment_reconciliations` row exists for the provider order with reason `provider_order_created_checkout_not_pending` and checkout receipt ID; no payment attempts inserted.
- `TestRemediationProviderOrderCreatedAfterCheckoutStateChanged/RazorpayOrder`: same scenario for Razorpay order endpoint; committed open reconciliation and zero attempts.
- `TestRemediationReusedCouponRedemptionRefreshesAppliedAt`: backdates an unbound applied signup redemption by 48h, creates a new pending checkout reusing it, asserts `applied_at` refreshed, runs normal `ProcessCouponExpiryOnce`, and asserts checkout stays `pending` and redemption stays `applied`/`pending` (not expired immediately).

These tests failed against `8e082c7` behavior and passed on `a84b718` (`go test ./internal/httpapi -run 'TestRemediationProviderOrderCreatedAfterCheckoutStateChanged|TestRemediationReusedCouponRedemptionRefreshesAppliedAt' -count=1 -v`).

Existing tests updated/retained to reflect new compensation policy:
- `TestCRMCouponsSignupAttributionAndCampaignAnalytics` (`crm_engagement_test.go`) now asserts that provider-not-configured checkout closes as `cancelled` with redemption `cancelled`/`not_applicable`, then creates a fresh pending checkout via core path and verifies successful activation/coupon revenue. Passed.
- Existing Razorpay/webhook/checkout/subscription tests included in full suite passed.

## 5. Unique coupon identity binding tests

File: `server/internal/httpapi/crm_unique_coupon_remediation_test.go` — `TestRemediationUniqueCouponIdentityBinding`.

Subtests passed:
- `SnapshotMismatchFailsClosed`: different buyer -> `ASSIGNED_TO_ANOTHER_CUSTOMER`, 0 redemption rows.
- `SnapshotWinsOverMutableLeadEmail`: mutating `crm_leads.email` to buyer email does not rebind; still rejected.
- `SnapshotMatchRequiresInputEmail`: missing input email produces validation reason `COUPON_IDENTITY_REQUIRED`; matching immutable snapshot succeeds and records lead + `applied` redemption.
- `BlankSnapshotRequiresConversionLink`: blank `assigned_to_email` + blank lead email without conversion link -> rejected with 0 redemptions; inserting explicit `crm_conversions` link permits redemption tied to the coupon lead; coupons cannot fail open to arbitrary customers.

## 6. Migration checks and data preservation

- Fresh PostgreSQL 16 drills:
  - Baseline production-schema simulation (all origin/main migrations excluding Phase 1–3 additions, through `0129`), then Phase 1–3 `0130` → `0128` → `0131` (release order) and separately `0128` → `0130` → `0131` (filename order).
  - Seeded a tenant, subscription, paid checkout, pending checkout, paid and created payment attempts, and a paid subscription invoice; snapshotted counts and md5 hashes of `(id, status)` rows into `drill_pre_0132`.
  - Applied `0132_financial_lifecycle_remediation.sql`.
  - Result in both drills: `rows_preserved = t` (counts + status hashes unchanged), `updated_at_present=1`, `status_reason_present=1`, `unique_idx=1`, `payment_reconciliations` created (0 rows), inserting a new `reconciliation_required` checkout succeeded, and inserting a second invoice with the same `checkout_id` failed with duplicate key on `subscription_invoices_checkout_uq`.
- `0128`/`0130`/`0131` are unchanged from base `7a6b163`; checksums are listed in `docs/PHASE_REMEDIATION_REPORT.md`.
- Migration `0132` is forward-only and transactional through the embedded migration runner; no down migration.

## 7. Commands and results

| Command | Result |
|---|---|
| `TEST_DATABASE_URL=postgres://postgres:audit@localhost:15433/stitchos_test?sslmode=disable go test ./... -count=1` after follow-up fixes (`a84b718`) | **PASS** (all packages; `internal/httpapi` 366.914s) |
| Initial full backend suite (`8e082c7`) | **PASS** (all packages; `internal/httpapi` 383.064s) |
| `go vet ./...` | **PASS** |
| `go test ./internal/httpapi -run 'TestRemediation' -count=1 -v` | **PASS** (all late-payment A–J and failed-lifecycle 1–11 subtests) |
| `go test ./internal/httpapi -run 'TestRemediationUniqueCouponIdentityBinding' -count=1 -v` | **PASS** (4 subtests) |
| `go test ./internal/httpapi -run 'TestRemediationProviderOrderCreatedAfterCheckoutStateChanged|TestRemediationReusedCouponRedemptionRefreshesAppliedAt' -count=1 -v` | **PASS** (2 tests / 3 subtests) |
| `go test ./internal/httpapi -run 'TestCRMCouponsSignupAttributionAndCampaignAnalytics' -count=1 -v` | **PASS** |
| Migration drills `run_drill.sh` / `verify_drill.sh` in fresh PostgreSQL 16 container | **PASS** for both orderings; exact outputs preserved in local logs (`C:\Users\User\AppData\Local\Temp\opencode\` if retained) |
| Race detector | **Not runnable locally** (`CGO_ENABLED=0`, clang cgo rejects `-mthreads`); concurrency tests passed without race instrumentation. CI/working cgo toolchain must run `go test -race` before production. |

## 8. Independent re-audit findings on initial remediation commit

The independent read-only re-audit of `8e082c7` verified late-payment A?J, failed/provider lifecycle 1?11, unique coupon identity and migration safety, but found two real edge-case defects: (1) provider-order-created-but-checkout-no-longer-pending reconciliation was rolled back inside the failed `WithTx` and then compensation no-opped, leaving the remote order untracked; (2) reused unbound coupon redemption kept old `applied_at`, so a fresh checkout could be expired by the next worker cycle. Both are fixed in `a84b718` with dedicated regression tests listed above. Follow-up independent re-audit independently reproduced both original scenarios and confirmed both fixed; only a low non-blocking cleanup remains (repeated non-pending compensation calls can append duplicate `payment.checkout_compensated` audit rows while the reconciliation row stays single/idempotent, with no financial state impact).

## 9. Residual financial limitations / operator conditions

- If a provider order creation response is lost (timeout/error), local state is compensated and an open `provider_order_unresolved` reconciliation is recorded; an operator must check the provider using the checkout receipt ID and refund/cancel any remotely created order. The system deliberately does not assume remote creation failed.
- A paid event for an obsolete/expired/superseded/failed checkout is intentionally **not** activated; it creates an open reconciliation for refund/operator handling. This policy change replaces the old "honour late payment" behavior.
- Migration `0132` requires no duplicate `subscription_invoices.checkout_id` values; if a production data check finds duplicates, reconcile them before applying (unique index deliberately fails safe).
- No production migration, deployment, provider action, or real payment was executed.
