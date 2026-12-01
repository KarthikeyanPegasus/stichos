# Garment Business Management SaaS — Product Requirements Document (PRD)

**Product name:** Sewio  
**Document type:** Product Requirements Document  
**Version:** 1.0  
**Status:** Product definition / full-platform scope  
**Audience:** Product, engineering, design, QA, implementation, business stakeholders

---

## 1. Executive Summary

Sewio is a multi-tenant SaaS platform for garment, textile, knitting, winding, stitching, and related small-to-medium manufacturing businesses. It replaces disconnected spreadsheets, paper records, and manually prepared invoices with a single operational system spanning customer and order management, production tracking, inventory and material movement, procurement, workforce and machine resources, billing, payments, delivery, reporting, and notifications.

The first reference business, AVM Knits, currently maintains daily production figures in Excel and issues tax invoices containing customer/buyer details, invoice numbering and dates, GST identifiers, particulars, lot number, delivery challan number, date, weight, rate, amount, service description, bank details, tax breakdown, rounding and amount-in-words. These are reference workflows, not tenant-specific assumptions to be hardcoded.

The product is designed from day one for multiple independent businesses. Every tenant has isolated data, configurable business details, users, roles, customers, products/services, materials, production processes, invoice templates, notification preferences, and subscription entitlements.

## 2. Vision

Give garment and textile business owners one reliable place to know what was ordered, what is being produced, what materials and resources are required, what has been completed, what has been delivered, what has been billed, and what money remains due.

## 3. Product Goals

1. Replace operational Excel workbooks with structured, auditable workflows.
2. Make order-to-delivery progress visible at a glance.
3. Capture daily production quickly with low-friction forms and bulk entry.
4. Track customer, order, production, material, resource, invoice, and payment information in one connected system.
5. Prevent avoidable shortages, missed delivery promises, duplicate billing, and missed follow-ups.
6. Give owners actionable alerts and reports without requiring them to inspect every module.
7. Support configurable workflows and units so the product serves multiple garment/textile business models.
8. Provide secure multi-tenant SaaS operation, onboarding, subscription controls, support, and tenant administration.
9. Support data migration from existing Excel files and allow users to export their data.
10. Be usable on desktop, tablet, and mobile, including factory-floor workflows.

## 4. Non-Goals / Boundaries

- The product is not initially a full statutory accounting/ledger replacement for every accounting package.
- It is not a general-purpose HRMS covering recruitment, performance reviews, benefits, and all payroll compliance.
- It will not assume all tenants manufacture the same garment, follow the same stages, use the same units, or bill in the same way.
- It will not hardcode AVM Knits, its GSTIN, bank information, customer, rates, production columns, or invoice numbering into shared product logic.
- Advanced AI forecasting, automatic machine telemetry, IoT integration, and computer-vision QC are future capabilities unless explicitly prioritized in a release plan.

## 5. Target Customers and Personas

### 5.1 Primary segments
- Small and medium garment manufacturers
- Knitting, winding, textile processing and job-work units
- Stitching and apparel production units
- Fabric and garment wholesalers with internal production
- Businesses managing outsourced production stages

### 5.2 Personas
**Owner / Business Admin:** Wants overview, order status, cash due, production risks, profit/cost visibility, and control over settings.  
**Sales / Customer Coordinator:** Maintains customer records, quotations, orders, delivery commitments, and customer communications.  
**Production Manager / Supervisor:** Plans work, stages, workers, machines, production quantities, rework, and completion.  
**Storekeeper:** Receives, issues, reserves, returns, transfers, and counts materials.  
**Purchaser:** Manages supplier quotes, purchase requests, POs, receipts, and purchase bills.  
**Accountant:** Creates invoices, records payments, manages taxes, credit/debit notes, expenses, and receivables.  
**QC Inspector:** Inspects output, records defects, accepts/rejects lots, and routes rework.  
**Worker / Operator:** Uses a simplified mobile view for assigned work and output updates where enabled.  
**SaaS Support / Platform Admin:** Supports tenant onboarding, subscriptions, platform configuration and service health; tenant business data access is tightly controlled and audited.

## 6. Product Principles

- **Tenant configurable, not customer-specific:** business fields, workflows, production stages, units, invoice layout and notifications are configurable.
- **Operational clarity over complexity:** common tasks should require minimal navigation.
- **Ledger-first integrity:** inventory and payments are recorded as transactions, not silently overwritten totals.
- **Progressive disclosure:** advanced options remain available without overwhelming small businesses.
- **Auditability:** sensitive changes and approvals are traceable.
- **Mobile practicality:** production/store-floor entry must work on smaller screens.
- **Migration-friendly:** spreadsheet import and export are first-class capabilities.

## 7. Core Product Scope

### 7.1 SaaS platform and tenant administration
- Tenant registration, tenant identity, tenant status, plan, trial, billing, feature entitlement, limits and suspension state.
- Tenant data isolation across all business data and files.
- Tenant-owned users, roles, permissions, locations, departments, settings and branding.
- Platform administration for plans, subscription state, support requests, feature flags, tenant lifecycle, usage and audit trails.
- Subscription lifecycle: trial, active, past due, grace period, suspended, cancelled, expired.
- Usage limits configurable by plan: users, locations, records/storage, modules or integrations.
- Tenant self-service profile, plan visibility, invoices for SaaS subscription and cancellation/renewal management where supported.

### 7.2 First-time onboarding
A guided onboarding wizard shall collect the tenant's business information and prepare the workspace. It shall support save-and-resume and skip optional sections.
1. Account creation and verification.
2. Business identity: legal/trade name, business type, logo, contact details, address, country, state, city, postal code, GST registration status and identifiers, currency, timezone, financial year, language.
3. Business model: manufacturing, job-work/service, trading, mixed; configurable operation types.
4. Locations/warehouses/workshops.
5. Production configuration: processes/stages, production units, daily production reporting method, enabled workflows.
6. Products/services and categories (manual entry or import).
7. Materials, units, opening stock, reorder levels, optional batch/lot tracking.
8. Customers and suppliers (manual entry or Excel/CSV import).
9. Workers, skill categories, machine/equipment registry (optional onboarding imports).
10. Invoice configuration: prefix, numbering rules, invoice fields, tax settings, payment terms, bank details, invoice logo/theme, service description defaults, amount-in-words, round-off policy.
11. Notification preferences and channels.
12. Invite users and assign roles.
13. Review checklist and workspace activation.
Onboarding must not require every module to be configured before the tenant can begin. Completion score and reminders may indicate incomplete setup.

### 7.3 Business profile and settings
- Edit business profile, GST/tax identifiers, addresses, contacts, logo, branding, invoice preferences and bank details.
- Manage locations, departments, shifts, operating calendars, holiday lists, fiscal year, timezone and currency.
- Configure document numbering per document type and optionally per location/fiscal year.
- Configure custom fields, statuses, units of measure, tax rates, payment terms, price lists and approval thresholds.
- Configure workflows and stage transitions with safeguards.

### 7.4 Customer CRM
- Customer code, name, business/person type, contacts, billing/shipping addresses, GSTIN/tax identifiers, customer category, notes, attachments, preferred terms, credit limit, price list and active status.
- Customer list search, filter, sort, duplicate detection, import/export.
- Customer detail with contacts, orders, quotations, invoices, payments, outstanding balance, delivery history, notes and attachments.
- Optional contact persons and multiple addresses.
- Customer statement and ageing view.
- Customer creation available independently and during order entry; quick-create must preserve entered order data.
- Customer merge with duplicate review and audit log.

### 7.5 Products, services and specifications
- Product/service catalog with code, name, category, description, unit, tax treatment, default price, cost estimate, active state, attachments and variants.
- Apparel-specific variant dimensions such as size, colour, style, design, composition, GSM, yarn count, pattern, finish or custom tenant-defined attributes.
- Configurable size grids and colour/variant matrix.
- Product specification sheet and attachments (images, artwork, measurements, technical documents).
- BOM (Bill of Materials) per product/variant or order-specific specification, with materials, quantities, wastage allowance, unit conversion, effective dates and versioning.
- Product/service costing defaults and price history.

### 7.6 Quotations and sales orders
- Quotation creation, revisions, expiry, approval, PDF/print/email, conversion to order and revision history.
- Sales order unique number, customer, order received date, expected delivery date, promised delivery date, shipping address, lines, quantities/variants, rates, discounts, taxes, delivery terms, payment terms, advance, attachments and notes.
- Support order line quantities and variant breakdown (e.g., size/colour matrix).
- Order-level and line-level status; partial fulfilment and partial delivery.
- Order confirmation, cancellation, hold, amendment, approval and change history.
- Order-level production/service type and configurable workflow.
- Job-work/service orders with supplied material, service charges, received/processed/returned quantities and challan references.
- Order list, board view, detail timeline and customer-linked history.
- Order documents and reference numbers including lot number, delivery challan, customer PO and internal work order.
- Duplicate/overlapping order detection warning where configurable.

### 7.7 Calendar and scheduling
- Calendar page with month/week/day/list views.
- Calendar entries for order received date, promised delivery date, production start/end, purchasing due date, machine maintenance, worker shifts, dispatch and custom reminders.
- Order received date and promised delivery date visible as separate events/markers.
- Filters by customer, order status, location, production stage, assigned person and event type.
- Click event opens order/resource detail; drag/drop rescheduling (if enabled) asks for confirmation and records audit trail.
- Overdue and at-risk orders visually distinct; configurable colour legend and accessible status labels.
- Calendar supports working days, holidays, non-working days and timezone.
- Calendar should not silently alter order dates when a production event is moved.

### 7.8 Production and work orders
- Create work orders from confirmed sales orders, independent job-work orders, or planned stock production.
- Work order number, linked sales order/line, product/specification, planned quantity, start/due dates, priority, location, routing, BOM version, resource assignments, notes and attachments.
- Configurable routing/production stages per product, order or tenant.
- Stage plan and actual start/finish; planned/actual quantity; accepted, rejected, rework and scrap quantities.
- Daily production entry by date, stage, machine, worker/team, product, work order and tenant-defined production columns.
- Bulk entry, copy previous day's setup, quick-entry grid, mobile form and correction workflow.
- Production sheet configurable to resemble existing spreadsheet layouts, with daily totals and period totals.
- Production history, stage timeline, WIP, bottleneck indicators and planned-vs-actual reporting.
- Work order statuses: draft, planned, released, in progress, on hold, completed, closed, cancelled; tenant may configure safe extensions.
- Stage transitions, quantity reconciliation and closure rules.
- Outsourced operations tracking: vendor, sent quantity, challan, expected return, returned quantity, quality and charges.

### 7.9 Material planning (MRP) and inventory
- Material catalog with code, category, specification, supplier links, unit of measure, alternate units/conversions, costing method, reorder levels, safety stock, location/bin, batch/lot/expiry where applicable and active state.
- Opening stock import and adjustments with reason, approval rules and audit.
- Stock ledger of receipts, issues, reservations, releases, transfers, returns, production consumption, scrap, adjustments and counts.
- On-hand, reserved, available, in-transit and rejected stock views.
- Reservation against order/work order; prevent over-reservation according to tenant policy.
- BOM-based requirements with configurable wastage, unit conversions, stock comparison, shortage and purchase suggestion.
- Material issue to work order, partial issue, return, substitution approval and actual consumption.
- Stock count/cycle count and reconciliation.
- Multi-warehouse/location, transfer, bin and batch tracking; feature/configurable where business needs differ.
- Valuation support (configurable policy; define supported methods in implementation), cost history and stock valuation reports.
- Low-stock, expiry, negative-stock and material-shortage alerts.
- No direct stock quantity edits after transactions exist; corrections use ledger adjustments.

### 7.10 Procurement and suppliers
- Supplier profiles, contacts, GST/tax identifiers, addresses, supplied categories, payment terms, rating/notes and purchase history.
- Purchase request from MRP shortage or manual request.
- Request approval based on thresholds/roles.
- RFQ/quotation comparison where enabled.
- Purchase orders with line items, unit, quantity, price, tax, delivery schedule, terms, attachments and revision history.
- PO statuses: draft, pending approval, approved, sent, partially received, received, closed, cancelled.
- Goods receipt note (GRN): received, rejected, damaged, short/excess, lot/batch and inspection.
- Supplier bill capture and match against PO/receipt where enabled.
- Purchase returns, supplier payments and supplier outstanding balance.
- Supplier price history and lead-time reporting.

### 7.11 Labour and workforce
- Worker profile, worker code, contact, emergency contact (optional), role, skill, skill level, wage model, rate, joining/exit, status, documents and notes.
- Skill matrix and eligible operations.
- Shift/attendance, leave/availability, overtime and assignment records.
- Production assignment to worker/team/operation/work order.
- Piece-rate, daily, hourly or monthly wage configuration; configurable calculation rules and approval.
- Output, rejected/rework quantity, hours and productivity capture.
- Wage calculation and wage reports; payroll export rather than full statutory payroll initially.
- Access-controlled personal information.

### 7.12 Machines and equipment
- Equipment registry, code, type, location, capacity, specification, purchase details, cost, warranty, status and attachments.
- Machine availability, assignment, utilization, downtime, fault, repair, maintenance history and consumables.
- Preventive maintenance schedules, alerts, work requests, checklist, service vendor, costs, parts and next due date.
- Machine-to-operation compatibility and capacity rules where configured.
- Machine assignment conflict warning.

### 7.13 Quality control and rework
- Inspection plans/checklists per product, process or order.
- QC checkpoints, sample size, criteria, tolerances, pass/fail and notes.
- Defect categories, severity, quantity, photo attachments and root-cause notes.
- Accepted, rejected, rework, scrap and hold quantities.
- Rework work orders/stage routing and closure verification.
- QC history, defect rates and supplier/operation quality trends.
- Final QC release required before dispatch where tenant policy enables it.

### 7.14 Dispatch, delivery and returns
- Packing list, package/carton details, quantity by size/variant, delivery challan, dispatch date, carrier/transport details, tracking/reference and delivery address.
- Partial shipments and multiple deliveries per order.
- Delivery confirmation, proof of delivery and attachments.
- Returned goods, reason, disposition, restock/rework/scrap, and credit note linkage.
- Order fulfillment status calculated from ordered, produced, QC-approved, dispatched and delivered quantities.

### 7.15 Billing, invoicing and payment management
- Tax invoice, proforma, credit note, debit note, receipt, payment allocation and customer statement.
- Invoice generated from order, delivery, service/job-work records or manual permitted flow.
- Invoice line particulars, lot number, D.C. number, date, quantity, weight/unit, rate, amount, service description, tax rate, tax components, round-off, total due and amount in words.
- Tenant invoice template with logo, business address, GSTIN, SAC/HSN configuration as applicable, buyer details, buyer GSTIN, bank details, signature block, notes and terms.
- Tax calculation and rounding rules configurable and validated; GST/tax configuration is tenant-specific and should be reviewed by qualified tax/accounting stakeholders.
- Invoice numbering, date, due date, status, payment terms, partial payment, payment mode, reference and allocation.
- Payment record must support payment against one or more invoices and partial allocations; avoid duplicate payment entry.
- Outstanding balance, overdue ageing, credit limit and customer statement.
- Invoice PDF generation, print, email/share and audit.
- Payment status: unpaid, partially paid, paid, overdue, void/cancelled (rules for status transitions).
- Expense capture, category, vendor, date, amount, tax, payment method, attachment, approval and reporting.
- Business cash/bank summary and operational revenue/expense reporting; accounting scope limitations clearly stated.

### 7.16 Notifications and reminders
- Event-based notification engine, tenant preferences, recipient rules, channel rules, templates, delivery status, retries and history.
- Events include new order, order confirmation/amendment/cancellation, promised-date approaching, overdue order, production started/completed/blocked, material shortage/low stock, purchase request/PO approval, material receipt, QC failure/rework, dispatch, invoice created, payment received/failed/partial/overdue, machine breakdown/maintenance due, new user invitation, onboarding reminders and SaaS subscription status.
- Notification recipients may be owner, assigned manager, sales owner, accountant, production supervisor, storekeeper or configured roles/users.
- Channels: in-app notifications required; email supported; SMS/WhatsApp integration planned/configurable based on provider, consent, tenant setup and cost.
- Notification priority, digest vs immediate, quiet hours, duplicate suppression, escalation, read/unread, deep links and delivery audit.
- Notifications must be configurable; tenants can disable non-critical notifications but cannot suppress critical system/security alerts.

### 7.17 Reports and analytics
- Dashboard KPIs: orders received, orders in production, overdue/at-risk, production today, output vs plan, inventory shortages, low-stock, receivables, overdue invoices, revenue, expenses and machine/labour utilization.
- Customer sales/order/outstanding/ageing.
- Order progress and delivery performance.
- Production by date, stage, worker, machine, product and order; planned vs actual, throughput, WIP, defect, rework and scrap.
- Material stock, movement, consumption, reserved, shortage, valuation, ageing and wastage.
- Purchase and supplier performance/price/lead time.
- Labour attendance, output, cost and productivity.
- Machine utilization, downtime and maintenance.
- Invoice, payment, receivable ageing, expenses, tax summary and order profitability.
- Filters, saved views, drill-down, export PDF/Excel/CSV and permission-aware data.

### 7.18 Files and document management
- Attachments on customers, orders, products, BOMs, work orders, suppliers, POs, GRNs, QC, invoices, machines and workers.
- Supported file type/size limits, secure storage, malware scanning where feasible, access control, versioning and retention rules.
- Document templates for quotations, work orders, material issue slips, purchase orders, delivery challans, invoices, packing lists and reports.

### 7.19 Audit, activity and approvals
- Audit record for critical changes: user, tenant, timestamp, entity, action, before/after (where appropriate), reason, source and correlation ID.
- Approval workflows for order discounts, credit-limit override, stock adjustment, purchase order, material substitution, invoice void, expense and other configurable sensitive actions.
- Activity timeline at customer/order/work order/invoice level.
- Audit records protected from tenant users' ordinary modification/deletion.

### 7.20 Import/export and migration
- Excel/CSV import for customers, suppliers, products, materials, workers, machines, opening stock, orders, production history and receivables where mapping is supported.
- Mapping wizard, preview, validation, row-level error report, duplicate handling, dry-run and retry.
- Import jobs with status and downloadable error results.
- Export to CSV/XLSX/PDF where appropriate.
- Tenant data export and documented exit process.

## 8. User Experience and Visual Design Requirements

### 8.1 Design direction
Use the provided invoice as visual inspiration for a clean, professional, textile-business interface: deep navy/blue header accents, restrained blue-grey surfaces, crisp table borders, readable typography, clear numeric alignment and print-friendly documents. Do not copy the invoice layout as the app shell.

### 8.2 Design system
- Primary: deep navy/blue suitable for business operations.
- Neutral surfaces: white, very light blue-grey, slate text and subtle borders.
- Status colours: success, warning, danger, neutral; do not rely on colour alone.
- Tables: compact but readable, sticky headers where helpful, column configuration, filters, sorting, pagination, totals, bulk actions and export.
- Forms: sectioned layouts, inline validation, autosave where appropriate, drafts, keyboard navigation and clear required/optional fields.
- Responsive: desktop navigation/sidebar; tablet adaptive; mobile bottom/compact navigation and task-focused forms.
- Accessibility: WCAG 2.2 AA target, keyboard support, contrast, labels, focus states, error announcements and reduced-motion support.
- Empty states explain how to create/import the first record.
- Confirm irreversible or high-impact actions; offer undo for safe reversible actions.

### 8.3 Main navigation
Dashboard; Calendar; Customers; Sales/Orders; Quotations; Production; Planning; Inventory; Procurement; Workforce; Machines; Quality; Dispatch; Billing/Payments; Expenses; Reports; Notifications; Settings.
Navigation and widgets are permission- and feature-aware.

### 8.4 Key screens
- Owner dashboard with configurable widgets and drill-down.
- Order list with filters, status, promised date, customer, quantity, payment and production indicators.
- Order detail with tabs: overview, items/specs, production, materials, delivery, billing, files, activity.
- Calendar with received/promised dates and production/resource events.
- Production quick-entry grid inspired by the existing daily production workbook, configurable columns and date rows, totals and safe bulk save.
- Material inventory with stock ledger and transaction actions.
- Customer detail with order and receivable summary.
- Invoice builder and print preview inspired by the supplied tax invoice's structured sections.
- Notifications inbox and preferences.
- Onboarding setup wizard and import wizard.

## 9. SaaS Business Model and Commercial Requirements
- Tenant-level trial and subscription plan support.
- Plans may differ by user seats, locations, enabled modules, storage, automation/integration limits and reporting capabilities.
- Billing cycle: monthly and annual options, configurable pricing, discounts, trials, renewal, cancellation and invoice/receipt history.
- Payment-provider integration selected for target market; India-ready payment methods where supported.
- Tenant owner can see plan, usage, renewal, payment state and upgrade/downgrade options.
- Grace period and suspension policy must preserve data and permit recovery/export according to policy.
- Platform admin can grant temporary entitlements and record reasons.
- No tenant should see another tenant's records, even through search, export, API, file access or guessed IDs.

## 10. Security, Privacy and Compliance
- Secure authentication, password policies, MFA option, session management, invite expiry and account recovery.
- Tenant isolation enforced in application and database access patterns; automated tests for cross-tenant leakage.
- Role and permission enforcement server-side, not only in UI.
- TLS in transit, encryption at rest for database/storage/backups where supported, secrets management and rotation.
- Least privilege; sensitive worker/customer data restricted.
- Audit logs for security and business events.
- Rate limiting, input validation, CSRF protection where applicable, secure headers, upload restrictions and malware scanning.
- Backups, restore testing, retention, disaster recovery and incident response procedures.
- Privacy policy, terms, consent for communications, data retention/deletion, export and tenant offboarding policies.
- GST/invoice configuration must be reviewed against applicable Indian tax requirements; software should not claim compliance without validated implementation.

## 11. Non-Functional Requirements
- **Availability:** target 99.9% monthly availability for production SaaS, excluding agreed maintenance (final SLO based on deployment maturity).
- **Performance:** common list/detail actions target p95 under 2 seconds under normal load; dashboard p95 under 3 seconds for typical tenant datasets; long reports run asynchronously.
- **Scale:** horizontally scalable application services; tenant sizes and plan limits measured; no tenant-specific code forks.
- **Reliability:** idempotency for payment, inventory, import and notification operations; transactional stock/payment posting.
- **Observability:** logs, metrics, traces, correlation IDs, health checks, alerts and tenant-safe support diagnostics.
- **Usability:** common daily production entry, payment receipt and stock receipt should be quick and low-click.
- **Compatibility:** supported current evergreen browsers; mobile-responsive operation.
- **Maintainability:** modular domain boundaries, versioned APIs, migration strategy, automated tests and documented operations.
- **Data integrity:** financial and stock ledgers append transactions; posted documents are corrected through reversal/credit/adjustment workflows rather than destructive edits.

## 12. Success Metrics
- Onboarding completion rate and time to first customer/order.
- Percentage of tenants importing initial data successfully.
- Weekly active owners/managers and shop-floor users.
- Orders created and tracked digitally.
- Daily production entries captured digitally.
- Inventory accuracy and stock-out incidents.
- Order delivery-on-time rate.
- Invoice/payment capture rate and overdue visibility.
- Reduction in Excel/manual duplicate entry.
- Notification delivery and actionable engagement.
- Tenant retention, expansion, conversion from trial and support volume.

## 13. Risks and Mitigations
| Risk | Mitigation |
|---|---|
| Different factories use different workflows | Configurable routing, units, fields and status templates |
| Excel migration data is inconsistent | Import preview, row validation, duplicate review and templates |
| Shop-floor adoption is low | Mobile-first quick entry, role-specific UX, training and offline-tolerant draft handling where feasible |
| Inventory balances become unreliable | Ledger-based movement, reservations, count/reconciliation and audit |
| Scope becomes too large | Full architecture scope, staged releases and explicit release gates |
| Tax invoicing errors | Configurable tax rules, validation, template preview and expert review |
| SaaS tenant leakage | Tenant isolation controls, automated adversarial tests and security review |
| Notification fatigue | Preferences, grouping, deduplication, role routing and quiet hours |
| Production data is hard to model | Discovery with real process maps, sample sheets, BOM/routing configuration and terminology mapping |

## 14. Acceptance Criteria at Product Level
- A business can sign up, complete or resume onboarding, configure its profile and begin using the workspace.
- Tenant admins can import/create customers, suppliers, products, materials, workers and machines.
- An order can be received, assigned a received date and promised delivery date, tracked on calendar and converted into production work.
- Production can be recorded by date, stage, worker/machine and quantities, with totals and history.
- Inventory transactions can be received, reserved, issued, returned and reconciled without silent balance overwrites.
- BOM/MRP can calculate requirements and shortages for supported configured products.
- Procurement can create PO, record receipt and update stock through controlled transactions.
- QC can record inspection, defects and rework, and release eligible quantities.
- Delivery can be partial or complete and is reflected in order status.
- Invoice can be generated with tenant-specific fields/tax/bank details and printable PDF.
- Payments can be captured and allocated, with balances and notifications updated.
- Owner notifications can be configured for new order, payment received, overdue, production risk, stock shortage and other selected events.
- Calendar displays order received and promised delivery dates and related events.
- Reports and exports respect permissions and tenant boundaries.
- SaaS platform admin can manage tenant plans, lifecycle and support access with audit.
- Cross-tenant security tests demonstrate isolation.

## 15. Product Decisions Requiring Discovery
Before finalizing implementation, validate with the first customer:
- Exact manufacturing/job-work processes and stage names.
- Whether production is knitting, winding, stitching, dyeing, finishing, outsourced or a combination.
- Meaning and units of each production column in the existing daily workbook.
- Whether production is reported per machine, operator, shift, product, lot, or only daily aggregate.
- Order lifecycle and how amendments/partial orders are handled.
- Inventory valuation and stock-count practices.
- Labour wage models and whether attendance is currently tracked.
- Machine capacity, assignment and maintenance expectations.
- Invoice numbering, tax, rounding, service particulars, lot/DC fields and payment terms.
- Notification recipients, urgency and preferred channels.
- Data migration volume and Excel file structure.
- Tenant plan/pricing, support and data residency requirements.

## 16. Glossary
- **Tenant:** An independent business workspace in the SaaS platform.
- **BOM:** Bill of Materials; planned material inputs for a product/order.
- **MRP:** Material Requirements Planning; calculates material needs and shortages from demand, BOM and stock.
- **Work order:** Production instruction linked to a product/order and planned quantity.
- **Routing:** Ordered production stages/operations.
- **WIP:** Work in progress.
- **GRN:** Goods Receipt Note.
- **QC:** Quality control.
- **D.C.:** Delivery challan reference.
- **Lot/Batch:** Traceable group of material or production output.
- **Reserved stock:** Inventory committed to a specific demand but not yet consumed.
