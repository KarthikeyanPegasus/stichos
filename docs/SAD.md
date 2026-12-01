# Garment Business Management SaaS — Software Architecture Document (SAD)
**Version:** 1.0  
**Status:** Proposed architecture  
**Related documents:** PRD.md, FRD.md


## 1. Architecture Objectives

- Deliver a configurable garment/textile operations SaaS, not an AVM-specific application.
- Enforce tenant isolation and role-based authorization across APIs, database access, files, caches, background jobs, search and notifications.
- Preserve business integrity for inventory, production, billing and payments.
- Start as a modular monolith with clear bounded contexts; avoid premature microservices while allowing future extraction.
- Support web, tablet and mobile workflows, especially production entry and inventory transactions.
- Enable tenant configuration without code forks.
- Provide observability, automated testing, backups, migration, audit and operational tooling.

## 2. Proposed Technology Stack

| Concern | Proposed technology | Notes |
|---|---|---|
| Web frontend | React + TypeScript | Responsive SPA or server-rendered hybrid depending on implementation choice |
| UI system | Tailwind CSS + accessible component library | Design tokens; navy/blue-grey visual language |
| Backend | Go | Modular monolith, domain/service boundaries |
| API | REST, OpenAPI | Versioned contract; optional event/websocket layer for live updates |
| Database | PostgreSQL | Tenant-scoped relational data, transactions and reporting |
| Cache | Redis (optional initially) | Rate limiting, short-lived cache, job coordination; never source of truth for stock/payment |
| Background jobs | Go worker process with durable queue | Imports, reports, email, notification delivery, scheduled reminders, PDF generation |
| File storage | S3-compatible object storage | Tenant-scoped paths and metadata; private access by default |
| Authentication | OIDC-compatible provider or secure managed auth | MFA support, session lifecycle, invitations and recovery |
| PDF/documents | Server-side template renderer | Invoice/quotation/challan/PO templates and immutable generated snapshots |
| Monitoring | Metrics, structured logs, tracing, error reporting | Tenant-safe correlation and alerting |
| Deployment | Docker; managed infrastructure or VPS/container platform | Separate app, worker and database lifecycle; automated backup and restore |

The stack is a recommendation, not a constraint. Specific provider selection should follow cost, availability, compliance, operational skill and deployment requirements.

## 3. High-Level Architecture

```mermaid
flowchart TB
  U[Owner / Staff / Operator] --> WEB[Responsive Web App]
  WEB --> EDGE[HTTPS / Reverse Proxy / WAF]
  EDGE --> API[Go API Application]
  API --> AUTH[Authentication & Tenant Context]
  AUTH --> MOD[Modular Domain Services]
  MOD --> DB[(PostgreSQL)]
  MOD --> OBJ[Private Object Storage]
  MOD --> CACHE[(Redis - Optional)]
  API --> EVT[Transactional Outbox]
  EVT --> WORKER[Background Workers]
  WORKER --> NOTIFY[Notification Providers]
  WORKER --> DOC[Document / PDF Rendering]
  WORKER --> REPORT[Async Report & Export]
  NOTIFY --> INAPP[In-app Inbox]
  NOTIFY --> EMAIL[Email]
  NOTIFY --> SMS[SMS / WhatsApp Provider]
  PLATFORM[Platform Admin] --> API
```

## 4. Architectural Style

### 4.1 Modular monolith
A single deployable backend with independent domain modules and explicit interfaces. Modules share a database but do not bypass domain services to mutate another module's data. Cross-module workflows use application orchestration and domain events/outbox.

### 4.2 Bounded contexts
- Identity & Access
- Tenant & Subscription
- Business Configuration
- CRM
- Catalog & Product Specification
- Quotations & Sales Orders
- Calendar & Scheduling
- Production Planning & Work Orders
- BOM & Material Planning
- Inventory & Warehouse
- Procurement & Supplier
- Workforce & Labour
- Equipment & Maintenance
- Quality Control
- Dispatch & Delivery
- Billing & Receivables
- Expenses
- Notification & Messaging
- Reporting & Analytics
- Document & File Management
- Audit & Activity

### 4.3 Domain ownership
Each module owns its tables, validations, state transitions and service API. Cross-module reads can use explicit query services/read models. Cross-module writes should call the owning module's service or publish a transactional event, not directly update its tables.

## 5. Multi-Tenant SaaS Model

### 5.1 Tenant strategy
Recommended initial strategy: shared PostgreSQL database and shared schema with mandatory `tenant_id` on tenant-owned rows, indexed with tenant context. This is economical for SMB SaaS and operationally simple. Architecture should permit dedicated database/schema for enterprise tenants later if required.

### 5.2 Tenant isolation controls
- Tenant context derived from authenticated membership, never trusted solely from client-provided tenant ID.
- All repository/query interfaces require tenant context.
- PostgreSQL row-level security (RLS) may provide defence-in-depth; application authorization remains required.
- Unique constraints should generally include tenant ID (e.g., `(tenant_id, customer_code)`).
- Tenant-scoped cache keys, job payloads, file paths, notification recipients and search documents.
- Automated cross-tenant negative tests for API, export, file and background job paths.
- Platform admin access is separate, logged, limited and explicit.

### 5.3 Tenant lifecycle
Tenant created → onboarding → trial/active → past due/grace → restricted/suspended → cancelled/expired. Data retention, export and reactivation rules are configurable by platform policy. Subscription status should not directly delete business data.

## 6. Data Architecture and Core Entities

### 6.1 Common fields
Most tenant-owned tables include: `id` (UUID), `tenant_id`, `created_at`, `created_by`, `updated_at`, `updated_by`, status/active fields as appropriate, and optional `deleted_at` for soft-delete-capable records. Use explicit version/revision fields for concurrent updates where needed.

### 6.2 Entity relationship overview

```mermaid
erDiagram
  TENANT ||--o{ USER_MEMBERSHIP : has
  TENANT ||--o{ CUSTOMER : owns
  TENANT ||--o{ SUPPLIER : owns
  TENANT ||--o{ PRODUCT : owns
  TENANT ||--o{ MATERIAL : owns
  CUSTOMER ||--o{ QUOTATION : receives
  CUSTOMER ||--o{ SALES_ORDER : places
  SALES_ORDER ||--o{ ORDER_LINE : contains
  ORDER_LINE ||--o{ WORK_ORDER : produces
  PRODUCT ||--o{ BOM_VERSION : defines
  BOM_VERSION ||--o{ BOM_LINE : contains
  WORK_ORDER ||--o{ WORK_ORDER_STAGE : follows
  WORK_ORDER ||--o{ MATERIAL_RESERVATION : reserves
  MATERIAL ||--o{ INVENTORY_TRANSACTION : moves
  WORK_ORDER ||--o{ PRODUCTION_ENTRY : records
  WORK_ORDER ||--o{ QC_INSPECTION : inspected
  WORK_ORDER ||--o{ DISPATCH : fulfils
  SALES_ORDER ||--o{ INVOICE : billed
  INVOICE ||--o{ PAYMENT_ALLOCATION : receives
  PAYMENT ||--o{ PAYMENT_ALLOCATION : allocated
  SUPPLIER ||--o{ PURCHASE_ORDER : receives
  PURCHASE_ORDER ||--o{ GOODS_RECEIPT : fulfilled
  WORKER ||--o{ LABOUR_ASSIGNMENT : assigned
  MACHINE ||--o{ MACHINE_ASSIGNMENT : assigned
  TENANT ||--o{ NOTIFICATION_PREFERENCE : configures
  TENANT ||--o{ AUDIT_EVENT : records
```

### 6.3 Entity groups
**Tenant/platform:** Tenant, Plan, Subscription, Entitlement, TenantUsage, User, Membership, Role, Permission, Invitation, Location, Department, Shift, Calendar.  
**CRM:** Customer, ContactPerson, CustomerAddress, CustomerTag, CustomerNote, CustomerAttachment, PriceList, PaymentTerm.  
**Catalog:** Product, ProductCategory, ProductVariant, ProductAttribute, ProductSpecification, Service, TaxProfile.  
**Sales:** Quotation, QuotationRevision, QuotationLine, SalesOrder, OrderRevision, OrderLine, OrderVariantQuantity, OrderEvent.  
**Manufacturing:** Routing, RoutingStage, WorkOrder, WorkOrderStage, ProductionEntry, LabourAssignment, MachineAssignment, OutsourcedOperation.  
**Materials:** Material, MaterialCategory, UOM, UOMConversion, BOM, BOMVersion, BOMLine, MaterialReservation, InventoryTransaction, StockBalanceReadModel, StockCount, StockCountLine, Warehouse, Bin, Batch/Lot.  
**Procurement:** Supplier, SupplierMaterial, PurchaseRequest, PurchaseRequestLine, SupplierQuote, PurchaseOrder, PurchaseOrderLine, GoodsReceipt, GoodsReceiptLine, SupplierBill, PurchaseReturn, SupplierPayment.  
**Workforce:** Worker, Skill, WorkerSkill, Attendance, Leave/Availability, WageRate, WageEntry.  
**Equipment:** Machine, MachineType, MachineAssignment, Downtime, MaintenancePlan, MaintenanceWorkOrder, MaintenanceRecord.  
**Quality:** InspectionPlan, Inspection, InspectionLine, Defect, ReworkTask, QCDisposition.  
**Delivery:** PackingList, DeliveryChallan, Dispatch, DispatchLine, ProofOfDelivery, CustomerReturn.  
**Finance:** Invoice, InvoiceLine, TaxLine, CreditNote, DebitNote, Payment, PaymentAllocation, Expense, ExpenseCategory, CustomerStatement.  
**Platform services:** NotificationEvent, Notification, NotificationPreference, NotificationTemplate, DeliveryAttempt, Document, FileMetadata, AuditEvent, ApprovalRequest, ApprovalStep, ImportJob, ExportJob, OutboxEvent.

### 6.4 Snapshot and history rules
- Orders and work orders snapshot specifications, rates, tax inputs, BOM/routing versions and relevant customer data when confirmed/released.
- Posted invoices snapshot billing fields and tax breakdown.
- Historical records must not change when master data changes.
- Master data can be archived; referenced records cannot be hard-deleted without an approved retention/cleanup policy.

## 7. Domain Modules and Service Responsibilities

### 7.1 Identity and access
Authentication provider integration, sessions, invitations, tenant membership, role assignment, permission checks, MFA and audit security events.

### 7.2 Tenant configuration
Business profile, locations, workflow templates, production stages, units, numbering, tax configuration, invoice templates, custom fields, notification settings and feature entitlements.

### 7.3 CRM and catalog
Customer/supplier CRUD and query, duplicate detection, contact/address management, product/material catalog, variant matrices, specification and BOM versioning.

### 7.4 Sales/order orchestration
Quotation lifecycle, order lifecycle, pricing/tax calculation, dates, order revisions, partial fulfilment and timeline.

### 7.5 Calendar
Calendar query/read model for order received dates, promise dates, production events, resources, maintenance, purchase due and delivery. Rescheduling invokes owning domain service.

### 7.6 Production
Work order generation, routing, stage transition, production entry, quantity reconciliation, WIP read models, capacity/assignment validation and outsourced work.

### 7.7 Inventory/MRP
Ledger posting, reservation, issue/return, stock counts, batch traceability, UOM conversion, valuation read models and material requirement calculations.

### 7.8 Procurement
Purchase requests, approvals, supplier quote comparisons, PO lifecycle, receipt posting, supplier bill matching and return workflows.

### 7.9 Workforce/equipment
Worker skills/attendance/assignments/wage calculation; machine registry, compatibility, scheduling, downtime and maintenance.

### 7.10 Quality
Inspection plans, inspections, disposition, defect tracking, rework and release constraints.

### 7.11 Dispatch
Packing, challan, partial dispatch, tracking, proof of delivery, returns and fulfilment read model.

### 7.12 Billing and finance
Invoice posting, tax calculation, credit/debit notes, receipts, allocations, customer balances, expenses, receivable ageing and invoice documents.

### 7.13 Notification service
Consumes event/outbox records, evaluates tenant preference and recipient rules, renders templates, delivers channels, retries, deduplicates and stores status.

### 7.14 Reporting
Permission-aware queries/read models; complex report/export requests executed asynchronously; report definitions versioned.

## 8. Event and Workflow Architecture

### 8.1 Transactional outbox
Business transaction and outbox event are written in the same database transaction. Workers publish/process events. This avoids losing notification/workflow events when the API commits but a downstream process fails.

### 8.2 Event envelope
Events contain: event ID, tenant ID, event type, entity type/ID, occurred-at timestamp, actor, schema version, correlation ID, idempotency key and minimal payload. Avoid sensitive payloads in events; consumers load authorized business data.

### 8.3 Example events
- `order.created`, `order.confirmed`, `order.promised_date_changed`, `order.cancelled`
- `work_order.released`, `production.entry_posted`, `production.stage_completed`, `production.blocked`
- `inventory.received`, `inventory.reserved`, `inventory.issued`, `inventory.shortage_detected`
- `purchase_order.approved`, `goods_receipt.posted`
- `qc.failed`, `qc.released`, `rework.created`
- `dispatch.created`, `delivery.confirmed`
- `invoice.issued`, `payment.received`, `payment.allocated`, `invoice.overdue`
- `machine.breakdown`, `maintenance.due`
- `tenant.subscription_changed`, `tenant.invitation_created`

### 8.4 Workflow engine
Initial implementation uses configurable state-transition definitions and domain-specific validation, not a generic arbitrary-code workflow engine. Workflow configuration defines allowed stages, transitions, roles, approval requirements, mandatory fields, transition side effects and notification rules. Configuration is versioned; active records preserve workflow version.

## 9. Inventory Integrity Architecture

- Inventory transaction ledger is source of truth; balances are derived or maintained transactional read models.
- Posting requires transaction scope and idempotency key.
- Stock reservations are separate from physical transactions and use atomic quantity checks.
- For concurrent reservation/issue, use database locking or atomic conditional updates with invariant enforcement.
- Receipt, issue, return, transfer and adjustment post ledger rows and update balance read model in one transaction.
- No worker/API path directly edits a stock balance without corresponding ledger entries.
- Stock count creates adjustment transactions after approval.
- UOM conversion is explicit, versioned/controlled and validated; do not infer conversions between unrelated units.
- Negative stock is tenant-policy-controlled and audit logged.

## 10. Billing and Payment Integrity

- Invoice draft may be editable; posted/issued invoices are immutable except defined correction/reversal/credit/debit workflows.
- Invoice posting computes and stores monetary values, tax components and round-off snapshot.
- Payment receipt creation and allocation are transactional and idempotent.
- Payment allocation cannot exceed receipt available amount or invoice balance unless explicit unapplied credit policy.
- Invoice outstanding is derived from posted invoice minus allocations and adjustments.
- Amount-in-words is generated from final rounded total and localized/currency-aware.
- Tax calculation engine is versioned and tenant-configured; tax rules require business review before production.
- Bank/account details and financial permissions are protected.

## 11. Notification Architecture

```mermaid
flowchart LR
  D[Domain transaction] --> O[Outbox row]
  O --> P[Worker / Event processor]
  P --> R[Recipient & Preference resolver]
  R --> T[Template renderer]
  T --> C1[In-app inbox]
  T --> C2[Email provider]
  T --> C3[SMS/WhatsApp provider]
  C1 --> S[Delivery state / retry / audit]
  C2 --> S
  C3 --> S
```

- In-app notification is stored before/with dispatch where possible.
- Provider adapters are isolated behind interfaces.
- Retry transient errors with bounded exponential backoff; dead-letter persistent failures.
- Deduplicate using event + recipient + channel + template/rule key.
- Recipient resolution checks tenant membership, status, permissions and preferences.
- Templates are tenant-configurable within safe placeholders and versioned.
- Quiet hours and digests are applied to non-critical events.
- Notification deep links are checked for authorization when opened.

## 12. Calendar Architecture

- Calendar read model combines domain-owned date events; it does not own order dates.
- Event types include order received, promised delivery, production milestone, stage due, maintenance, shift, PO due, dispatch and reminder.
- Store source entity, source ID, date/time or all-day flag, location, owner, event type, display metadata and status.
- Order received and promised dates are distinct events.
- Calendar drag/drop calls the order or scheduling domain service; date changes are validated and audited.
- Calendar queries are tenant/location/user permission aware.
- Risk score/read model can flag late/at-risk orders with explanatory reason codes.

## 13. Import, Export and Document Generation

### Import pipeline
Upload → validate file → parse → map columns → preview → duplicate/validation checks → commit → job summary/errors. Imports are asynchronous for large files, idempotent and resumable where possible. Import errors are downloadable without exposing unrelated tenant records.

### Export pipeline
Small exports may be synchronous; large exports use worker jobs, status, secure temporary download link, expiry and notification. Export permissions and row-level scope are applied before generation.

### Document generation
Template engine renders invoice/quotation/PO/challan/work order/packing list. Generated document stores template version and source snapshot or immutable render reference. PDF rendering is isolated from API request latency for large batches.

## 14. API Design

- REST API under `/api/v1`.
- OpenAPI contract maintained with code and reviewed.
- Standard response/error envelope; validation errors include field-level codes/messages.
- Pagination cursor or stable page-based strategy; document it consistently.
- Search/filter parameters validated and bounded.
- Idempotency key for posting operations, payment creation, stock transactions and imports.
- Optimistic concurrency (`version`/ETag) for editable records to prevent lost updates.
- Authorization applied before data access and again at action boundaries.
- API rate limiting per tenant/user and protection against abusive bulk actions.
- Webhooks/integrations, if introduced, require signed payloads, retry, idempotency and tenant-scoped secrets.

### Suggested API resource families
`/tenants`, `/memberships`, `/roles`, `/permissions`, `/onboarding`, `/business-profile`, `/locations`, `/customers`, `/suppliers`, `/products`, `/variants`, `/materials`, `/boms`, `/quotations`, `/orders`, `/calendar/events`, `/work-orders`, `/production-entries`, `/inventory/transactions`, `/inventory/reservations`, `/mrp/runs`, `/purchase-requests`, `/purchase-orders`, `/goods-receipts`, `/workers`, `/attendance`, `/machines`, `/maintenance`, `/inspections`, `/dispatches`, `/invoices`, `/payments`, `/expenses`, `/notifications`, `/reports`, `/imports`, `/exports`, `/documents`, `/audit`.

## 15. Frontend Architecture

- Feature-oriented application structure with shared design system, API client, auth/tenant context, permission guards, form/validation layer, table primitives and notification centre.
- Route/navigation generation based on tenant entitlements and role permissions; server authorization remains authoritative.
- Query/cache invalidation follows domain event or mutation result.
- Forms use draft and validation state; complex forms are sectioned and autosave only where safe.
- Production-entry UI supports compact grid, date selection, configurable columns, keyboard navigation, paste/import from spreadsheet, totals and bulk commit.
- Order details use a consistent timeline and tabs to avoid a single overwhelming page.
- Calendar accessible list view complements visual calendar.
- Invoice preview is separate from the operational form and supports print/PDF.
- Responsive breakpoints prioritize a compact mobile workflow for production entry, material issue, QC and payment receipt.

## 16. Design System and UI Direction

### 16.1 Visual reference interpretation
The supplied invoice uses a navy header/border, blue-grey section backgrounds, strong tabular hierarchy, restrained colours and structured information. The production sheet uses dense date rows, per-column values and daily totals. The application should translate these patterns into a modern web design:
- Deep navy primary/header and action colour.
- Blue-grey panels and table headers.
- White or pale background, neutral border and clear typography.
- Tabular numeric alignment and right-aligned totals.
- Status badges with text/icon as well as colour.
- Invoice print layout remains formal and close to the supplied structure, but is configurable by tenant.

### 16.2 App shell
- Desktop: collapsible sidebar, top bar with tenant switcher, global search, quick create, notifications, user menu.
- Main content: title/breadcrumb, primary action, filters, page body and optional side summary.
- Tenant branding can change logo/name/accent within platform-safe design constraints.
- No tenant branding can affect another tenant.

### 16.3 Page-level UX
- Dashboard cards and charts drill into filtered lists.
- Tables have empty/loading/error states, persistent column configuration, filters and pagination.
- Forms have clear save/cancel, draft/post distinction and contextual help.
- Confirmation dialogs show meaningful impact, not generic warnings.
- Mobile uses task-focused pages rather than compressing desktop tables beyond usability.

## 17. Database Design Guidance

- PostgreSQL UUID primary keys; human-readable numbers are separate fields.
- Tenant-scoped unique constraints and indexes include tenant ID.
- Foreign keys and transaction boundaries enforce consistency.
- Numeric quantities use appropriate decimal precision; monetary amounts use fixed precision and currency metadata.
- Use `date` for business dates and timezone-aware timestamps for event times.
- JSONB is allowed for tenant-defined fields and limited flexible configuration, not core relational relationships.
- Avoid storing every production column as an arbitrary spreadsheet cell; model production dimensions and configurable entry schemas with structured records.
- Use versioned configuration snapshots for routing, BOM, tax and templates.
- Ledger transaction tables are append-only or correction through reversal records.
- Audit/outbox tables require retention, partitioning or archival strategy as volume grows.
- Index tenant_id with commonly filtered columns, document numbers, dates, statuses and foreign keys; evaluate with real query plans.

## 18. Security Architecture

- Identity provider or secure authentication module; MFA supported.
- Tenant membership context validated on each request.
- RBAC and optional location/record scope.
- PostgreSQL RLS defence-in-depth if practical, with careful connection tenant context reset.
- TLS, secure cookies, CSRF protection where relevant, XSS prevention, CSP, safe file upload/download, antivirus scanning, rate limits and secrets vault.
- Sensitive data encryption at rest, backups and object storage.
- Password/session secrets never logged.
- Audit log for admin/support/permission changes and financial/stock posting.
- Dependency scanning, static analysis, code review and security testing.
- Platform support access is time-bounded, reason-required and visible/auditable.

## 19. Reliability and Performance

### Targets (initial SLO proposal)
- 99.9% monthly availability after production maturity.
- API p95 under 500 ms for simple reads and p95 under 1 s for ordinary mutations, excluding external providers and complex operations.
- Common list/detail pages p95 under 2 seconds for typical tenant sizes.
- Dashboard p95 under 3 seconds with cached/optimized read models.
- Report generation and imports are asynchronous; progress/status visible.
- RPO target <= 15 minutes and RTO target <= 4 hours as initial disaster-recovery goals, subject to infrastructure cost and validation.

### Reliability controls
- Health/readiness probes, graceful shutdown and database connection limits.
- Transactional integrity for inventory, payment and invoice operations.
- Retry only safe/idempotent operations.
- Outbox processing with retry and dead-letter visibility.
- Backups and scheduled restore drills.
- Migration checks, rollback strategy and deploy health verification.
- Rate limiting and tenant resource controls to prevent noisy neighbours.

## 20. Observability and Operations

- Structured logs with timestamp, severity, service, tenant ID (safe), actor ID, request ID, correlation ID and event name; avoid sensitive content.
- Metrics: API latency/error rate, DB connections/queries, worker backlog, import/export time, notification delivery, storage, tenant usage, stock/payment transaction errors.
- Tracing across API, DB and workers.
- Alerting on service health, queue lag, DB saturation, backup failures, provider failures and unusual tenant errors.
- Tenant support diagnostics with redaction and permission controls.
- Operational dashboards and runbooks for incident, deployment, backup/restore and tenant recovery.

## 21. Deployment and Infrastructure

### 21.1 Environment strategy
Local development, test, staging and production are separate. Tenant test data is synthetic or masked. Secrets are not committed to source control.

### 21.2 Production topology (initial)
- Reverse proxy/WAF and TLS.
- Stateless API container(s).
- Background worker container(s).
- PostgreSQL managed or well-operated instance with backups, encryption and monitoring.
- Redis optional, monitored and not authoritative for financial/inventory data.
- Private object storage.
- Email and optional messaging provider integrations.
- Centralized logs/metrics/traces.

### 21.3 Deployment
- CI build, lint, unit/integration/security checks, migrations, image scanning, staging deployment and smoke tests.
- Database migrations are backward-compatible across rolling deployment where possible.
- Feature flags for incomplete/tenant-specific rollout.
- Rollback strategy considers schema migrations and irreversible data changes.
- Infrastructure-as-code recommended.

## 22. Testing Strategy

### Unit tests
- Domain calculations, status transitions, BOM/MRP, unit conversions, tax/rounding, allocation, permission evaluation and notification preference resolution.

### Integration tests
- PostgreSQL transactions, tenant scoping, inventory posting, reservation concurrency, invoice/payment allocation, outbox processing, import validation and document generation.

### Contract tests
- OpenAPI validation, API schemas, provider adapter contracts and event schema versioning.

### End-to-end tests
- Onboarding to order to production to QC to dispatch to invoice/payment.
- Excel import, customer quick-create, calendar date change, notification delivery and tenant subscription restrictions.

### Security tests
- Cross-tenant access, permission bypass, IDOR, file access, export leakage, session/MFA, injection, rate-limit and privilege escalation tests.

### Performance tests
- Large customer/order lists, production entry grids, dashboard aggregates, stock ledger, report exports and import batches.

### Acceptance testing
- Validate workflows with the first garment business using sanitized sample data and real terminology; test with owner, production, store and accounts roles.

## 23. Migration Strategy

1. Inventory existing Excel files and paper documents.
2. Document sheet purpose, columns, formulas, units, status meanings and data ownership.
3. Define canonical data templates for customers, suppliers, products, materials, workers, machines, orders, production and opening stock.
4. Import sample into sandbox; map and validate.
5. Reconcile row counts, production totals, outstanding balances and stock quantities.
6. Obtain customer sign-off before production import.
7. Keep source exports archived according to customer policy.
8. Train staff and run parallel process for a controlled period.
9. Cut over and track adoption/issues.

## 24. Phased Delivery Plan (Full Product, Not MVP Scope)

This is a release sequencing strategy, not a reduction in final product requirements.

### Release A — SaaS foundation and onboarding
Tenant lifecycle, authentication, RBAC, onboarding wizard, business profile, locations, custom settings, customer/supplier/catalog, import/export, audit foundation, notifications inbox, platform admin.

### Release B — Sales, order calendar and billing foundation
Quotations, sales orders, customer pricing/terms, order calendar received/promised dates, invoice templates, invoicing, receipts/payments, expenses, receivables and basic reports.

### Release C — Inventory and procurement
Materials/UOM, ledger, opening stock, reservations, purchase requests, PO, receipts, supplier bills/returns, stock count, low-stock and shortage notification.

### Release D — Production and planning
BOM, routing, work orders, daily production grid, stage quantities, WIP, MRP, resource allocation, outsourced operations and production reports.

### Release E — Workforce, equipment, QC and dispatch
Workers, skills, attendance, wages, machine registry, maintenance, downtime, QC, defects/rework, packing, challans, partial dispatch, returns and delivery.

### Release F — Advanced SaaS and analytics
Subscription self-service, advanced analytics, multi-location optimization, forecasting, automation rules, richer integrations, tenant-configurable templates and enhanced capacity planning.

Release dependencies and quality gates must be maintained. A release is complete only after automated tests, security checks, migration validation, documentation, monitoring and tenant acceptance.

## 25. Risks and Architectural Decisions

| Decision / risk | Position | Reason / mitigation |
|---|---|---|
| Microservices vs monolith | Modular monolith initially | Lower operational complexity; domain boundaries allow extraction later |
| Shared DB vs per-tenant DB | Shared schema with tenant key initially | Cost-effective SMB SaaS; isolation controls and possible enterprise isolation later |
| Spreadsheet-like production data | Structured entry model with configurable columns | Avoid unmaintainable arbitrary cell storage; retain flexible templates |
| Generic workflow engine | Domain state machines/configurable transitions | Safer, easier validation than arbitrary workflow scripting |
| Offline factory floor | Evaluate and design extension points | Connectivity needs discovery; offline synchronization introduces conflict complexity |
| Accounting scope | Operational finance first | Avoid statutory accounting complexity; integrate/export to accounting tools as validated |
| WhatsApp | Provider adapter and opt-in | Costs, consent, template approvals and provider constraints vary |
| Tenant customization | Configuration and custom fields | Avoid code forks; keep core data strongly typed |

## 26. Architecture Decision Records (Initial)

### ADR-001 — Modular monolith
**Decision:** Go modular monolith with bounded contexts.  
**Status:** Proposed.  
**Consequences:** Shared deployment/database at first; modules must maintain ownership and use explicit service contracts.

### ADR-002 — Shared-schema tenant isolation
**Decision:** Shared PostgreSQL schema with tenant ID on tenant-owned entities and defence-in-depth controls.  
**Status:** Proposed.  
**Consequences:** Efficient SaaS operations; strict tenant query discipline, RLS consideration and cross-tenant tests required.

### ADR-003 — Ledger-backed stock
**Decision:** Inventory balances are derived from transactions/read models, not manually editable.  
**Status:** Proposed.  
**Consequences:** More robust audit and reconciliation; transaction and reservation logic is more complex.

### ADR-004 — Transactional outbox
**Decision:** Domain events use an outbox written in the same transaction as business changes.  
**Status:** Proposed.  
**Consequences:** Reliable notification and async processing; requires worker monitoring and event schema management.

### ADR-005 — Configuration-driven production stages
**Decision:** Tenant-configurable routing and stage schemas, with versioned snapshots on work orders.  
**Status:** Proposed.  
**Consequences:** Broad business support; configuration validation and migration are important.

## 27. Future Extension Points

- Offline-first production and inventory capture with conflict reconciliation.
- QR/barcode labels for materials, lots, work orders and finished goods.
- WhatsApp customer updates and supplier follow-up automation.
- Accounting software integration and bank reconciliation.
- Machine IoT telemetry and automated downtime.
- AI-assisted production planning, demand estimation, stock forecasting and invoice/document extraction.
- Multi-tenant benchmarking only with anonymized, opt-in and policy-compliant data.
- Dedicated database deployment for enterprise tenants.
- API/webhooks for third-party systems.

## 28. Open Technical Questions

- Expected tenant/user count and production scale at launch.
- Whether app must operate offline in workshops with unreliable internet.
- Preferred auth provider and India-specific payment/subscription provider.
- Email/SMS/WhatsApp vendors and consent workflow.
- Hosting region, data residency, backup retention and recovery objectives.
- Whether worker/operator accounts are seat-counted or low-cost kiosk accounts.
- Exact production entry columns and whether each represents machine, worker, shift, process, product or another dimension.
- Exact stock valuation and financial integration needs.
- Required GST invoice fields and compliance validation by qualified tax stakeholder.
