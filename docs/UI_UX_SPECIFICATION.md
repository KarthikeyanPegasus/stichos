# UI/UX Specification — Garment Business SaaS
**Document ID:** GBS-UX-001 | **Version:** 1.0


## 1. Product design direction

### Visual reference
Use the provided AVM Knits invoice as the design direction: deep navy, muted blue-gray, crisp white surfaces, restrained borders, strong typography and legible data. Use the production Excel sheet as a functional reference for daily production quantity entry and totals, not as the visual target.

### Design principles
- Desktop-first for admin, sales, finance, planning; responsive mobile-first quick actions for floor/store users.
- High information density without cramped text.
- Consistent page header: title, description, breadcrumb, primary action and contextual actions.
- Tables use sticky headers, filters, pagination, column visibility and saved views where appropriate.
- Status uses text/icon plus color (never color alone).
- Forms use logical sections, progressive disclosure, inline validation and unsaved-change protection.
- Loading, empty, error, permission-denied, offline/failed-save and success states are designed.
- Support keyboard focus, accessible labels, contrast, predictable tab order and responsive layouts.

### Color and type guidance
- Primary navy: `#18364F` (reference-inspired; may be adjusted after design system validation).
- Secondary steel blue: `#315C7D`.
- Panel background: `#E7EEF4`.
- Page background: white/very light neutral.
- Typography: modern sans-serif, numeric tabular figures for quantities and currency.
- Status palette: success, warning, error, neutral with icons/labels.

## 2. Global shell
### Desktop layout
- Left navigation rail/sidebar, collapsible.
- Top bar: tenant switcher, global search, quick-create, notifications, help, user menu.
- Main content with breadcrumb, page heading, toolbar and content region.
- Tenant switcher only shows memberships the user can access.
### Primary navigation
1. Overview
2. Customers
3. Sales & Orders
4. Calendar
5. Production
6. Planning Board
7. Inventory
8. Procurement
9. Workforce
10. Machines & Maintenance
11. Quality Control
12. Dispatch
13. Billing & Finance
14. Reports
15. Settings

Navigation entries are permission/entitlement aware; direct URLs still require authorization.
### Global components
- Search results across permitted entities.
- Quick-create: customer, order, quotation, receipt, production entry, stock movement.
- Notification bell with unread count and drawer/page.
- Contextual help and keyboard shortcuts.
- Breadcrumbs.
- Date/number/currency formatting using tenant locale.

## 3. Onboarding experience
### Screen 0 — Welcome / create business
- Product logo, concise value proposition, create business / join business options.
- Existing-user sign-in and invitation acceptance.
### Screen 1 — Business profile
Fields: display/legal name, business type (manufacturer, job worker, trader, mixed), contact, email, phone, website, logo.\n- Validation: business name, contact route; legal fields marked optional/required according to tenant region/setup.
### Screen 2 — Address and tax
Fields: address, city, state, postal code, country, GSTIN, PAN if required, default tax setup.
- GSTIN validation format; do not treat format check as official verification.
### Screen 3 — Bank and invoice identity
Fields: bank name, account name, account number, IFSC, branch, invoice footer, signature/branding.
- Sensitive banking data access restricted; preview invoice.
### Screen 4 — Operations
Fields: locations, departments, production stages, units, shifts, machine types, workforce categories.
- Offer recommended presets but allow custom values and later editing.
### Screen 5 — Document numbering and defaults
Configure quotation/order/work-order/PO/GRN/invoice/receipt/dispatch prefixes, fiscal year, numbering format, tax rounding and currency.
### Screen 6 — Add customers and suppliers
- Options: create one, import CSV/XLSX template, skip for later.
- Import flow: upload → map columns → preview → validation → duplicate review → commit → results.
### Screen 7 — Add products and materials
- Add manually, import, or skip.
- Separate product catalogue from material catalogue.
### Screen 8 — Invite team
- Email/phone invitation; assign roles; preview permissions; skip.
### Screen 9 — Completion
- Setup summary, remaining checklist, CTA to dashboard and quick-create order.
- Setup status can be resumed from Settings.
## 4. Dashboard / overview
### Layout
- Date range and location filter.
- KPI cards: sales, orders received, open orders, due/overdue orders, production output, stock shortage, receivables, cash/payment received.
- Widgets: order status funnel, production output trend, upcoming promised deliveries, low stock, recent payments, delayed work, machine status.
- Quick actions: New order, add customer, record production, receive stock, record payment.
### Interaction
- Every metric drills into a filtered view.
- KPI cards show comparison only when comparison period is defined.
- Dashboard widget preferences can be saved per user; business-wide defaults controlled by owner.
### Empty state
Explain that metrics appear after records are entered; provide actions to add/import customers, products, orders.
## 5. Customers
### Customer list
Columns: code, name, type, primary contact, phone, GSTIN, open orders, outstanding, status, last activity.
Controls: search, type/status/outstanding filters, sort, pagination, import/export, add customer.
### Create/edit customer form
Sections: basic identity; contacts; addresses; tax; payment/credit; pricing; notes/attachments.
Validation: code uniqueness, phone/email format, credit limit non-negative, required address fields.\n### Customer detail
Header with name/code/status, actions (edit, new order, quotation, receipt where permitted). Tabs: Overview, Orders, Quotations, Invoices, Payments/Ledger, Contacts & Addresses, Activity, Attachments.
Overview cards: sales, outstanding, active orders, last order; timeline.
## 6. Suppliers
List columns: supplier code, name, contact, material categories, open POs, outstanding, status.\nSupplier detail tabs: Overview, Materials & Rates, Purchase Orders, Goods Receipts, Bills, Payments, Ledger, Contacts, Documents, Activity.
Actions: new PO, bill, payment, edit/deactivate.
## 7. Product and material catalogue
### Products list
Columns: SKU, product, category, variants, active, default price, BOM status.
Filters: category, status, product type. Actions: create, import, export.
### Product detail
Tabs: Overview, Variants, Specifications, BOM & revisions, Pricing, Attachments, Activity.
BOM editor: searchable material, quantity, unit, waste %, operation stage; totals and requirement preview.
### Material list
Columns: material code, name, category, base unit, on-hand, reserved, available, reorder threshold, cost, status.\nMaterial detail: Overview, Stock by location/lot, Ledger, Suppliers/Rates, Reorder rules, Attachments.
## 8. Quotations
### Quote list
Columns: quote no, customer, date, validity, amount, status, owner.\nCreate quote form: customer, date/validity, items, variants/size breakdown, quantities, rate, discount, tax, delivery estimate, terms, attachments.\nQuote preview uses branded print layout. Actions: save draft, preview, send, revise, accept/reject, convert to order. Conversion confirmation summarizes order and delivery dates.
## 9. Sales orders
### Order list
Columns: order no, customer, received date, promised date, product/summary, quantity, production progress, fulfillment, amount, status, priority.
Filters: status, customer, received-date range, promised-date range, overdue, priority, location, product.
Views: table, board, optionally saved views.
### Order creation wizard
1. Customer and order dates (received date, promised delivery date)
2. Products/services and quantity breakdown (size, color, variant)
3. Price, discount, tax, terms, advance/payment expectations
4. Specifications, notes, attachments
5. Review totals and confirm/save
- Date validation: promised delivery cannot be earlier than received date unless permission and override reason.
- Size/color rows sum to line quantity; mismatch displayed and blocked or explicitly confirmed based on policy.
### Order detail
Header: order number, customer, status, promised date, priority, amount, progress.
Tabs: Overview, Items/Specs, Production, Materials, QC, Dispatch, Invoices & Payments, Documents, Timeline.
Overview: received/promised dates, customer info, progress, alerts, next actions.
Actions: confirm, revise, hold/resume, cancel, create work order, material plan, invoice/dispatch depending on permissions/state.
## 10. Calendar
Views: month, week, day, agenda/list.\nEvent types: order received, promised delivery, production start/end, procurement expected, maintenance due, leave/shift as configured.
- Order received and promised dates have distinct labels and display styles.
- Filters: event type, customer, order status, location, owner.
- Click opens entity side panel/detail.
- Drag/reschedule (only where permitted) opens confirmation with new date, impact preview, reason, save/cancel.
- Delivery deadlines show overdue and risk indicators.
- Calendar supports timezone-aware events; date-only order events do not shift by timezone.
- Empty state provides CTA to create an order or configure schedules.
## 11. Production
### Work-order list
Columns: WO number, linked order, product, target qty, completed, rejected/rework, planned start/end, status, priority, stage.\nFilters: status, date, product, order, stage, work center, priority.\n### Work-order detail
Tabs: Summary, Routing & Stages, Material, Labour, Machines, Production Entries, QC, Costing, Timeline.\nStage board: stage cards with input, good, rework, rejected, WIP and assigned resources.\nActions: release, start, hold, resume, report production, handoff, complete, cancel.\n### Daily production entry screen (Excel replacement)
- Default date selector and stage/work-center filters.
- Dense editable grid; columns configurable: order/WO, stage, worker/operator, machine, input, good output, rejection, rework, hours, notes.
- Bulk entry, keyboard navigation, autosave draft with explicit posting/approval policy.
- Daily total and filtered total visible; group by stage/worker/machine.
- Existing daily production report can be imported.
- Submitted/posting state visibly distinguishes draft from finalized values; corrections are audited.
- Mobile quick-entry form optimized for one production entry at a time.
## 12. Planning board
- Resource lanes for stage/work center/machine and time scale (day/week).
- Work orders draggable only by permitted planner; conflict and capacity warning before commit.
- Display due date, priority, remaining quantity, material availability, skill and machine requirements.
- Filters: location, stage, product, order, status, resource.
- Unscheduled work orders queue.
- Conflict detail: resource collision, maintenance, worker shift, material shortage.
- Plan changes require confirmation; affected orders/dates and notifications preview.
## 13. Inventory
### Inventory overview
Cards: total stock, low stock, reservations, pending receipts, shortage by active orders.\n### Balances table
Columns: material, lot, location, on-hand, reserved, available, unit, average/standard cost, reorder status.\nFilters: warehouse, location, material category, lot, low stock, status.
### Material detail
Tabs: Overview, balances, ledger, lots, supplier/rates, reorder rules, attachments.
### Stock movement forms
Receipt, issue, return, transfer, adjustment. Capture source/reason, material, quantity, unit, lot and locations. Preview balance impact. Posted transactions immutable; corrections via reversal.
### Stock count
Create count session, optionally blind count, enter counted amount, variance, submit, approve, post adjustment; progress and reconciliation report.
## 14. Procurement
- Requisition list with statuses and approval queue.
- Requisition form supports manual demand and order/work-order shortage linkage.
- Material shortage screen compares required, stock, reserved, available, incoming, net shortage.
- Purchase order form supplier, expected date, destination, items, rates, taxes, terms, notes; total preview.
- PO detail tabs: lines, receipts, bills, payments, timeline, attachments.
- GRN screen captures ordered/received/accepted/rejected/damaged quantities, lots, QC, challan and invoice refs.
- Partial receipt and remaining balance clearly visible.
## 15. Workforce
- Worker directory with code, name, contact, skills, wage method, active status.
- Worker profile tabs: details, skills, attendance, assignments, output, payments, documents.
- Attendance screen: date/shift grid, bulk mark, import, correction reason.
- Assignment board: workers by skill, stage and shift; availability/conflict warning.
- Sensitive wage/pay fields restricted by permission.
## 16. Machines and maintenance
- Machine register columns: code, type, location, capability, status, current work order, next maintenance.
- Detail tabs: specifications, assignments, utilization, downtime, maintenance, parts, documents.
- Maintenance calendar and due list.
- Breakdown entry: start, reason, severity, expected restore, repair record; notify configured roles.
## 17. Quality control
- Inspection queue by order, work order and stage.
- Template builder for pass/fail, numeric ranges, text and photo evidence.
- Inspection entry shows sample/inspected quantity, checklist, results and defects.
- Failed checks show hold/rework/scrap disposition actions.
- Defect analytics by type, stage, product, worker/resource subject to permissions.
## 18. Dispatch and returns
- Ready-to-dispatch queue with accepted finished quantity and remaining order quantity.
- Packing form: carton/package, quantity, size/color breakdown, labels.
- Dispatch form: date, carrier, tracking, challan, invoice link, destination, quantities.
- Partial dispatch supported; shipped quantity and remaining quantity shown.
- Delivery confirmation with proof attachment.
- Returns form links original order/document, reason and inspection; disposition workflow.
## 19. Billing and finance
### Invoice list
Columns: invoice number, customer, date, due date, taxable amount, tax, total, paid, outstanding, status.\nFilters: customer, status, overdue, date, payment method, location.
### Invoice creation
From order/dispatch or permitted manual service invoice. Capture particulars, lot/challan/date, quantity/weight, unit, rate, discounts, tax. Live summary: taxable, tax components, round-off, total and amount in words. Preview before issue.
### Invoice preview/print
Tenant branding; seller details, GSTIN, buyer/address/GSTIN, invoice number/date, particulars, lot/DC/date, weight/quantity, rate, amount, tax summary, bank details, amount due, amount in words, authorized signature and footer. Issued document snapshot.
### Payment receipt
Customer, date, amount, mode, reference, account, invoices to allocate, unallocated balance, receipt preview. Payment posting confirmation.
### Finance dashboard
Revenue, received, outstanding, ageing, expenses, supplier payable. Drill-down and permission controls.
### Expenses
Table with date, category, vendor, description, amount, payment status, approval. Create/edit/submit/approve/post; attach evidence.
## 20. Reports
Report catalog grouped Sales, Production, Inventory, Procurement, Workforce, Machines, QC, Dispatch and Finance.
- Filters: date range, customer, order, product, material, stage, location and status as applicable.
- Table preview, saved filters, export CSV/XLSX/PDF.
- Export large reports asynchronously; user receives in-app notification.
- Export data scope matches user's permissions.
## 21. Notifications center
- Bell badge, grouped list (unread/read), event icon/title, entity link, time, priority.
- Filters: event, priority, unread, date.
- Mark read, mark all read, notification settings.
- Clicking event opens linked record and contextual next action.
- Failed external deliveries shown to authorized admins, not as noise to every recipient.
## 22. Settings
Tabs: Business profile, locations, users, roles/permissions, numbering, tax, units, workflows/routes, custom fields, notification rules/templates, integrations, subscription, data import/export, audit log.
- Risky changes use confirmation and explain impact.
- Configuration has effective dates where changing it affects future documents.
## 23. Platform administration (SaaS operator)
Separate privileged console: tenant search, lifecycle/status, plans/entitlements, billing events, usage/limits, platform health, support access approvals, audit, delivery failures and feature flags. Tenant business data is not browsable by default; support access is explicit, scoped, time-limited and audited.
## 24. UX state inventory
Every page/form must implement: initial loading; skeleton; empty; populated; filtered-empty; validation error; server error/retry; permission denied; stale/conflict; offline/network failure; save success; destructive confirmation; import/export progress; partial bulk-operation result.
## 25. Interaction and accessibility requirements
- Confirm destructive actions and status transitions that affect stock/finance/delivery.
- Provide undo/reversal pathway where business-safe.
- Keep keyboard focus visible and table/form navigation accessible.
- Use accessible labels for icon-only controls and tooltips.
- Mobile: avoid horizontally scrolling forms; use grouped cards and quick-entry patterns; critical actions reachable.
- Use locale-aware date/currency/number formatting and explicit unit labels.
