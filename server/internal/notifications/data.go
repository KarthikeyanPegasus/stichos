package notifications

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// EventContext carries template data plus internal routing identifiers used by
// the engine to resolve customer recipients. Internal fields are never injected
// into template data automatically.
type EventContext struct {
	Data          map[string]any
	CustomerID    string
	CustomerEmail string
	CustomerName  string
	OrderID       string
	InvoiceID     string
	WorkOrderID   string
}

func trimNumeric(value string) string {
	value = strings.TrimSpace(value)
	if strings.Contains(value, ".") {
		value = strings.TrimRight(value, "0")
		value = strings.TrimRight(value, ".")
	}
	if value == "" || value == "-" {
		return "0"
	}
	return value
}

func formatQuantity(value string) string {
	return trimNumeric(value)
}

func formatAmount(currency, value string) string {
	value = trimNumeric(value)
	number, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return strings.TrimSpace(currency + " " + value)
	}
	negative := number < 0
	number = math.Abs(number)
	formatted := strconv.FormatFloat(number, 'f', 2, 64)
	parts := strings.SplitN(formatted, ".", 2)
	whole := parts[0]
	var grouped []string
	for len(whole) > 3 {
		grouped = append([]string{whole[len(whole)-3:]}, grouped...)
		whole = whole[:len(whole)-3]
	}
	grouped = append([]string{whole}, grouped...)
	out := strings.Join(grouped, ",")
	if len(parts) == 2 {
		out += "." + parts[1]
	}
	if negative {
		out = "-" + out
	}
	if currency == "" {
		return out
	}
	return currency + " " + out
}

func formatDateValue(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.Format("02 Jan 2006")
}

func payloadString(payload map[string]any, key string) string {
	value, ok := payload[key]
	if !ok || value == nil {
		return ""
	}
	switch t := value.(type) {
	case string:
		return t
	case float64:
		if t == math.Trunc(t) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	case json.Number:
		return t.String()
	default:
		return fmt.Sprint(value)
	}
}

func humanizeStatus(value string) string {
	value = strings.TrimSpace(strings.ReplaceAll(value, "_", " "))
	if value == "" {
		return ""
	}
	return strings.ToUpper(value[:1]) + value[1:]
}

// BuildEventContext loads real business data for the event payload. Missing
// entities are tolerated so a deleted record still produces a safe generic
// notification instead of failing the worker.
func BuildEventContext(ctx context.Context, q querier, tenantID, eventKey, aggregateType, aggregateID string,
	rawPayload []byte, def EventDef, title, body, appURL string) EventContext {
	payload := map[string]any{}
	if len(rawPayload) > 0 {
		_ = json.Unmarshal(rawPayload, &payload)
	}
	data := map[string]any{
		"notification_title": title,
		"notification_body":  body,
		"event_name":         def.Name,
		"event_description":  def.Description,
		"application_url":    appURL,
		"order_items":        []OrderItem{},
		"timestamp":          time.Now().UTC().Format("02 Jan 2006 15:04 MST"),
	}
	for key := range payload {
		if text := payloadString(payload, key); text != "" {
			data[key] = text
		}
	}
	ctxResult := EventContext{Data: data}

	// Organization identity and optional logo from workspace settings.
	var orgName, orgLogo string
	if err := q.QueryRow(ctx, `
		SELECT display_name,
		       COALESCE(settings->>'logo_url', settings #>> '{branding,logo_url}', '')
		FROM tenants WHERE id=$1`, tenantID).Scan(&orgName, &orgLogo); err == nil {
		data["organization_name"] = orgName
		if orgLogo != "" {
			ctxResult.Data["organization_logo"] = orgLogo
		}
	}

	orderID := payloadString(payload, "order_id")
	if orderID == "" && aggregateType == "sales_order" {
		orderID = aggregateID
	}
	invoiceID := ""
	if aggregateType == "sales_invoice" {
		invoiceID = aggregateID
	} else if value := payloadString(payload, "invoice_id"); value != "" {
		invoiceID = value
	}
	receiptID := ""
	if aggregateType == "customer_receipt" {
		receiptID = aggregateID
	}
	workOrderID := ""
	if aggregateType == "work_order" {
		workOrderID = aggregateID
	} else if value := payloadString(payload, "work_order_id"); value != "" {
		workOrderID = value
	}
	customerID := payloadString(payload, "customer_id")

	if invoiceID != "" {
		var number, customerName, currency, status, orderNumber string
		var customerIDValue, orderIDValue *string
		var invoiceDate, dueDate time.Time
		var grandTotal, amountPaid string
		err := q.QueryRow(ctx, `
			SELECT invoice_number, customer_name, customer_id::text, order_id::text, invoice_date, due_date,
			       status, currency, grand_total::text, amount_paid::text
			FROM sales_invoices WHERE tenant_id=$1 AND id=$2`, tenantID, invoiceID).
			Scan(&number, &customerName, &customerIDValue, &orderIDValue, &invoiceDate, &dueDate,
				&status, &currency, &grandTotal, &amountPaid)
		if err == nil {
			ctxResult.InvoiceID = invoiceID
			if customerIDValue != nil {
				customerID = *customerIDValue
			}
			if orderIDValue != nil && orderID == "" {
				orderID = *orderIDValue
			}
			data["invoice_number"] = number
			data["invoice_status"] = humanizeStatus(status)
			data["order_status"] = humanizeStatus(status)
			data["invoice_date"] = formatDateValue(invoiceDate)
			data["due_date"] = formatDateValue(dueDate)
			data["customer_name"] = customerName
			data["order_total"] = formatAmount(currency, grandTotal)
			data["payment_amount"] = formatAmount(currency, amountPaid)
			data["payment_status"] = humanizeStatus(status)
			if orderID != "" {
				if err := q.QueryRow(ctx, `SELECT order_number FROM sales_orders WHERE tenant_id=$1 AND id=$2`, tenantID, orderID).Scan(&orderNumber); err == nil {
					data["order_number"] = orderNumber
					data["order_id"] = orderNumber
				}
			}
		}
	}

	if receiptID != "" {
		var number, customerIDValue, amount, method, reference string
		var receiptDate time.Time
		var currency string
		err := q.QueryRow(ctx, `
			SELECT r.receipt_number, r.customer_id::text, r.amount::text, r.receipt_date, r.method,
			       COALESCE(r.reference,''), COALESCE(c.default_currency,'INR')
			FROM customer_receipts r JOIN customers c ON c.id=r.customer_id AND c.tenant_id=r.tenant_id
			WHERE r.tenant_id=$1 AND r.id=$2`, tenantID, receiptID).
			Scan(&number, &customerIDValue, &amount, &receiptDate, &method, &reference, &currency)
		if err == nil {
			customerID = customerIDValue
			data["payment_amount"] = formatAmount(currency, amount)
			data["payment_date"] = formatDateValue(receiptDate)
			data["payment_status"] = "Received"
			data["payment_method"] = humanizeStatus(method)
			data["payment_reference"] = reference
			data["amount"] = formatAmount(currency, amount)
		}
	}

	if workOrderID != "" {
		var number, status, description, quantity, currency string
		var salesOrderID *string
		var plannedEnd *time.Time
		err := q.QueryRow(ctx, `
			SELECT work_order_number, status, description, target_quantity::text, planned_end
			FROM work_orders WHERE tenant_id=$1 AND id=$2`, tenantID, workOrderID).
			Scan(&number, &status, &description, &quantity, &plannedEnd)
		if err == nil {
			ctxResult.WorkOrderID = workOrderID
			data["work_order_number"] = number
			data["work_order_status"] = humanizeStatus(status)
			data["quantity"] = formatQuantity(quantity)
			data["event_description"] = description
			if plannedEnd != nil {
				data["delivery_date"] = formatDateValue(*plannedEnd)
			}
			_ = currency
		}
		var soID *string
		if err := q.QueryRow(ctx, `SELECT sales_order_id::text FROM work_orders WHERE tenant_id=$1 AND id=$2`, tenantID, workOrderID).Scan(&soID); err == nil && soID != nil && orderID == "" {
			orderID = *soID
		}
		_ = salesOrderID
	}

	if orderID != "" {
		var orderNumber, status, currency, grandTotal string
		var receivedDate, promisedDate time.Time
		var customerIDValue, customerName, customerEmail, customerPhone string
		err := q.QueryRow(ctx, `
			SELECT o.order_number, o.status, o.currency, o.grand_total::text, o.received_date, o.promised_delivery_date,
			       c.id::text, c.name, COALESCE(c.email::text,''), COALESCE(c.phone,'')
			FROM sales_orders o JOIN customers c ON c.id=o.customer_id AND c.tenant_id=o.tenant_id
			WHERE o.tenant_id=$1 AND o.id=$2`, tenantID, orderID).
			Scan(&orderNumber, &status, &currency, &grandTotal, &receivedDate, &promisedDate,
				&customerIDValue, &customerName, &customerEmail, &customerPhone)
		if err == nil {
			ctxResult.OrderID = orderID
			customerID = customerIDValue
			if customerEmail != "" {
				ctxResult.CustomerEmail = customerEmail
			}
			ctxResult.CustomerName = customerName
			if status == "cancelled" {
				status = "cancelled"
			}
			data["order_number"] = orderNumber
			data["order_id"] = orderNumber
			data["order_status"] = humanizeStatus(status)
			data["order_date"] = formatDateValue(receivedDate)
			data["delivery_date"] = formatDateValue(promisedDate)
			data["order_total"] = formatAmount(currency, grandTotal)
			data["customer_name"] = customerName
			data["customer_email"] = customerEmail
			data["customer_phone"] = customerPhone
			if payloadStatus := payloadString(payload, "order_status"); payloadStatus != "" {
				data["order_status"] = humanizeStatus(payloadStatus)
			}
			if payloadDate := payloadString(payload, "new_date"); payloadDate != "" {
				if parsed, err := time.Parse("2006-01-02", payloadDate); err == nil {
					data["delivery_date"] = formatDateValue(parsed)
				}
			}
			if payloadAmount := payloadString(payload, "amount"); payloadAmount != "" {
				data["payment_amount"] = formatAmount(currency, payloadAmount)
				data["amount"] = formatAmount(currency, payloadAmount)
			}
			if payloadStatus := payloadString(payload, "status"); payloadStatus != "" {
				data["payment_status"] = humanizeStatus(payloadStatus)
			}
			if value := payloadString(payload, "payment_amount"); value != "" {
				data["payment_amount"] = formatAmount(currency, value)
			}
			if value := payloadString(payload, "payment_date"); value != "" {
				if parsed, err := time.Parse("2006-01-02", value); err == nil {
					data["payment_date"] = formatDateValue(parsed)
				}
			}
			if value := payloadString(payload, "payment_status"); value != "" {
				data["payment_status"] = humanizeStatus(value)
			}
			if value := payloadString(payload, "due_date"); value != "" {
				if parsed, err := time.Parse("2006-01-02", value); err == nil {
					data["due_date"] = formatDateValue(parsed)
				}
			}
			if value := payloadString(payload, "days_overdue"); value != "" {
				data["days_overdue"] = value
			}
			rows, err := q.Query(ctx, `
				SELECT description, quantity::text, unit, unit_rate::text, line_total::text
				FROM sales_order_lines WHERE tenant_id=$1 AND order_id=$2 ORDER BY sort_order, created_at`, tenantID, orderID)
			if err == nil {
				items := []OrderItem{}
				for rows.Next() {
					var description, quantity, unit, rate, total string
					if err := rows.Scan(&description, &quantity, &unit, &rate, &total); err == nil {
						items = append(items, OrderItem{
							Description: description, Quantity: formatQuantity(quantity), Unit: unit,
							UnitRate: formatAmount(currency, rate), LineTotal: formatAmount(currency, total),
						})
					}
				}
				rows.Close()
				data["order_items"] = items
				data["order_items_text"] = RenderOrderItemsText(items)
			}
		}
	}

	if customerID != "" && (ctxResult.CustomerEmail == "" || ctxResult.CustomerName == "") {
		var name, email, phone string
		if err := q.QueryRow(ctx, `SELECT name, COALESCE(email::text,''), COALESCE(phone,'') FROM customers WHERE tenant_id=$1 AND id=$2`, tenantID, customerID).
			Scan(&name, &email, &phone); err == nil {
			ctxResult.CustomerName = name
			ctxResult.CustomerEmail = email
			data["customer_name"] = name
			data["customer_email"] = email
			data["customer_phone"] = phone
		}
	}
	ctxResult.CustomerID = customerID
	if email := payloadString(payload, "email"); email != "" && ctxResult.CustomerEmail == "" {
		ctxResult.CustomerEmail = email
		data["customer_email"] = email
	}
	if phone := payloadString(payload, "phone"); phone != "" {
		data["customer_phone"] = phone
	}

	link := ""
	switch {
	case orderID != "":
		link = fmt.Sprintf("%s/?page=orders&id=%s", strings.TrimRight(appURL, "/"), orderID)
	case invoiceID != "":
		link = fmt.Sprintf("%s/?page=billing&id=%s", strings.TrimRight(appURL, "/"), invoiceID)
	case receiptID != "":
		link = fmt.Sprintf("%s/?page=billing&id=%s", strings.TrimRight(appURL, "/"), receiptID)
	case workOrderID != "":
		link = fmt.Sprintf("%s/?page=production&id=%s", strings.TrimRight(appURL, "/"), workOrderID)
	default:
		link = strings.TrimRight(appURL, "/") + "/?page=notifications"
	}
	data["action_url"] = link
	if def.Priority != "" {
		data["priority"] = def.Priority
	}
	return ctxResult
}

// CloneData returns a shallow copy so per-recipient variables do not leak.
func CloneData(source map[string]any) map[string]any {
	out := make(map[string]any, len(source)+4)
	for key, value := range source {
		out[key] = value
	}
	return out
}
