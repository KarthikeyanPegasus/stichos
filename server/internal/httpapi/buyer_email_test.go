package httpapi

import (
	"context"
	"strings"
	"testing"

	"github.com/sewio/sewio/internal/notify"
)

type captureEmailSender struct {
	messages []notify.Message
}

func (s *captureEmailSender) Channel() string { return "email" }

func (s *captureEmailSender) Send(_ context.Context, message notify.Message) (string, error) {
	s.messages = append(s.messages, message)
	return "fake-message-id", nil
}

func TestBuyerEmailWorkerRendersAndSends(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	registered := env.register(t, "emailworker@sewio.test", "SuperSecret123", "Email Owner", "Email Works")
	tenantID := registered.Data.ActiveTenant.ID

	if _, err := env.pool.Exec(t.Context(), `
		INSERT INTO buyer_email_outbox (tenant_id, to_email, template_key, payload)
		VALUES ($1, 'buyer@email.test', 'buyer.order_status',
		        '{"order_number":"ORD-777","status":"in_production","supplier":"Email Works","slug":"email-works"}')`,
		tenantID); err != nil {
		t.Fatalf("queue email: %v", err)
	}
	sender := &captureEmailSender{}
	if err := notify.NewBuyerEmailWorker(env.pool, sender, "https://order.test").ProcessOnce(t.Context()); err != nil {
		t.Fatalf("worker: %v", err)
	}
	if len(sender.messages) != 1 {
		t.Fatalf("sent messages = %d, want 1", len(sender.messages))
	}
	if !strings.Contains(sender.messages[0].Subject, "ORD-777") || !strings.Contains(sender.messages[0].Body, "In production") {
		t.Fatalf("unexpected email: %+v", sender.messages[0])
	}
	var status string
	if err := env.pool.QueryRow(t.Context(), `
		SELECT status FROM buyer_email_outbox WHERE tenant_id = $1`, tenantID).Scan(&status); err != nil {
		t.Fatalf("read outbox: %v", err)
	}
	if status != "sent" {
		t.Fatalf("outbox status = %s, want sent", status)
	}
}
