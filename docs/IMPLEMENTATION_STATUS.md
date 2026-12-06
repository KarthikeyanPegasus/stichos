# Implementation Status

**Last updated:** 30 November 2026
**Scope of this iteration:** first working foundation slice (Release A start) plus Google SSO.

This document maps the implementation to the specification set and records what remains. It is intentionally honest: the product described in the PRD/FRD is large, and only the foundation and the first CRM vertical slice are implemented.

## 1. What is implemented

### 1.1 Platform and tenancy

| Capability | Status | Evidence |
|---|---|---|
| Shared-schema multi-tenancy with `tenant_id` | Implemented | `server/internal/database/migrations/0001_foundation.sql` |
| Tenant provisioning with unique slug, trial status, owner membership | Implemented | `provisionTenant` in `server/internal/identity/service.go` |
| Tenant-scoped queries and cross-tenant 404s | Implemented, tested | `TestTenantIsolationAndRBAC` |
| Active tenant selection per session | Implemented | `POST /auth/select-tenant` |
| Tenant settings hooks | Implemented, tested | `/settings/preferences`, invoice terms/footer, worker requirement |
| Plans, subscriptions, entitlements, quotas | Implemented, tested | `/plans`, `/settings/subscription`, subscription tests |

### 1.2 Identity and authentication

| Capability | Status | Evidence |
|---|---|---|
| Email/password registration | Implemented | `POST /api/v1/auth/register` |
| Email/password login | Implemented, rate-limited | `POST /api/v1/auth/login` |
| Opaque session tokens, hashed at rest | Implemented | `sessions` table, `internal/auth/token.go` |
| HttpOnly cookie + Bearer token support | Implemented | `setSessionCookie`, `bearerToken` |
| Session rotation / logout | Implemented | `POST /auth/refresh`, `/auth/logout` |
| Role/permission model per tenant | Implemented | 9 seeded system roles, server-side checks |
| RBAC enforcement | Implemented, tested | worker role denied `customers.view` |
| Google SSO (OIDC authorization code + PKCE) | Implemented | `internal/auth/google.go`, `google_handlers.go` |
| Google JWKS signature / issuer / audience / expiry checks | Implemented, tested | `TestGoogleOIDCVerify`, `TestGoogleSSOAuthorizationCodeFlow` |
| Google account linking by verified email | Implemented | `LoginWithGoogle` |
| Google SSO single-use state | Implemented, tested | replay test in `TestGoogleSSOAuthorizationCodeFlow` |
| Email verification | Implemented | `POST /auth/verify-email`, `/auth/verify-email/request` |
| Password reset / forgot password | Implemented | `POST /auth/reset-password` |
| MFA (TOTP) | Implemented, tested | `/auth/mfa/setup`, `/enable`, `/disable` |
| Invitations and acceptance | Implemented, tested | `/invitations`, `/invitations/accept` |
| User/role administration API | Implemented, tested | `/roles`, `/permissions`, `/members`, role assignment and suspension |

### 1.3 Onboarding (FR-ONB)

| Capability | Status | Evidence |
|---|---|---|
| Resumable onboarding status/checklist | Implemented | `GET /onboarding/status` |
| Business profile (identity, address, GSTIN/PAN validation) | Implemented | `PUT /onboarding/business-profile` |
| Locations/workshops | Implemented | `GET/POST /locations` |
| Workspace activation | Implemented | `POST /onboarding/complete` |
| First-run setup wizard after organisation creation | Implemented | `web/src/OnboardingWizard.tsx`: business → locations → shifts → team → review, then workspace |
| Onboarding completion outbox event | Implemented, tested | `tenant.onboarding.completed` |
| Production configuration, units, numbering UI, tax setup, imports, team invite | Implemented | Settings preferences/numbering and work-center editing |

### 1.4 Customer CRM (FR-CUS, US-CRM-001/002)

| Capability | Status | Evidence |
|---|---|---|
| Customer create with generated tenant-scoped code | Implemented | `CUS-00001` via `document_sequences` |
| Customer list/search (name, code, phone, GSTIN) | Implemented | cursor pagination |
| Customer detail | Implemented | `GET /customers/{id}` |
| Customer update with `version` / `If-Match` optimistic concurrency | Implemented, tested | 409 on stale version |
| Duplicate warnings (name/phone/GSTIN) | Implemented, tested | `meta.warnings` on create |
| GSTIN/email/credit-limit validation | Implemented | handler validation |
| Per-customer GST preference (`gst_applicable`) | Implemented, tested | `0030_customer_gst_setting.sql`; invoices, credit notes and imported invoices bill at 0 tax when off |
| Customer drawer with settings, statement, prices and archive | Implemented | click a customer row in `web/src/Customers.tsx` |
| Customer addresses/contacts APIs | Schema only | tables created |
| Customer merge, archive, statements and customer-specific pricing | Implemented, tested | `/customers/{id}/merge`, `/archive`, `/statement`, `/prices` |

### 1.5 Sales orders, calendar and deliveries

| Capability | Status | Evidence |
|---|---|---|
| Sales order creation with customer, dates, priority and lines | Implemented | `POST /orders` |
| Server-calculated subtotal, tax and grand total | Implemented | decimal arithmetic in `sales_handlers.go` |
| Order numbering | Implemented | `ORD-00001` via document sequences |
| Order list with status/customer/date/late filters and cursor pagination | Implemented | `GET /orders` |
| Order detail with per-line delivered quantity | Implemented | `GET /orders/{id}` |
| Promised date rescheduling with reason and audit | Implemented | `POST /orders/{id}/reschedule` |
| Order cancellation | Implemented | `POST /orders/{id}/cancel` |
| Calendar projection for received, promised and delivery events | Implemented | `GET /calendar/events` |
| Month/agenda calendar UI with overdue indicators | Implemented | `web/src/Calendar.tsx` |
| Partial and full delivery planning | Implemented | `POST /deliveries` |
| Over-delivery protection | Implemented, tested | 422 `OVER_DELIVERY` |
| Dispatch and delivery confirmation | Implemented | `/deliveries/{id}/dispatch`, `/deliver` |
| Order status updates from delivered quantities | Implemented | partially_delivered/delivered |
| Dashboard order/receivable KPIs | Implemented | `GET /dashboard/summary` |
| Business insight metrics (growth, AOV, on-time delivery, collection rate, DSO, repeat customers, reject rate, overdue receivables) | Implemented, tested | `insights` in `GET /dashboard/summary` |
| Top customers and receivables ageing breakdown | Implemented | `insights.top_customers`, `insights.receivables_aging` |

### 1.6 Billing and payments

| Capability | Status | Evidence |
|---|---|---|
| Tax invoice creation from an order or manual lines | Implemented | `POST /invoices` |
| Tenant invoice numbering and customer/tax snapshots | Implemented | `INV-00001`, `customer_name`, `customer_gstin` |
| Per-line tax, taxable amount and totals | Implemented | decimal arithmetic |
| Round-off to the nearest rupee | Implemented, tested | `TestInvoiceRounding` |
| Amount in words (Indian numbering) | Implemented, tested | `internal/money` |
| Draft → issued → partially paid → paid lifecycle | Implemented | invoice status transitions |
| Overdue display status | Implemented | derived by due date and balance |
| Void draft/issued unpaid invoices | Implemented | `POST /invoices/{id}/void` |
| Duplicate invoice prevention per order | Implemented, tested | 409 `INVOICE_EXISTS` |
| Customer receipts with multiple invoice allocations | Implemented | `POST /customer-receipts` |
| Over-allocation and over-payment prevention | Implemented, tested | 422 `OVER_ALLOCATED` |
| Unallocated receipt balance | Implemented | receipt response |
| Invoice print layout | Implemented | `web/src/Billing.tsx` print view |
| Credit/debit notes with invoice linkage and PDF rendering | Implemented, tested | `/credit-notes`, `/credit-notes/{id}/pdf` |
| Receivables ageing reports | Implemented, tested | `GET /finance/receivables-aging` |

### 1.7 Quotations, expenses and receivables

| Capability | Status | Evidence |
|---|---|---|
| Quotation creation with customer, validity and lines | Implemented | `POST /quotations` |
| Quotation numbering and server-side totals | Implemented | `QUO-00001` |
| Draft → sent → accepted/rejected lifecycle | Implemented | `POST /quotations/{id}/{action}` |
| Expired quotation display status | Implemented | derived from validity date |
| Convert quotation to confirmed sales order | Implemented, tested | `POST /quotations/{id}/convert` |
| Idempotent quotation conversion | Implemented, tested | repeat conversion returns the same order |
| Expense capture with category, vendor, tax and method | Implemented | `POST /expenses` |
| Expense submit → approve/reject → post | Implemented, tested | `POST /expenses/{id}/{action}` |
| Receivables ageing buckets per customer | Implemented, tested | `GET /finance/receivables-aging` |
| Quotation/expense tenant isolation | Implemented, tested | cross-tenant 404 / scoped lists |
| Credit/debit notes and formal finance reports | Implemented, tested | invoice balance adjustments, receivables ageing |

### 1.8 Inventory and procurement

| Capability | Status | Evidence |
|---|---|---|
| Units of measure and default unit seeding | Implemented | `units_of_measure`, tenant provisioning |
| Product catalogue and variants (variants table) | Implemented core | `products`, `product_variants` |
| Material catalogue with lot tracking and reorder levels | Implemented | `materials` |
| Warehouses and storage locations | Implemented | `warehouses`, `storage_locations` |
| Append-only stock ledger and derived balances | Implemented | `inventory_transactions`, `inventory_balances` |
| Receipts, issues, transfers and signed adjustments | Implemented, tested | `/inventory/receipts`, `/issues`, `/transfers`, `/adjustments` |
| Over-issue and negative-stock protection | Implemented, tested | 422 `INSUFFICIENT_STOCK` |
| Lot numbers on receipt and balance rows | Implemented | `material_lots`, `inventory_balances.lot_id` |
| Stock reservations and release | Implemented, tested | `/inventory/reservations` |
| Low-stock detection | Implemented, tested | `/inventory/low-stock` |
| Stock counts with submit/approve/post variance | Implemented, tested | `/inventory/stock-counts` |
| Suppliers | Implemented | `/suppliers` |
| Purchase orders and approval/send lifecycle | Implemented, tested | `/purchase-orders` |
| Goods receipts with accepted/rejected quantities | Implemented, tested | `/goods-receipts` |
| Receipt posting updates ledger, balances and PO received status | Implemented, tested | `goods_receipt.posted` |
| BOM/MRP and stock valuation reports | Implemented, tested | BOM revisions, MRP, stock valuation report |
| Supplier bills and payments | Implemented, tested | `/supplier-bills`, `/supplier-payments` |
| Purchase requisitions with approval and PO conversion | Implemented, tested | `/purchase-requisitions` |

### 1.9 Production, workforce and machines

| Capability | Status |
|---|---|
| Production routes with ordered stages | Implemented |
| Work orders from routes/orders with planned dates and priorities | Implemented |
| Release/start/complete/cancel work-order lifecycle | Implemented |
| Work-order stages with planned/good/rework/reject/input quantities | Implemented |
| Daily production entries updating stage and work-order totals | Implemented, tested |
| Daily output summary | Implemented |
| Workers, wage type/rate and generated worker codes | Implemented, tested |
| Attendance upsert by worker/date, hours and overtime | Implemented, tested |
| Machine registry, status and generated machine codes | Implemented, tested |
| Machine downtime and breakdown status | Implemented, tested |
| Payroll runs with monthly/daily/hourly/piece-rate wages | Implemented, tested |
| WIP ageing buckets (0–2, 3–7, 8–14, 15+ days) with quantity and cost valuation | Implemented |
| Preventive maintenance schedules, due list and maintenance records | Implemented, tested |
| BOM revisions, release and requirements preview | Implemented, tested |
| MRP gross requirement, availability and shortage calculation | Implemented, tested |
| Stage handoffs with quantity validation and stage status updates | Implemented, tested |
| WIP quantity and ageing by stage | Implemented, tested |
| Work centers and capacity utilisation by date range | Implemented, tested |
| Outsourced operations with partial accepted/rejected returns | Implemented, tested |
| Payroll calculation and WIP cost valuation | Implemented, tested |
| Shift timings (`/settings/shifts`) and shift selection on production entries | Implemented, tested |
| Machine-aware production entries with drawer capture and unit | Implemented, tested |
| Yarn/fabric order specification (GSM, mill, counts, bags, error rate, roll weight, loop length/texture) | Implemented, tested |
| Standardised sales/production units (rolls, kg, pieces) | Implemented |
| Business logo upload used on invoice/challan/statement PDFs and on-screen invoices | Implemented |
| Working hours, holidays and leave management (casual/paid leave types, worker leave approval) | Implemented, tested |
| Tenant integrations: Razorpay, Stripe, PayPal, Google Calendar, iCal, webhook, WhatsApp | Implemented, tested |
| Hosted checkout creation per invoice (Razorpay payment links, Stripe Checkout, PayPal Orders) | Implemented |
| Signed payment webhooks for Razorpay, Stripe and PayPal with attempt reconciliation | Implemented |
| Google Calendar event sync and subscribeable iCal feed | Implemented |
| Per-tenant notification provider credentials resolved at delivery time (webhook/WhatsApp) | Implemented |
| Sewio MCP server at `/api/v1/mcp` with scoped API keys | Implemented, tested |
| Subdomain URL strategy (`www`, `auth`, `admin`, `superadmin`, `order`) with shared session cookie support | Implemented |
| Public marketing landing page | Implemented |
| Per-tenant storefront with theme, copy, sections, minimum order and lead time | Implemented, tested |
| Public storefront catalogue and order submission that creates a draft order and customer | Implemented, tested |
| Storefront live preview and publish controls in Settings | Implemented |
| Storefront media: custom logo, cover image and up to 8 gallery images | Implemented, tested |
| Public storefront media serving restricted to images the storefront references | Implemented, tested |
| Large "Powered by Sewio" storefront footer | Implemented |
| Buyer accounts for the storefront with email/password login and per-tenant sessions | Implemented, tested |
| Buyer order history, order status and line-level order detail | Implemented, tested |
| Buyer profile name/phone editing | Implemented, tested |
| Buyer portal order detail with lines, totals, spec and invoice list | Implemented, tested |
| Storefront product-level images, category and search/sort filters | Implemented, tested |
| Global workspace search (`/api/v1/search`, ⌘K overlay) | Implemented, tested |
| Post-setup adoption checklist with next-best actions in Settings | Implemented |
| Customer PO, delivery address and shipping terms on orders and storefront checkout | Implemented, tested |
| Duplicate customer PO and overlapping order warnings | Implemented, tested |
| Buyer forgot/reset password with hashed single-use tokens | Implemented, tested |
| Retention worker for expired sessions, reset tokens, read notifications and old audit logs | Implemented, tested |
| Product availability and per-product lead time on the storefront | Implemented, tested |
| Storefront deposit percentage and hosted deposit link for signed-in buyers | Implemented, tested (requires provider credentials) |
| Buyer in-app notifications with unread state and order-status feed | Implemented, tested |
| Company buyer accounts with owner/buyer/viewer roles and team invitations | Implemented, tested |
| Buyer transactional email outbox/worker with reset, invite and order-status templates | Implemented, tested (SMTP credentials required) |
| Self-service subscription checkout with coupon pricing, hosted payment and activation | Implemented, tested (provider credentials required) |
| Subscription invoices, renewal invoices, dunning notices and cancel/resume | Implemented, tested |
| Copy previous production day onto a new date | Implemented, tested |
| Worker PIN login, worker sessions and stage assignment | Implemented, tested |
| Buyer team invitations, resend/revoke and roles | Implemented, tested; delivery requires SMTP |
| Support SLA tracking and reporting | Implemented, tested |
| Dispatch transporter and e-way bill details | Implemented, tested; EWB number capture is manual unless GSP auto-generation is configured |
| Buyer saved carts and draft orders | Implemented, tested |
| Buyer portal invoice PDF downloads | Implemented, tested |
| Tenant custom domains and sender identity | Implemented, tested; DNS records and TLS certificates are deployment setup |
| Partner referrals, commissions and settlements | Implemented, tested |
| Machine telemetry and IoT thresholds | Implemented, tested |
| Usage metering and enforcement | Implemented, tested |
| Tenant health scoring, inactivity alerts and funnel | Implemented, tested |
| Tenant subscription invoice PDF and email | Implemented, tested |
| Contractor output and settlement | Implemented, tested |
| Line/order discounts, schemes, freight and rounding | Implemented, tested |
| Sample/development tracking with revisions | Implemented, tested |
| Guided import mapping, preview and rollback | Implemented, tested |
| Multi-unit conversion UI and calculator | Implemented, tested |
| Order approval rules and credit-hold enforcement | Implemented, tested |
| Storefront and portal accessibility fixes/checks | Implemented, verified with `npm run check:storefront-a11y` |
| Production Gantt and drag scheduling | Implemented, tested |
| Storefront languages and currencies | Implemented, tested |
| Worker self-service attendance and payslip summaries | Implemented, tested |
| Skill matrix and training records | Implemented, tested |
| Production bottleneck and at-risk alerts | Implemented, tested |
| Rework cost and root-cause analytics | Implemented, tested |
| Subcontract bill reconciliation and vendor quality | Implemented, tested |
| Legal holds and retention pause controls | Implemented, tested |
| Inspection photo evidence and CAPA | Implemented, tested |
| RFQs and supplier quote comparison | Implemented, tested |
| AQL sampling plans and inspection measurements | Implemented, tested |
| Warehouse bins and directed put-away | Implemented, tested |
| Landed cost and freight allocation | Implemented, tested |
| Configurable purchase approval matrix | Implemented, tested |
| Planned-versus-actual production reporting | Implemented, tested |
| Mobile-optimised admin tables and forms | Implemented, verified with `npm run check:mobile` |
| Customer complaints and return analytics | Implemented, tested |
| Delivery route planning and vehicle allocation | Implemented, tested |
| Dispatch test certificates and compliance documents | Implemented, tested |
| Biometric attendance devices and punch import | Implemented, tested |
| Cycle-count schedules and variance approvals | Implemented, tested |
| Lot expiry alerts and FEFO issue | Implemented, tested |
| Purchase returns and supplier debit notes | Implemented, tested |
| Reorder suggestions and draft PO generation | Implemented, tested |
| Supplier scorecards (OTIF, rejection, price trend) | Implemented, tested |
| Customer advances and application to invoices | Implemented, tested |
| Dunning and payment reminder automation | Implemented, tested (email delivery still needs SMTP) |
| Multi-country tax regimes (GST, VAT, US sales tax, no tax) | Implemented, tested |
| Interface localisation (English, Hindi, Tamil, Gujarati) | Implemented, verified with `npm run check:i18n` |
| Keyboard shortcuts and power-user navigation | Implemented, verified with `npm run check:shortcuts` |
| Consistent page states, error boundary and offline/reconnect banners | Implemented, verified with `npm run check:states` |
| Hardware devices, readings and machine/barcode/weighbridge ingest | Implemented, tested |
| Shopify / WooCommerce order import | Implemented, tested |
| Courier booking, tracking and webhooks (Shiprocket/Delhivery/generic) | Implemented, tested |
| Zoho Books / QuickBooks journal connectors | Implemented, tested with fake provider APIs |
| Two-way Google/Outlook calendar write-back | Implemented, tested |
| Inbound email/WhatsApp/webhook order channels | Implemented, tested |
| Industry route templates for knitting/dyeing/stitching | Implemented, tested |
| Dark mode with system/light/dark toggle and accessibility asset checks | Implemented, verified with `npm run check:a11y` |
| Payment refunds and partial refunds with provider gate | Implemented, tested |
| Feature flags with plan/rollout/tenant overrides | Implemented, tested |
| Profitability drill-down by customer, product line and order | Implemented, tested |
| Monthly sales budgets with actual-vs-budget/target and forecast | Implemented, tested |
| Custom report builder with saved/shared reports | Implemented, tested |
| Multiple invoice templates applied to invoice PDFs | Implemented, tested |
| Period-over-period anomaly detection report | Implemented, tested |
| Warehouse NDJSON exports and scheduled export email delivery | Implemented, tested (email needs SMTP) |
| Multi-currency invoices/receipts with FX rates and realized gain/loss | Implemented, tested |
| Buyer retention cohorts and repeat-rate report | Implemented, tested |
| Cash-flow calendar with daily inflow, outflow and cumulative balance | Implemented, tested |
| Per-user table column preferences and bulk order cancellation | Implemented, tested |
| Tenant webhook subscriptions with signed delivery, retries and logs | Implemented, tested |
| Automatic receipt creation and invoice allocation from payment webhooks | Implemented, tested |
| TDS/TCS rules, invoice TCS, supplier-bill TDS and register | Implemented, tested |
| Accounting ledger CSV and Tally XML export | Implemented, tested |
| Bank statement import and reconciliation with receipts/expenses | Implemented, tested |
| Barcode lookup, Code128 label PDFs and scan-to-issue stock | Implemented, tested |
| Payroll advances, loans, bonus, deductions, arrears and recovery with net recalculation | Implemented, tested |
| Payslip PDFs and employee payroll statements | Implemented, tested |
| Security alert rules/events, platform SIEM export and signed alert webhook | Implemented, tested |
| Installable PWA with service worker, offline shell and install prompt | Implemented, verified with `npm run check:pwa` |
| E-invoice/e-way bill provider callback tracking, retry and cancel | Implemented, tested (GSP credentials required for live IRN/EWB) |
| Plan-level GST on subscription checkouts and renewal invoices with CGST/SGST/IGST split | Implemented, tested |
| Guided opening balances for stock, receivables and payables | Implemented, tested |
| Master-data quality dashboard with ten checks | Implemented, tested |
| In-app help topics, role-based onboarding guides and completion tracking | Implemented, tested |
| Optional one-click sample customer and order | Implemented, tested |
| GSTR-3B working summary with ITC offset and CSV export | Implemented, tested |
| Buyer portal change/cancel requests with staff approve/reject | Implemented, tested |
| One-click buyer reorder into a new confirmed order | Implemented, tested |
| Sales targets, rep/territory attribution and commission reporting | Implemented, tested |
| Order status board with list/board toggle and saved views | Implemented, tested |
| Shipment tracking events, proof of delivery and packing-list PDF | Implemented, tested |
| Buyer portal shipment tracking timeline | Implemented, tested |
| Per-order buyer-supplier messaging in the portal and staff order detail | Implemented, tested |
| Customer addresses and contacts management | Implemented, tested |
| Customer communication log with follow-ups | Implemented, tested |
| Order confirmation PDF and buyer email queue | Implemented, tested (email delivery needs SMTP) |
| Multi-row production quick grid and transactional bulk endpoint (1–50 rows) | Implemented, tested |
| Worker offline entry queue with reconnect flush | Implemented (client-side queue) |
| Worker floor portal at `/worker` with assigned/open stages and production entry | Implemented, tested |
| Automatic subscription charging with backoff retry, attempt history, manual retry and webhook settlement | Implemented, tested (provider credentials required) |
| Public status page with component health, active/past incidents and audited updates | Implemented, tested |
| Platform incident console for publishing incidents and status updates | Implemented, tested |
| DPA template, versioned acceptance and platform review | Implemented, tested (legal sign-off is an operator task) |
| Subprocessor disclosure endpoint and documentation | Implemented, tested |
| DSAR export / anonymise / delete workflow for customers, buyers, workers and staff | Implemented, tested |
| Trust-centre status with honest SOC 2 `not_certified` state | Implemented, tested |
| Broader audit coverage: buyer sign-in, staff exports, GSTR-1 export, DPA and DSAR events | Implemented, tested |
| Support tickets with requester/support threads, priorities, statuses and assignees | Implemented, tested |
| Platform-wide support queue for Sewio staff | Implemented, tested |
| Time-boxed, audited platform-admin impersonation with session marker | Implemented, tested |
| GST tax split (CGST/SGST vs IGST) on invoices | Implemented, tested |
| GSTR-1 JSON/CSV export with B2B, B2C(S) and HSN sections | Implemented, tested |
| GST period closing with totals snapshot | Implemented, tested |
| E-invoice / e-way bill payload preview and submission queue | Implemented with provider credential gate; real IRN/EWB needs a GSP integration |
| Orders placed while signed in are linked to the buyer's customer record | Implemented, tested |
| Central buyer portal at `order-sewio.<domain>/` with one sign-in across suppliers | Implemented, tested |
| Combined cross-supplier order history with per-supplier cards and counts | Implemented, tested |
| Public supplier directory removed; no "browse suppliers" entry points | Implemented |

### 1.10 Quality, returns, notifications and reports

| Capability | Status |
|---|---|
| QC templates with checklist items | Implemented |
| QC inspections with pass/fail/hold and quantities | Implemented, tested |
| Defects with severity/disposition | Implemented, tested |
| Rework order lifecycle | Implemented, tested |
| Production, material consumption, procurement, QC, dispatch, profitability and labour reports | Implemented, tested |
| Order register, stock ledger, shortage, machine utilisation, expenses and tax reports | Implemented, tested |
| Customer returns with receive/inspect/approve/post | Implemented, tested |
| Outbox-driven in-app notification worker | Implemented, tested |
| Owner/manager recipient resolution and dedupe | Implemented |
| Notification rules and user channel preferences | Implemented, tested |
| Notification inbox, read/unread | Implemented |
| Sales and stock valuation reports | Implemented |
| Audit log API/UI | Implemented |
| Email/SMS/WhatsApp delivery adapters | Implemented; live delivery needs provider credentials |

### 1.11 Files, imports, documents and security

| Capability | Status |
|---|---|
| Private attachment upload/list/download/delete with tenant scoping | Implemented, tested |
| Attachment size/type limits and checksum metadata | Implemented |
| Customer, supplier, product, material and opening-stock CSV/XLSX imports | Implemented, tested |
| Order, invoice and goods-receipt transactional imports | Implemented, tested (orders/invoices) |
| CSV and XLSX export jobs for customers, orders, invoices and stock ledger | Implemented, tested |
| Scheduled daily/weekly/monthly exports with in-app notifications | Implemented, tested |
| Invoice PDF generation | Implemented, tested |
| Quotation PDF generation | Implemented, tested |
| Delivery challan PDF generation | Implemented, tested |
| Password reset tokens, session revocation and login with new password | Implemented, tested |
| Email verification tokens and verified-email state | Implemented, tested |
| TOTP MFA setup/enable/disable and MFA-required login | Implemented, tested |
| Platform-admin tenant list and lifecycle status control | Implemented, tested |
| Distributed Redis rate limiting with local fallback | Implemented, tested |
| GitHub Actions CI (format, tidy, vet, race tests, drift, web, Docker) | Implemented |
| Attachments on every core entity (contextual panels + Documents page) | Implemented |
| Malware scanner command hook | Implemented, tested |
| Email (SMTP) and SMS/WhatsApp webhook notification adapters | Implemented, tested with fake providers |
| Notification delivery retries, idempotency and delivery status API | Implemented, tested |
| Payroll statutory export (PF/ESI/PT/net pay CSV) | Implemented, tested |
| Niche reports and statutory payroll export | Implemented, tested |
| Email/SMS/WhatsApp live provider credentials | Blocked: needs SMTP/webhook credentials |
| PostgreSQL RLS policies on all tenant-owned tables | Implemented, tested (requires non-owner API role in production) |
| CSRF double-submit protection for cookie mutations | Implemented, tested |
| Production security headers (HSTS, CSP, frame denial, Permissions-Policy, COOP/CORP, no-store API cache) | Implemented |
| Tenant integration credentials and staff TOTP secrets encrypted at rest with AES-256-GCM | Implemented, tested |
| Per-email login throttling alongside per-IP limiting (staff, buyer and portal) | Implemented |
| Raster-only inline images; SVG/active formats forced to download | Implemented |
| Buyer account deletion with session revocation and order retention | Implemented, tested |
| PII inventory and SOC 2 control mapping | Documented in `docs/SECURITY_COMPLIANCE.md` |
| Prometheus metrics endpoint and W3C trace propagation | Implemented, tested |
| OpenAPI drift test and `make openapi-check` | Implemented, tested |
| CI workflow running drift/security checks | Implemented | `.github/workflows/ci.yml` |

### 1.12 Platform services

| Capability | Status |
|---|---|
| Audit log on auth and mutations | Implemented (`audit_logs`) |
| Transactional outbox table and event writes | Implemented, tested (`outbox_events`, notification worker) |
| Document numbering sequences | Implemented |
| Structured logs, correlation IDs, health checks | Implemented |
| Rate limiting | Implemented: Redis limiter with in-process fallback, tested |
| Background workers, notifications, PDF, imports | Implemented, tested | notification, delivery and scheduler workers; PDF, import/export endpoints |
| PostgreSQL RLS | Implemented | RLS migration; production must use a non-owner role |
| OpenAPI contract file | Implemented, tested | `docs/openapi.yaml`, `TestOpenAPIDrift` |
| Object storage/files | Implemented | attachment upload/download, optional malware scan hook |

### 1.13 Web application

| Capability | Status |
|---|---|
| Email/password sign-in and registration | Implemented |
| “Continue with Google” entry point | Implemented |
| Google callback landing and session bootstrap | Implemented |
| Responsive app shell (navy/blue-grey direction) | Implemented |
| Overview KPIs, setup checklist | Implemented (KPI placeholders for modules not built) |
| Business profile and location settings | Implemented |
| Customer directory, search and quick-create | Implemented |
| Sales orders, reschedule, partial deliveries | Implemented |
| Calendar month and agenda views with rescheduling | Implemented |
| Invoice creation, issue, print view and payments | Implemented |
| Quotations page with conversion to order | Implemented |
| Expense and receivables ageing tabs | Implemented |
| Inventory products/materials/stock/movements/counts | Implemented |
| Procurement suppliers/purchase orders/goods receipts | Implemented |
| Production, workforce, machines and quality pages | Implemented |
| Notification inbox and preferences | Implemented |
| Reports and audit pages | Implemented |
| Subscription plan and invitation settings | Implemented |
| Attachments panels on orders/invoices | Implemented |
| CSV import/export and security/MFA settings | Implemented |
| Platform-admin console | Implemented (visible only to platform admins) |
| Dedicated super-admin login at `/admin` with platform-admin verification | Implemented |
| Company-scoped URLs `/&lt;company-slug&gt;` with tenant resolution and auto-selection | Implemented |
| Super admin analytics: tenants, users, locations, orders, GMV, MRR/ARR, 30-day growth and churn, 12-month series, top companies | Implemented, tested |
| Plan management: create/edit price, billing interval, trial, user/location limits and enforcement | Implemented |
| Discounts, offers and coupon codes: percent/fixed, plan targeting, validity windows, redemption caps, activate/deactivate, public validation endpoint | Implemented, tested |

## 2. Verification commands and latest results

```bash
cd server
TEST_DATABASE_URL='postgres://localhost:5432/stitchos_test?sslmode=disable' go test ./...
# ok github.com/sewio/sewio/internal/auth
# ok github.com/sewio/sewio/internal/httpapi

cd web
npm run build
# tsc -b && vite build → success
```

Latest verified results at the time of writing:

- `go vet ./...` clean; `gofmt` clean.
- `go test -race ./...` all packages pass (auth, money, and PostgreSQL HTTP integration tests for auth, onboarding, CRM, orders, quotations, calendar, deliveries, billing, expenses and receivables).
- Foundation API verification: **33/33 checks** passed against a fresh database.
- Sales/calendar/billing API verification: **31/31 checks** passed against a fresh database (order totals, reschedule, over-delivery, partial/full delivery, invoice from order, duplicate invoice rejection, round-off, partial/full receipts, over-allocation rejection, cross-tenant isolation).
- Quotation/expense/ageing integration tests pass (send/accept/convert, idempotent conversion, expense approve/post, ageing buckets, tenant isolation).
- Catalogue/inventory/procurement integration test passes (products, materials, warehouse setup, receipt/issue/transfer/adjustment, reservations, stock counts, low stock, purchase order lifecycle, goods receipt posting and supplier bill payment).
- Production/workforce/machine/quality integration tests pass (routes, work orders, entries, stage handoffs, WIP ageing, capacity, outsourced returns, attendance, payroll, downtime, maintenance, inspections, defects, rework and returns).
- Report catalogue test, payroll calculation test and scheduled export delivery test pass.
- Goods-receipt import test, external delivery retry/idempotency test, webhook adapter test and payroll statutory export test pass.
- `TestPlanEntitlementEnforcement`, `TestPlatformPlanAndEntitlementAdministration`, `TestPlatformAdminTenantLifecycle`, `TestSubscriptionLifecycleWorker` and `TestProductionDefaultRouteAndRouteLifecycle` pass.
- `TestSupplierDuplicateDetectionAndHistory`, `TestOrderRevisionAndTimeline` and `TestProductVariantMatrix` pass.
- Notification worker and subscription/invitation integration tests pass.
- RLS policy test (non-owner role sees only the tenant in `app.tenant_id`) passes.
- CSRF tests pass for cookie rejection/acceptance and Bearer exemption.
- Metrics/trace test and OpenAPI drift test pass.
- Redis limiter tests pass, including distributed rejection across instances, window reset and fallback on Redis failure.
- CI workflow validated (YAML) and `make ci` target added.
- Attachment/import/export integration tests pass (multipart upload/download/delete, CSV and XLSX validation/import, supplier/product/material/opening-stock and order/invoice imports, CSV/XLSX export).
- PDF generation tests pass for invoices, quotations and delivery challans.
- Password reset, email verification, MFA and platform-admin lifecycle tests pass.
- `npm run build` production build succeeds.
- Manual smoke flow: register → onboarding profile → activate → create location → create customer → create order → calendar → reschedule → partial/full delivery → invoice from order → issue → partial/full receipt → print view → logout.
- Browser walkthrough: order creation/detail, calendar month and agenda views, invoice creation/issue/print and receipt allocation completed without console errors.
- Google SSO smoke flow is covered end-to-end by integration tests using a fake Google token endpoint and verifier; live Google credentials are not committed.

## 3. Key implementation decisions

1. **Server-side opaque sessions instead of JWTs.** Matches the SAD session model, supports immediate revocation and active-tenant switching, and returns the token to API clients as well as setting an HttpOnly cookie.
2. **Google uses OIDC + PKCE, not the deprecated implicit flow.** State is hashed, single-use and stored in PostgreSQL so multiple API instances can serve the callback. ID tokens are verified against Google's JWKS with issuer/audience/expiry checks and verified-email enforcement.
3. **Roles are copied per tenant.** This preserves tenant-level customisation later while keeping seeded system roles consistent. Internal-only permissions are enforced on the server, not just hidden in the UI.
4. **Ledger/outbox groundwork before modules.** Customer creation and onboarding already emit outbox events, so notifications and workers can be added without rewriting business flows.
5. **Customer writes use explicit transactions and version checks.** This establishes the concurrency pattern for later order/invoice/stock work.

## 4. Known gaps and next steps

### Immediate hardening (before Release A acceptance)

- Add email delivery and verification tokens; stop marking accounts verified implicitly at signup. Add password reset.
- Add invitation create/accept/revoke endpoints and invitation emails.
- Add plan/subscription/entitlement tables and middleware; enforce limits server-side.
- Move rate limiting to Redis/edge and add CSRF token validation for cookie-authenticated unsafe requests.
- Use a dedicated non-owner PostgreSQL role in production so RLS policies apply to the API (owner bypasses RLS).
- Wire `make openapi-check` and the test suite into CI.
- Tune Redis rate limits per endpoint/tenant and move edge abuse controls into the proxy/WAF.
- Add outbox retry/dead-letter handling and alerting.
- Add refresh-token rotation to native clients and session listing/revocation UI.

### Release B (sales and billing foundation)

Implemented: quotations and order conversion, sales orders with received/promised dates, calendar projections, invoices with tax/round-off/amount-in-words, receipts and allocations, expenses and receivables ageing. Remaining: configurable invoice templates/PDF rendering, credit/debit notes, delivery challans and richer receivable reports.

### Release C (inventory and procurement)

Implemented: UOM, product/material master, append-only ledger, balances, reservations, issues/transfers/adjustments, stock counts, suppliers, purchase orders and goods receipt posting. Remaining: BOM/MRP, purchase requisitions, supplier bills/payments, valuation reports and low-stock notifications.

### Release D (production)

BOM versions, routing/stages, work orders, daily production entry grid with idempotent posting, WIP and MRP.

### Releases E–F

Workforce, machines/maintenance, QC/rework, dispatch/returns, advanced analytics, subscription self-service, forecasting and integrations.

## 5. Traceability

| Requirement group | Status |
|---|---|
| FR-AUTH-001/002 | Implemented (SSO, sessions, recovery and TOTP MFA) |
| FR-TEN-001/002 | Implemented for tenant creation and isolation |
| FR-TEN-003/004 | Implemented and tested: plan CRUD, seat/location limits with block/warn/overage enforcement, downgrade guards, scheduled trial expiry/grace suspension, tenant detail with usage/owner/subscription events/audit history |
| FR-ONB-001/002/004/009 | Implemented |
| FR-ONB-003/005–008 | Implemented and tested: business model, default route + route lifecycle, imports, invoice config, invitations |
| FR-CUS-001/002/003/004 | Implemented (core fields, quick-create, duplicate warnings) |
| FR-SUP-001/002/003 | Implemented and tested: supplier CRUD, history summary (purchases, receipts, bills, payments, prices, lead time), duplicate warnings |
| FR-PRO-003 | Implemented: generic attachments and order specification snapshots preserved through revisions |
| FR-CUS-005 | Implemented (merge, archive, statements, pricing) |
| FR-ORD-001/002/003/006 | Implemented (creation, totals, status, partial fulfilment via deliveries) |
| FR-ORD-004/005 | Implemented and tested: revision snapshots with reason, recalculated totals, impact flags, revision history and order timeline |
| FR-CAL-001–006 | Implemented (month/agenda views, received/promised/delivery events, reschedule, overdue) |
| FR-BIL-001/002/003/004 | Implemented core (order/manual invoices, template print, tax, round-off, statuses) |
| FR-QUO-001 | Implemented (create, send, accept/reject, convert) |
| FR-PRO-001/002 | Implemented and tested: product catalogue plus variant matrix API/UI with duplicate-combination rejection |
| FR-MAT-001 | Implemented |
| FR-INV-001/002/003/004/005/006/007 | Implemented core ledger, balances, adjustments, reservations, issue/return, counts and lots |
| FR-PO-001/003/004 | Implemented purchase orders, requisitions, approvals, goods receipts and supplier bills |
| FR-FIN-001 | Implemented (expenses, approval, posting) |
| FR-FIN-002 | Implemented (receivables ageing) |
| FR-PAY-001/002/003 | Implemented (receipts, allocations, over-allocation protection, outbox event) |
| FR-DSP-001–003 | Implemented (delivery planning, dispatch, delivery confirmation, challan PDF) |
| FR-WO-001/003/004/005 | Implemented core (routes, work orders, stages, production entries, daily totals) |
| FR-BOM-001 / FR-MRP-001 | Implemented (BOM revisions, release, gross/available/shortage requirements) |
| FR-WRK-001/003 | Implemented (worker registry, attendance, payroll runs and statutory export) |
| FR-MCH-001/003/004 | Implemented (registry, downtime, maintenance) |
| FR-QC-001/002/003 | Implemented core (templates, inspections, defects, rework) |
| FR-DSP-004 | Implemented (customer returns) |
| FR-NOT-001/002/004/005 | Implemented; live email/SMS/WhatsApp delivery needs provider credentials |
| FR-REP-001/002 | Implemented (sales, stock, receivables, production, procurement, quality, dispatch, labour, profitability, tax and operational reports) |
| FR-IMP-* / FR-EXP-* / FR-FILE-* | Implemented (CSV/XLSX imports and exports, scheduled exports, attachments) |
| US-IAM-001/002 | Implemented (RBAC enforcement, role/member administration API and UI) |
| AT-01/AT-03/AT-13/AT-14 | Implemented and covered by integration tests |
