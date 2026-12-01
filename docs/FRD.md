# Garment Business Management SaaS — Functional Requirements Document (FRD)

**Version:** 1.0  
**Status:** Full product functional specification  
**Related document:** PRD.md


## 1. Purpose

Define the functional behaviour, fields, workflows, validation rules, state transitions, permissions, notifications and acceptance expectations for a multi-tenant garment/textile business management SaaS.

## 2. Global Functional Rules

- Every business record is scoped to a tenant. Requests must be authorized against tenant membership and role permissions.
- Records have unique identifiers and human-readable document numbers where applicable.
- Date/time is stored consistently and displayed using tenant timezone. Date-only business fields remain date-only.
- Monetary values use currency-aware precision. Tax, discounts and rounding are explicit, configurable and auditable.
- Posted stock, payment and invoice transactions are not destructively edited; correction workflows create reversals/adjustments.
- List pages support search, filters, sorting, pagination, saved views where supported, bulk operations only for safe actions and exports.
- User-visible errors identify the problem and next action; technical details are not exposed.
- All create/update/delete/approve/post/void operations are validated server-side.
- Status changes create activity events. High-impact actions require confirmation and/or approval according to tenant policy.
- Tenant administrators can configure fields, stages, units, numbering, notification routing and document templates within supported limits.

## 3. Authentication, Tenant and SaaS Administration

### FR-AUTH-001 Account registration
**Requirement:** User can register with email and/or supported identity provider, verify identity and create or join a tenant.  
**Acceptance:** Unverified account cannot perform privileged business actions; verification flow is replay-safe; expired verification can be renewed.

### FR-AUTH-002 Login/session
- Login, logout, session expiry, account recovery, session revocation and optional MFA.
- Login attempts are rate-limited and security events are logged.

### FR-TEN-001 Tenant creation
- Create tenant with legal/trade name, slug, owner, locale, timezone, currency and initial plan/trial state.
- Slug uniqueness and reserved-name validation.
- Tenant creation is idempotent for retried requests.

### FR-TEN-002 Tenant isolation
- All tenant-owned API reads/writes are tenant-scoped.
- Tenant ID cannot be trusted solely from client input; derive and validate from authenticated context.
- Files, exports, notifications, background jobs, search indexes and caches are tenant scoped.
- Automated test suite attempts cross-tenant ID access and must return no data.

### FR-TEN-003 SaaS plans and entitlements
- Platform admin defines plans, pricing metadata, trial duration, seat/location/storage limits, modules and entitlements.
- Tenant plan changes are effective-dated and recorded.
- Limit exceeded behaviour is defined per entitlement: block, warn, or permit temporary overage.
- Trial expiry, past due, grace period, suspension, reactivation and cancellation are supported.
- Tenant data is retained according to policy; suspended tenants have a defined read/export/recovery experience.

### FR-TEN-004 Platform administration
- Platform admin can search tenants, view tenant status, plan, usage, owner and support history.
- Support impersonation or elevated access, if implemented, must require reason, explicit access banner, expiry, audit and least privilege; prefer read-only support access.
- Platform admin operations are separate from tenant business roles.

## 4. Onboarding Wizard

### FR-ONB-001 Progress and resumability
- Wizard saves each completed step.
- User may resume later and see progress.
- Required steps block activation only where truly necessary; optional setup can be skipped.

### FR-ONB-002 Business details
Fields: business/legal name, display name, business type, industry subtype, logo, primary contact, phone, email, address, country, state, city, postal code, tax/GST status, GSTIN, financial year, timezone, currency, language.
- Validate formats where applicable, but allow businesses without registration identifiers.

### FR-ONB-003 Business model selection
Options include manufacturing, job-work/services, trading, mixed. Selection activates relevant navigation and setup questions; user can change later.

### FR-ONB-004 Location setup
Create one default location/warehouse/workshop; support adding more. Location code/name, type, address, active status and optional bins.

### FR-ONB-005 Production setup
- Configure operations/stages, order types, default routing, daily reporting fields, units and shift schedule.
- Provide suggested templates, editable by tenant.

### FR-ONB-006 Catalog and opening data
- Add/import customers, suppliers, products, materials, workers, machines and opening stock.
- Imports are previewed and validated before committing.

### FR-ONB-007 Invoice configuration
- Business invoice header/footer, logo, address, tax IDs, invoice numbering prefix/sequence, tax settings, bank details, payment terms, service description defaults, fields shown and amount-in-words setting.
- Preview sample invoice before activation.

### FR-ONB-008 User invitation
- Invite users by email, assign role/location, expire/revoke invite and show invitation state.

### FR-ONB-009 Activation checklist
- Show setup completeness and recommended next steps.
- Workspace can activate with incomplete optional data.

## 5. Customer CRM

### FR-CUS-001 Create customer
Fields: customer code (generated/configurable), display/legal name, customer type, phone, alternate phone, email, GSTIN/tax ID, billing address, shipping addresses, category, price list, payment terms, credit limit, notes, tags, active state, attachments and optional contact persons.

### FR-CUS-002 Customer validation
- Customer code unique within tenant.
- GSTIN validation format where relevant.
- Warn for possible duplicates based on normalized name, phone, GSTIN/email; user can confirm or link existing record.

### FR-CUS-003 Customer list/detail
- Search name/code/contact/GSTIN.
- Filter category, active state, location, outstanding range and date.
- Detail page shows profile, order history, quotations, invoices, payments, statement, notes and attachments.

### FR-CUS-004 Quick-create customer from order
- Quick-create modal allows required fields only.
- Save customer and return to the in-progress order without losing entered data.

### FR-CUS-005 Customer update/archive/merge
- Archive is preferred to deletion where referenced.
- Merge requires selecting surviving customer, previewing linked records, confirmation and audit trail.

## 6. Supplier Management

### FR-SUP-001 Supplier profile
Fields: supplier code, legal/display name, contacts, address, GST/tax ID, payment terms, categories/materials, bank/payment details (permission-restricted), notes, attachments, active state.

### FR-SUP-002 Supplier history
Show purchases, POs, receipts, bills, returns, payments, lead times, prices and outstanding.

### FR-SUP-003 Duplicate detection
Warn on normalized name, phone, tax ID or bank details matches; do not automatically merge.

## 7. Product, Service, Variant and BOM

### FR-PRO-001 Catalog record
- Product/service code, name, type, category, description, base unit, default price, tax category, cost estimate, status, attachments and custom fields.
- Code unique per tenant.

### FR-PRO-002 Variants
- Configure dimensions (size, colour, style, GSM, yarn count or tenant-specific dimensions).
- Maintain variant matrix and per-variant SKU/stock where relevant.
- Prevent duplicate variant combinations.

### FR-PRO-003 Specification
- Attach artwork, technical specs, measurement sheet, composition and revision.
- Order may snapshot specification so future product edits do not rewrite historical orders.

### FR-BOM-001 BOM
- BOM includes version, effective dates, material lines, quantity per finished unit or batch, UOM, wastage percentage, alternate materials, notes and approval.
- BOM calculations use unit conversion and rounding policy.
- BOM changes do not alter released work orders; work orders reference a BOM version or order-specific snapshot.

## 8. Quotations and Orders

### FR-QUO-001 Quotation
- Create quote with customer, issue/expiry dates, lines, variants, quantities, rates, discounts, tax, terms and notes.
- Save draft, submit for approval if configured, issue, revise, accept, reject, expire or convert to order.
- Issued quote changes create a revision; accepted quote conversion preserves reference and snapshot.

### FR-ORD-001 Sales order creation
Fields: order number, customer, received date, created by, customer PO/reference, promised delivery date, requested date, location, product/service lines, size/colour/variant matrix, quantities, unit/rate, discount, tax, payment terms, advance, delivery instructions, production type, attachments, notes, priority and assigned owner.

### FR-ORD-002 Order calculations
- Line amount, discount, taxable amount, tax components and grand total calculated from configured rules.
- Totals recalculate when valid inputs change.
- Quantity and price cannot be negative; fractional quantity permitted only for configured units.

### FR-ORD-003 Order lifecycle
Supported baseline states: draft, pending approval, confirmed, planning, in production, partially completed, ready for QC, QC hold, ready to dispatch, partially delivered, delivered, on hold, cancelled, closed. Tenant may configure additional safe statuses and transitions.
- Transition validation prevents skipping mandatory stages when tenant workflow requires them.
- Cancelled/closed orders cannot receive production or dispatch transactions except controlled reopening.

### FR-ORD-004 Order changes
- Changes to quantity, specifications, rates, delivery promise or customer after confirmation require change reason.
- System recalculates material requirements and flags impact on reservations, production and delivery.
- User must confirm any impact and permitted approval is applied.

### FR-ORD-005 Order timeline
- Timeline includes received, confirmed, date changes, production, material issues, QC, dispatch, delivery, invoice, payment and notes.
- Event actor and timestamp are displayed.

### FR-ORD-006 Partial fulfilment
- Orders support partial production, QC release, delivery, invoicing and payment.
- Remaining quantities and status are calculated and visible.

## 9. Calendar and Scheduling

### FR-CAL-001 Calendar views
Month, week, day and list views. Tenant timezone and working calendar are respected.

### FR-CAL-002 Order date events
- Order received date and promised delivery date are visible as separate calendar events.
- Events link to order detail.
- Received date is not silently changed when promised date is moved.

### FR-CAL-003 Filters
Filter by event type, customer, order, location, owner, stage, status and assigned resource.

### FR-CAL-004 Risk indicators
Show overdue and at-risk dates. At-risk logic uses configured lead time, production progress, material readiness and capacity signals; explain the reason, not only a red marker.

### FR-CAL-005 Rescheduling
- Rescheduling prompts confirmation and records actor, old date, new date and reason.
- Production/resource conflicts are surfaced.
- Drag/drop is optional; forms remain available for accessible keyboard use.

### FR-CAL-006 Other calendar items
Maintenance, shifts, production milestones, purchase due dates, reminders, dispatch and delivery events.

## 10. Production and Work Orders

### FR-WO-001 Work order creation
Create from confirmed order lines, job-work/service orders or planned stock production. Required fields: work order number, tenant/location, product/specification snapshot, quantity, routing, dates, priority, BOM version, linked order, assignments and notes.

### FR-WO-002 Routing configuration
- Define stages, sequence, stage type, required QC, resource skills, machine types, planned duration and subcontract flag.
- Allow order-specific routing override with approval/reason.

### FR-WO-003 Stage tracking
- Planned and actual start/finish, assigned worker/team/machine, input/output, accepted, rejected, rework, scrap, notes and attachments.
- Stage can be queued, ready, in progress, blocked, completed, skipped (permission-controlled), cancelled.
- Stage completion validates quantities and downstream availability.

### FR-WO-004 Daily production entry
- Record date, work order/product, stage, machine, worker/team, shift, quantity, accepted quantity, rejected quantity, rework quantity, downtime, note and source.
- Quick-entry grid supports configurable production columns, date rows, totals, inline validation, draft save and bulk commit.
- Import/copy previous entry can be used but duplicate submissions must be idempotent.
- Editing posted entries requires permission and reason; adjustment history retained.

### FR-WO-005 Production totals
- Daily, stage, order, product, machine and worker totals calculated.
- Dashboard/report totals use a defined treatment of accepted/rejected/rework; configurable report dimensions but consistent ledger definitions.
- Prevent double counting when a quantity moves between stages.

### FR-WO-006 WIP and bottleneck
- Display WIP quantity at each stage and aging.
- Identify stage with accumulating queue, blocked orders and capacity conflicts.
- Bottleneck indicators are advisory and based on measurable data.

### FR-WO-007 Outsourcing
- Record vendor, operation, sent quantity, date, challan, expected return, charges, received quantity, quality and discrepancies.
- Partial returns and reconciliation supported.

### FR-WO-008 Work order close
- Closure validates completed/remaining quantities, material transactions, QC disposition, outsourced balance and linked order state.
- Close requires role permission and optionally approval.

## 11. Material, Inventory and MRP

### FR-MAT-001 Material master
Fields: material code, name, category, specification, supplier, base UOM, alternate UOM conversions, reorder level, safety stock, preferred location, costing settings, batch tracking, expiry tracking, active state and attachments.

### FR-INV-001 Stock ledger
Transactions: opening, receipt, issue, reservation, reservation release, return, transfer, production consumption, scrap, adjustment, count variance, supplier return and customer return. Each transaction stores source, material, quantity, UOM, location, batch/lot, date, actor, reason and linkage.

### FR-INV-002 Stock balances
- On-hand = posted physical receipts minus posted physical issues/consumption plus adjustments and returns according to ledger rules.
- Reserved stock is separately tracked.
- Available stock is calculated as on-hand minus active reservations, subject to tenant policy.
- In-transit and QC-hold stock are separately represented.

### FR-INV-003 Stock adjustment
- Adjustment requires reason, permission and approval based on threshold.
- Negative-stock policy configurable: disallow, warn/allow by permission, or allow with audit.
- No direct edit to ledger-derived balance.

### FR-INV-004 Reservation
- Reserve materials for order/work order.
- Validate available quantity; support partial reservation and shortage visibility.
- Reservation can be released when order is cancelled, changed or completed.
- Prevent reservation race conditions with transaction/locking strategy.

### FR-MRP-001 Material requirements
- Calculate requirements from BOM version, planned production quantity, already consumed quantity, reservation, stock, open POs and tenant-configured safety stock.
- Wastage allowance applied according to BOM configuration.
- Show gross requirement, available, reserved for other demand, on-order, net shortage and suggested purchase quantity.
- Allow planner to review before creating requests.

### FR-INV-005 Material issue/return
- Issue materials to work order, with batch/location selection and quantity validation.
- Return unused materials to stock; capture disposition and source.
- Substitution requires configured approval and records actual BOM deviation.

### FR-INV-006 Stock count
- Create count sheet by location/category/material.
- Capture expected, counted and variance.
- Reconciliation posts adjustment transaction after approval.

### FR-INV-007 Batch/lot traceability
- Track batch/lot through receipt, stock location, issue, production consumption and output where enabled.
- Search traceability for affected material/output.

## 12. Procurement

### FR-PO-001 Purchase request
- Created manually or from shortage suggestions.
- Lines include material, quantity, UOM, suggested supplier, need-by date, linked demand and notes.
- Approval based on configurable amount/role.

### FR-PO-002 Supplier quote/RFQ
- Capture supplier quotes, price, lead time, validity, taxes, freight, terms and attachments.
- Compare multiple quotes and record selection rationale.

### FR-PO-003 Purchase order
- PO number, supplier, delivery location, expected date, line items, price, tax, discount, freight, terms, linked request and approval.
- Revision and approval history.
- Send/print/email PDF.

### FR-PO-004 Receipt/GRN
- Receive full or partial quantity against PO.
- Capture accepted, rejected, damaged, shortage, excess, batch, inspection, date and documents.
- Posting accepted receipt updates inventory transactionally; QC-hold quantities remain unavailable until released.

### FR-PO-005 Purchase return and supplier bill
- Returns linked to receipt/PO.
- Supplier bills may be matched to PO and receipt; variance warning for quantity/price/tax.
- Supplier payment and payable balance tracked if finance module enabled.

## 13. Workforce and Labour

### FR-WRK-001 Worker record
Worker code, name, contact, address, employment/contract type, skill, skill level, wage type, rates, active status, joining/exit, documents and notes.

### FR-WRK-002 Skills
- Skill categories and skill levels configurable.
- Work assignment validates required skills or warns according to policy.

### FR-WRK-003 Attendance/availability
- Attendance by date, shift, present/absent/leave, hours and overtime.
- Manual corrections require permission and audit.

### FR-WRK-004 Production assignment
- Assign worker/team to work order/stage/operation and shift.
- Conflict/availability warnings.
- Capture output and labour time.

### FR-WRK-005 Wage calculation
- Support hourly, daily, monthly and piece-rate models.
- Rules, rounding, adjustments, approvals and calculation details are traceable.
- Export wage report; full statutory payroll is outside initial accounting boundary.

## 14. Machines and Maintenance

### FR-MCH-001 Equipment registry
Equipment ID, name, category/type, manufacturer, model, serial, purchase date/cost, location, capacity, status, warranty, attachments and notes.

### FR-MCH-002 Assignment
- Assign compatible machine to stage/work order and time period.
- Detect scheduling conflicts; allow authorized override with reason.

### FR-MCH-003 Downtime
- Start/end, reason/category, machine, work order impact, operator report, repair action and cost.
- Downtime included in utilization reporting.

### FR-MCH-004 Maintenance
- Preventive schedule, checklist, due date, service provider, work request, completion, parts and cost.
- Due/overdue alerts.
- Machine status changes to maintenance and is unavailable for assignment when policy requires.

## 15. Quality Control

### FR-QC-001 Inspection plans
- Configurable checkpoints by product, order, operation or stage.
- Define sample quantity, measurement/criteria, tolerances and required evidence.

### FR-QC-002 Inspection record
- Inspection linked to order/work order/stage/lot.
- Inspector, date, sample, passed, failed, defect category, severity, quantity, notes and photos.

### FR-QC-003 Disposition
- Pass, hold, rework, reject/scrap.
- QC hold prevents dispatch or downstream processing according to workflow.
- Rework creates traceable task/stage and requires follow-up inspection.

### FR-QC-004 Analytics
- Defects by type, operation, worker/team, machine, product, supplier and period.
- Rates use defined denominators and are documented in reports.

## 16. Dispatch, Delivery and Returns

### FR-DSP-001 Dispatch plan
- Select QC-released quantities, packaging, size/variant breakdown, destination, planned dispatch date and carrier.

### FR-DSP-002 Delivery challan
- Generate tenant-branded document with number, buyer, item, quantity, lot/reference, dispatch details and signatures as configured.

### FR-DSP-003 Dispatch record
- Partial dispatch allowed.
- Track dispatched, delivered, returned and remaining quantities.
- Store tracking/carrier reference, proof of dispatch and delivery.

### FR-DSP-004 Returns
- Customer return reason, quantity, lot, inspection, disposition and credit-note linkage.
- Restock only after appropriate inspection/transaction.

## 17. Invoicing and Payments

### FR-BIL-001 Invoice creation
- Create invoice from order, delivery, job-work service, or authorized manual entry.
- Prevent duplicate invoice for same quantity unless partial/remaining billing is allowed.
- Invoice snapshots customer, item, rate, tax and address information at posting.

### FR-BIL-002 Invoice fields/template
- Tenant business name/address/contact/GSTIN.
- Buyer details/address/GSTIN.
- Invoice number/date, order reference, buyer PO, lot number, D.C. number/date.
- Particulars, quantity/weight, UOM, rate, taxable amount.
- Tax breakdown, round-off, total, amount in words.
- Service description, bank details, terms, signature and footer.
- Configurable visibility/ordering/labels and print preview.

### FR-BIL-003 Tax calculation
- Tax rates and components configurable by tenant and document type.
- Validate tax configuration and rounding; do not infer tax treatment solely from location.
- Store taxable base, component rates/amounts, round-off and final total.

### FR-BIL-004 Invoice status
Draft, issued, partially paid, paid, overdue, void/cancelled. Status rules based on due date, payment allocation and allowed actions.

### FR-PAY-001 Payment entry
- Date, amount, mode, transaction reference, payer, bank/cash account, notes, attachment and allocation.
- Modes: cash, UPI, bank transfer, cheque, card/other tenant-defined.
- Partial payments and multiple invoices per receipt supported.

### FR-PAY-002 Allocation
- Allocate receipt across invoices and optionally customer advance/on-account balance.
- Recalculate outstanding atomically.
- Prevent amount allocation exceeding available receipt amount unless policy permits unapplied credit.
- Duplicate transaction reference warning.

### FR-PAY-003 Payment notification
- Event triggers configured notifications on payment received, partial payment, payment reversal and overdue milestones.
- Notification should contain amount, customer, invoice and secure link; avoid exposing sensitive details in insecure channels.

### FR-FIN-001 Expenses
- Expense category, vendor, date, amount, tax, payment mode/account, attachment, notes and approval state.
- Expense report and category totals.

### FR-FIN-002 Receivables
- Outstanding by customer and invoice.
- Ageing buckets configurable (e.g. current, 1–30, 31–60, 61–90, 90+ days).
- Overdue reminders and statement generation.

## 18. Notification Engine

### FR-NOT-001 Event catalogue
Minimum events: new order, order confirmed, order amended/cancelled, promised delivery approaching, order overdue/at risk, production started/completed/blocked, daily production threshold/summary, material shortage, low stock, purchase request pending, PO approved/rejected, receipt posted, QC failed/rework created, order ready to dispatch, dispatched/delivered, invoice issued, payment received/partial, payment overdue, expense approval, machine breakdown, maintenance due, user invited, onboarding incomplete, subscription renewal/payment/failure/expiry.

### FR-NOT-002 Recipient rules
- Default role-based recipient mapping and explicit user overrides.
- Owner receives configured business-critical events.
- Event can notify assigned person, role, location manager or watchers.
- Recipients must be active tenant members with permission.

### FR-NOT-003 Channels
- In-app inbox mandatory.
- Email channel with tenant preferences and verified recipients.
- SMS/WhatsApp channel via provider integration; requires tenant configuration, consent and provider policy compliance.

### FR-NOT-004 Notification preferences
- Enable/disable event and channel.
- Immediate/digest, quiet hours, escalation and severity.
- Critical security/platform messages are not controlled by ordinary business notification settings.

### FR-NOT-005 Delivery handling
- Store notification event, rendered template version, recipient, channel, status, retry count, timestamps and provider ID.
- Retries with backoff for transient failure; permanent failure surfaced.
- Deduplicate repeated events using idempotency key.
- Read/unread and mark read; bulk mark read.
- Deep link to authorized record.

### FR-NOT-006 Example event rules
| Event | Default recipients | Default priority | Default delivery |
|---|---|---|---|
| New order received | Owner, sales lead | High | In-app + email |
| Payment received | Owner, accountant, assigned sales | Normal | In-app; optional email |
| Order delivery approaching | Owner, manager, production lead | High | In-app; digest/email configurable |
| Order overdue | Owner, manager | High | Immediate in-app + email |
| Material shortage | Production manager, storekeeper, purchaser, owner | High | In-app |
| QC failure | QC lead, production supervisor | High | In-app |
| Machine breakdown | Production manager, maintenance owner | High | In-app |
| Invoice overdue | Owner, accountant, sales owner | Normal/high based on ageing | In-app + optional email |
| PO awaiting approval | Approver | Normal | In-app |

## 19. Dashboard and Reports

### FR-DASH-001 Role-aware dashboard
- Widgets are permission-aware and configurable.
- Owner dashboard includes order KPIs, production, risk, inventory, receivables, sales and notifications.
- Other roles see relevant operational widgets.

### FR-REP-001 Reports catalogue
Reports include customer activity, sales/order register, order ageing, promised delivery adherence, production by date/stage/worker/machine, planned vs actual, WIP ageing, material consumption/variance, stock ledger, stock valuation, shortage, purchases, supplier lead time, labour output/wages, machine downtime/utilization, QC defects/rework, dispatch/delivery, invoices, payments, receivables ageing, expenses and order profitability.

### FR-REP-002 Filtering/export
- Date, location, customer, order, product, stage, worker, machine, supplier, status filters as applicable.
- Export respects filters and access permissions.
- Large exports run asynchronously and notify requester when ready.

### FR-REP-003 Saved views
Users may save permitted filters/column settings. Saved views are user-private or shared within tenant according to setting.

## 20. Document and File Handling

### FR-FILE-001 Attachments
- Attach file to supported records, with filename, type, size, uploader, date, visibility and optional description.
- Validate allowed types and size; secure access via authorization-controlled download.

### FR-FILE-002 Document templates
- Tenant-specific templates for quotations, invoices, challans, purchase orders, work orders, packing lists and statements.
- Preview and version templates.
- Generated documents preserve snapshot of source data at generation/posting time.

## 21. Import and Export

### FR-IMP-001 Import wizard
- Select data type and file; map columns; validate; preview; resolve duplicates; commit; display job status.
- Provide sample templates and mapping profiles.
- Invalid rows do not silently import; user can correct/retry.

### FR-IMP-002 Opening balances
- Stock, receivables/payables, worker records and other opening data imported with effective date and source.
- Financial and stock opening balances require confirmation and audit.

### FR-EXP-001 Export
- Export selected list/report to CSV/XLSX/PDF where applicable.
- Data export includes record identifiers and configured fields; sensitive fields excluded unless authorized.

## 22. Settings, RBAC and Approval

### FR-RBAC-001 Roles
Tenant may create roles from templates and assign permissions by module/action/location. Baseline roles: Owner/Admin, Manager, Sales, Production, Storekeeper, Purchaser, Accountant, QC, Dispatch, Worker/Operator.

### FR-RBAC-002 Permissions
Actions include view, create, edit, delete/archive, approve, post, void, export, manage settings and manage users. Permissions are server-enforced.

### FR-RBAC-003 Data scope
- Tenant-wide, location-scoped, assigned-record scoped or own records, depending on role and feature.
- Financial visibility separately controlled.

### FR-APR-001 Approvals
Approval workflows configurable for discount, credit-limit override, stock adjustment, purchase request/PO, expense, material substitution, invoice void and other sensitive operations.
- Approver, threshold, status, comments, rejection reason and audit.
- Requester cannot approve own action if separation-of-duty policy enabled.

## 23. Audit and Activity

### FR-AUD-001 Audit trail
Record actor, tenant, action, entity type/id, timestamp, source, reason, request/correlation ID, and before/after values where safe. Critical logs are immutable to tenant roles.

### FR-AUD-002 Activity timeline
Display relevant events on customer, order, work order, invoice, material, PO and machine records. Filterable and permission-aware.

## 24. Acceptance Test Scenarios (End-to-End)

### AT-01 Tenant onboarding
Given a new business, when owner signs up and completes setup, then a tenant workspace is created with business profile, timezone, currency, invoice settings, initial location, owner role and configured workflow; setup can be resumed.

### AT-02 Excel customer import
Given a valid customer spreadsheet, when columns are mapped and previewed, then valid rows import, duplicate warnings are presented, invalid rows are downloadable and no row is silently discarded.

### AT-03 Create customer and order
Given a user with order permission, when they create or quick-create a customer and place an order, then order number, received date, promised delivery date, line quantities, pricing/tax and customer links are saved and visible on calendar.

### AT-04 New order notification
Given owner notification preferences include new orders, when a new order is confirmed/received, then an in-app notification is created for configured recipients, delivered through enabled channels, and deep-links to the order.

### AT-05 Calendar promise date
Given an order with received and promised dates, then both events appear, filters work, and changing the promise date records old/new values and does not alter received date.

### AT-06 Material planning
Given a released BOM and order quantity, when MRP runs, then gross requirements, available/reserved/on-order quantities and shortages are calculated consistently and can generate a purchase request.

### AT-07 Stock receipt and issue
Given a PO, when accepted material is received, then stock ledger and balance update transactionally; when issued to work order, reservation/available quantity and material traceability update correctly.

### AT-08 Production entry
Given a work order, when supervisor records daily output, then stage, worker/machine, accepted/rejected/rework quantities and totals update; duplicate request cannot double post.

### AT-09 QC and rework
Given a failed inspection, then affected quantity is held, defect record is created, rework is assigned, and dispatch is blocked until released under configured policy.

### AT-10 Partial dispatch
Given QC-approved production, when partial quantities are dispatched, then delivered/remaining quantities are accurate and order status is partial/complete as appropriate.

### AT-11 Invoice and payment
Given an order/delivery, when invoice is posted, then invoice snapshot, tax components, total, round-off and amount-in-words are generated; partial payment allocation updates balance and payment notification is sent.

### AT-12 Notifications
Given tenant-configured events and recipients, when event occurs, then duplicate suppression, channel delivery, retry, status, read/unread and audit work.

### AT-13 Tenant isolation
Given user in tenant A, when they attempt to access tenant B record by URL/API/export/file identifier, then access is denied and no information leaks.

### AT-14 Permissions
Given role without invoice-post permission, when it attempts invoice posting, then server rejects it regardless of UI state.

### AT-15 Audit and corrections
Given posted stock/payment/invoice transaction, when correction is made, then reversal/adjustment workflow preserves original record and audit history.

### AT-16 SaaS lifecycle
Given tenant trial expires or payment becomes past due, then configured warnings/grace/suspension occur without destructive data loss and owner can recover according to policy.

## 25. Requirements Traceability
Each functional requirement must have implementation ticket(s), design reference, automated test(s), release tag and status. Requirement IDs must remain stable through revisions; deprecated IDs must be documented.
