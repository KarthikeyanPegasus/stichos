# Database Schema Specification — Garment Business SaaS

**Document ID:** GBS-DB-001 | **Version:** 1.0 | **Database:** PostgreSQL


## 1. Design principles

1. SaaS tenant-owned business tables carry `tenant_id NOT NULL`.
2. Tenant isolation is enforced by application authorization and PostgreSQL Row-Level Security (RLS); neither is considered sufficient alone.
3. IDs are UUIDs. Business document numbers are human-readable, tenant-scoped and never used as primary keys.
4. Monetary values use `NUMERIC(19,4)` (or an explicitly justified precision); quantities use `NUMERIC(20,6)`. Currency uses ISO 4217 code.
5. Business records include `created_at`, `created_by`, `updated_at`, `updated_by` where applicable; soft-delete is limited to master records. Posted ledgers and documents are not destructively deleted.
6. Store UTC timestamps; date-only order dates/delivery dates use `DATE`. Tenant time zone controls UI, calendar and notification scheduling.
7. Use immutable ledger/event records and reversal transactions for corrections.
8. Snapshot invoice/customer/product details at document issue time.
9. Avoid polymorphic foreign keys where integrity can be maintained with explicit link tables.
10. Use optimistic concurrency (`version` integer) for editable records prone to simultaneous updates.

## 2. Tenant/security conventions

- Tenant-owned rows: `tenant_id UUID NOT NULL REFERENCES tenants(id)`.
- Unique business codes: `UNIQUE (tenant_id, code)`.
- For relationships across tenant rows, use composite keys/constraints such as `UNIQUE (tenant_id, id)` on parent and `FOREIGN KEY (tenant_id, parent_id) REFERENCES parent(tenant_id,id)`.
- RLS policy uses session tenant context set transaction-locally by trusted middleware; never accept tenant context directly from untrusted request body.
- Platform tables such as plans, feature definitions and platform audit records are not tenant tables.
- Cross-tenant support access is a separate privileged workflow, time-limited and audit logged.

## 3. Common data types

```sql
CREATE DOMAIN money_amount AS NUMERIC(19,4);
CREATE DOMAIN item_quantity AS NUMERIC(20,6);
CREATE DOMAIN percentage_rate AS NUMERIC(9,6);
-- IDs use UUID; currency_code uses CHAR(3); phone/email are validated in application.
```

## 4. Platform and tenant tables

### `tenants`
- `id UUID PK`
- `slug VARCHAR(80) UNIQUE NOT NULL`
- `legal_name VARCHAR(200) NOT NULL`
- `display_name VARCHAR(200) NOT NULL`
- `status VARCHAR(24) NOT NULL` — pending_setup, active, trial, past_due, suspended, closed
- `default_currency CHAR(3) NOT NULL DEFAULT 'INR'`
- `timezone VARCHAR(64) NOT NULL DEFAULT 'Asia/Kolkata'`
- `locale VARCHAR(16) NOT NULL DEFAULT 'en-IN'`
- `created_at TIMESTAMPTZ NOT NULL`, `updated_at TIMESTAMPTZ NOT NULL`
- `settings JSONB NOT NULL DEFAULT '{}'` for non-critical extensible settings; validated keys still defined by application.

Indexes: unique slug; status index.


### `plans`
- `id UUID PK`, `code VARCHAR(60) UNIQUE`, `name VARCHAR(120)`, `description TEXT`
- `status VARCHAR(20)`, `billing_interval VARCHAR(20)`, `price NUMERIC(19,4)`, `currency CHAR(3)`
- `created_at`, `updated_at`

### `plan_entitlements`
- `plan_id UUID FK plans`, `feature_key VARCHAR(100)`, `limit_value BIGINT NULL`, `enabled BOOLEAN`
- PK `(plan_id, feature_key)`

### `subscriptions`
- `id UUID PK`, `tenant_id UUID FK tenants`, `plan_id UUID FK plans`
- `status VARCHAR(24)`, `trial_start TIMESTAMPTZ`, `trial_end TIMESTAMPTZ`, `period_start TIMESTAMPTZ`, `period_end TIMESTAMPTZ`
- `provider VARCHAR(40)`, `provider_subscription_id VARCHAR(200)`, `cancel_at_period_end BOOLEAN`
- `created_at`, `updated_at`
Indexes: `(tenant_id,status)`, provider subscription ID unique where present.

### `subscription_events`
- `id UUID PK`, `tenant_id UUID`, `subscription_id UUID FK`, `event_type VARCHAR(80)`, `payload JSONB`, `occurred_at TIMESTAMPTZ`, `created_at TIMESTAMPTZ`

### `users`
- `id UUID PK`, `email CITEXT UNIQUE`, `phone VARCHAR(32) NULL`, `display_name VARCHAR(160)`, `password_hash TEXT NULL`, `identity_provider VARCHAR(40)`, `identity_subject VARCHAR(200)`, `status VARCHAR(20)`, `last_login_at TIMESTAMPTZ`, `created_at`, `updated_at`

### `tenant_memberships`
- `id UUID PK`, `tenant_id UUID FK`, `user_id UUID FK`, `status VARCHAR(20)`, `joined_at TIMESTAMPTZ`, `created_at`
- `UNIQUE (tenant_id,user_id)`; index `(user_id,status)`

### `roles`, `permissions`, `role_permissions`, `membership_roles`
- `roles`: `id`, `tenant_id NULL` (NULL for platform roles), `code`, `name`, `description`, `is_system`, timestamps; unique tenant/code.
- `permissions`: `id`, `code UNIQUE`, `module`, `action`, `description`.
- `role_permissions`: `role_id FK`, `permission_id FK`, PK `(role_id,permission_id)`.
- `membership_roles`: `membership_id FK`, `role_id FK`, PK `(membership_id,role_id)`.

### `invitations`
- `id UUID PK`, `tenant_id UUID`, `email CITEXT`, `token_hash TEXT`, `role_ids JSONB`, `expires_at TIMESTAMPTZ`, `accepted_at TIMESTAMPTZ`, `created_by UUID`, `created_at`
- index `(tenant_id,email,status)`.

### `tenant_business_profiles`
- `id UUID PK`, `tenant_id UUID UNIQUE`, `business_name`, `legal_name`, `business_type`, `phone`, `email`, `website`, `gstin`, `pan` (sensitive/access restricted), `logo_object_key`, `address_json JSONB`, `invoice_footer`, `default_tax_profile_id UUID NULL`, `created_at`, `updated_at`.

### `tenant_locations`
- `id UUID PK`, `tenant_id`, `code`, `name`, `location_type`, `address_json`, `is_default BOOLEAN`, `status`, timestamps; unique `(tenant_id,code)`.

### `tenant_settings`
- `id UUID PK`, `tenant_id`, `key VARCHAR(120)`, `value JSONB`, `updated_by`, `updated_at`; unique `(tenant_id,key)`.

### `document_sequences`
- `id UUID PK`, `tenant_id`, `document_type`, `prefix`, `suffix`, `fiscal_period`, `next_number BIGINT`, `padding INT`, `reset_policy`, `updated_at`; unique tenant/type/period. Sequence advancement occurs transactionally; gaps are allowed, numbers are not reused.

## 5. Customer/supplier/master data

### `customers`
- `id UUID PK`, `tenant_id`, `code`, `name`, `customer_type`, `phone`, `email`, `gstin`, `status`, `credit_limit money_amount NULL`, `payment_terms_days INT`, `default_currency CHAR(3)`, `notes TEXT`, `created_at`, `updated_at`, `created_by`, `updated_by`, `version INT`
- unique `(tenant_id,code)`; indexes `(tenant_id,name)`, `(tenant_id,phone)`, `(tenant_id,gstin)`.

### `customer_addresses`
- `id UUID PK`, `tenant_id`, `customer_id`, `address_type`, `label`, `line1`, `line2`, `city`, `state_code`, `postal_code`, `country_code`, `is_default`, timestamps
- composite FK `(tenant_id,customer_id)`.

### `customer_contacts`
- `id UUID PK`, `tenant_id`, `customer_id`, `name`, `designation`, `phone`, `email`, `is_primary`, `notes`, timestamps.

### `suppliers`, `supplier_addresses`, `supplier_contacts`
Mirror customer structures; suppliers include payment terms, tax identifier, currency, active status, notes. Unique supplier code per tenant.

### `products`
- `id UUID PK`, `tenant_id`, `sku`, `name`, `category_id UUID`, `product_type`, `description`, `base_unit_id UUID`, `status`, `default_sale_rate money_amount NULL`, `default_tax_profile_id UUID NULL`, timestamps, `version`
- unique `(tenant_id,sku)`; indexes category/status.

### `product_variants`
- `id UUID PK`, `tenant_id`, `product_id`, `variant_code`, `size`, `color`, `attributes JSONB`, `barcode`, `status`, timestamps
- unique `(tenant_id,variant_code)`; unique barcode per tenant where not null.

### `material_categories`, `product_categories`
- `id UUID PK`, `tenant_id`, `code`, `name`, `parent_id UUID NULL`, `status`, timestamps; unique tenant/code.

### `units_of_measure`
- `id UUID PK`, `tenant_id`, `code`, `name`, `dimension`, `is_base`, `precision`, timestamps; unique tenant/code.

### `unit_conversions`
- `id UUID PK`, `tenant_id`, `from_unit_id`, `to_unit_id`, `factor NUMERIC(20,10)`, `effective_from DATE`, `effective_to DATE NULL`, timestamps.
- Positive factor; no overlapping effective periods for same conversion pair.

### `materials`
- `id UUID PK`, `tenant_id`, `code`, `name`, `category_id`, `base_unit_id`, `tracking_mode` (none/lot), `default_supplier_id NULL`, `reorder_level`, `reorder_quantity`, `standard_cost`, `status`, attributes JSONB, timestamps, version
- unique `(tenant_id,code)`; index `(tenant_id,name)`.

### `product_specifications`
- `id UUID PK`, `tenant_id`, `product_id`, `revision`, `specification_json JSONB`, `effective_from DATE`, `effective_to DATE NULL`, `status`, `created_by`, `created_at`
- unique `(tenant_id,product_id,revision)`.

### `bom_headers`, `bom_lines`
- Header: `id`, `tenant_id`, `product_id`, `variant_id NULL`, `revision`, `status`, `effective_from`, `effective_to`, `yield_quantity`, `notes`, timestamps.
- Line: `id`, `tenant_id`, `bom_id`, `material_id`, `quantity_per_yield`, `unit_id`, `waste_percent`, `operation_stage_id NULL`, `sort_order`, notes.
- BOM revision immutable once referenced by released work order; line quantity positive.

## 6. Quotations, orders and calendar

### `quotations`
- `id UUID PK`, `tenant_id`, `quote_number`, `customer_id`, `quote_date DATE`, `valid_until DATE`, `status`, `currency`, `subtotal`, `discount_total`, `tax_total`, `grand_total`, `notes`, `revision`, `created_by`, timestamps
- unique `(tenant_id,quote_number)`.

### `quotation_lines`
- `id UUID PK`, `tenant_id`, `quotation_id`, `product_id NULL`, `variant_id NULL`, `description`, `quantity`, `unit_id`, `unit_rate`, `discount_type`, `discount_value`, `tax_profile_id`, `tax_amount`, `line_total`, `size_color_breakdown JSONB`, `sort_order`.

### `sales_orders`
- `id UUID PK`, `tenant_id`, `order_number`, `customer_id`, `quotation_id NULL`, `received_date DATE`, `confirmed_date DATE NULL`, `promised_delivery_date DATE`, `actual_delivery_date DATE NULL`, `status`, `priority`, `currency`, `subtotal`, `discount_total`, `tax_total`, `grand_total`, `advance_received`, `payment_terms`, `shipping_address_id NULL`, `billing_address_id NULL`, `notes`, `version`, `created_by`, `updated_by`, timestamps
- unique `(tenant_id,order_number)`; indexes `(tenant_id,status)`, `(tenant_id,promised_delivery_date)`, `(tenant_id,received_date)`, `(tenant_id,customer_id,received_date)`.

### `sales_order_lines`
- `id UUID PK`, `tenant_id`, `sales_order_id`, `product_id`, `variant_id NULL`, `description_snapshot`, `quantity`, `unit_id`, `unit_rate`, `discount_type`, `discount_value`, `tax_profile_snapshot JSONB`, `tax_amount`, `line_total`, `size_color_breakdown JSONB`, `fulfilled_quantity`, `cancelled_quantity`, `notes`.
- Quantity positive; fulfilled + cancelled <= ordered unless explicit approved adjustment.

### `order_revisions`
- `id UUID PK`, `tenant_id`, `sales_order_id`, `revision_number`, `snapshot JSONB`, `change_reason`, `changed_by`, `changed_at`; unique order/revision.

### `calendar_events`
- `id UUID PK`, `tenant_id`, `event_type`, `title`, `start_at TIMESTAMPTZ NULL`, `end_at TIMESTAMPTZ NULL`, `start_date DATE NULL`, `end_date DATE NULL`, `entity_type`, `entity_id UUID`, `location_id UUID NULL`, `status`, `metadata JSONB`, timestamps
- indexes `(tenant_id,start_date)`, `(tenant_id,start_at)`, `(tenant_id,event_type)`.
- Order received/promised dates remain authoritative on order; calendar events are projections/scheduling records and must reconcile.

## 7. Inventory and procurement

### `warehouses`, `storage_locations`
- Warehouse: `id`, `tenant_id`, `code`, `name`, `location_id`, `status`, timestamps; unique tenant/code.
- Storage location: `id`, `tenant_id`, `warehouse_id`, `code`, `name`, `parent_id`, timestamps; unique warehouse/code.

### `material_lots`
- `id UUID PK`, `tenant_id`, `material_id`, `lot_number`, `supplier_id NULL`, `received_date`, `expiry_date NULL`, `quality_status`, `attributes JSONB`, timestamps; unique tenant/material/lot.

### `inventory_transactions`
- `id UUID PK`, `tenant_id`, `transaction_number`, `transaction_type`, `status`, `transaction_date`, `source_document_type`, `source_document_id UUID`, `reason_code`, `notes`, `posted_at`, `posted_by`, `created_by`, timestamps
- unique tenant/transaction number; posted transactions immutable; indexes tenant/type/date and source reference.

### `inventory_transaction_lines`
- `id UUID PK`, `tenant_id`, `transaction_id`, `material_id`, `variant_id NULL`, `lot_id NULL`, `from_location_id NULL`, `to_location_id NULL`, `quantity`, `unit_id`, `base_quantity`, `unit_cost`, `value`, `line_type`, `notes`.
- Quantities positive; movement direction determined by transaction type/locations.

### `inventory_balances`
- `tenant_id`, `material_id`, `variant_id NULL`, `lot_id NULL`, `location_id`, `on_hand_quantity`, `reserved_quantity`, `updated_at`, `version`
- composite unique key on tenant/material/variant/lot/location (NULL handling via normalized sentinel or unique index strategy).
- available = on_hand − reserved; never negative without approved override.
- Balance is a transactional projection reconciled against ledger.

### `stock_reservations`
- `id UUID PK`, `tenant_id`, `material_id`, `lot_id NULL`, `location_id`, `source_type`, `source_id UUID`, `quantity`, `status`, `reserved_at`, `released_at`, timestamps
- indexes source and status; active reservation quantities cannot exceed allocatable balance except authorized override.

### `purchase_requisitions`, `purchase_requisition_lines`
- Header: `id`, `tenant_id`, `requisition_number`, `requester_id`, `needed_by`, `status`, `reason`, `approved_by`, timestamps.
- Lines: material, quantity, unit, suggested supplier, source order/work order, notes.

### `purchase_orders`, `purchase_order_lines`
- Header: `id`, `tenant_id`, `po_number`, `supplier_id`, `order_date`, `expected_date`, `status`, currency, subtotal, tax, total, terms, location, notes, version, timestamps.
- Lines: material, description, ordered_qty, received_qty, rejected_qty, unit, rate, tax profile snapshot, line total, needed_by.
- unique tenant/PO number; index supplier/status/expected date.

### `goods_receipts`, `goods_receipt_lines`
- Header: `id`, `tenant_id`, `grn_number`, `purchase_order_id`, `supplier_id`, `received_at`, `status`, supplier_invoice_ref, challan_ref, notes, created_by, timestamps.
- Lines: PO line, material, lot, received_qty, accepted_qty, rejected_qty, damaged_qty, unit, unit_cost, destination location.
- Receipt posting creates inventory ledger transactions atomically.

### `supplier_bills`, `supplier_bill_lines`, `supplier_payments`, `supplier_payment_allocations`
- Supplier bill records supplier invoice number, bill date, due date, tax, total, status, PO/GRN links and document references.
- Bill lines capture material/service, quantity, unit, rate, tax and totals.
- Supplier payment stores date, method, amount, reference and account.
- Allocations link payment to bill; partial and unallocated balances supported.

## 8. Production, workforce and machines

### `production_routes`, `production_route_stages`
- Route: `id`, `tenant_id`, `code`, `name`, `product/category applicability`, `revision`, `status`, timestamps.
- Stage: `id`, `tenant_id`, `route_id`, `stage_code`, `name`, `sequence`, `work_center_id NULL`, `expected_duration`, `capacity_basis`, `qc_required`, `dependencies JSONB`, timestamps.

### `work_centers`
- `id UUID PK`, `tenant_id`, `code`, `name`, `location_id`, `capacity`, `capacity_unit`, `status`, timestamps.

### `work_orders`
- `id UUID PK`, `tenant_id`, `work_order_number`, `sales_order_id NULL`, `sales_order_line_id NULL`, `product_id`, `variant_id NULL`, `bom_id NULL`, `route_id`, `target_quantity`, `completed_quantity`, `rejected_quantity`, `planned_start`, `planned_end`, `actual_start`, `actual_end`, `priority`, `status`, `instructions`, `version`, timestamps
- unique tenant/WO number; indexes status/date/order/product.

### `work_order_stages`
- `id UUID PK`, `tenant_id`, `work_order_id`, `route_stage_id`, `sequence`, `stage_name_snapshot`, `planned_quantity`, `input_quantity`, `good_quantity`, `rework_quantity`, `reject_quantity`, `status`, `planned_start`, `planned_end`, `actual_start`, `actual_end`, `assigned_work_center_id`, timestamps.

### `production_entries`
- `id UUID PK`, `tenant_id`, `entry_number`, `work_order_id`, `work_order_stage_id`, `production_date DATE`, `worker_id NULL`, `machine_id NULL`, `shift_id NULL`, `input_quantity`, `good_quantity`, `reject_quantity`, `rework_quantity`, `hours_worked`, `notes`, `status`, `entered_by`, `approved_by NULL`, `created_at`, `updated_at`.
- indexes tenant/date, WO/stage, worker/date, machine/date.
- `good + reject + rework` reconciliation is validated per configured production accounting rule.

### `stage_handoffs`
- `id UUID PK`, `tenant_id`, `work_order_id`, `from_stage_id`, `to_stage_id`, `quantity`, `handoff_at`, `accepted_by`, `notes`, timestamps.

### `workers`
- `id UUID PK`, `tenant_id`, `worker_code`, `name`, `phone`, `employment_type`, `wage_type`, `rate`, `joining_date`, `status`, `address_json`, `notes`, timestamps, version; unique tenant/code.

### `worker_skills`, `worker_attendance`, `worker_assignments`, `worker_payments`
- Skills: worker/skill, proficiency, certified date.
- Attendance: worker, date, shift, attendance status, hours, overtime, approval.
- Assignments: worker, work order/stage, shift, planned hours, actual hours, status.
- Worker payments: worker, period, amount, payment date, method, reference, status; payroll calculation scope must be explicitly configured and legally reviewed before representing as statutory payroll.

### `machines`
- `id UUID PK`, `tenant_id`, `machine_code`, `name`, `machine_type`, manufacturer, model, serial_number, location_id, work_center_id, capacity, capacity_unit, purchase_date, purchase_cost, status, notes, timestamps, version; unique tenant/machine code.

### `machine_assignments`, `machine_downtime`, `maintenance_schedules`, `maintenance_records`
- Assignment: machine, work order/stage, scheduled interval, operator, status.
- Downtime: machine, start/end, category, reason, linked maintenance.
- Schedule: machine, frequency/next due, checklist, active status.
- Record: machine, date, technician, work performed, parts, cost, next due, downtime, attachments.

## 9. Quality, dispatch and returns

### `qc_templates`, `qc_template_items`
- Template: tenant, code, name, stage, revision, status.
- Items: label, type (pass/fail, numeric, text, photo), required, range/allowed values, sequence.

### `qc_inspections`, `qc_inspection_results`
- Inspection: tenant, inspection number, order/work order/stage, inspected quantity, passed, failed, inspector, result, notes, date, status.
- Results: template item, value, pass/fail, notes, attachment.

### `defects`, `rework_orders`
- Defect: tenant, work order/stage, inspection, defect code, severity, quantity, disposition, source, notes.
- Rework: tenant, source defect, work order, quantity, assigned stage/worker, status, accepted quantity, scrap quantity, timestamps.

### `dispatches`, `dispatch_lines`, `delivery_confirmations`
- Dispatch: tenant, dispatch number, order, customer, dispatch date, carrier, tracking number, status, delivery address snapshot, challan/invoice links.
- Lines: order line, product/variant, quantity, packed quantity, lot references.
- Confirmation: dispatch, delivered date, recipient, proof object key, notes.

### `customer_returns`, `customer_return_lines`
- Return: tenant, return number, customer, original order/invoice/dispatch, date, reason, status, disposition.
- Lines: product, quantity, inspected quantity, accepted/restock/rework/scrap quantities, location.

## 10. Finance and billing

### `tax_profiles`, `tax_components`
- Tenant-owned tax profile with code, name, applicability, effective dates and components/rates/compound rules. Issued documents store tax snapshot.

### `sales_invoices`, `sales_invoice_lines`
- Invoice header: tenant, invoice number, customer, invoice date, due date, status, currency, billing/shipping snapshots, order/dispatch refs, subtotal, discount, taxable amount, tax, round-off, total, amount paid, outstanding, terms, issued_at, created_by.
- Lines: particulars, lot, challan, date, quantity/weight, unit, rate, tax profile snapshot, taxable amount, tax, total.
- Unique tenant/invoice number; indexes customer/date/status/due date.

### `credit_notes`, `debit_notes`
- Tenant, document number, customer/supplier, original document, date, reason, amounts/tax, status, lines, issued timestamps. Posted notes adjust financial balances through explicit transactions.

### `customer_receipts`, `receipt_allocations`
- Receipt: tenant, receipt number, customer, date, amount, method, reference, account, status, notes.
- Allocation: receipt, invoice, allocated amount.
- Partial/unallocated receipts supported; posted receipts corrected through reversal.

### `expense_categories`, `expenses`
- Category hierarchy tenant-owned.
- Expense: tenant, expense number, date, category, vendor, amount, tax, currency, payment account, approval status, attachment, order/work order optional, notes.

### `financial_accounts`
- Tenant, account code, name, type, bank details encrypted/masked where required, status.
- Bank account identifiers should be encrypted at rest at application layer and access restricted.

## 11. Notification, audit, attachments, import and settings

### `notification_rules`
- `id`, `tenant_id`, `event_key`, enabled, recipient_selector JSONB, channels JSONB, template_id, priority, throttle_seconds, conditions JSONB, timestamps.

### `notification_templates`
- Tenant nullable for platform defaults; event/channel, locale, subject, body, version, status.

### `notifications`
- `id`, `tenant_id`, `recipient_user_id`, event_key, entity_type, entity_id, title, body, payload JSONB, priority, read_at, created_at, expires_at.
- index recipient/read/time.

### `notification_deliveries`
- `id`, `tenant_id`, notification_id, channel, destination_ref, provider, status, attempts, next_attempt_at, sent_at, provider_message_id, error_code, error_detail_redacted, idempotency_key, created_at, updated_at.
- unique idempotency key; index status/next retry.

### `outbox_events`
- `id UUID PK`, `tenant_id`, `event_key`, `aggregate_type`, `aggregate_id`, `payload JSONB`, `occurred_at`, `published_at`, `attempts`, `next_attempt_at`, `status`.
- transactional outbox rows are written with business transactions.

### `audit_logs`
- `id`, `tenant_id NULL`, `actor_user_id NULL`, `action`, `entity_type`, `entity_id`, `before_json`, `after_json`, `reason`, `ip_hash/metadata`, `correlation_id`, `created_at`.
- append-only; redact secrets and sensitive identifiers.

### `attachments`
- `id`, `tenant_id`, `object_key`, `original_filename`, `mime_type`, `size_bytes`, `checksum`, `uploaded_by`, `created_at`, `scan_status`.
- Files stored in private object storage; download uses authorization and short-lived signed URLs.

### `import_jobs`, `import_job_rows`
- Import job: tenant, type, file attachment, mapping JSON, status, counts, started/finished, created_by.
- Row: row number, source JSON, normalized JSON, status, error JSON, created entity ID.

### `custom_field_definitions`, `custom_field_values`
- Definition: tenant, module/entity, key, label, data type, options, required, permissions, status.
- Values: tenant, definition, entity ID, value JSON. Validate type and entity ownership; index selectively.

## 12. Relationship summary

- Tenant 1—N users through memberships; tenant 1—N master/transaction rows.
- Customer 1—N quotations/orders/invoices/receipts/returns.
- Sales order 1—N lines; order may 1—N work orders and dispatches.
- Product/variant 1—N BOM/spec revisions.
- Work order 1—N stages, production entries, QC, rework and material consumption.
- Supplier 1—N purchase orders/bills/payments; PO 1—N receipts.
- Material 1—N lots and inventory transactions/balances/reservations.
- Invoice 1—N lines; receipt N—N invoices via allocations.
- Tenant 1—N notification rules, notifications, audit logs and attachments.

## 13. Critical indexes
- Tenant ID on all tenant tables; combine with commonly queried status/date/foreign key.
- Orders: `(tenant_id,status,promised_delivery_date)`, `(tenant_id,customer_id,received_date)`.
- Production: `(tenant_id,work_order_id,production_date)`, `(tenant_id,production_date,stage_id)` where stage_id is available through stage join or denormalized carefully.
- Stock ledger: `(tenant_id,material_id,transaction_date)`, source document reference.
- Balances: unique tenant/material/lot/location keys.
- Invoices: `(tenant_id,customer_id,due_date,status)`, `(tenant_id,invoice_date)`.
- Notifications: `(tenant_id,recipient_user_id,read_at,created_at DESC)`.
- Audit: `(tenant_id,entity_type,entity_id,created_at DESC)`.
- Use partial indexes for active records and retryable jobs where appropriate; validate with query plans.

## 14. Constraints and posting rules
- Document numbers unique within tenant and document type.
- Quantity/rate/amount fields non-negative unless explicitly signed adjustment type.
- Tax rates constrained to valid configured range; legal tax rules validated separately.
- A posted stock movement requires a source/reason and valid material/unit/location.
- Invoice total = taxable value + tax + adjustments/round-off according to tenant policy.
- Payment allocations cannot exceed receipt amount or invoice outstanding unless credit/unapplied logic is explicit.
- Foreign keys always tenant-consistent.
- Posted invoice, payment, stock ledger and audit records cannot be physically deleted.
- Status transitions are validated in application/domain layer and recorded in transition history.

## 15. Migration and schema evolution
- Use versioned migrations, backward-compatible rollout, and migration checks.
- Never rely on JSONB for core relational data, balances, joins or permissions.
- JSONB is for extensible attributes, snapshots and event payloads.
- Create retention and archive policy for notification deliveries, imports, audit and attachments.
- Test tenant isolation and restore procedure on every release candidate.
