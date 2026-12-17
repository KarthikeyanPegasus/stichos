# Payment Reconciliation Operator Runbook

Release-candidate source commit: `5fb77da521b0cb1b4f555a18752042999d7eeb91`
Date: 2026-12-17
Scope: Operator handling of `payment_reconciliations` records created by subscription checkout/payment lifecycle remediation (`remediation/phases-1-3`, migrations through `0132_financial_lifecycle_remediation.sql`).

> **Safety rule:** This runbook contains read-only diagnostic SQL only. Do **not** manually `UPDATE`, `DELETE`, `INSERT`, or otherwise edit financial tables (`subscription_checkouts`, `payment_attempts`, `payment_intents`, `subscription_invoices`, `crm_coupon_redemptions`, `subscriptions`, `payment_reconciliations`) without a controlled, reviewed, audited application/change workflow. Refunds and provider-side actions require documented approval and must be performed in the provider dashboard/test-mode first for staging. Never paste provider secrets, full payment credentials, or customer PII into tickets/logs.

## 1. What `reconciliation_required` means

`subscription_checkouts.status = 'reconciliation_required'` means a provider payment event or provider call result could not be applied automatically to a checkout because the checkout was no longer payable or the provider outcome was unresolved. The application deliberately did **not** activate a subscription, issue an invoice, consume coupon quota, or overwrite a newer subscription. Instead it recorded (or should have recorded) a durable open row in `payment_reconciliations` keyed by `idempotency_key` and wrote `payment.*` audit events.

Typical reasons (`payment_reconciliations.reason`):

- `late_payment_obsolete_checkout` — paid callback arrived for an expired/failed/cancelled/superseded checkout.
- `duplicate_paid_checkout` — an additional distinct payment attempt was paid on a checkout already marked `paid`.
- `additional_payment_on_reconciliation_checkout` — a second distinct attempt was paid on a checkout already in reconciliation.
- `superseded_checkout_already_paid` — another checkout activated while this checkout already had a paid attempt.
- `provider_order_created_checkout_not_pending` — provider created an order while the checkout concurrently changed state before persistence; the remote order reference is preserved for reconciliation.
- `provider_order_unresolved` — provider order creation errored/timed out (or persistence failed while checkout was still pending); remote creation is unknown or order reference may need verification.
- `coupon_reservation_invalid` — paid pending checkout had no valid bound coupon reservation at activation time.

A checkout can also be `failed`, `cancelled`, `expired`, `superseded`, `pending`, or `paid`; only `paid` checkouts have an activation/invoice. `payment_attempts` statuses include `created`, `pending`, `paid`, `failed`, `cancelled`, `expired`, `reconciliation_required`.

## 2. Identifying affected payments (read-only SQL)

Run with a read-only database role where possible. Use `psql` with `-X -v ON_ERROR_STOP=1` and set `\set tenant_id '...'` only if filtering.

### 2.1 Open reconciliation queue

```sql
SELECT
    r.id,
    r.tenant_id,
    r.subscription_checkout_id,
    r.payment_attempt_id,
    r.reason,
    r.status,
    r.provider,
    r.provider_order_id,
    r.provider_payment_id,
    r.amount,
    r.currency,
    r.idempotency_key,
    r.created_at
FROM payment_reconciliations r
WHERE r.status IN ('open','in_progress','refund_pending')
ORDER BY r.created_at ASC;
```

### 2.2 Full context for one reconciliation/checkout

```sql
SELECT
    r.id AS reconciliation_id,
    r.reason,
    r.status AS reconciliation_status,
    r.provider,
    r.provider_order_id,
    r.provider_payment_id,
    r.amount AS reconciliation_amount,
    r.currency,
    r.details,
    r.idempotency_key,
    r.created_at,
    sc.id AS checkout_id,
    sc.status AS checkout_status,
    sc.status_reason,
    sc.total_amount,
    sc.crm_coupon_code,
    sc.provider_checkout_id,
    sc.created_at AS checkout_created_at,
    sc.completed_at AS checkout_completed_at,
    a.id AS attempt_id,
    a.status AS attempt_status,
    a.amount AS attempt_amount,
    a.raw AS attempt_raw,
    i.id AS invoice_id,
    i.status AS invoice_status,
    i.invoice_number,
    s.id AS subscription_id,
    s.status AS subscription_status,
    s.provider_subscription_id
FROM payment_reconciliations r
LEFT JOIN subscription_checkouts sc ON sc.id = r.subscription_checkout_id
LEFT JOIN payment_attempts a ON a.id = r.payment_attempt_id
LEFT JOIN subscription_invoices i ON i.checkout_id = sc.id
LEFT JOIN subscriptions s ON s.tenant_id = r.tenant_id
WHERE r.id = :'reconciliation_id'::uuid
ORDER BY s.created_at DESC NULLS LAST;
```

### 2.3 Coupon/quota context (read-only)

```sql
SELECT
    r.id AS reconciliation_id,
    r.reason,
    cr.id AS redemption_id,
    cr.redemption_status,
    cr.payment_status,
    cr.applied_at,
    cr.redeemed_at,
    cr.payment_completed_at,
    c.code AS coupon_code,
    c.mode,
    c.redemption_count,
    c.redeemed_count,
    cc.max_redemptions,
    cc.max_redemptions_per_customer
FROM payment_reconciliations r
LEFT JOIN subscription_checkouts sc ON sc.id = r.subscription_checkout_id
LEFT JOIN crm_coupon_redemptions cr ON cr.subscription_checkout_id = sc.id
LEFT JOIN crm_coupons c ON c.id = cr.coupon_id
LEFT JOIN crm_coupon_campaigns cc ON cc.id = c.coupon_campaign_id
WHERE r.id = :'reconciliation_id'::uuid;
```

### 2.4 Audit trail for checkout/attempt/reconciliation

```sql
SELECT created_at, action, entity_type, entity_id, reason, correlation_id, after
FROM audit_logs
WHERE action LIKE 'payment.%'
  AND (
    entity_id = :'reconciliation_id'
    OR entity_id = :'checkout_id'
    OR (after->>'checkout_id') = :'checkout_id'
    OR (after->>'payment_attempt_id') = :'attempt_id'
  )
ORDER BY created_at ASC;
```

### 2.5 Duplicate provider reference / duplicate invoice checks

```sql
-- Duplicate reconciliation rows for the same provider order/payment (should be none;
-- if present, do not assume each row is a separate charge until provider verifies).
SELECT provider, provider_order_id, provider_payment_id, count(*) AS rows,
       array_agg(id ORDER BY created_at) AS reconciliation_ids,
       array_agg(DISTINCT reason) AS reasons
FROM payment_reconciliations
WHERE provider_order_id IS NOT NULL OR provider_payment_id IS NOT NULL
GROUP BY provider, provider_order_id, provider_payment_id
HAVING count(*) > 1;

-- Duplicate paid attempts for the same checkout (requires provider verification).
SELECT subscription_checkout_id, count(*) AS paid_attempts,
       array_agg(id ORDER BY created_at) AS attempt_ids,
       array_agg(provider_order_id) AS provider_order_ids
FROM payment_attempts
WHERE status = 'paid' AND subscription_checkout_id IS NOT NULL
GROUP BY subscription_checkout_id
HAVING count(*) > 1;

-- Duplicate checkout invoices (must be zero; migration 0132 prevents new ones).
SELECT checkout_id, count(*) AS invoice_count, array_agg(id) AS invoice_ids
FROM subscription_invoices
WHERE checkout_id IS NOT NULL
GROUP BY checkout_id
HAVING count(*) > 1;
```

## 3. Investigation procedure

1. **Pick the oldest open reconciliation** from 2.1 and capture the full context from 2.2–2.4 into the incident/reconciliation ticket (redact PII as required).
2. **Verify in the payment provider dashboard** using provider order ID and payment ID: confirm whether a real captured payment exists, amount, currency, status, whether it was already refunded, and whether multiple payments exist for the same checkout/order.
3. **Distinguish real payment vs duplicate webhook:**
   - The API deduplicates by provider order/attempt and idempotency key. A duplicate webhook for the same paid attempt normally creates no new reconciliation/invoice/activation (HTTP 200 duplicate).
   - Same `provider_payment_id` appearing across multiple attempts or multiple reconciliation rows is an anomaly: stop automated action, verify provider side, and escalate to finance/engineering (possible duplicate provider capture or legacy data).
   - A paid event for an obsolete checkout is a real payment requiring refund/credit decision even though activation is blocked.
4. **Verify the current checkout/subscription state:** ensure no newer active subscription or paid invoice for this tenant was overwritten. Check `subscriptions` current period and latest paid invoice. If a duplicate invoice exists, stop and escalate before any further action.
5. **Confirm coupon state:** a reconciliation must not consume extra coupon quota. If a quota overrun or duplicate redemption is observed, stop and escalate; do not manually decrement counters outside a reviewed workflow.

## 4. Decision policy by scenario

| Scenario | Activation? | Operator action |
|---|---|---|
| Late payment after expiry/obsolete checkout (`late_payment_obsolete_checkout`) | **Never activate** through this checkout. | Verify real payment in provider; refund via approved provider flow or record finance decision; mark reconciliation resolved/refunded through controlled audited workflow. If customer wants service, they must use a new valid checkout (or approved sales workflow). |
| Payment on failed/cancelled checkout (failed-then-paid) | **Never activate** the failed checkout. | Verify provider capture; refund or apply controlled credit; customer may create a new checkout. Do not revive the failed checkout. |
| Superseded checkout already paid | Do not activate a second subscription. | Verify whether a newer subscription is active; refund/credit duplicate payment; if both payments captured, refund the obsolete one first. |
| Duplicate paid webhook on a paid checkout | Already activated once; duplicate is idempotent. | No financial action if provider confirms a single capture. Record closure if a reconciliation row was created for a distinct second attempt. |
| Second distinct payment on already paid checkout | Do not create another invoice/activation. | Verify both captures with provider; refund the duplicate/unintended capture. |
| Provider order timeout/error (`provider_order_unresolved`) | Checkout was failed/cancelled and compensated; do not activate old checkout. | Check provider by checkout receipt ID / order ID in `details` or `provider_order_id`. If an order exists but was never paid, cancel it in provider; if paid, treat as obsolete payment and refund/reconcile. |
| Provider order created after checkout state changed (`provider_order_created_checkout_not_pending`) | Checkout remains in its newer state; do not activate old checkout. | Verify the remote order reference in provider; cancel/expire unused order or refund if paid; record outcome. |
| Coupon reservation invalid on pending checkout paid | Do not consume coupon quota; activation blocked. | Verify coupon expiry/invalid state and payment; refund/reconcile or customer re-checkout with valid coupon; escalate if coupon was wrongly released. |

### When refund is appropriate

- Provider confirms a captured/paid amount that is not associated with exactly one valid paid checkout/invoice and cannot be legitimately applied under an approved exception.
- Duplicate capture or obsolete checkout capture.
- Refund must be initiated in provider dashboard/API using approved credentials/authorized operator; staging must use test mode only. Never refund from staging or by editing local DB rows alone.

### When subscription activation is permitted

- Automatic activation occurs only through the normal verified payment flow on a `pending` checkout with a valid coupon reservation, or zero-value checkout activation.
- Do **not** manually set a checkout to `paid`, insert an invoice, or overwrite a subscription to activate a reconciliation. If an exception activation is approved by finance/product, it requires a separately reviewed, tested, audited application workflow/change (not direct SQL). Current release candidate has no operator HTTP endpoint to resolve `payment_reconciliations`; resolution state changes require controlled engineering change.

## 5. Recording decisions and safe retry

- Record decision in the reconciliation/incident ticket: provider verification evidence (order/payment IDs, captured/refunded amounts, timestamps), operator/approver, chosen action, customer communication reference (if any).
- Record decision in the application audit trail only through an authorized audited workflow. If a controlled administrator tool/workflow is later provided, it must update `payment_reconciliations.status` (`in_progress`, `refund_pending`, `refunded`, `resolved`, `dismissed`) and write `audit_logs` with correlation ID/reason; no direct SQL edits.
- **Safe retry:** re-sending the same provider webhook/event is safe/idempotent (same attempt/checkout returns duplicate; no extra invoice/activation; no duplicate reconciliation for same idempotency key). Do not create a fake second attempt or alter idempotency keys to force new rows.
- Repeated provider callbacks for the same payment must be verified by provider order/payment ID; if duplicate reconciliation rows are observed for same provider order/payment, treat as anomaly and escalate; do not process/refund each row independently without deduplication.
- Note low-severity audit dedupe behavior in frozen RC: repeated non-pending compensation calls can append duplicate `payment.checkout_compensated` audit rows while reconciliation remains idempotent. Operators should dedupe audit events by entity/reason/timestamp instead of assuming one audit row per reconciliation.

## 6. Escalation conditions

Escalate immediately to engineering/finance/security if any of the following:
- Provider confirms payment but no durable reconciliation record exists, or a paid payment is missing from both attempts and reconciliations.
- Duplicate `subscription_invoices.checkout_id` rows, multiple paid checkouts/invoices for same intended coupon purchase, or coupon quota exceeds campaign/customer limits.
- Same `provider_payment_id` or `provider_order_id` appears on multiple paid attempts/reconciliations with conflicting amounts/currencies.
- Refund was processed but reconciliation/provider status cannot be reconciled, or customer claims double charge.
- Webhook signature/auth anomalies, unexpected provider events, or reconciliation created for wrong tenant/checkout.
- Any need to change financial state outside the controlled application workflow or migration 0132 preflight failure.

## 7. Audit requirements

- All provider webhook events and lifecycle transitions are written to `audit_logs` with `correlation_id`; keep audit rows immutable.
- Ticket evidence must include: date/time UTC, operator/approver, tenant ID, checkout ID, attempt IDs, provider order/payment IDs, amounts/currency, provider verification reference, refund reference, reconciliation ID/status, and resolution decision.
- Never store provider API secrets, complete card data, or unnecessary customer PII in tickets/logs.
- Staging incidents must use synthetic/test data only. Production actions require explicit written production authorization and separation of duties (initiator vs approver/refund reviewer).
