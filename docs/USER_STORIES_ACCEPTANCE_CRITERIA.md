# User Stories & Acceptance Criteria — Garment Business SaaS

**Document ID:** GBS-TS-001  
**Version:** 1.0  
**Status:** Product baseline  
**Scope:** Full product; not MVP-only  

## 1. Conventions

- Stories are grouped by domain and use IDs `US-{DOMAIN}-{NNN}`.
- Acceptance criteria use Given/When/Then and are testable.
- Unless stated otherwise, actions are tenant-scoped and require the appropriate permission.
- The platform must record audit history for business-critical changes.
- “Owner” means an authorized tenant owner; “Platform Admin” is a SaaS operator and is not a tenant business user.
- Dates are stored consistently, displayed in the tenant's configured time zone, and date-only business fields remain date-only.

## 2. Roles

- **Platform Admin:** SaaS tenant lifecycle, plan catalog, support tooling, platform health; tenant business data access is restricted and audited.
- **Tenant Owner:** business settings, users, approvals, all tenant business modules, financial visibility.
- **Business Manager:** operational management; permissions configurable.
- **Sales:** customer, quotation and order access; no default cost/profit access.
- **Accountant:** billing, receipts, expenses, tax reports and receivables.
- **Storekeeper:** stock, receipts, issues, transfers and stock counts.
- **Production Planner/Supervisor:** work orders, routing, schedules, stage progress, worker/machine assignments.
- **Worker/Operator:** assigned tasks and limited production reporting.
- **Quality Inspector:** QC inspections, defect/rework records and release decisions.
- **Dispatch:** packing, delivery and dispatch records.

## 3. Tenant, subscription and platform administration

### US-TEN-001 — Create a tenant
**As** a business owner, **I want** to register my garment business as a tenant, **so that** my business information and records are isolated from other businesses.
- AC1: Registration creates a unique tenant ID and initial owner membership.
- AC2: Tenant records cannot be read or modified by another tenant's users.
- AC3: Registration validates email/phone and applies anti-abuse controls.
- AC4: Tenant creation is idempotent for retry-safe registration operations.

### US-TEN-002 — Manage tenant subscription
**As** a tenant owner, **I want** to view my plan, billing period, entitlements and subscription status.
- AC1: Plan, limits, enabled features and renewal information are visible.
- AC2: Plan entitlement checks are enforced server-side.
- AC3: Downgrades do not silently delete data; limit conflicts are surfaced with a resolution path.
- AC4: Payment failure and grace-period policies are configurable and clearly communicated.

### US-TEN-003 — Platform-admin tenant operations
**As** a platform admin, **I want** to activate, suspend, resume and inspect tenant lifecycle metadata.
- AC1: Platform actions are audit logged with actor, reason, timestamp and affected tenant.
- AC2: Suspension blocks tenant access according to policy without deleting data.
- AC3: Support access to tenant data requires scoped, time-limited, auditable authorization.

## 4. Onboarding and business configuration

### US-ONB-001 — Guided onboarding
**As** a new tenant owner, **I want** a guided setup wizard, **so that** I can configure the business before entering operational data.
- AC1: Wizard covers business identity, contact/address, tax details, financial defaults, units, locations, production setup, invoice settings and user invitation.
- AC2: Progress is saved; owner may exit and resume.
- AC3: Required fields are validated inline and at step transition.
- AC4: Completion creates a setup summary and checklist.
- AC5: Skip/optional steps are clearly identified and can be completed later.

### US-ONB-002 — Configure business profile
**As** an owner, **I want** to enter business name, logo, address, contact details, GSTIN, bank details and invoice footer.
- AC1: Validated fields are saved and versioned where changes affect documents.
- AC2: Invoice preview reflects configuration before saving.
- AC3: Sensitive fields are masked where appropriate and access-controlled.

### US-ONB-003 — Configure units, numbering and tax defaults
**As** an owner, **I want** to set units, fiscal year, document prefixes, tax defaults and rounding.
- AC1: Numbering rules are unique within the tenant and document type.
- AC2: Issued numbers are never reused after void/cancel.
- AC3: Defaults can be overridden only where permitted on the transaction.
- AC4: Tax settings are effective-dated and retained for issued documents.

### US-ONB-004 — Import existing spreadsheets
**As** an owner, **I want** to import customers, products/materials, opening inventory and historical/active orders.
- AC1: Import supports template download, mapping, preview, validation and confirmation.
- AC2: Invalid rows show field-level errors and can be corrected without re-uploading valid rows.
- AC3: Duplicate detection is configurable and reports potential matches.
- AC4: Import results provide counts of created, skipped and failed records and a downloadable error report.
- AC5: Import cannot bypass tenant isolation, stock rules or audit history.

## 5. Users, roles and permissions
### US-IAM-001 — Invite users
**As** an owner/admin, **I want** to invite staff and assign roles, **so that** they can work within appropriate permissions.
- AC1: Invite has expiry and acceptance flow.
- AC2: Role assignment is tenant-scoped and can be changed or revoked.
- AC3: Revocation invalidates active sessions/tokens within configured limits.

### US-IAM-002 — Configure permission matrix
**As** an owner, **I want** permission grants by module and action, **so that** staff access is least-privilege.
- AC1: View/create/edit/delete/approve/export permissions can be configured where supported.
- AC2: Financial fields and cost/profit data can have separate permissions.
- AC3: Server authorization is authoritative; UI hiding alone is insufficient.
- AC4: Role changes and permission edits are audited.

## 6. Customer and supplier management
### US-CRM-001 — Create customer
**As** sales, **I want** to create a customer with contacts, addresses, GST/tax details, terms, credit limit and notes.
- AC1: Customer code is unique per tenant.
- AC2: Required customer fields are configurable; duplicates are flagged.
- AC3: Customer can have multiple billing/shipping/contact addresses.
- AC4: Customer profile displays orders, invoices, receipts, outstanding and activity history subject to permissions.

### US-CRM-002 — Customer search and import
**As** sales, **I want** to search/filter/import customers, **so that** I can quickly find and maintain accounts.
- AC1: Search supports code, name, phone, GSTIN and contact identifiers.
- AC2: Filters and pagination preserve query state.
- AC3: Bulk import uses preview, validation, duplicate review and audit record.

### US-CRM-003 — Customer pricing and credit
**As** an authorized user, **I want** customer-specific prices, terms and credit limits.
- AC1: Pricing rules have effective dates and priority.
- AC2: Orders beyond credit policy show a warning or approval requirement, not silent acceptance.
- AC3: Credit exposure includes configured outstanding and open order exposure.

### US-SUP-001 — Manage suppliers
**As** procurement, **I want** supplier profiles, contacts, GST/tax details, terms, materials, price history and outstanding balances.
- AC1: Supplier code is unique per tenant.
- AC2: Supplier profile links purchase orders, receipts, bills and payments.
- AC3: Supplier records can be inactive without losing history.

## 7. Products, specifications and BOM
### US-PROD-001 — Maintain product catalogue
**As** an authorized user, **I want** products/services with SKU, category, description, variants, size/color, units and attachments.
- AC1: SKU uniqueness is tenant-scoped.
- AC2: Product variants can define size/color/style attributes.
- AC3: Inactive products cannot be selected for new transactions unless policy allows.

### US-PROD-002 — Define product specification and BOM
**As** a planner, **I want** versioned garment specifications and bills of material.
- AC1: BOM includes components, quantity per finished unit, unit, waste allowance and effective version.
- AC2: BOM supports size/variant-specific consumption.
- AC3: BOM changes do not rewrite released work orders.
- AC4: Material requirement calculations show assumptions and rounding.

## 8. Quotations and order management
### US-ORD-001 — Create quotation
**As** sales, **I want** to prepare and send a quotation with items, quantities, prices, tax, discount, validity and delivery estimate.
- AC1: Totals, tax and rounding are computed consistently.
- AC2: Quotation can be drafted, sent, revised, accepted, rejected or expired.
- AC3: Accepted quotation can convert to order while preserving reference and revision.

### US-ORD-002 — Create customer order
**As** sales, **I want** to record an order with customer, received date, promised delivery date, items, quantities, size/color breakdown, price and instructions.
- AC1: Order number is unique and generated by tenant numbering rule.
- AC2: Received date and promised date are captured and visible on calendar.
- AC3: Size/variant quantities sum to order line quantity or validation reports mismatch.
- AC4: Order totals are recalculated server-side.
- AC5: Customer and order attachments are supported.
- AC6: Order changes after confirmation are versioned and may require re-planning.

### US-ORD-003 — Track order lifecycle
**As** a manager, **I want** order status and timeline, **so that** I can understand its progress.
- AC1: Status transitions follow defined rules and authorized actions.
- AC2: Timeline shows status, actor, timestamp, notes and linked events.
- AC3: Partial fulfillment is supported; completed quantity cannot exceed ordered quantity without an authorized adjustment.
- AC4: Cancellation requires a reason and handles reservations, production and financial records according to policy.

### US-ORD-004 — Calendar order view
**As** an owner/manager, **I want** calendar views for order received dates and promised delivery dates.
- AC1: Calendar supports month/week/day/list views.
- AC2: Orders appear on received and promised dates with distinguishable labels/colors.
- AC3: Filters include customer, status, priority and location.
- AC4: Clicking an event opens the order; authorized users can reschedule and record a reason.
- AC5: Overdue orders and delivery risk are visually highlighted.

### US-ORD-005 — Order documents
**As** sales/admin, **I want** printable order confirmation, job sheet and delivery documents.
- AC1: Documents use tenant branding and configured numbering.
- AC2: PDF output is previewable and records document revision.
- AC3: Issued document snapshot remains reproducible after later profile changes.

## 9. Inventory and stores
### US-INV-001 — Material catalogue and stock units
**As** a storekeeper, **I want** materials with SKU, category, unit, conversions, reorder levels, storage location and batch policy.
- AC1: Unit conversions are explicit and validated.
- AC2: Stock is stored in a canonical base unit; displayed units use approved conversion.
- AC3: Batch/lot tracking is configurable by material.

### US-INV-002 — Inventory ledger
**As** a storekeeper, **I want** stock changes recorded as transactions.
- AC1: Receipts, issues, returns, transfers, adjustments and consumption create ledger entries.
- AC2: Ledger entries are immutable; correction is through reversal/adjustment.
- AC3: Transaction and balance update are atomic.
- AC4: Stock balance is derivable/reconcilable from ledger.

### US-INV-003 — Reserve material for orders
**As** a planner, **I want** to reserve material against an order/work order.
- AC1: Reserved quantity reduces available-to-promise but not physical on-hand.
- AC2: Reservation cannot exceed available quantity unless an authorized override is recorded.
- AC3: Reservation release and consumption are traceable.

### US-INV-004 — Stock count and adjustment
**As** a storekeeper, **I want** stock counts, variance and approved adjustments.
- AC1: Count records expected and counted quantities.
- AC2: Variance requires reason and approval based on threshold.
- AC3: Approved adjustment generates ledger entries.

### US-INV-005 — Low-stock alert
**As** an owner/storekeeper, **I want** low-stock and shortage alerts.
- AC1: Alert thresholds are configurable per material/location.
- AC2: Alert deduplication prevents repeated notifications for the same active shortage.
- AC3: Alert links to stock and recommended replenishment context.

## 10. Procurement
### US-PUR-001 — Purchase requisition
**As** a planner/storekeeper, **I want** to request materials from shortage or manual demand.
- AC1: Requisition lines include material, quantity, needed-by date, source demand and notes.
- AC2: Requisition can be submitted, approved, rejected or cancelled.
- AC3: Requisition can be grouped into supplier purchase orders.

### US-PUR-002 — Purchase order
**As** procurement, **I want** to issue a supplier PO with lines, pricing, tax, terms, promised date and delivery location.
- AC1: PO totals and tax are server-calculated.
- AC2: Approval rules support amount thresholds.
- AC3: PO revisions are tracked.
- AC4: PO can be partially received and backordered.

### US-PUR-003 — Goods receipt
**As** a storekeeper, **I want** to record received, rejected, damaged and short quantities against a PO.
- AC1: Receipt is linked to PO and supplier.
- AC2: Receipt quantity cannot exceed remaining PO quantity unless authorized over-receipt policy permits.
- AC3: Accepted quantity updates inventory ledger; rejected/damaged quantity is separately tracked.
- AC4: Batch/lot, invoice/challan and attachments can be captured.

## 11. Production planning and execution
### US-MFG-001 — Define routing/stages
**As** a manager, **I want** configurable production routes and stages per product/order type.
- AC1: Route stages have order, work center, optional dependencies, expected duration and QC requirements.
- AC2: Route revision is preserved on released work orders.
- AC3: Optional/parallel stages are supported by configuration where applicable.

### US-MFG-002 — Generate work order
**As** a planner, **I want** to create work orders from customer orders or internal production.
- AC1: Work order has product/variant, target quantity, source order, route, dates, priority and instructions.
- AC2: Work order release validates material availability, route and resource requirements according to policy.
- AC3: Work orders may split/aggregate quantities under controlled linkage.

### US-MFG-003 — Daily production entry
**As** a supervisor, **I want** to enter daily production by date, stage, worker/machine and quantity.
- AC1: Entry supports completed, rejected, rework and notes.
- AC2: Totals are calculated and displayed by day, stage, worker, machine and order.
- AC3: Corrections are audited; approved records can be locked.
- AC4: Data entry supports efficient grid/bulk entry and mobile entry.

### US-MFG-004 — Track WIP and stage handoff
**As** a supervisor, **I want** stage quantities and handoffs visible.
- AC1: Completed quantity at a stage cannot exceed stage input except authorized tolerance/adjustment.
- AC2: Stage handoff records quantity, time, source/destination and operator.
- AC3: WIP balances reconcile across stages and exceptions are surfaced.

### US-MFG-005 — Labour assignment and output
**As** a planner, **I want** workers assigned by skill, shift and stage.
- AC1: Worker skill and availability are checked.
- AC2: Concurrent assignment conflicts are flagged based on configured capacity.
- AC3: Worker output, hours, overtime, piece-rate and labour cost can be tracked.

### US-MFG-006 — Machine assignment and capacity
**As** a planner, **I want** machines assigned to operations with availability and capacity checks.
- AC1: Machine type/capability matches the operation.
- AC2: Schedule conflict, maintenance and downtime are shown.
- AC3: Override requires permission and reason.

### US-MFG-007 — Production delay and reschedule
**As** a manager, **I want** to record delay reasons and revise planned dates.
- AC1: Delay reason, affected stage and revised date are recorded.
- AC2: Impacted promised dates are recalculated or flagged for manual review.
- AC3: Stakeholders can be notified based on rules.

## 12. Workforce and machine maintenance
### US-HR-001 — Worker records and attendance
**As** a manager, **I want** worker profiles, skills, wage method, attendance, leave and shift records.
- AC1: Worker profile supports active/inactive and skill matrix.
- AC2: Attendance corrections are audited.
- AC3: Payroll-sensitive data is permission-controlled.

### US-MCH-001 — Machine registry
**As** a manager, **I want** machine register, location, capabilities, capacity, purchase and service history.
- AC1: Machine identifier is unique per tenant.
- AC2: Machine status is available, in-use, maintenance, inactive or configured equivalent.
- AC3: Machine history remains available when machine is retired.

### US-MCH-002 — Preventive maintenance
**As** a maintenance owner, **I want** maintenance schedules, work records, costs, parts and downtime.
- AC1: Due-date alerts are generated.
- AC2: Machine is unavailable during maintenance if configured.
- AC3: Completed maintenance records next due date and technician/notes.

## 13. Quality control and rework
### US-QC-001 — Record inspection
**As** a QC inspector, **I want** configurable inspection checklists at production stages and final inspection.
- AC1: Checklist supports pass/fail, numeric, text and photo evidence fields.
- AC2: Inspection is linked to order/work order/stage/lot and inspected quantity.
- AC3: Failed inspection creates defect/rework/hold outcome according to policy.

### US-QC-002 — Defect and rework
**As** a supervisor, **I want** defects classified, quantity tracked and rework assigned.
- AC1: Defect type, quantity, severity, source stage and disposition are recorded.
- AC2: Rework quantity is not counted as good output until accepted.
- AC3: Scrap and rework costs are included in costing/reporting.

## 14. Billing, payments and expenses
### US-FIN-001 — Generate tax invoice
**As** an accountant, **I want** invoices from order/dispatch data with customer, particulars, lot, challan, date, quantity/weight, rate, tax and total.
- AC1: Invoice numbering is unique and sequential according to configured policy.
- AC2: GST/tax, discount, rounding and amount-in-words are computed server-side.
- AC3: Issued invoice is immutable except via legally appropriate credit/debit note or cancellation workflow.
- AC4: PDF includes tenant business, bank, tax and buyer information from effective snapshot.
- AC5: Invoice can be linked to one or more orders/dispatches per configured policy.

### US-FIN-002 — Receive and allocate payment
**As** an accountant, **I want** receipts and allocations to customer invoices.
- AC1: Receipt captures date, amount, method, reference, account and notes.
- AC2: Receipt can be allocated partially or across invoices if policy allows.
- AC3: Unallocated advance is visible and can later be allocated.
- AC4: Payment status and outstanding update atomically.
- AC5: Receipt notification is generated only after successful posting.

### US-FIN-003 — Supplier bills and payments
**As** an accountant, **I want** supplier bills, due dates, payment allocations and outstanding.
- AC1: Bill can link PO and goods receipts.
- AC2: Duplicate supplier invoice numbers are flagged.
- AC3: Payment allocations preserve bill history and balances.

### US-FIN-004 — Expenses
**As** an owner/accountant, **I want** categorized expenses with date, amount, tax, payment account, vendor and attachment.
- AC1: Expense categories are configurable.
- AC2: Approval rules apply by amount/category.
- AC3: Reports include expense totals and linked production/order costs where applicable.

### US-FIN-005 — Order costing and profitability
**As** an owner, **I want** estimated and actual cost and margin per order.
- AC1: Cost components include material, labour, outsourced process, machine/overhead allocation, wastage, packaging and transport as configured.
- AC2: Estimated cost is based on BOM/rates; actual cost is based on posted consumption and cost records.
- AC3: Margin visibility is permission-controlled.
- AC4: Costing methodology is configurable and documented; financial figures are not presented as audited accounting unless supported.

## 15. Dispatch, returns and customer service
### US-DSP-001 — Packing and dispatch
**As** dispatch staff, **I want** packing lists, delivery challans, dispatch quantities, carrier and tracking.
- AC1: Partial dispatch is supported.
- AC2: Dispatch cannot exceed available accepted finished goods without approved exception.
- AC3: Dispatch reduces finished goods stock and links invoice/delivery documents per policy.
- AC4: Delivery confirmation and proof of delivery can be attached.

### US-DSP-002 — Customer returns
**As** a manager, **I want** return authorization, reason, inspection and disposition.
- AC1: Return links original order/invoice/dispatch when known.
- AC2: Returned stock is quarantined until disposition.
- AC3: Restock, rework, scrap or credit actions are audited and linked.

## 16. Notifications and activity
### US-NOT-001 — Configure notification preferences
**As** a tenant user, **I want** preferences for event types and channels.
- AC1: Tenant defaults and user overrides are supported.
- AC2: Critical operational notifications cannot be disabled where policy requires, but channel preferences remain configurable.
- AC3: Notification delivery status and failures are visible to authorized users.

### US-NOT-002 — Receive business alerts
**As** an owner/manager, **I want** alerts for new orders, posted payments, overdue invoices, stock shortage, delays, approvals and machine issues.
- AC1: Alert includes event, entity link, timestamp and concise actionable context.
- AC2: Alerts are deduplicated and delivery is retried for transient errors.
- AC3: Notification is not sent for a transaction that failed or rolled back.
- AC4: In-app notifications are retained and marked read/unread.

### US-AUD-001 — Audit trail
**As** an owner, **I want** an audit history of important changes.
- AC1: Audit includes actor, action, entity, timestamp, tenant, correlation ID and before/after values where safe.
- AC2: Sensitive values are redacted.
- AC3: Audit records cannot be edited by tenant users.

## 17. Reports, dashboard and exports
### US-REP-001 — Business dashboard
**As** an owner, **I want** configurable KPI dashboard for sales, orders, production, inventory, receivables and resources.
- AC1: Dashboard metrics honor tenant, date, location and permission filters.
- AC2: KPI definitions and calculation time are discoverable.
- AC3: Drill-down opens filtered source records.

### US-REP-002 — Generate reports
**As** an authorized user, **I want** reports with filters, sorting and export.
- AC1: Reports include customer/order, production, stock ledger, material usage, procurement, labour, machine, QC, dispatch, invoice, payments, ageing and profitability.
- AC2: Export respects current filters and permissions.
- AC3: Large exports run asynchronously and notify requester when ready.

## 18. SaaS configuration, support and reliability
### US-SYS-001 — Tenant configuration
**As** an owner, **I want** configurable locations, departments, document prefixes, workflow stages, units, tax defaults, notification rules and custom fields.
- AC1: Configuration changes validate dependencies and are audited.
- AC2: Existing transaction snapshots are not retroactively altered.

### US-SYS-002 — Data export and tenant offboarding
**As** an owner, **I want** to export my tenant data and request closure.
- AC1: Export includes tenant data and attachments subject to permissions and format policy.
- AC2: Closure follows retention, legal and billing policies with confirmation and audit.
- AC3: Deletion is delayed/controlled and never cross-tenant.

### US-SYS-003 — Accessibility and responsive operation
**As** a user, **I want** usable desktop, tablet and mobile screens.
- AC1: Core workflows support keyboard navigation and semantic labels.
- AC2: Mobile production/inventory actions are responsive and practical.
- AC3: Status is not conveyed by color alone.

## 19. Cross-cutting acceptance requirements
- Tenant isolation is tested at API, query, background job, cache, file and export layers.
- Monetary values use decimal precision and currency metadata; floating point is not used for persisted financial calculations.
- Inventory posting and payment posting are atomic and idempotent.
- Every critical action is permission checked server-side.
- State transitions have explicit validation and audit events.
- User-visible failures include actionable messages and correlation IDs where appropriate.
- Search, filters, sort, pagination and exports are consistent across relevant tables.
- Bulk operations show preview, scope, validation and result summary.
- Notification jobs do not block transaction completion and cannot duplicate messages due to retry.
