# Local Financial Integrity, Provider Simulation, Email/CRM, Redis & Monitoring Report — Sewio

- Date: 2026-12-17
- **Exact target commit:** `93ffb26aa287b1a1b086409d931da5d4a6347fa2` (branch `fix/def-rc-01-reconciliation-idempotency`; validation worktree `validation/local-docker-deployment` adds validation files/reports only)
- Environment: isolated local Docker Compose stack (`sewio-validation`), PostgreSQL **16.16** (`postgres:16-alpine`), Redis **7.4.12** (`redis:7-alpine`), Mailpit **v1.21.8**, API image built from exact target commit, Caddy **2.8.4**, Prometheus **3.1.0**, Alertmanager **0.28.0**; plus host Go 1.26.0 test runner for full/race suites against local disposable PostgreSQL 16.6/Redis 5.0.14.1.
- All payments/webhooks were synthetic/mocked. **No live Razorpay test-mode credentials or Mailjet sandbox credentials were available; external provider verification is NOT RUN.** No real payments, refunds, or customer emails were triggered.

## 1. Dockerized financial lifecycle suite

A dedicated Compose `test` service (`Dockerfile.test`, Go 1.26 Alpine) ran the exact target test suites against a dedicated database `sewio_validation_test` inside the Dockerized PostgreSQL container (`TEST_DATABASE_URL` internal only; no DB port published). Tests reset/truncate their own disposable test database; the live validation database was separate.

Command:

```powershell
docker compose --env-file .env.validation -f docker-compose.validation.yml --profile tools run --rm test \
  test ./internal/httpapi -run '^(TestDEFRC01|TestRemediation)' -count=1 -v
```

Result: **PASS exit 0**, `internal/httpapi 84.028s`. Passing tests/subtests:
- `TestDEFRC01CompensationReconciliationIdentity` — trimmed/whitespace/empty/blank identity cases.
- `TestDEFRC01CompensationReconciliationIdempotency` (25.47s): 1 PendingCheckoutCompensation; 2 RepeatedPendingCompensation; 3 PendingToNonPendingTransitionThenCompensation; 4 RepeatedNonPendingCompensation; 5 SameProviderOrderDifferentCompensationReasons (including whitespace-padded order retry); 5b NoProviderOrderCheckoutScopedIdentity; 6 DifferentProviderOrdersSameCheckout; 7 ConcurrentCompensationCalls_50Iterations; 8 TransactionRollback; 9 ReconciliationRetry (new API instance against durable DB); 10 LatePaymentAndFailedLifecycleRegression; 11 LegacyEmptyOrderReconciliationRowReuse.
- `TestRemediationLatePaymentScenarios` (19.38s): A OldExpiresSameCustomerReappliesOldPays; B OldExpiresNewCheckoutBothPaymentsSucceed; C OldPaymentAfterNewerSubscriptionPaid; D DuplicatePaidWebhookForOldCheckout; E DuplicatePaidWebhookForNewCheckout; F TwoPendingCheckoutsRaceToActivate; G TwoConcurrentLatePaymentWebhooks; H QuotaOneExpiredRedemptionThenAnotherApplication; I PerCustomerLimitOne; J LatePaymentAfterIndependentSubscriptionChange.
- `TestRemediationFailedPaymentLifecycle` (21.17s): 1 SignedFailedWebhook; 2 DuplicateFailedWebhook; 3 FailedThenSuccessfulPayment; 4 SuccessfulThenDelayedFailed; 5 CancelledPayment; 6 ProviderOrderCreationError; 7 ProviderOrderCreationTimeout; 8 WebhookUnknownPayment; 9 WebhookWrongCheckout; 10 ConcurrentFailedAndSuccessfulEvents; 11 ExpiryWorkerRacesPaymentWebhook.
- `TestRemediationProviderOrderCreatedAfterCheckoutStateChanged` (HostedCheckout + RazorpayOrder).
- `TestRemediationReusedCouponRedemptionRefreshesAppliedAt`.
- `TestRemediationUniqueCouponIdentityBinding` (4 subtests).

### Required scenario coverage map

| Required scenario | Executed test coverage |
|---|---|
| Normal successful payment | LatePaymentScenarios A/B; FailedPaymentLifecycle `3_FailedThenSuccessfulPayment`; `TestRazorpayStandardCheckoutVerifyActivatesPlan`; `TestSubscriptionCheckoutCouponAndActivation` |
| Failed payment | FailedPaymentLifecycle `1_SignedFailedWebhook`, `2_DuplicateFailedWebhook`, `3_FailedThenSuccessfulPayment`, `6_ProviderOrderCreationError`, `7_ProviderOrderCreationTimeout` |
| Cancelled payment | FailedPaymentLifecycle `5_CancelledPayment` |
| Expired checkout | LatePaymentScenarios A/H; FailedPaymentLifecycle `11_ExpiryWorkerRacesPaymentWebhook`; DEFRC01 `10_LatePaymentAndFailedLifecycleRegression` |
| Late payment | LatePaymentScenarios A–J (incl. `C_OldPaymentAfterNewerSubscriptionPaid`, `J_LatePaymentAfterIndependentSubscriptionChange`); DEFRC01 `10` |
| Duplicate payment webhook | LatePaymentScenarios D/E/G; FailedPaymentLifecycle `2_DuplicateFailedWebhook`, `4_SuccessfulThenDelayedFailed`, `10_ConcurrentFailedAndSuccessfulEvents`; CRM/email duplicate webhook tests below |
| Duplicate provider order | `TestRemediationProviderOrderCreatedAfterCheckoutStateChanged` (Hosted + Razorpay); `TestRemediationReusedCouponRedemptionRefreshesAppliedAt`; DEFRC01 `3/4/5/5b/11` |
| Old checkout payment after newer checkout | LatePaymentScenarios B/C/G/J |
| Concurrent checkout creation/activation | LatePaymentScenarios `F_TwoPendingCheckoutsRaceToActivate`, `G_TwoConcurrentLatePaymentWebhooks` |
| Concurrent compensation | DEFRC01 `7_ConcurrentCompensationCalls_50Iterations` (4 concurrent workers × 50 iterations per run) |
| Payment after subscription state changes | LatePaymentScenarios C/J; FailedPaymentLifecycle `10_ConcurrentFailedAndSuccessfulEvents` |
| Reconciliation retry | DEFRC01 `9_ReconciliationRetry` (new API instance/durable DB) |
| DEF-RC-01 pending-to-non-pending transition | DEFRC01 `3_PendingToNonPendingTransitionThenCompensation`, `4_RepeatedNonPendingCompensation`, `5_SameProviderOrderDifferentCompensationReasons` |
| Legacy empty-order reconciliation reuse | DEFRC01 `11_LegacyEmptyOrderReconciliationRowReuse` |

The tests inspect durable DB state for each scenario: `subscription_checkouts`, `payment_attempts`, `crm_coupon_redemptions`, coupon quota/counters, `subscription_invoices`, `subscriptions`, `payment_reconciliations`, and `audit_logs` (including one reconciliation/no duplicate open rows/no duplicate audit for unchanged operations, preserved reconciliation ID/original reason, no duplicate invoice/activation, no quota overrun or subscription overwrite). Example assertions are in `subscription_remediation_test.go` (`remediationSnapshotState` queries checkout/attempt/redemption/invoice/subscription/reconciliation/audit counts) and `subscription_reconciliation_idempotency_test.go`.

### Repeated financial and concurrency runs (Docker test service)

- `TestDEFRC01CompensationReconciliationIdempotency -count=3` -> **PASS** exit 0, `internal/httpapi 84.417s` (three runs: 27.06s, 26.32s, 31.03s); log `docker-test-defrc-repeat3.log`.
- Concurrency subtest `7_ConcurrentCompensationCalls_50Iterations -count=50` -> **PASS** exit 0; 50/50 outer runs passed (~50 × 50 inner iterations = 2,500 concurrent compensation iterations); log `docker-test-concurrency50x.log`.
- Existing remediation tests `TestRemediationLatePaymentScenarios|TestRemediationFailedPaymentLifecycle|TestRemediationProviderOrderCreatedAfterCheckoutStateChanged|TestRemediationReusedCouponRedemptionRefreshesAppliedAt -count=2` -> **PASS** exit 0, `internal/httpapi 108.933s` (both iterations passed all four tests; log `docker-test-existing-repeat2.log`); log `docker-test-existing-repeat2.log`.

### Full host automated suites

- `go vet ./...` -> **PASS** exit 0.
- `go test -race -count=1 -timeout 45m ./...` (Go 1.26.0, CGO=1, MinGW GCC 14.2.0) -> **PASS** exit 0, total **1,586,862 ms**, `internal/httpapi` **1,530.996s**, no data race reported; log `val-host-race.log`.
- `go test ./... -count=1 -timeout 35m`: first run concurrent with race failed one unrelated pre-existing intermittent test `TestGoogleSSOAuthorizationCodeFlow` (exit 1, 739,132 ms; log `val-host-full.log`; isolated rerun passed 4/5); full rerun alone **PASS** exit 0, total **431,345 ms**, `internal/httpapi` **429.580s** (log `val-host-full-rerun.log`).

## 2. Payment provider simulation (mocked/local only)

Dockerized payment/provider tests (additional database `sewio_validation_test3`) — `go test ./internal/httpapi -run '^(TestRazorpayStandardCheckoutVerifyActivatesPlan|TestRazorpayVerifyRejectsUnknownOrder|TestPlatformRazorpayConfigAndPlanActivationWebhook|TestSubscriptionCheckoutCouponAndActivation|TestSubscriptionLifecycleWorker|TestSubscriptionRenewalDunningAndCancellation)$' -count=1 -v` -> **PASS exit 0** (`internal/httpapi 15.373s`):
- Signature verification and valid activation: `TestRazorpayStandardCheckoutVerifyActivatesPlan` (bad checkout signature -> 400 and checkout remains `pending`; valid HMAC signature activates plan); `TestPlatformRazorpayConfigAndPlanActivationWebhook`.
- Invalid signature rejection / unknown order: `TestRazorpayVerifyRejectsUnknownOrder`; `TestRazorpayStandardCheckoutVerifyActivatesPlan`; CRM webhook bad-signature/auth tests below.
- Duplicate webhook handling: LatePaymentScenarios D/E; FailedPaymentLifecycle `2_DuplicateFailedWebhook`, `4_SuccessfulThenDelayedFailed`, `10_ConcurrentFailedAndSuccessfulEvents`; CRM Phase2 event-idempotency test.
- Delayed webhook: FailedPaymentLifecycle `4_SuccessfulThenDelayedFailed`; late payment A/B/C/J.
- Failed/successful payment: FailedPaymentLifecycle `1`, `3`; `TestSubscriptionCheckoutCouponAndActivation`.
- Provider timeout/error: FailedPaymentLifecycle `7_ProviderOrderCreationTimeout`, `6_ProviderOrderCreationError`; `TestRemediationProviderOrderCreatedAfterCheckoutStateChanged`.
- Unknown payment / wrong checkout: FailedPaymentLifecycle `8_WebhookUnknownPayment`, `9_WebhookWrongCheckout`.
- Reconciliation after process restart/retry: DEFRC01 `9_ReconciliationRetry` (new API instance against durable DB) and subtest `8_TransactionRollback` + clean retry.
- Live Dockerized API webhook smoke through Caddy (`live-webhook-smoke.log`): POST `/api/v1/webhooks/payments/razorpay` with unknown order and bogus signature -> **404 `unknown payment`**; `payment_reconciliations` count unchanged (**1** before/after; no mutation). Invalid/unknown requests fail closed.
- External Razorpay test-mode verification: **NOT RUN** (no authorized credentials; external gate). No live order/payment/refund was created.

## 3. Email and CRM validation (Mailpit + mocked flows)

Live Mailpit end-to-end (Dockerized API configured with `SMTP_HOST=mailpit`, `SMTP_PORT=1025`, `SMTP_FROM=no-reply@validation.test`):
- Registered synthetic owner, enabled personal `customer` email preference (`PATCH /api/v1/notification-preferences` -> 200), set organization `customer.created` channels `["email","in_app"]` (`PUT /api/v1/settings/notifications/events/customer.created` -> 200), created `Validation Customer Two` -> 201.
- Worker processed outbox/delivery within ~12s; `notification_deliveries` showed 1 `email` row `sent`; Mailpit `/api/v1/messages` captured **1** message from `no-reply@validation.test` to `owner@validation.test`, subject `Customer created - Validation Customer Two`, HTML/text body present. No duplicate delivery.
- Mailpit outage/retry live test (`failure-mailpit-outage.log`): stopped Mailpit, created `Validation Customer Outage` -> 201; API `/health/ready` remained **200**; notification delivery row went `queued -> processing (attempt 1) -> queued` with `error_code=delivery_retry` (not lost); restarted Mailpit -> healthy; called manual retry `POST /api/v1/notification-deliveries/{id}/retry` -> 200; delivery row became `sent|1|` and Mailpit message count increased **1 -> 2** with the customer email captured. No silent loss and recovery verified.
- Dockerized automated email/CRM tests on `sewio_validation_test2` -> **PASS exit 0** (`internal/httpapi 21.540s`):
  - `TestBuyerEmailWorkerRendersAndSends`
  - `TestCRMWebhookMailjetBasicAuthBounceUnsubAndReplay` (Basic-auth webhook auth, bounce/unsubscribe/replay protections)
  - `TestCRMEmailEngagementTrackingAndWebhook` (tracking/open/click + webhook bad signature 401 etc.)
  - `TestCRMPhase2DeliveryStateMachineAndWebhookEventIdempotency`
  - `TestCRMPhase3InternalNotificationRetryAndDeadLetter` (retry/dead-letter)
  - `TestExternalNotificationDeliveryRetriesAndIdempotency`
  - `TestNotificationManagementHTMLDeliveryAndRecipients`
  - `TestNotificationTemplatesCustomerQueueReliabilityAndSuppression` (suppression/queue reliability)
  - `TestOutboxNotificationsAndPreferences`
- Live CRM webhook smoke through Caddy (`live-webhook-smoke.log`): no auth -> **401 INVALID_SIGNATURE**; wrong Basic auth -> **401 INVALID_SIGNATURE**; valid synthetic unmatched delivered event -> **200**; same `X-Webhook-Id` replay -> **200 `duplicate: true`**. CRM campaign/tracking/unsubscribe flows were validated by the Dockerized automated tests above (no browser/manual UI run).
- Mailjet external sandbox delivery/webhook verification: **NOT RUN** (no authorized credentials; local Mailpit capture is not Mailjet delivery confirmation). External gate remains open per checklist.

## 4. Redis validation

- Healthy startup: `redis-cli ping` -> `PONG`; Redis version **7.4.12**; API logs `redis rate limiting enabled`, `redis response cache enabled`, TTL 20s; `maxmemory=134217728`, `maxmemory-policy=allkeys-lru`, AOF enabled (`--appendonly yes`) with named volume.
- Shared rate limits across two API instances (`redis-shared-limit.log`): started a second isolated API container on the validation network sharing the same Redis DB; flushed `sewio:ratelimit:*`; sent 21 alternating invalid login POSTs (11 to api1, 10 to api2) from the same client container -> codes `[401 × 20, 429]`; shared Redis keys present. **PASS**.
- Redis outage during operation (`redis-outage-probe.log`, `redis-metrics-during.txt`): stopped Redis; 10 login requests -> all **401** (no 5xx, fallback served); API stayed healthy; `sewio_ratelimit_fallback_total{limiter="auth"}` -> **20**; `sewio_ratelimit_memory_keys{limiter="auth"}` -> **2** (bounded fallback); limiter fallback warning count increased by exactly **1** for 10 failed Redis calls (warning deduplication verified; `redis rate limiter unavailable; using local fallback` logged once). Note: cache fallback warning in `cache.go` is not rate-limited (only limiter warning dedupes); login probes did not trigger cache get/set warnings.
- Redis reconfiguration/reconnect: restarted Redis -> `PONG`; next login -> **401**; fallback counter stayed **20** (no increment; served through Redis again); new `sewio:ratelimit:*` key present. API remained healthy. **PASS**.
- Redis unavailable at startup (`failure-redis-unavailable-startup.log`): started API against `REDIS_URL=redis://redis:6399/0`; logs `redis rate limiter unavailable; using in-process limiter` and `redis cache unavailable; using in-process cache`; API container became **healthy**; `/health/ready` -> **200** `{"data":{"status":"ready"}}`. **PASS**.
- Bounded key retention / LRU eviction / expiration / warning dedupe: Dockerized `go test ./internal/ratelimit ./internal/cache -count=1 -v` -> **PASS** (`internal/ratelimit 0.711s`, `internal/cache 0.004s`), including `TestMemoryLimiterRemovesExpiredEntries`, `TestMemoryLimiterCapsKeysAndEvictsOldest`, `TestMemoryLimiterHugeKeysAreHashedAndBounded`, `TestMemoryLimiterConcurrent`, `TestRedisLimiterDistributedWindow`, `TestRedisLimiterFallsBackToLocal`, `TestRedisLimiterFallbackLogsAreRateLimited`; live key TTL probe `SET ... PX 1500` -> PTTL 1338 -> key gone after 2s.
- Production-compatible version note: local Docker Redis **7.4.12** (Redis 7 image) vs host additional test Redis 5.0.14.1; production managed Redis topology/auth/TLS/persistence still requires staging verification.

## 5. Monitoring validation (Prometheus / Alertmanager)

Tools/commands (host toolkit, exact target rule file):
- `promtool check rules ops/prometheus/sewio-alerts.yml` -> **SUCCESS: 30 rules found** exit 0.
- `promtool test rules docker/validation/prometheus-rules.test.yml` -> **SUCCESS** exit 0 (behavior tests: `SewioCRMWebhookProcessingFailures` critical fires; `SewioCRMInternalNotificationDeadLetters` warning fires with labels; `SewioWorkerError`; `SewioWorkerStale`; `SewioWorkerLivenessMissing` absent-series critical for missing `webhooks` worker). Logs `promtool-check-rules.log`, `promtool-test-rules.log`.
- `amtool check-config ops/alertmanager/alertmanager.yml` -> **SUCCESS** (global, route, 1 inhibit rule, 2 receivers, 0 templates) exit 0.
- `amtool check-config docker/validation/alertmanager.yml` -> **SUCCESS** (same structure; local receiver URLs) exit 0.

Live Dockerized monitoring:
- Prometheus loaded config/rules; scrape target `sewio-api` -> **up** (`http://api:8080/metrics`, lastError empty); rule groups loaded (`sewio-delivery-reliability`, `sewio-worker-liveness`, 30 rules, health ok). Prometheus query `sewio_worker_last_success_timestamp_seconds` returned live series for workers (`notification_engine`, `notification_queue`, `notification_delivery`, `buyer_email`, `crm`, `scheduled_export`, `webhooks`, `alerts`, `subscription_lifecycle`, `retention`, etc.); long-interval/lazy workers show pending absent-series liveness alerts as designed until their first success. `sewio_notification_queue_depth` was empty at sample time (no queued backlog; metric appears when queue has queued rows). API `/metrics` protected by local-only bearer token in internal scrape config.
- Alertmanager/alert-sink live delivery test (`alertmanager-live2.log`, `alertmanager-sink-summary.json`):
  - Warning routing + retry: `Val2RouteWarning` delivered to `/ops` first with HTTP **500** from local sink (deliberate failure), Alertmanager retried and delivered **200** for the same alert; receiver `ops-webhook`.
  - Grouping: `Val2Grouping` two alerts (`instance=a`,`b`, same alertname/worker/severity) delivered in one `/ops` webhook containing both alerts.
  - Deduplication: `Val2Dedup` posted 3 times quickly -> single firing `/ops` delivery (no duplicate firing notification).
  - Critical routing + inhibition: `Val2Inhibit` critical delivered to `/critical` (`critical-on-call`); warning with same alertname was suppressed (no `/ops` delivery for it) by inhibition `critical -> warning/info` equal `alertname`.
  - Resolution: `Val2Resolve` delivered firing (`/ops`), then with `endsAt` in past delivered `resolved` (`/ops`, `send_resolved: true`).
- Alertmanager unavailable (`failure-*`/evidence): stopped Alertmanager; API `/health/ready` remained **200**; Prometheus remained healthy/running; restarted Alertmanager -> healthy again. Note: Prometheus static `alertmanagers` discovery still lists the configured target while it is down; no active firing alert was generated during the outage window to force a failed dispatch/retry log (limitation).
- **Monitoring gaps discovered:** candidate `ops/prometheus/sewio-alerts.yml` has no dedicated **Redis outage** alert rule (only worker stale/missing, queue/dead-letter/delivery failure, CRM webhook/notification, send-limit, tracking alerts). Therefore "Redis outage alerts" cannot be verified against the candidate rule set; Redis outage behavior was validated via API fallback logs/metrics/tests instead. Production Prometheus scrape target/TLS/Alertmanager real receiver integration remains an external/operator gate.

## 6. Failures and limitations

- External Razorpay test-mode and Mailjet sandbox verification: **NOT RUN** (no authorized provider credentials; local mock/synthetic only). No real payment/refund/customer email.
- Host full non-race suite first run had an unrelated intermittent failure (`TestGoogleSSOAuthorizationCodeFlow`) concurrent with the race suite; rerun recorded above.
- Mailpit capture is local only and does not prove Mailjet delivery; Mailjet `sent` remains provider acceptance, not delivered confirmation.
- Redis outage fallback is per-process memory limiter (not globally coordinated across instances); cache fallback warning does not currently dedupe like limiter warning.
- No dedicated Redis outage alert rule in candidate monitoring rules; Alertmanager-unavailable test did not force a firing alert dispatch.
- No manual/browser UI walkthrough; automated/static/HTTP checks only.
- Production credentials/migrations/backup deployment remain unauthorized and unverified.
