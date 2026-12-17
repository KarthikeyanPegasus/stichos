package httpapi

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type compensationReconRow struct {
	ID              string
	Reason          string
	Status          string
	ProviderOrderID string
	IdempotencyKey  string
	Details         string
}

func compensationReconRows(t *testing.T, env *testEnv, tenantID, checkoutID string) []compensationReconRow {
	t.Helper()
	rows, err := env.pool.Query(t.Context(), `
		SELECT id::text, reason, status, COALESCE(provider_order_id,''), idempotency_key, details::text
		FROM payment_reconciliations
		WHERE tenant_id=$1 AND subscription_checkout_id=$2
		ORDER BY created_at, id`, tenantID, checkoutID)
	if err != nil {
		t.Fatalf("load reconciliation rows: %v", err)
	}
	defer rows.Close()
	var out []compensationReconRow
	for rows.Next() {
		var r compensationReconRow
		if err := rows.Scan(&r.ID, &r.Reason, &r.Status, &r.ProviderOrderID, &r.IdempotencyKey, &r.Details); err != nil {
			t.Fatalf("scan reconciliation row: %v", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate reconciliation rows: %v", err)
	}
	return out
}

func compensationAuditCount(t *testing.T, env *testEnv, tenantID, checkoutID, action string) int {
	t.Helper()
	var n int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND entity_id=$2 AND action=$3`,
		tenantID, checkoutID, action).Scan(&n); err != nil {
		t.Fatalf("count audit %s: %v", action, err)
	}
	return n
}

func compensationReconciliationAuditCount(t *testing.T, env *testEnv, tenantID string) int {
	t.Helper()
	var n int
	if err := env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='payment.reconciliation_recorded'`,
		tenantID).Scan(&n); err != nil {
		t.Fatalf("count reconciliation audit: %v", err)
	}
	return n
}

func prepareCompensationCheckout(t *testing.T, env *testEnv, tenantID, userID, planID, couponCode, orderID string) (string, string) {
	t.Helper()
	checkout := remediationCreateCheckout(t, env, tenantID, userID, planID, couponCode)
	attempt := remediationInsertAttempt(t, env, tenantID, checkout.ID, orderID, checkout.TotalAmount)
	return checkout.ID, attempt
}

func compensationCheckoutState(t *testing.T, env *testEnv, tenantID, checkoutID string) (checkoutStatus, attemptStatus string) {
	t.Helper()
	if err := env.pool.QueryRow(t.Context(), `SELECT status FROM subscription_checkouts WHERE tenant_id=$1 AND id=$2`,
		tenantID, checkoutID).Scan(&checkoutStatus); err != nil {
		t.Fatalf("load checkout state: %v", err)
	}
	_ = env.pool.QueryRow(t.Context(), `
		SELECT status FROM payment_attempts
		WHERE tenant_id=$1 AND subscription_checkout_id=$2
		ORDER BY created_at DESC LIMIT 1`, tenantID, checkoutID).Scan(&attemptStatus)
	return checkoutStatus, attemptStatus
}

func compensationCouponState(t *testing.T, env *testEnv, tenantID, couponCode string) (redemptionCount int, activeRedemptions int, redemptionStatus, paymentStatus string) {
	t.Helper()
	if err := env.pool.QueryRow(t.Context(), `SELECT redemption_count FROM crm_coupons WHERE code=$1`, couponCode).Scan(&redemptionCount); err != nil {
		t.Fatalf("load coupon count: %v", err)
	}
	_ = env.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM crm_coupon_redemptions
		WHERE coupon_code=$1 AND tenant_id=$2
		  AND redemption_status IN ('applied','redeemed','payment_completed')`, couponCode, tenantID).Scan(&activeRedemptions)
	_ = env.pool.QueryRow(t.Context(), `
		SELECT redemption_status, payment_status FROM crm_coupon_redemptions
		WHERE coupon_code=$1 AND tenant_id=$2 ORDER BY created_at DESC LIMIT 1`, couponCode, tenantID).
		Scan(&redemptionStatus, &paymentStatus)
	return
}

func assertNoCompensationFinancialSideEffects(t *testing.T, env *testEnv, tenantID string) {
	t.Helper()
	var invoices, activations int
	if err := env.pool.QueryRow(t.Context(), `SELECT count(*) FROM subscription_invoices WHERE tenant_id=$1`, tenantID).Scan(&invoices); err != nil {
		t.Fatalf("count invoices: %v", err)
	}
	if err := env.pool.QueryRow(t.Context(), `SELECT count(*) FROM subscription_events WHERE tenant_id=$1 AND event_type='checkout_paid'`, tenantID).Scan(&activations); err != nil {
		t.Fatalf("count activation events: %v", err)
	}
	if invoices != 0 || activations != 0 {
		t.Fatalf("compensation produced invoices=%d activations=%d, want 0/0", invoices, activations)
	}
	var status string
	if err := env.pool.QueryRow(t.Context(), `SELECT status FROM subscriptions WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 1`, tenantID).Scan(&status); err != nil {
		t.Fatalf("load subscription status: %v", err)
	}
	if status == "active" {
		t.Fatalf("compensation activated subscription")
	}
}

func assertSingleCompensationReconciliation(t *testing.T, env *testEnv, tenantID, checkoutID, wantReason, wantOrderID, wantKey string) compensationReconRow {
	t.Helper()
	rows := compensationReconRows(t, env, tenantID, checkoutID)
	if len(rows) != 1 {
		t.Fatalf("reconciliation rows = %d, want 1: %+v", len(rows), rows)
	}
	r := rows[0]
	if r.Status != "open" || r.Reason != wantReason || r.ProviderOrderID != wantOrderID || r.IdempotencyKey != wantKey {
		t.Fatalf("reconciliation row wrong: %+v (want open/%s/order=%s/key=%s)", r, wantReason, wantOrderID, wantKey)
	}
	if got := compensationAuditCount(t, env, tenantID, checkoutID, "payment.checkout_compensated"); got != 1 {
		t.Fatalf("payment.checkout_compensated audit rows = %d, want 1", got)
	}
	if got := compensationReconciliationAuditCount(t, env, tenantID); got != 1 {
		t.Fatalf("payment.reconciliation_recorded audit rows = %d, want 1", got)
	}
	var auditReconID string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT COALESCE(after_json->>'reconciliation_id','') FROM audit_logs
		WHERE tenant_id=$1 AND entity_id=$2 AND action='payment.checkout_compensated'
		ORDER BY created_at DESC LIMIT 1`, tenantID, checkoutID).Scan(&auditReconID); err != nil {
		t.Fatalf("load compensation audit reconciliation_id: %v", err)
	}
	if auditReconID != r.ID {
		t.Fatalf("compensation audit reconciliation_id = %q, want %q", auditReconID, r.ID)
	}
	return r
}

func TestDEFRC01CompensationReconciliationIdempotency(t *testing.T) {
	t.Run("1_PendingCheckoutCompensation", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "DRC1", 5, 5)
		planID := remediationPlanID(t, env, "starter")
		checkoutID, _ := prepareCompensationCheckout(t, env, tenantID, userID, planID, "DRC1", "order_drc_pending")
		api := &API{pool: env.pool}
		if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
			"provider_order_creation_failed", checkoutStatusFailed, true, "order_drc_pending",
			map[string]any{"timeout": false, "provider_order_id": "order_drc_pending"}); err != nil {
			t.Fatalf("pending compensation: %v", err)
		}
		status, attempt := compensationCheckoutState(t, env, tenantID, checkoutID)
		if status != checkoutStatusFailed || attempt != "cancelled" {
			t.Fatalf("checkout/attempt state = %s/%s, want failed/cancelled", status, attempt)
		}
		quota, active, redStatus, payStatus := compensationCouponState(t, env, tenantID, "DRC1")
		if quota != 0 || active != 0 || redStatus != "cancelled" || payStatus != "not_applicable" {
			t.Fatalf("coupon state quota=%d active=%d red=%s pay=%s, want 0/0/cancelled/not_applicable", quota, active, redStatus, payStatus)
		}
		r := assertSingleCompensationReconciliation(t, env, tenantID, checkoutID, "provider_order_unresolved", "order_drc_pending", "checkout:"+checkoutID+":unbound_order:order_drc_pending")
		var auditReconID, auditDetailsReconID string
		if err := env.pool.QueryRow(t.Context(), `
			SELECT COALESCE(after_json->>'reconciliation_id',''), COALESCE(after_json->'details'->>'reconciliation_id','')
			FROM audit_logs
			WHERE tenant_id=$1 AND entity_id=$2 AND action='payment.checkout_compensated'
			ORDER BY created_at DESC LIMIT 1`, tenantID, checkoutID).Scan(&auditReconID, &auditDetailsReconID); err != nil {
			t.Fatalf("load compensation audit reconciliation_id: %v", err)
		}
		if auditReconID != r.ID || auditDetailsReconID != r.ID {
			t.Fatalf("compensation audit reconciliation_id = %q / details=%q, want %q", auditReconID, auditDetailsReconID, r.ID)
		}
		assertNoCompensationFinancialSideEffects(t, env, tenantID)
	})

	t.Run("2_RepeatedPendingCompensation", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "DRC2", 5, 5)
		planID := remediationPlanID(t, env, "starter")
		checkoutID, _ := prepareCompensationCheckout(t, env, tenantID, userID, planID, "DRC2", "order_drc_repeat_pending")
		api := &API{pool: env.pool}
		for i := 0; i < 2; i++ {
			if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
				"provider_order_creation_failed", checkoutStatusFailed, true, "order_drc_repeat_pending",
				map[string]any{"timeout": false, "provider_order_id": "order_drc_repeat_pending"}); err != nil {
				t.Fatalf("compensation %d: %v", i, err)
			}
		}
		status, attempt := compensationCheckoutState(t, env, tenantID, checkoutID)
		if status != checkoutStatusFailed || attempt != "cancelled" {
			t.Fatalf("checkout/attempt state = %s/%s, want failed/cancelled", status, attempt)
		}
		quota, active, _, _ := compensationCouponState(t, env, tenantID, "DRC2")
		if quota != 0 || active != 0 {
			t.Fatalf("coupon quota=%d active=%d, want 0/0", quota, active)
		}
		assertSingleCompensationReconciliation(t, env, tenantID, checkoutID, "provider_order_unresolved", "order_drc_repeat_pending", "checkout:"+checkoutID+":unbound_order:order_drc_repeat_pending")
		assertNoCompensationFinancialSideEffects(t, env, tenantID)
	})

	t.Run("3_PendingToNonPendingTransitionThenCompensation", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "DRC3", 5, 5)
		planID := remediationPlanID(t, env, "starter")
		checkoutID, _ := prepareCompensationCheckout(t, env, tenantID, userID, planID, "DRC3", "order_drc_transition")
		api := &API{pool: env.pool}
		if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
			"provider_order_creation_failed", checkoutStatusFailed, true, "order_drc_transition",
			map[string]any{"timeout": false}); err != nil {
			t.Fatalf("initial pending compensation: %v", err)
		}
		firstRows := compensationReconRows(t, env, tenantID, checkoutID)
		if len(firstRows) != 1 {
			t.Fatalf("initial reconciliation rows = %d, want 1", len(firstRows))
		}
		// Simulate a further deliberate checkout state transition without changing
		// the durable reconciliation identity.
		if _, err := env.pool.Exec(t.Context(), `
			UPDATE subscription_checkouts SET status='superseded', status_reason='test_after_compensation', updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, checkoutID); err != nil {
			t.Fatalf("simulate transition: %v", err)
		}
		if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
			"provider_order_persist_failed", checkoutStatusFailed, true, "order_drc_transition",
			map[string]any{"timeout": false}); err != nil {
			t.Fatalf("post-transition compensation: %v", err)
		}
		status, _ := compensationCheckoutState(t, env, tenantID, checkoutID)
		if status != checkoutStatusSuperseded {
			t.Fatalf("checkout status = %s, want superseded (non-pending state preserved)", status)
		}
		r := assertSingleCompensationReconciliation(t, env, tenantID, checkoutID, "provider_order_unresolved", "order_drc_transition", "checkout:"+checkoutID+":unbound_order:order_drc_transition")
		if r.ID != firstRows[0].ID {
			t.Fatalf("reconciliation ID changed: before=%s after=%s", firstRows[0].ID, r.ID)
		}
		quota, active, _, _ := compensationCouponState(t, env, tenantID, "DRC3")
		if quota != 0 || active != 0 {
			t.Fatalf("coupon quota=%d active=%d, want 0/0", quota, active)
		}
		assertNoCompensationFinancialSideEffects(t, env, tenantID)
	})

	t.Run("4_RepeatedNonPendingCompensation", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "DRC4", 5, 5)
		planID := remediationPlanID(t, env, "starter")
		checkoutID, _ := prepareCompensationCheckout(t, env, tenantID, userID, planID, "DRC4", "order_drc_nonpending")
		if _, err := env.pool.Exec(t.Context(), `
			UPDATE subscription_checkouts SET status='superseded', status_reason='test_nonpending', updated_at=now()
			WHERE tenant_id=$1 AND id=$2`, tenantID, checkoutID); err != nil {
			t.Fatalf("seed non-pending transition: %v", err)
		}
		api := &API{pool: env.pool}
		for i := 0; i < 2; i++ {
			if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
				"provider_order_persist_failed", checkoutStatusFailed, true, "order_drc_nonpending",
				map[string]any{"timeout": false}); err != nil {
				t.Fatalf("non-pending compensation %d: %v", i, err)
			}
		}
		status, _ := compensationCheckoutState(t, env, tenantID, checkoutID)
		if status != checkoutStatusSuperseded {
			t.Fatalf("checkout status = %s, want superseded preserved", status)
		}
		assertSingleCompensationReconciliation(t, env, tenantID, checkoutID, "provider_order_created_checkout_not_pending", "order_drc_nonpending", "checkout:"+checkoutID+":unbound_order:order_drc_nonpending")
		assertNoCompensationFinancialSideEffects(t, env, tenantID)
	})

	t.Run("5_SameProviderOrderDifferentCompensationReasons", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "DRC5", 5, 5)
		planID := remediationPlanID(t, env, "starter")
		checkoutID, _ := prepareCompensationCheckout(t, env, tenantID, userID, planID, "DRC5", "order_drc_reasons")
		api := &API{pool: env.pool}
		if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
			"provider_order_creation_timeout", checkoutStatusFailed, true, "order_drc_reasons",
			map[string]any{"timeout": true}); err != nil {
			t.Fatalf("initial compensation: %v", err)
		}
		first := compensationReconRows(t, env, tenantID, checkoutID)
		if len(first) != 1 {
			t.Fatalf("initial reconciliation rows = %d, want 1", len(first))
		}
		for _, reason := range []string{"provider_order_creation_failed", "provider_order_persist_failed", "late_reconcile_retry"} {
			if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
				reason, checkoutStatusFailed, true, "order_drc_reasons",
				map[string]any{"timeout": false}); err != nil {
				t.Fatalf("retry compensation reason %s: %v", reason, err)
			}
		}
		if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
			"provider_order_retry_trim", checkoutStatusFailed, true, "  order_drc_reasons  ",
			map[string]any{"timeout": false}); err != nil {
			t.Fatalf("retry compensation with whitespace order: %v", err)
		}
		r := assertSingleCompensationReconciliation(t, env, tenantID, checkoutID, "provider_order_unresolved", "order_drc_reasons", "checkout:"+checkoutID+":unbound_order:order_drc_reasons")
		if r.ID != first[0].ID || r.Reason != first[0].Reason || r.IdempotencyKey != first[0].IdempotencyKey {
			t.Fatalf("original reconciliation identity not preserved: first=%+v after=%+v", first[0], r)
		}
		assertNoCompensationFinancialSideEffects(t, env, tenantID)
	})

	t.Run("5b_NoProviderOrderCheckoutScopedIdentity", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "DRC5B", 5, 5)
		planID := remediationPlanID(t, env, "starter")
		checkoutID, _ := prepareCompensationCheckout(t, env, tenantID, userID, planID, "DRC5B", "order_drc_unused_for_no_order")
		api := &API{pool: env.pool}
		if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
			"provider_order_creation_timeout", checkoutStatusFailed, true, "",
			map[string]any{"timeout": true}); err != nil {
			t.Fatalf("initial no-order compensation: %v", err)
		}
		for _, reason := range []string{"provider_order_creation_failed", "late_reconcile_retry"} {
			if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
				reason, checkoutStatusFailed, true, "", map[string]any{"timeout": false}); err != nil {
				t.Fatalf("no-order retry reason %s: %v", reason, err)
			}
		}
		assertSingleCompensationReconciliation(t, env, tenantID, checkoutID, "provider_order_unresolved", "", "checkout:"+checkoutID+":unbound_order")
		assertNoCompensationFinancialSideEffects(t, env, tenantID)
	})

	t.Run("6_DifferentProviderOrdersSameCheckout", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "DRC6", 5, 5)
		planID := remediationPlanID(t, env, "starter")
		checkoutID, _ := prepareCompensationCheckout(t, env, tenantID, userID, planID, "DRC6", "order_drc_first")
		api := &API{pool: env.pool}
		if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
			"provider_order_persist_failed", checkoutStatusFailed, true, "order_drc_first",
			map[string]any{"timeout": false}); err != nil {
			t.Fatalf("first order compensation: %v", err)
		}
		if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
			"provider_order_persist_failed", checkoutStatusFailed, true, "order_drc_second",
			map[string]any{"timeout": false}); err != nil {
			t.Fatalf("second order compensation: %v", err)
		}
		rows := compensationReconRows(t, env, tenantID, checkoutID)
		if len(rows) != 2 {
			t.Fatalf("reconciliation rows for two provider orders = %d, want 2: %+v", len(rows), rows)
		}
		seen := map[string]bool{}
		for _, r := range rows {
			if r.Status != "open" || !strings.HasPrefix(r.IdempotencyKey, "checkout:"+checkoutID+":unbound_order:") {
				t.Fatalf("unexpected reconciliation row for distinct order: %+v", r)
			}
			seen[r.ProviderOrderID] = true
		}
		if !seen["order_drc_first"] || !seen["order_drc_second"] {
			t.Fatalf("distinct provider orders not both reconciled: %v", seen)
		}
		if got := compensationAuditCount(t, env, tenantID, checkoutID, "payment.checkout_compensated"); got != 2 {
			t.Fatalf("compensation audit rows for two new reconciliation operations = %d, want 2", got)
		}
		if got := compensationReconciliationAuditCount(t, env, tenantID); got != 2 {
			t.Fatalf("reconciliation recorded audit rows for two new operations = %d, want 2", got)
		}
		assertNoCompensationFinancialSideEffects(t, env, tenantID)
	})

	t.Run("7_ConcurrentCompensationCalls_50Iterations", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "DRC7", 5, 5)
		planID := remediationPlanID(t, env, "starter")
		api := &API{pool: env.pool}
		const iterations = 50
		for i := 0; i < iterations; i++ {
			orderID := fmt.Sprintf("order_drc_concurrent_%02d", i)
			checkout := remediationCreateCheckout(t, env, tenantID, userID, planID, "")
			remediationInsertAttempt(t, env, tenantID, checkout.ID, orderID, checkout.TotalAmount)
			const workers = 4
			start := make(chan struct{})
			var wg sync.WaitGroup
			errs := make([]error, workers)
			for w := 0; w < workers; w++ {
				wg.Add(1)
				go func(w int) {
					defer wg.Done()
					<-start
					errs[w] = api.compensatePendingCheckout(context.Background(), tenantID, checkout.ID, "razorpay",
						"provider_order_creation_failed", checkoutStatusFailed, true, orderID,
						map[string]any{"timeout": false})
				}(w)
			}
			close(start)
			wg.Wait()
			for w, err := range errs {
				if err != nil {
					t.Fatalf("iteration %d worker %d compensation error: %v", i, w, err)
				}
			}
			rows := compensationReconRows(t, env, tenantID, checkout.ID)
			if len(rows) != 1 {
				t.Fatalf("iteration %d reconciliation rows = %d, want 1: %+v", i, len(rows), rows)
			}
			wantKey := "checkout:" + checkout.ID + ":unbound_order:" + orderID
			if rows[0].Status != "open" || rows[0].ProviderOrderID != orderID || rows[0].IdempotencyKey != wantKey {
				t.Fatalf("iteration %d reconciliation row wrong: %+v", i, rows[0])
			}
			if got := compensationAuditCount(t, env, tenantID, checkout.ID, "payment.checkout_compensated"); got != 1 {
				t.Fatalf("iteration %d compensation audit rows = %d, want 1", i, got)
			}
			if got := compensationReconciliationAuditCount(t, env, tenantID); got != i+1 {
				t.Fatalf("iteration %d reconciliation recorded audit rows = %d, want %d", i, got, i+1)
			}
			status, attempt := compensationCheckoutState(t, env, tenantID, checkout.ID)
			if status != checkoutStatusFailed || attempt != "cancelled" {
				t.Fatalf("iteration %d checkout/attempt = %s/%s, want failed/cancelled", i, status, attempt)
			}
		}
		assertNoCompensationFinancialSideEffects(t, env, tenantID)
	})

	t.Run("8_TransactionRollback", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "DRC8", 5, 5)
		planID := remediationPlanID(t, env, "starter")
		checkoutID, _ := prepareCompensationCheckout(t, env, tenantID, userID, planID, "DRC8", "order_drc_rollback")
		api := &API{pool: env.pool}
		tooLong := strings.Repeat("x", 250)
		if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
			"provider_order_creation_failed", checkoutStatusFailed, true, tooLong,
			map[string]any{"timeout": false}); err == nil {
			t.Fatalf("compensation with oversized provider order did not fail")
		}
		// The whole compensation transaction must roll back: no status change,
		// attempts canceled, reservation release or orphan reconciliation/audit.
		status, attempt := compensationCheckoutState(t, env, tenantID, checkoutID)
		if status != checkoutStatusPending || attempt != "created" {
			t.Fatalf("rollback left checkout/attempt = %s/%s, want pending/created", status, attempt)
		}
		quota, active, redStatus, payStatus := compensationCouponState(t, env, tenantID, "DRC8")
		if quota != 1 || active != 1 || redStatus != "applied" || payStatus != "pending" {
			t.Fatalf("rollback left coupon quota=%d active=%d red=%s pay=%s, want 1/1/applied/pending", quota, active, redStatus, payStatus)
		}
		if rows := compensationReconRows(t, env, tenantID, checkoutID); len(rows) != 0 {
			t.Fatalf("rollback left reconciliation rows: %+v", rows)
		}
		if got := compensationAuditCount(t, env, tenantID, checkoutID, "payment.checkout_compensated"); got != 0 {
			t.Fatalf("rollback left %d compensation audit rows", got)
		}
		if got := compensationReconciliationAuditCount(t, env, tenantID); got != 0 {
			t.Fatalf("rollback left %d reconciliation audit rows", got)
		}
		// Retrying with a valid identity succeeds cleanly.
		if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
			"provider_order_creation_failed", checkoutStatusFailed, true, "order_drc_rollback_valid",
			map[string]any{"timeout": false}); err != nil {
			t.Fatalf("retry compensation after rollback: %v", err)
		}
		status, attempt = compensationCheckoutState(t, env, tenantID, checkoutID)
		if status != checkoutStatusFailed || attempt != "cancelled" {
			t.Fatalf("post-rollback retry state = %s/%s, want failed/cancelled", status, attempt)
		}
		quota, active, _, _ = compensationCouponState(t, env, tenantID, "DRC8")
		if quota != 0 || active != 0 {
			t.Fatalf("post-rollback coupon quota=%d active=%d, want 0/0", quota, active)
		}
		assertSingleCompensationReconciliation(t, env, tenantID, checkoutID, "provider_order_unresolved", "order_drc_rollback_valid", "checkout:"+checkoutID+":unbound_order:order_drc_rollback_valid")
		assertNoCompensationFinancialSideEffects(t, env, tenantID)
	})

	t.Run("9_ReconciliationRetry", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "DRC9", 5, 5)
		planID := remediationPlanID(t, env, "starter")
		checkoutID, _ := prepareCompensationCheckout(t, env, tenantID, userID, planID, "DRC9", "order_drc_retry")
		api := &API{pool: env.pool}
		if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
			"provider_order_creation_failed", checkoutStatusFailed, true, "order_drc_retry",
			map[string]any{"timeout": false}); err != nil {
			t.Fatalf("initial compensation: %v", err)
		}
		first := assertSingleCompensationReconciliation(t, env, tenantID, checkoutID, "provider_order_unresolved", "order_drc_retry", "checkout:"+checkoutID+":unbound_order:order_drc_retry")
		// Simulate retry from a new API instance/durable DB state.
		retryAPI := &API{pool: env.pool}
		for i := 0; i < 3; i++ {
			if err := retryAPI.compensatePendingCheckout(context.Background(), tenantID, checkoutID, "razorpay",
				"provider_order_persist_failed", checkoutStatusFailed, true, "order_drc_retry",
				map[string]any{"timeout": false}); err != nil {
				t.Fatalf("reconciliation retry %d: %v", i, err)
			}
		}
		again := assertSingleCompensationReconciliation(t, env, tenantID, checkoutID, "provider_order_unresolved", "order_drc_retry", "checkout:"+checkoutID+":unbound_order:order_drc_retry")
		if again.ID != first.ID {
			t.Fatalf("reconciliation retry changed ID: %s -> %s", first.ID, again.ID)
		}
		if again.Details != first.Details {
			t.Fatalf("reconciliation retry changed details: %s -> %s", first.Details, again.Details)
		}
		assertNoCompensationFinancialSideEffects(t, env, tenantID)
	})

	t.Run("10_LatePaymentAndFailedLifecycleRegression", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "DRC10", 5, 5)
		planID := remediationPlanID(t, env, "starter")
		checkoutID, attemptID := prepareCompensationCheckout(t, env, tenantID, userID, planID, "DRC10", "plink_drc_late")
		remediationExpire(t, env, time.Now().Add(48*time.Hour))
		code, body := remediationWebhook(t, env, "remediation-webhook-secret", "payment_link.paid", "plink_drc_late", "paid")
		if code != 200 {
			t.Fatalf("late paid webhook: %d %s", code, body)
		}
		before := remediationSnapshotState(t, env, tenantID, "DRC10")
		if before.Checkouts[checkoutID] != checkoutStatusReconciliationRequired || before.Attempts[attemptID] != "reconciliation_required" ||
			before.CouponRedemptionCount != 0 || before.PaidInvoices != 0 || before.ActivationEvents != 0 || before.Reconciliations != 1 {
			t.Fatalf("late payment regression state wrong: %+v", before)
		}
		code, body = remediationWebhook(t, env, "remediation-webhook-secret", "payment_link.paid", "plink_drc_late", "paid")
		if code != 200 {
			t.Fatalf("duplicate late paid webhook: %d %s", code, body)
		}
		after := remediationSnapshotState(t, env, tenantID, "DRC10")
		if !reflect.DeepEqual(after, before) {
			t.Fatalf("duplicate late paid webhook mutated state: before=%+v after=%+v", before, after)
		}
	})

	t.Run("11_LegacyEmptyOrderReconciliationRowReuse", func(t *testing.T) {
		env, _, _, _, tenantID, userID := remediationSetupCase(t, "DRC11", 5, 5)
		planID := remediationPlanID(t, env, "starter")
		checkoutID, _ := prepareCompensationCheckout(t, env, tenantID, userID, planID, "DRC11", "order_drc_legacy")
		legacyKey := "checkout:" + checkoutID + ":provider_unresolved:provider_order_creation_timeout"
		var legacyID string
		if err := env.pool.QueryRow(t.Context(), `
			INSERT INTO payment_reconciliations
				(tenant_id, subscription_checkout_id, reason, status, provider, idempotency_key)
			VALUES ($1,$2,'provider_order_unresolved','open','razorpay',$3)
			RETURNING id::text`, tenantID, checkoutID, legacyKey).Scan(&legacyID); err != nil {
			t.Fatalf("seed legacy empty-order reconciliation: %v", err)
		}
		api := &API{pool: env.pool}
		if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
			"provider_order_creation_failed", checkoutStatusFailed, true, "",
			map[string]any{"timeout": false}); err != nil {
			t.Fatalf("pending compensation with legacy row: %v", err)
		}
		if err := api.compensatePendingCheckout(t.Context(), tenantID, checkoutID, "razorpay",
			"late_reconcile_retry", checkoutStatusFailed, true, "",
			map[string]any{"timeout": false}); err != nil {
			t.Fatalf("repeat compensation with legacy row: %v", err)
		}
		rows := compensationReconRows(t, env, tenantID, checkoutID)
		if len(rows) != 1 || rows[0].ID != legacyID || rows[0].Reason != "provider_order_unresolved" || rows[0].IdempotencyKey != legacyKey || rows[0].Status != "open" {
			t.Fatalf("legacy empty-order reconciliation not preserved: %+v want id=%s key=%s", rows, legacyID, legacyKey)
		}
		if got := compensationAuditCount(t, env, tenantID, checkoutID, "payment.checkout_compensated"); got != 1 {
			t.Fatalf("legacy empty-order compensation audit rows = %d, want 1", got)
		}
		if got := compensationReconciliationAuditCount(t, env, tenantID); got != 0 {
			t.Fatalf("legacy pre-existing row unexpectedly produced %d reconciliation_recorded audits", got)
		}
		var auditReconID string
		if err := env.pool.QueryRow(t.Context(), `
			SELECT COALESCE(after_json->>'reconciliation_id','') FROM audit_logs
			WHERE tenant_id=$1 AND entity_id=$2 AND action='payment.checkout_compensated'
			ORDER BY created_at DESC LIMIT 1`, tenantID, checkoutID).Scan(&auditReconID); err != nil {
			t.Fatalf("load legacy audit reconciliation_id: %v", err)
		}
		if auditReconID != legacyID {
			t.Fatalf("legacy audit reconciliation_id = %q, want %q", auditReconID, legacyID)
		}
		status, attempt := compensationCheckoutState(t, env, tenantID, checkoutID)
		if status != checkoutStatusFailed || attempt != "cancelled" {
			t.Fatalf("legacy compensation state = %s/%s, want failed/cancelled", status, attempt)
		}
		quota, active, _, _ := compensationCouponState(t, env, tenantID, "DRC11")
		if quota != 0 || active != 0 {
			t.Fatalf("legacy compensation coupon quota=%d active=%d, want 0/0", quota, active)
		}
		assertNoCompensationFinancialSideEffects(t, env, tenantID)
	})
}

func TestDEFRC01CompensationReconciliationIdentity(t *testing.T) {
	cases := []struct {
		name    string
		orderID string
		wantOrd string
		wantKey string
	}{
		{"trimmed_order", "order_123", "order_123", "checkout:chk_1:unbound_order:order_123"},
		{"whitespace_order", "  order_123  ", "order_123", "checkout:chk_1:unbound_order:order_123"},
		{"empty_order", "", "", "checkout:chk_1:unbound_order"},
		{"blank_order", "   ", "", "checkout:chk_1:unbound_order"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ord, key := compensationReconciliationIdentity("chk_1", tc.orderID)
			if ord != tc.wantOrd || key != tc.wantKey {
				t.Fatalf("compensationReconciliationIdentity(%q) = (%q,%q), want (%q,%q)", tc.orderID, ord, key, tc.wantOrd, tc.wantKey)
			}
		})
	}
}
