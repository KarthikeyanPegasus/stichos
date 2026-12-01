# API Specification — Garment Business SaaS
**Document ID:** GBS-API-001 | **Version:** 1.0 | **Baseline:** REST/JSON, `/api/v1`


## 1. API conventions

- HTTPS only. JSON request/response; multipart for uploads.
- UUID resource IDs. Human-readable document numbers are display values.
- Tenant scope is derived from authenticated membership/tenant context, not trusted request payload.
- Pagination: cursor-based `limit` (default 25, max 100) and opaque `cursor`.
- List filters use documented query parameters; sorting uses allowlisted `sort` and `direction`.
- Mutating requests accept `Idempotency-Key` where transaction duplication is risky.
- Editable resources use `If-Match`/version for optimistic concurrency.
- Errors follow a consistent envelope.
- All endpoints require authentication unless explicitly public (registration, invitation acceptance, auth callbacks).

## 2. Error envelope

```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "Request could not be processed.",
    "details": [{"field": "promised_delivery_date", "code": "DATE_ORDER", "message": "Delivery date must not precede order date."}],
    "correlation_id": "uuid"
  }
}
```
HTTP mapping: 400 malformed/validation; 401 unauthenticated; 403 unauthorized; 404 missing or inaccessible resource (avoid tenant existence leakage); 409 state/conflict; 422 semantic validation; 429 rate limit; 500 unexpected.

## 3. Authentication and tenant context
- `POST /auth/register` — create user and tenant registration flow (may return setup token/session).
- `POST /auth/login` — authenticate.
- `POST /auth/logout` — invalidate session.
- `POST /auth/refresh` — rotate refresh token/session.
- `GET /auth/me` — current user, memberships and permissions.
- `POST /auth/select-tenant` — select membership/tenant; server validates membership.
- `POST /auth/forgot-password`, `POST /auth/reset-password`.
- `POST /invitations/accept` — accept invitation using token.
- `POST /tenants/{tenantId}/invitations` — invite staff (authorized tenant context).
- `GET /tenants/{tenantId}/members`, `PATCH /tenants/{tenantId}/members/{memberId}`, `DELETE ...`.
- `GET/POST /tenants/{tenantId}/roles`; `GET/PUT /tenants/{tenantId}/roles/{roleId}/permissions`.

## 4. Tenant onboarding and configuration
- `GET /onboarding/status`
- `PUT /onboarding/business-profile`
- `PUT /onboarding/tax-settings`
- `PUT /onboarding/bank-details`
- `PUT /onboarding/units`
- `PUT /onboarding/document-numbering`
- `PUT /onboarding/locations`
- `PUT /onboarding/production-setup`
- `POST /onboarding/imports` — start import.
- `GET /onboarding/imports/{jobId}` — status/validation summary.
- `POST /onboarding/imports/{jobId}/confirm` — commit validated import.
- `GET /onboarding/summary`; `POST /onboarding/complete`.
- `GET/PATCH /settings/business`, `/settings/tax`, `/settings/notifications`, `/settings/units`, `/settings/workflows`, `/settings/custom-fields`.

## 5. Customers and suppliers
### Customers
- `GET /customers` — query: `q`, `status`, `type`, `has_outstanding`, `limit`, `cursor`, `sort`.
- `POST /customers`
- `GET /customers/{id}`
- `PATCH /customers/{id}`
- `POST /customers/{id}/addresses`; `PATCH/DELETE /customers/{id}/addresses/{addressId}`
- `POST /customers/{id}/contacts`; `PATCH/DELETE /customers/{id}/contacts/{contactId}`
- `GET /customers/{id}/orders`, `/invoices`, `/payments`, `/activity`, `/outstanding`, `/pricing`.
- `POST /customers/imports`; `GET /customers/imports/{jobId}`; `POST /customers/imports/{jobId}/confirm`.
### Suppliers
- `GET/POST /suppliers`; `GET/PATCH /suppliers/{id}`.
- `GET /suppliers/{id}/purchase-orders`, `/receipts`, `/bills`, `/payments`, `/price-history`.
- Supplier contacts and addresses use parallel customer patterns.

## 6. Product/material catalogue and BOM
- `GET/POST /products`; `GET/PATCH /products/{id}`; `POST /products/{id}/deactivate`.
- `GET/POST /products/{id}/variants`; `PATCH /products/{id}/variants/{variantId}`.
- `GET/POST /materials`; `GET/PATCH /materials/{id}`; `GET /materials/{id}/ledger`, `/balances`, `/suppliers`.
- `GET/POST /units`; `GET/POST /units/conversions`.
- `GET/POST /products/{id}/specifications`; `POST /products/{id}/specifications/{revision}/activate`.
- `GET/POST /products/{id}/boms`; `GET/PATCH /boms/{bomId}`; `POST /boms/{bomId}/release`; `POST /boms/{bomId}/clone-revision`.
- `GET /boms/{bomId}/requirements?quantity=...` — calculation preview; includes effective BOM, rounding, waste and availability.

## 7. Quotations and orders
### Quotations
- `GET/POST /quotations`; `GET/PATCH /quotations/{id}`.
- `POST /quotations/{id}/send`; `POST /quotations/{id}/accept`; `POST /quotations/{id}/reject`; `POST /quotations/{id}/expire`; `POST /quotations/{id}/convert-to-order`.
- `GET /quotations/{id}/pdf`.
### Sales orders
- `GET /orders` — filters: customer, status, priority, received-date range, promised-date range, late, location.
- `POST /orders`; `GET /orders/{id}`; `PATCH /orders/{id}`.
- `POST /orders/{id}/confirm`; `POST /orders/{id}/hold`; `POST /orders/{id}/resume`; `POST /orders/{id}/cancel`.
- `POST /orders/{id}/revise` — change reason and revision payload.
- `POST /orders/{id}/split`; `POST /orders/{id}/work-orders`.
- `GET /orders/{id}/timeline`; `/documents`; `/material-requirements`; `/costing` (permission gated).
- `POST /orders/{id}/attachments`.
- `GET /calendar/events` — range, view, event types, status, customer, location.
- `POST /calendar/events`; `PATCH /calendar/events/{id}`; `POST /calendar/events/{id}/reschedule`.

### Create order payload (example)
```json
{
  "customer_id": "uuid",
  "received_date": "2026-11-30",
  "promised_delivery_date": "2026-12-15",
  "priority": "normal",
  "currency": "INR",
  "lines": [
    {
      "product_id": "uuid",
      "variant_id": null,
      "description": "40s winding cone service",
      "quantity": "1156.100",
      "unit_id": "uuid",
      "unit_rate": "12.0000",
      "size_color_breakdown": [],
      "tax_profile_id": "uuid"
      }
  ],
  "notes": "Customer reference and handling instructions"
}
```
Server-calculated values are returned; clients must not be trusted to provide final totals/taxes.

## 8. Inventory and procurement
### Inventory
- `GET /inventory/balances` — material, lot, location, on-hand, reserved, available.
- `GET /inventory/ledger` — filters by material, location, lot, date, source.
- `POST /inventory/receipts` — controlled manual receipt (policy may require GRN).
- `POST /inventory/issues` — issue material to work order/stage.
- `POST /inventory/transfers` — location transfer.
- `POST /inventory/adjustments` — request adjustment.
- `POST /inventory/adjustments/{id}/approve`; `POST /inventory/adjustments/{id}/post`.
- `POST /inventory/reservations`; `POST /inventory/reservations/{id}/release`.
- `GET /inventory/shortages`; `GET /inventory/low-stock`.
- `POST /inventory/stock-counts`; `POST /inventory/stock-counts/{id}/submit`; `POST /inventory/stock-counts/{id}/approve`.
### Procurement
- `GET/POST /purchase-requisitions`; `GET/PATCH /purchase-requisitions/{id}`; submit/approve/reject endpoints.
- `GET/POST /purchase-orders`; `GET/PATCH /purchase-orders/{id}`; `POST /purchase-orders/{id}/submit`, `/approve`, `/send`, `/cancel`.
- `POST /purchase-orders/{id}/receipts`; `GET /goods-receipts/{id}`; `POST /goods-receipts/{id}/inspect`, `/post`.
- `GET/POST /supplier-bills`; `GET/PATCH /supplier-bills/{id}`; `POST /supplier-bills/{id}/approve`, `/post`.
- `GET/POST /supplier-payments`; `POST /supplier-payments/{id}/allocate`; `POST /supplier-payments/{id}/post`.

## 9. Production, workers and machines
### Production
- `GET/POST /production/routes`; `GET/PATCH /production/routes/{id}`; `POST /production/routes/{id}/release-revision`.
- `GET/POST /work-orders`; `GET/PATCH /work-orders/{id}`; `POST /work-orders/{id}/release`, `/start`, `/hold`, `/resume`, `/complete`, `/cancel`.
- `GET /work-orders/{id}/stages`; `PATCH /work-orders/{id}/stages/{stageId}/schedule`.
- `POST /work-orders/{id}/stage-handoffs`; `GET /work-orders/{id}/wip`.
- `GET/POST /production-entries`; `GET/PATCH /production-entries/{id}`; `POST /production-entries/{id}/submit`, `/approve`, `/reverse`.
- `GET /production/daily-summary`; query date range, stage, worker, machine, product, order.
- `GET /production/planning-board`; `POST /production/schedules`; `PATCH /production/schedules/{id}`.
### Workers
- `GET/POST /workers`; `GET/PATCH /workers/{id}`.
- `GET/POST /workers/{id}/skills`; `POST /attendance/import`; `GET/POST /attendance`.
- `GET/POST /worker-assignments`; `PATCH /worker-assignments/{id}`; `POST /worker-assignments/{id}/complete`.
- `GET /workers/{id}/productivity`; `GET /workers/{id}/payments`.
### Machines
- `GET/POST /machines`; `GET/PATCH /machines/{id}`; `POST /machines/{id}/deactivate`.
- `GET/POST /machine-assignments`; `PATCH /machine-assignments/{id}`.
- `POST /machines/{id}/downtime`; `GET /machines/{id}/utilization`.
- `GET/POST /maintenance-schedules`; `POST /maintenance-records`; `GET /maintenance/due`.

## 10. QC, dispatch and returns
- `GET/POST /qc/templates`; `PATCH /qc/templates/{id}`; `POST /qc/templates/{id}/release`.
- `GET/POST /qc/inspections`; `GET /qc/inspections/{id}`; `POST /qc/inspections/{id}/submit`, `/approve`, `/fail`.
- `GET/POST /defects`; `GET/PATCH /defects/{id}`.
- `GET/POST /rework-orders`; `POST /rework-orders/{id}/complete`, `/inspect`.
- `GET/POST /dispatches`; `GET /dispatches/{id}`; `POST /dispatches/{id}/pack`, `/dispatch`, `/confirm-delivery`.
- `GET/POST /customer-returns`; `POST /customer-returns/{id}/inspect`, `/approve-disposition`, `/post`.

## 11. Billing and finance
- `GET/POST /invoices`; `GET /invoices/{id}`; `POST /invoices/{id}/issue`, `/cancel` (policy); `GET /invoices/{id}/pdf`.
- `POST /invoices/{id}/credit-notes`; `POST /invoices/{id}/debit-notes`.
- `GET/POST /customer-receipts`; `GET /customer-receipts/{id}`; `POST /customer-receipts/{id}/allocate`, `/post`, `/reverse`.
- `GET /customers/{id}/ledger`; `GET /finance/receivables-aging`; `GET /finance/payables-aging`.
- `GET/POST /expenses`; `GET/PATCH /expenses/{id}`; `POST /expenses/{id}/submit`, `/approve`, `/post`.
- `GET /finance/reports/revenue`, `/expenses`, `/order-costing`, `/cash-flow-summary`.

## 12. Notifications, audit, files and reports
- `GET /notifications`; `POST /notifications/{id}/read`; `POST /notifications/read-all`.
- `GET/PATCH /notification-preferences`; `GET/POST /notification-rules`; `PATCH /notification-rules/{id}`.
- `GET /notification-deliveries` (admin/owner); `POST /notification-deliveries/{id}/retry` (permission gated).
- `GET /audit-logs` — filter by entity, actor, action and date; tenant-scoped.
- `POST /attachments/upload-init`; `POST /attachments/{id}/complete`; `GET /attachments/{id}/download-url`; `DELETE /attachments/{id}` (only if not referenced/retained).
- `GET /reports/{reportKey}`; `POST /reports/{reportKey}/exports`; `GET /report-exports/{jobId}`.
- `GET /dashboard/summary`; `GET /dashboard/production`; `GET /dashboard/finance`; `GET /dashboard/inventory`.
- `GET /health/live` and `/health/ready` are infrastructure endpoints; no sensitive configuration exposed.

## 13. Response envelope and example
```json
{
  "data": {
    "id": "uuid",
    "order_number": "ORD-2026-00421",
    "status": "confirmed",
    "received_date": "2026-11-30",
    "promised_delivery_date": "2026-12-15",
    "currency": "INR",
  },
  "meta": {"version": 3}
}
```
List response:
```json
{"data": [], "meta":{"limit":25,"next_cursor":null,"total_estimate":null}}
```
## 14. Validation and concurrency
- Server validates tenant-owned references, permissions, status transition, dates, quantity, tax and totals.
- Use optimistic version checks on PATCH; return 409 conflict with current version indicator.
- Posted transaction endpoint uses idempotency key; duplicate request returns original result.
- Create operations return 201; action/command endpoints return 200/202 as appropriate; asynchronous export returns job ID.
- Validation details must identify field, rule and readable message.
## 15. API security and operational requirements
- Rate-limit login, registration, invitations, import and export endpoints.
- Use short-lived sessions/access tokens, secure cookies where web sessions are used, refresh rotation and revocation.
- Restrict upload MIME/size, malware scan, private object storage and signed download URLs.
- Do not expose provider secrets, internal stack traces, SQL or cross-tenant existence.
- API versioning; deprecation policy; OpenAPI-generated contract and contract tests.
