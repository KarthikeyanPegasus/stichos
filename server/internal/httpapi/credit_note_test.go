package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestCreditAndDebitNotes(t *testing.T) {
	env := newTestEnv(t, nil, nil)
	reg := env.register(t, "notes@sewio.test", "SuperSecret123", "Notes Owner", "Notes Works")
	token := reg.Data.SessionToken

	resp, body := env.do(t, http.MethodPost, "/api/v1/customers", token, map[string]any{"name": "Note Customer"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("customer: %d %s", resp.StatusCode, body)
	}
	var customerOut struct {
		Data customer `json:"data"`
	}
	_ = json.Unmarshal(body, &customerOut)
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices", token, map[string]any{
		"customer_id":  customerOut.Data.ID,
		"invoice_date": time.Now().Format("2006-01-02"),
		"due_date":     time.Now().AddDate(0, 0, 30).Format("2006-01-02"),
		"lines":        []map[string]string{{"description": "Note test", "quantity": "10", "unit_rate": "100", "tax_rate": "18"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invoice: %d %s", resp.StatusCode, body)
	}
	var invoiceOut struct {
		Data invoice `json:"data"`
	}
	_ = json.Unmarshal(body, &invoiceOut)
	invoiceID := invoiceOut.Data.ID
	resp, body = env.do(t, http.MethodPost, "/api/v1/invoices/"+invoiceID+"/issue", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue invoice: %d %s", resp.StatusCode, body)
	}

	createNote := func(noteType, quantity, rate, tax string) creditNote {
		resp, body := env.do(t, http.MethodPost, "/api/v1/credit-notes", token, map[string]any{
			"note_type": noteType, "customer_id": customerOut.Data.ID, "invoice_id": invoiceID,
			"note_date": time.Now().Format("2006-01-02"), "reason": "Adjustment",
			"lines": []map[string]string{{"description": "Adjustment line", "quantity": quantity,
				"unit_rate": rate, "tax_rate": tax}},
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("%s note: %d %s", noteType, resp.StatusCode, body)
		}
		var out struct {
			Data creditNote `json:"data"`
		}
		_ = json.Unmarshal(body, &out)
		return out.Data
	}

	credit := createNote("credit", "2", "100", "18")
	if !decimal.RequireFromString(credit.GrandTotal).Equal(decimal.RequireFromString("236")) ||
		!strings.HasPrefix(credit.NoteNumber, "CN-") || credit.Status != "draft" {
		t.Fatalf("credit note: %+v", credit)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/credit-notes/"+credit.ID+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue credit: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/invoices/"+invoiceID, token, nil)
	if !strings.Contains(string(body), `"credit_total":"236.0000"`) ||
		!strings.Contains(string(body), `"outstanding":"944.0000"`) {
		t.Fatalf("invoice after credit: %s", body)
	}

	debit := createNote("debit", "1", "50", "0")
	if !strings.HasPrefix(debit.NoteNumber, "DN-") {
		t.Fatalf("debit note number: %s", debit.NoteNumber)
	}
	resp, body = env.do(t, http.MethodPost, "/api/v1/credit-notes/"+debit.ID+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issue debit: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/invoices/"+invoiceID, token, nil)
	if !strings.Contains(string(body), `"debit_total":"50.0000"`) ||
		!strings.Contains(string(body), `"outstanding":"994.0000"`) {
		t.Fatalf("invoice after debit: %s", body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/credit-notes/"+credit.ID+"/pdf", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("credit note pdf: %d %q", resp.StatusCode, body[:min(8, len(body))])
	}

	// Over-credit is rejected at issue time.
	over := createNote("credit", "100", "100", "18")
	resp, body = env.do(t, http.MethodPost, "/api/v1/credit-notes/"+over.ID+"/issue", token, map[string]any{})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "OVER_CREDIT") {
		t.Fatalf("over-credit: %d %s", resp.StatusCode, body)
	}

	// Voiding the credit restores the receivable.
	resp, body = env.do(t, http.MethodPost, "/api/v1/credit-notes/"+credit.ID+"/void", token, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("void credit: %d %s", resp.StatusCode, body)
	}
	resp, body = env.do(t, http.MethodGet, "/api/v1/invoices/"+invoiceID, token, nil)
	if !strings.Contains(string(body), `"credit_total":"0.0000"`) ||
		!strings.Contains(string(body), `"outstanding":"1230.0000"`) {
		t.Fatalf("invoice after void: %s", body)
	}

	resp, body = env.do(t, http.MethodGet, "/api/v1/credit-notes?type=credit", token, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), credit.NoteNumber) ||
		strings.Contains(string(body), debit.NoteNumber) {
		t.Fatalf("credit notes list: %d %s", resp.StatusCode, body)
	}
}
