# Sewio product gap analysis

**Owner:** Product  
**Status:** Review for prioritisation  
**Last updated:** 1 December 2026  
**Scope reviewed:** repository code, `docs/PRD.md`, `docs/FRD.md`, `docs/UI_UX_SPECIFICATION.md`, `docs/IMPLEMENTATION_STATUS.md`, OpenAPI, live admin, storefront and buyer portal flows.

---

## 1. Executive summary

Sewio already has an unusually deep operational core for a young product: multi-tenant onboarding, CRM, quotations, orders, delivery, production, BOM/MRP, inventory, procurement, workforce, machines, quality, billing, reports, a public storefront, buyer accounts, a central order portal, integrations and a platform-admin console. The hard manufacturing workflows are not the gap.

The gaps are in the **commercial loop around the software**, the **buyer's self-service experience**, **shop-floor adoption**, **Indian statutory compliance**, and the **trust/support operations** needed to sell to businesses rather than demo to them.

In one line: **Sewio can run a garment unit's operations, but it cannot yet reliably sell itself, onboard a real team without hand-holding, let a buyer complete a modern digital purchase, or satisfy an auditor or enterprise buyer.**

The ten highest-leverage gaps are:

1. Self-service subscription checkout, renewal, cancellation and SaaS invoices.
2. Storefront commerce basics: product media, categories/search, stock, delivery address, online payment/deposit.
3. Buyer portal depth: order detail, invoices/payments, documents, notifications and password reset.
4. India tax compliance: GSTR-1 export, e-invoice/IRN, e-way bill.
5. Shop-floor adoption: worker login, assigned-work view, bulk/copy production entry, offline tolerance.
6. Reliable outbound communication: branded email/WhatsApp templates, delivery logs, inbound replies.
7. Guided migration and post-setup adoption (mapping, validation, rollback, checklist).
8. Admin efficiency: global search, saved views, bulk actions, mobile-friendly tables.
9. Support operations: tenant health, safe impersonation, support tickets, status page.
10. Trust operations: retention automation, DSAR/export/delete, broader audit coverage, DPAs.

---

## 2. Method and assumptions

This review is based on what is in the repository today, not on the wider PRD wish list. Where a capability exists in the schema but not in the UI or workflow, it is treated as missing for the user.

Working assumptions:

- Primary market is Indian garment and textile SMBs, roughly 10–200 staff, one to three units.
- The buyer is a business, not a consumer: purchase orders, approvals, GST and delivery terms matter.
- Owners buy outcomes (fewer missed orders, less leakage, faster cash), not modules.
- The product is sold direct for now; partner/reseller distribution is a later decision.
- Field connectivity can be poor; phones and tablets are often shared.

---

## 3. Stakeholders and what they actually need

| Stakeholder | Primary job | What works today | What is still missing |
|---|---|---|---|
| **Owner / MD** | Know the order book, cash and risk without asking five people | Dashboard KPIs, insight tiles, order and receivable views | Mobile owner view, exception digest, cash-flow forecast, multi-unit consolidated view, approvals for discounts/credit |
| **Merchandiser / sales** | Convert enquiries, protect delivery promises, keep buyers informed | Quotations, orders, rescheduling, customer pricing, GST switch | Discounts, order approvals, customer contacts/addresses, communication history, sample tracking, order confirmation to buyer |
| **Production manager** | Plan capacity, hit dates, see bottlenecks early | Routes, work orders, stage hand-offs, WIP, capacity, outsourcing | Gantt/planning board, bottleneck alerts, planned-vs-actual views, bulk entry, realistic rework cost |
| **Supervisor / operator** | Record output quickly, know what to make next | Production entry with machine, shift, quantities | Worker login, assigned-work list, scan/label flow, offline mode, bulk/copy entry |
| **Storekeeper** | Know stock, issue correctly, avoid shortages | Ledger, lots, reservations, transfers, counts, low-stock | Barcode/QR, bin locations, expiry alerts, multi-UoM, reorder automation, scan-based issue |
| **Purchaser** | Buy at the right price, on time, without maverick spend | Requisitions, POs, receipts, supplier bills/payments | RFQ comparison, configurable approval matrix, purchase returns/debit notes, landed cost, supplier scorecards |
| **Accountant** | Bill correctly, collect faster, stay compliant | GST invoices, receipts, credit notes, ageing, payment links | GSTR-1/3B, e-invoice, e-way bill, TDS/TCS, bank reconciliation, gateway auto-reconciliation, accounting export |
| **QC inspector** | Catch defects, route rework, prove quality | Templates, inspections, defects, rework, returns | AQL plans, inspection media/measurements, CAPA, certificates, complaint tracking |
| **Buyer** | Order easily, know status, get documents | Branded storefront, account, previous orders, central portal | Product images/search, online payment, delivery address/PO, order detail, invoices, notifications, password reset |
| **Worker** | See work, attendance and pay | Worker registry and payroll inside admin | Self-service attendance, assigned work, payslip, advances/deductions |
| **Platform admin / provider** | Sell, onboard, support, retain tenants | Plans, entitlements, coupons, metrics, tenant lifecycle | Checkout, dunning, support tickets, tenant health, safe impersonation, subscription invoices |
| **Auditor / enterprise buyer** | Evidence that data and access are controlled | Tenant isolation, RBAC, MFA, audit log, security headers | SOC 2 report, DPAs, retention automation, DSAR workflow, broader audit coverage, status page |

---

## 4. Journey gaps

| Journey stage | Today | Gap |
|---|---|---|
| **Discover and buy Sewio** | Marketing site, trial via signup, plans shown | No self-service checkout, payment, invoice or upgrade/downgrade; coupons exist but cannot be redeemed |
| **Sign up and onboard** | Five-step wizard, imports, invitations | No guided column mapping or rollback; no post-setup adoption checklist; no in-app help |
| **Set up catalogue and pricing** | Products, variants, BOM, customer prices | No product images, no price lists/history UI, no costing defaults |
| **Quote and confirm an order** | Quotation → order, revisions, timeline | No discounts, advance, credit check, approval, customer PO reference, confirmation document |
| **Plan and produce** | Routes, work orders, stages, entries, capacity | No visual plan, no worker app, no bulk entry, no bottleneck warnings |
| **Buy and store material** | Requisitions, POs, receipts, ledger, counts | No RFQ, barcode, bin UI, expiry, reorder automation, purchase returns |
| **Quality and dispatch** | Inspections, rework, challans, returns | No AQL, packing list, e-way bill, transporter/POD, certificates |
| **Invoice and collect** | GST invoice, receipts, credit notes, links | No GSTR-1/e-invoice, bank reconciliation, dunning, automatic gateway receipt |
| **Buyer reorders** | Storefront + portal login, order history | No product imagery/search, online payment, order detail, documents, notifications |
| **Renew and expand** | Plan limits and admin controls | No self-service renewal, seat changes, subscription invoices, cancellation |
| **Get support** | In-app notification centre | No help centre, tickets, chat, tenant health, safe impersonation |

---

## 5. Gap register

Priority: **P0** = blocks paid adoption or creates material risk; **P1** = needed to win/retain the segment; **P2** = differentiator or later expansion.

### 5.1 Commercial SaaS loop (provider stakeholder)

| ID | Gap | Who feels it | Why it matters | Current state |
|---|---|---|---|---|
| G-01 (implemented) | Self-service checkout, renewal, cancellation and plan changes | Provider, owner | Cannot monetise at scale; every sale is manual | Hosted checkout, zero-value activation, renewal, cancel/resume and plan changes; live payment requires provider credentials |
| G-02 (implemented) | SaaS subscription invoices and GST on plans | Provider, accountant | Buyers need a compliant invoice; provider needs recognised revenue | Plan GST rate and HSN/SAC, taxed checkouts and renewal invoices with CGST/SGST vs IGST split, place of supply and tax columns on subscription invoices |
| G-03 (implemented) | Dunning, grace-period messaging and payment retry | Provider | Silent churn and manual follow-up | Renewal creates an invoice and an automatic charge attempt; retries at 1/3/7 days, dunning notifications, manual retry and webhook settlement reset the subscription |
| G-04 (implemented) | Coupon redemption and price application | Provider, buyer | Coupons are decorative without checkout | Coupons are priced, applied, redeemed and listed with checkout |
| G-05 (implemented) | Usage metering beyond users/locations (storage, records, orders, messages) | Provider | Pricing cannot follow value | Metered records, monthly orders, monthly messages and attachment storage, plan limits with block enforcement at create/upload points, live usage API, periodic counter/event snapshots, usage UI and seeded plan limits |
| G-06 | Tenant health scoring, inactivity alerts and onboarding funnel | Provider, CS | Cannot see which trials will convert | Metrics are aggregate |
| G-07 (implemented) | Support tickets, in-app messaging and status page | Provider, tenant | Support runs on email/WhatsApp; no SLA evidence | Threaded tickets with requester/support replies, priorities, statuses, assignees, platform queue, priority-based SLA policies, first-response/resolution due times, breach/at-risk tracking, tenant and platform SLA summaries, status-page links and SLA UI |
| G-08 (implemented) | Time-bound, consented, audited tenant impersonation | Provider, auditor | Support cannot safely reproduce issues | Platform-admin sessions with 5–60 minute expiry, required reason, visible banner, wildcard tenant scope, start/end audit rows and an impersonation audit log |
| G-09 | Reseller/partner and affiliate support | Provider | Limits distribution | Not present |
| G-10 | Tenant custom domain and sender identity | Provider, owner | `order-sewio.<domain>` only; email comes from shared sender | Subdomains only |

### 5.2 Onboarding and adoption

| ID | Gap | Who feels it | Why it matters | Current state |
|---|---|---|---|---|
| G-11 (implemented) | Guided import mapping, preview, validation report and rollback | Owner, accountant, storekeeper | Real data is messy; failed imports kill confidence | File preview with automatic column suggestions and editable mapping, stored mapping per job, per-row validation report, rollback of created entities with stock and PO reversal, partial-rollback reporting and audit trail |
| G-12 | Post-setup adoption checklist and next-best-action | Owner, admin | After the wizard, teams stall | Overview checklist was removed; wizard only |
| G-13 (implemented) | In-app help, tours, sample data and contextual docs | All users | SMB users do not read manuals | Help drawer with contextual topics and steps, completion tracking, optional one-click sample customer/order, and role-aware guide |
| G-14 (implemented) | Role-based onboarding (supervisor vs accountant vs storekeeper) | Team | One wizard cannot teach every role | Seeded guides for owner, manager, accountant, storekeeper, production, sales and worker with page actions and progress |
| G-15 (implemented) | Opening balances for stock, receivables and payables in one guided flow | Accountant | Migration without opening balances is incomplete | Draft opening balance with stock/receivable/payable lines, totals, posting, opening stock transaction and balance update |
| G-16 (implemented) | Data quality dashboard (missing GSTIN, units, routes, prices) | Owner | Bad master data surfaces later as errors | Reports → Data quality with ten checks, counts, samples and severity; covers customer/supplier GSTIN, contacts, product units/prices, material units/cost, invoice HSN, empty routes and orders without delivery addresses |

### 5.3 Sales, CRM and merchandising

| ID | Gap | Who feels it | Why it matters | Current state |
|---|---|---|---|---|
| G-17 (implemented) | Line/order discounts, schemes, freight and rounding controls | Merchandiser, accountant | Real quotes rarely use list price | Per-line discounts, order-level discounts, reusable percent/fixed schemes with minimum subtotals, freight charges, configurable none/nearest/up/down rounding, proportional tax adjustment, scheme management UI and audit trail |
| G-18 (implemented) | Order approval and credit-hold rules | Owner, accountant | Unapproved discounts and over-credit orders leak margin | Amount-band order approval rules, automatic pending status, customer credit-limit exposure checks, approval/rejection workflow with notes, credit-hold release, settings UI and audit trail |
| G-19 (implemented) | Customer contacts and multiple addresses UI | Merchandiser | Schema exists but users cannot manage them | Address and contact CRUD in the customer drawer; defaults per address type and a primary contact |
| G-20 (implemented) | Customer communication log (email/WhatsApp/call) and follow-ups | Merchandiser | Context lives in personal phones | Log calls, email, WhatsApp, meetings and notes with direction, occurred date and follow-up date; complete follow-ups from the timeline |
| G-21 (implemented) | Sample/development tracking (request → approval → revision) | Merchandiser | Marketing mentions sampling; no module | Sample requests with numbering, customer and due dates, revision history, submit/approve/reject workflow, rejection feedback, resubmission revisions, filtered list and audit trail |
| G-22 | Duplicate/overlapping order warning | Merchandiser | Prevents double booking and duplicate dispatch | Not present |
| G-23 | Customer PO number, shipping terms and delivery address on order | Merchandiser, buyer | Needed for B2B execution | Notes only |
| G-24 (implemented) | Order confirmation PDF/email and branded documents | Merchandiser, buyer | Buyers expect a confirmation, not a dashboard login | Branded order confirmation PDF, queued buyer email, sent timestamp and communication log entry; template designer remains G-85 |
| G-25 (implemented) | Kanban/board order view and saved views | Merchandiser | List view does not show workload | Status board grouped by order stage, list/board toggle, private or shared saved views with filters |
| G-41 (implemented) | Storefront and buyer-portal accessibility audit/fixes with automated checks | `Storefront.tsx`, `Portal.tsx`, `styles.css`, `scripts/check-storefront-a11y.mjs` |
| G-18 (implemented) | Order approval and credit-hold enforcement | `0109_order_approval_credit.sql`, `order_approval_handlers.go`, Orders approval UI |
| G-54 (implemented) | Multi-unit conversions with direct/inverse/chained conversion API and UI | `unit_conversion_handlers.go`, `UnitConversionsSettings.tsx` |
| G-11 (implemented) | Guided import preview, mapping, validation report and rollback | `0110_import_mapping_rollback.sql`, `import_guided_handlers.go`, Settings data import UI |
| G-21 (implemented) | Sample and development tracking with request, approval and revision workflow | `0111_samples.sql`, `sample_handlers.go`, Production → Samples |
| G-17 (implemented) | Line/order discounts, schemes, freight and configurable rounding on orders and invoices | `0112_discounts_freight_rounding.sql`, `pricing.go`, `discount_scheme_handlers.go`, order/invoice forms and settings UI |
| G-66 (implemented) | Contractor teams, output approval and settlement | `0113_contractors.sql`, `contractor_handlers.go`, Workforce → Contractors |
| G-86 (implemented) | Tenant subscription invoice detail, PDF, email delivery and tax breakdown | `0114_subscription_invoice_delivery.sql`, `subscription_invoice_handlers.go`, Settings → Subscription |
| G-06 (implemented) | Tenant health scoring, inactivity alerts and onboarding funnel | `0115_tenant_health.sql`, `tenant_health_handlers.go`, `scheduler/tenant_health.go`, Platform → Health |
| G-05 (implemented) | Usage metering for records, orders, messages and storage with enforcement | `0116_usage_metering.sql`, `internal/metering`, `usage_handlers.go`, `UsageMetering.tsx` |
| G-49 (implemented) | Machine telemetry ingest, rollups, thresholds and alerts | `0117_machine_telemetry.sql`, `machine_telemetry_handlers.go`, `scheduler/machine_telemetry.go`, Machines → Telemetry |
| G-09 (implemented) | Reseller/affiliate referrals, commission accrual and settlements | `0118_partners.sql`, `internal/partners`, `partner_handlers.go`, Platform → Partners |
| G-10 (implemented) | Tenant custom domains, DNS verification, sender identity and buyer-email From selection | `0119_tenant_domains.sql`, `domain_handlers.go`, `TenantDomainSettings.tsx`, `notify/buyer_email.go` |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric attendance devices, punch ingest and CSV import | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-61 (implemented) | Cycle-count schedules and variance approval workflow | `0092_cycle_counts.sql`, `cycle_count_handlers.go`, `inventory_handlers.go`, Inventory counts UI |
| G-53 (implemented) | Lot expiry alerts, scheduled notifications and FEFO issue | `0091_lot_expiry.sql`, `lot_handlers.go`, `scheduler/expiry.go`, `LotExpiry.tsx` |
| G-58 (implemented) | Purchase returns with stock movement, supplier debit notes and bill application | `0090_purchase_returns.sql`, `purchase_return_handlers.go`, `PurchaseReturns.tsx` |
| G-55 (implemented) | Reorder suggestions with preferred suppliers and draft PO generation | `0089_reorder_automation.sql`, `reorder_handlers.go`, `ReorderSuggestions.tsx` |
| G-60 (implemented) | Supplier scorecards with OTIF, rejection, lead time and price trend | `supplier_scorecard_handlers.go`, `Reports.tsx` |
| G-82 (implemented) | Customer advance receipts and application to open invoices | `0088_customer_advances.sql`, `advance_handlers.go`, `CustomerAdvances.tsx` |
| G-81 (implemented) | Dunning rules, scheduled/manual reminder runs, email queue, in-app notifications and log | `0087_dunning.sql`, `internal/dunning/processor.go`, `scheduler/dunning.go`, `dunning_handlers.go`, `DunningSettings.tsx` |
| G-118 (implemented) | Multi-country tax regimes with invoice snapshots, VAT summary and tax profile settings | `0086_tax_regimes.sql`, `tax_regime_handlers.go`, `billing_handlers.go`, `TaxRegimeSettings.tsx` |
| G-119 (implemented) | en/hi/ta/gu interface localisation with persisted tenant locale and language picker | `i18n.tsx`, `LanguageSettings.tsx`, `tenant_config_handlers.go`, `scripts/check-i18n.mjs` |
| G-99 (implemented) | Global keyboard shortcuts with navigation, search, new-order, sidebar toggle and help dialog | `shortcuts.ts`, `ShortcutHelp.tsx`, `Workspace.tsx`, `scripts/check-shortcuts.mjs` |
| G-100 (implemented) | Shared loading/error/empty states, error boundary and offline/reconnect banners | `PageState.tsx`, `ErrorBoundary.tsx`, `PWA.tsx`, `scripts/check-page-states.mjs` |
| G-103 (implemented) | Hardware device registry, token ingest, barcode resolution, weighbridge readings and machine status capture | `0085_hardware_devices.sql`, `hardware_handlers.go`, `HardwareSettings.tsx` |
| G-104 (implemented) | Shopify / WooCommerce order import with dedupe and run history | `0084_commerce_integrations.sql`, `commerce_handlers.go`, `integrations/commerce.go`, `CommerceSettings.tsx` |
| G-102 (implemented) | Courier booking, tracking pulls and inbound tracking webhooks for Shiprocket/Delhivery/generic | `0083_courier_tracking.sql`, `courier_handlers.go`, `integrations/courier.go`, `CourierSettings.tsx`, Orders delivery actions |
| G-101 (implemented) | Zoho Books / QuickBooks journal connectors with mapping, dry run, dedupe and run history | `0081_accounting_connectors.sql`, `0082_accounting_integration_category.sql`, `accounting_connector_handlers.go`, `integrations/accounting.go`, `AccountingConnectorSettings.tsx` |
| G-108 (implemented) | Two-way Google/Outlook calendar write-back with local events and remote deletion | `0080_calendar_writeback.sql`, `calendar_writeback_handlers.go`, `integrations/calendar.go`, `LocalCalendarEvents.tsx` |
| G-105 (implemented) | Inbound email/WhatsApp/webhook channels creating or updating orders | `0079_inbound_channels.sql`, `inbound_channel_handlers.go`, `InboundChannelSettings.tsx` |
| G-120 (implemented) | Industry production-route templates applied as editable routes | `0078_vertical_templates.sql`, `vertical_template_handlers.go`, `VerticalTemplateSettings.tsx` |
| G-98 (implemented) | Dark mode, theme persistence, skip link, focus-visible styles and reduced-motion support | `theme.ts`, `ThemeToggle.tsx`, `styles.css`, `scripts/check-a11y.mjs` |
| G-107 (implemented) | Payment refunds and partial refunds with provider gate and paid-amount adjustment | `0077_payment_refunds.sql`, `payment_refund_handlers.go`, Billing invoice detail |
| G-116 (implemented) | Feature flags with plan targeting, percentage rollout, tenant overrides and evaluation API | `0076_feature_flags.sql`, `feature_flag_handlers.go`, Platform → Feature flags |
| G-90 (implemented) | Customer, product-line and order profitability drill-down with proportional cost allocation | `handleProfitabilityReport`, Reports → Operations → Profitability |
| G-88 (implemented) | Monthly sales budgets, actual vs target/budget variance and run-rate forecast | `0075_sales_budgets.sql`, `sales_performance_handlers.go`, Reports → Sales performance |
| G-87 (implemented) | Custom report builder with preview, aggregation, grouping and saved shared reports | `0074_custom_reports.sql`, `custom_report_handlers.go`, `CustomReportBuilder.tsx` |
| G-85 (implemented) | Invoice template designer with default template applied to PDFs | `0073_invoice_templates.sql`, `invoice_template_handlers.go`, `InvoiceTemplateSettings.tsx`, invoice PDF |
| G-92 (implemented) | Period-over-period metric anomaly report with severity | `anomaly_handlers.go`, Reports → Anomalies |
| G-93 (implemented) | NDJSON warehouse exports and email delivery of scheduled exports | `warehouse_export_handlers.go`, `scheduler/worker.go`, `settings_handlers.go`, Settings → Data |
| G-83 (implemented) | Exchange rates, FX invoice/receipt amounts and realized FX gain/loss | `0071_multicurrency.sql`, `currency_handlers.go`, Billing invoice form, Reports → FX gain / loss |
| G-91 (implemented) | Buyer retention cohorts and repeat rate report | `cohort_handlers.go`, Reports → Buyer cohorts |
| G-89 (implemented) | Cash-flow calendar from invoice dues, supplier bills, payroll and expenses | `cash_flow_handlers.go`, Reports → Cash flow |
| G-95 (implemented) | Per-user table column preferences, bulk selection and bulk order cancellation | `0070_table_preferences.sql`, `table_preference_handlers.go`, `Orders.tsx` |
| G-106 (implemented) | Tenant webhook subscriptions, signed delivery worker, retries and delivery log | `0069_webhooks.sql`, `internal/webhooks/worker.go`, `webhook_subscription_handlers.go`, `WebhookSettings.tsx` |
| G-80 (implemented) | Webhook-driven automatic receipts and invoice allocation | `0068_auto_receipts.sql`, `auto_receipt_handlers.go`, payment webhook |
| G-78 (implemented) | TDS/TCS rules, invoice TCS, supplier-bill TDS and withholding register | `0067_withholding.sql`, `withholding_handlers.go`, Billing invoice detail, Reports → Operations |
| G-84 (implemented) | Balanced accounting ledger CSV and Tally XML export with audited downloads | `accounting_export_handlers.go`, Reports → Accounting export |
| G-79 (implemented) | Bank statement CSV import, automatic receipt/expense matching and line ignore | `0066_bank_reconciliation.sql`, `bank_reconciliation_handlers.go`, Billing → Reconciliation |
| G-51 (implemented) | Barcode lookup, Code128 label printing and scan-based stock issue | `0065_barcodes.sql`, `barcode_handlers.go`, `Inventory.tsx` |
| G-65 (implemented) | Worker advances/loans, payroll adjustments, net recalculation and payslip breakdown | `0064_payroll_adjustments.sql`, `payroll_adjustment_handlers.go`, `Workforce.tsx` |
| G-64 (implemented) | Payslip PDF per payroll line and employee statement PDF across runs | `payroll_pdf_handlers.go`, `Workforce.tsx` |
| G-114 (implemented) | SIEM export, alert rules/events, signed alert webhook, status page and incident communication | `0063_alerting.sql`, `internal/alerts/worker.go`, `alert_handlers.go`, Platform → Security alerts |
| G-47/G-97 (implemented) | Installable PWA with manifest, icons, service worker, offline shell, offline banner, install prompt and worker queue | `web/public/manifest.webmanifest`, `sw.js`, `offline.html`, `src/PWA.tsx`, `scripts/check-pwa.mjs` |
| G-76/G-77 (implemented) | Provider-gated e-invoice/e-way bill submission lifecycle with callback tracking, retry, cancel and invoice UI | `0062_gst_submission_tracking.sql`, `gst_submission_handlers.go`, `Billing.tsx` |
| G-02 (implemented) | Plan-level GST, taxed checkout totals, CGST/SGST/IGST split on SaaS invoices, platform plan tax fields | `0061_plan_gst.sql`, `subscription_checkout_handlers.go`, `lifecycle.go`, Platform plan UI, Settings → Plan |
| G-15 (implemented) | Guided opening balances for stock, receivables and payables with draft, posting and opening stock transaction | `0060_opening_balances.sql`, `opening_balance_handlers.go`, `OpeningBalances.tsx` |
| G-16 (implemented) | Master-data quality dashboard with counts, samples and severity | `data_quality_handlers.go`, Reports → Data quality |
| G-13/G-14 (implemented) | Contextual help topics, role guides, completion tracking and optional sample customer/order | `0059_help_guides.sql`, `help_handlers.go`, `HelpPanel.tsx` |
| G-75 (implemented) | GSTR-3B outward tax, ITC split by supplier state, net payable and CSV export | `buildGSTR3B` in `gst_handlers.go`, Reports → GST / GSTR-1 |
| G-36 (implemented) | Saved carts, reorder and draft orders with staff notification | `0120_saved_carts.sql`, `portal_cart_handlers.go`, `PortalCarts.tsx` |
| G-37 (implemented) | Buyer change/cancel requests with staff decision, buyer notifications and audited cancellation | `0058_order_change_requests.sql`, `order_request_handlers.go`, `Portal.tsx`, `Orders.tsx` |
| G-26 (implemented) | Sales targets, commission and territory | Owner | Common in agent-led garment sales | Period targets per member, territory on orders, achieved/commission/progress metrics and archive; Reports → Sales targets |

### 5.4 Storefront and buyer portal

| ID | Gap | Who feels it | Why it matters | Current state |
|---|---|---|---|---|
| G-27 | Product images and product-level media | Buyer | A catalogue without fabric images is not credible | Logo/hero/gallery only |
| G-28 | Categories, search, filter and sort | Buyer | Long catalogues become unusable | Flat list |
| G-29 | Stock availability and lead-time per product | Buyer | Buyers cannot judge what is orderable | Price/tax only |
| G-30 | Online payment, deposit or credit-term checkout | Buyer, accountant | B2B buyers expect at least a deposit link | Payment links exist on invoices only |
| G-31 | Delivery address, customer PO and attachments at checkout | Buyer | Purchase process requires them | Name/company/email/phone/notes |
| G-32 | Buyer order detail, invoice/payment history and documents in the central portal | Buyer | Portal rows currently open the catalogue | Summary list only |
| G-33 | Buyer notifications on status, invoice and dispatch | Buyer | Buyers should not poll the portal | Not present |
| G-34 | Buyer password reset, email verification and MFA | Buyer, auditor | Account lifecycle is incomplete | Login/register/delete only |
| G-35 | Company buyer accounts with multiple users and roles | Buyer | One shared login is a security and adoption problem | Single buyer account |
| G-36 (implemented) | Reorder, draft orders and saved carts | Buyer | Repeat buying is the core B2B habit | One-click portal reorder, persistent named saved carts, save-an-order-as-cart, cart line editing, cart-to-draft-order conversion with calculated tax/totals, staff notifications, audit trail and portal carts UI |
| G-37 (implemented) | Order cancellation/change request from the portal | Buyer | Keeps changes inside the system | Portal change/cancel requests with staff approve/reject, buyer notifications and automatic order cancellation on approved cancel requests |
| G-38 (implemented) | Buyer-supplier messaging per order | Buyer, merchandiser | Side-channel chat loses context | Threaded buyer/supplier messages on the order in both the buyer portal and staff order detail, with notifications and audit |
| G-39 (implemented) | Shipment tracking, POD and packing list | Buyer | Last mile is invisible | Tracking timeline events, proof of delivery, packing-list PDF and buyer-portal shipment view |
| G-40 (implemented) | Multi-language and multi-currency storefront | Buyer | Limits market reach | en/hi/ta/gu storefront languages with translated buyer labels, configurable supported currencies and FX rates, converted catalogue prices, language/currency selectors, and checkout orders stored in the selected currency |
| G-41 (implemented) | Accessibility and mobile audit of storefront and portal | Buyer | Compliance and reach | Skip links, main landmarks, labelled navigation, assertive error announcements, visible focus styles, reduced-motion support and an automated structural accessibility check for storefront and portal |

### 5.5 Production and the floor

| ID | Gap | Who feels it | Why it matters | Current state |
|---|---|---|---|---|
| G-42 | Worker/operator login and assigned-work view | Supervisor, worker | The people who make the product do not use it | Admin-only production entry |
| G-43 | Bulk/copy-previous-day entry and quick grid | Supervisor | One-entry-at-a-time is slow at shift end | Single form |
| G-44 (implemented) | Visual production plan/Gantt with drag scheduling | Production manager | Capacity list cannot resolve conflicts | Date-window Gantt of stages, draggable bars preserving duration, worker/work-center overlap detection with force override, work-order date rollup, audit trail and responsive Gantt UI |
| G-45 (implemented) | Bottleneck, delay and at-risk alerts | Owner, production manager | Early warning is the product promise | Overdue and low-progress work-order risk report, delayed-stage detection, WIP bottleneck ranking, scheduled daily in-app alerts and Production UI |
| G-46 (implemented) | Planned vs actual by stage, product, machine and worker | Production manager | Needed for accountability | Focused plan-vs-actual report grouped by stage, product, machine or worker with planned/actual quantities, variance, attainment, reject/rework, hours, entry counts and totals |
| G-47 | Offline-tolerant floor entry / PWA | Supervisor | Factory Wi-Fi is unreliable | Online only |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | Owner, QC | Rework is a silent margin leak | Rework reason-code catalogue, cost-per-unit capture, total rework cost, cost/unit, reason and defect-code root-cause breakdowns, monthly trend and Quality UI |
| G-49 (implemented) | Machine telemetry / IoT | Owner | Future differentiator, not needed now | IoT ingest through hardware devices, machine telemetry overview and detail, daily rollups, latest-state detection, configurable min/max/offline thresholds, threshold and breakdown alerts with deduplication, and telemetry UI |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality | Production manager | Outsourcing is common in garment units | Invoice quantity/amount reconciliation against accepted output and pro-rata charges, matched/disputed flags, vendor rejection rate, turnaround, charges and bill-variance reporting |

### 5.6 Inventory and procurement

| ID | Gap | Who feels it | Why it matters | Current state |
|---|---|---|---|---|
| G-51 (implemented) | Barcode/QR scanning, label printing and scan-based issue | Storekeeper | Manual entry slows stores and causes errors | Barcode fields on materials/products, cross-entity barcode lookup, Code128 label PDFs and scan-to-issue stock flow |
| G-52 (implemented) | Bin/location UI and directed put-away | Storekeeper | Warehouse accuracy | Bin registry with capacity and preferred material, bin-level stock, directed put-away suggestions by preferred bin and free capacity, capacity/warehouse-stock guards, audit trail and Inventory UI |
| G-53 (implemented) | Expiry/shelf-life alerts and FEFO | Storekeeper | Dye/chemical and lot control | Lot creation with received/expiry/quality, 30-day and expired alert API with scheduled notifications, FEFO allocation preview and issue across lots, inventory transaction/audit trail and Inventory UI |
| G-54 (implemented) | Multi-unit conversions UI (kg ↔ rolls ↔ pieces) | Storekeeper | Garment units use mixed UoM daily | Conversion table UI, add/delete factors, direct, inverse and chained conversion calculator, validation and API |
| G-55 (implemented) | Reorder automation and shortage-to-PO suggestions | Purchaser | Prevent stock-outs proactively | Reorder suggestions net of available stock and open POs, preferred supplier and lead-time mappings, one-click draft PO generation grouped by supplier, duplicate suppression via reorder actions, audit trail and Procurement UI |
| G-56 (implemented) | RFQ and supplier quote comparison | Purchaser | Price discipline | RFQ creation with lines, supplier quotes with per-line rates, lead times and totals, per-line best-rate comparison, award workflow, quote rejection and audit trail |
| G-57 (implemented) | Configurable purchase approval matrix | Owner, purchaser | Prevent maverick spend | Amount-band approval rules with 1–5 sequential approval steps, automatic step creation on submit, step-by-step approval, final PO approval, approvals API and Procurement UI |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric attendance devices, punch ingest and CSV import | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-61 (implemented) | Cycle-count schedules and variance approval workflow | `0092_cycle_counts.sql`, `cycle_count_handlers.go`, `inventory_handlers.go`, Inventory counts UI |
| G-53 (implemented) | Lot expiry alerts, scheduled notifications and FEFO issue | `0091_lot_expiry.sql`, `lot_handlers.go`, `scheduler/expiry.go`, `LotExpiry.tsx` |
| G-58 (implemented) | Purchase returns and supplier debit notes | Accountant, storekeeper | Rejected material needs a financial trail | Draft/post/cancel purchase returns, accepted-quantity validation, stock decrement with inventory transactions, automatic supplier debit notes, debit-note application to supplier bills via bill credit totals, audit/outbox events and Procurement UI |
| G-59 (implemented) | Landed cost and freight allocation | Accountant | True material cost | Freight/duty/insurance/handling entries on posted receipts, value or quantity allocation across receipt lines, allocation previews, ledger and landed-cost report, audit rows and Procurement UI |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric attendance devices, punch ingest and CSV import | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-61 (implemented) | Cycle-count schedules and variance approval workflow | `0092_cycle_counts.sql`, `cycle_count_handlers.go`, `inventory_handlers.go`, Inventory counts UI |
| G-53 (implemented) | Lot expiry alerts, scheduled notifications and FEFO issue | `0091_lot_expiry.sql`, `lot_handlers.go`, `scheduler/expiry.go`, `LotExpiry.tsx` |
| G-58 (implemented) | Purchase returns with stock movement, supplier debit notes and bill application | `0090_purchase_returns.sql`, `purchase_return_handlers.go`, `PurchaseReturns.tsx` |
| G-55 (implemented) | Reorder suggestions with preferred suppliers and draft PO generation | `0089_reorder_automation.sql`, `reorder_handlers.go`, `ReorderSuggestions.tsx` |
| G-60 (implemented) | Supplier scorecards (OTIF, rejection, price trend) | Purchaser | Supplier negotiation | API and Reports tab scoring OTIF, rejection rate, lead time, weighted price trend, open exposure and A–D grade from purchase orders, goods receipts and receipt lines |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric attendance devices, punch ingest and CSV import | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-61 (implemented) | Cycle-count scheduling and count variance approval | Storekeeper | Stock accuracy over time | Recurring cycle-count schedules with next-due tracking, one-click count start, count-line entry, configurable variance threshold, pending variance approvals with segregation of duties, approve/reject decisions and stock posting |

### 5.7 Workforce, payroll and machines

| ID | Gap | Who feels it | Why it matters | Current state |
|---|---|---|---|---|
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service: attendance, assigned work, payslips | Worker | Adoption and trust | Worker PIN portal now shows assigned/open stages, recent production, this month's attendance with overtime, and payroll payslip summaries; worker-scoped attendance and payslip APIs |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric/device attendance import | HR, supervisor | Manual attendance is error-prone | Device registry with one-time tokens and rotation, token-authenticated punch ingest, JSON/CSV imports, worker biometric/code matching, deduplication, automatic daily hours/overtime/half-day rebuild, audit rows and Workforce UI |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric attendance devices, punch ingest and CSV import | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-61 (implemented) | Cycle-count schedules and variance approval workflow | `0092_cycle_counts.sql`, `cycle_count_handlers.go`, `inventory_handlers.go`, Inventory counts UI |
| G-53 (implemented) | Lot expiry alerts, scheduled notifications and FEFO issue | `0091_lot_expiry.sql`, `lot_handlers.go`, `scheduler/expiry.go`, `LotExpiry.tsx` |
| G-58 (implemented) | Purchase returns with stock movement, supplier debit notes and bill application | `0090_purchase_returns.sql`, `purchase_return_handlers.go`, `PurchaseReturns.tsx` |
| G-55 (implemented) | Reorder suggestions with preferred suppliers and draft PO generation | `0089_reorder_automation.sql`, `reorder_handlers.go`, `ReorderSuggestions.tsx` |
| G-60 (implemented) | Supplier scorecards with OTIF, rejection, lead time and price trend | `supplier_scorecard_handlers.go`, `Reports.tsx` |
| G-82 (implemented) | Customer advance receipts and application to open invoices | `0088_customer_advances.sql`, `advance_handlers.go`, `CustomerAdvances.tsx` |
| G-81 (implemented) | Dunning rules, scheduled/manual reminder runs, email queue, in-app notifications and log | `0087_dunning.sql`, `internal/dunning/processor.go`, `scheduler/dunning.go`, `dunning_handlers.go`, `DunningSettings.tsx` |
| G-118 (implemented) | Multi-country tax regimes with invoice snapshots, VAT summary and tax profile settings | `0086_tax_regimes.sql`, `tax_regime_handlers.go`, `billing_handlers.go`, `TaxRegimeSettings.tsx` |
| G-119 (implemented) | en/hi/ta/gu interface localisation with persisted tenant locale and language picker | `i18n.tsx`, `LanguageSettings.tsx`, `tenant_config_handlers.go`, `scripts/check-i18n.mjs` |
| G-99 (implemented) | Global keyboard shortcuts with navigation, search, new-order, sidebar toggle and help dialog | `shortcuts.ts`, `ShortcutHelp.tsx`, `Workspace.tsx`, `scripts/check-shortcuts.mjs` |
| G-100 (implemented) | Shared loading/error/empty states, error boundary and offline/reconnect banners | `PageState.tsx`, `ErrorBoundary.tsx`, `PWA.tsx`, `scripts/check-page-states.mjs` |
| G-103 (implemented) | Hardware device registry, token ingest, barcode resolution, weighbridge readings and machine status capture | `0085_hardware_devices.sql`, `hardware_handlers.go`, `HardwareSettings.tsx` |
| G-104 (implemented) | Shopify / WooCommerce order import with dedupe and run history | `0084_commerce_integrations.sql`, `commerce_handlers.go`, `integrations/commerce.go`, `CommerceSettings.tsx` |
| G-102 (implemented) | Courier booking, tracking pulls and inbound tracking webhooks for Shiprocket/Delhivery/generic | `0083_courier_tracking.sql`, `courier_handlers.go`, `integrations/courier.go`, `CourierSettings.tsx`, Orders delivery actions |
| G-101 (implemented) | Zoho Books / QuickBooks journal connectors with mapping, dry run, dedupe and run history | `0081_accounting_connectors.sql`, `0082_accounting_integration_category.sql`, `accounting_connector_handlers.go`, `integrations/accounting.go`, `AccountingConnectorSettings.tsx` |
| G-108 (implemented) | Two-way Google/Outlook calendar write-back with local events and remote deletion | `0080_calendar_writeback.sql`, `calendar_writeback_handlers.go`, `integrations/calendar.go`, `LocalCalendarEvents.tsx` |
| G-105 (implemented) | Inbound email/WhatsApp/webhook channels creating or updating orders | `0079_inbound_channels.sql`, `inbound_channel_handlers.go`, `InboundChannelSettings.tsx` |
| G-120 (implemented) | Industry production-route templates applied as editable routes | `0078_vertical_templates.sql`, `vertical_template_handlers.go`, `VerticalTemplateSettings.tsx` |
| G-98 (implemented) | Dark mode, theme persistence, skip link, focus-visible styles and reduced-motion support | `theme.ts`, `ThemeToggle.tsx`, `styles.css`, `scripts/check-a11y.mjs` |
| G-107 (implemented) | Payment refunds and partial refunds with provider gate and paid-amount adjustment | `0077_payment_refunds.sql`, `payment_refund_handlers.go`, Billing invoice detail |
| G-116 (implemented) | Feature flags with plan targeting, percentage rollout, tenant overrides and evaluation API | `0076_feature_flags.sql`, `feature_flag_handlers.go`, Platform → Feature flags |
| G-90 (implemented) | Customer, product-line and order profitability drill-down with proportional cost allocation | `handleProfitabilityReport`, Reports → Operations → Profitability |
| G-88 (implemented) | Monthly sales budgets, actual vs target/budget variance and run-rate forecast | `0075_sales_budgets.sql`, `sales_performance_handlers.go`, Reports → Sales performance |
| G-87 (implemented) | Custom report builder with preview, aggregation, grouping and saved shared reports | `0074_custom_reports.sql`, `custom_report_handlers.go`, `CustomReportBuilder.tsx` |
| G-85 (implemented) | Invoice template designer with default template applied to PDFs | `0073_invoice_templates.sql`, `invoice_template_handlers.go`, `InvoiceTemplateSettings.tsx`, invoice PDF |
| G-92 (implemented) | Period-over-period metric anomaly report with severity | `anomaly_handlers.go`, Reports → Anomalies |
| G-93 (implemented) | NDJSON warehouse exports and email delivery of scheduled exports | `warehouse_export_handlers.go`, `scheduler/worker.go`, `settings_handlers.go`, Settings → Data |
| G-83 (implemented) | Exchange rates, FX invoice/receipt amounts and realized FX gain/loss | `0071_multicurrency.sql`, `currency_handlers.go`, Billing invoice form, Reports → FX gain / loss |
| G-91 (implemented) | Buyer retention cohorts and repeat rate report | `cohort_handlers.go`, Reports → Buyer cohorts |
| G-89 (implemented) | Cash-flow calendar from invoice dues, supplier bills, payroll and expenses | `cash_flow_handlers.go`, Reports → Cash flow |
| G-95 (implemented) | Per-user table column preferences, bulk selection and bulk order cancellation | `0070_table_preferences.sql`, `table_preference_handlers.go`, `Orders.tsx` |
| G-106 (implemented) | Tenant webhook subscriptions, signed delivery worker, retries and delivery log | `0069_webhooks.sql`, `internal/webhooks/worker.go`, `webhook_subscription_handlers.go`, `WebhookSettings.tsx` |
| G-80 (implemented) | Webhook-driven automatic receipts and invoice allocation | `0068_auto_receipts.sql`, `auto_receipt_handlers.go`, payment webhook |
| G-78 (implemented) | TDS/TCS rules, invoice TCS, supplier-bill TDS and withholding register | `0067_withholding.sql`, `withholding_handlers.go`, Billing invoice detail, Reports → Operations |
| G-84 (implemented) | Balanced accounting ledger CSV and Tally XML export with audited downloads | `accounting_export_handlers.go`, Reports → Accounting export |
| G-79 (implemented) | Bank statement CSV import, automatic receipt/expense matching and line ignore | `0066_bank_reconciliation.sql`, `bank_reconciliation_handlers.go`, Billing → Reconciliation |
| G-51 (implemented) | Barcode lookup, Code128 label printing and scan-based stock issue | `0065_barcodes.sql`, `barcode_handlers.go`, `Inventory.tsx` |
| G-65 (implemented) | Worker advances/loans, payroll adjustments, net recalculation and payslip breakdown | `0064_payroll_adjustments.sql`, `payroll_adjustment_handlers.go`, `Workforce.tsx` |
| G-64 (implemented) | Payslip PDF and employee Statement | Worker, accountant | Statutory and employee expectation | Per-line payslip PDF and per-worker statement PDF across payroll runs with totals; deductions/statutory contributions remain under G-65 |
| G-65 (implemented) | Advances, loans, deductions, arrears and bonus | Accountant | Real payroll is not just rate × days | Worker advances/loans with balances, payroll adjustments for bonus/deduction/arrears/advance recovery/loan repayment, automatic net recalculation and payslip components |
| G-66 (implemented) | Contractor/team output and settlement | Owner | Common in stitching units | Contractor teams with piece/hour/day/fixed rates, output capture with rejects and approvals, period settlements with deductions, approve/pay workflow, remaining-output protection and audit trail |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | Production manager | Capacity planning by skill | Skill catalogue, worker proficiency/years/certification, training records with provider, expiry and attachment, skill matrix report with coverage and expiring-training counts, Workforce UI |

### 5.8 Quality, dispatch and logistics

| ID | Gap | Who feels it | Why it matters | Current state |
|---|---|---|---|---|
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and inspection measurements | QC | Standard quality practice | Seeded ISO 2859-1 AQL 2.5 sampling plans by lot size, plan resolution, inspection snapshot of sample/Ac/Re, numeric sample measurements against lower/upper limits, pass/fail per sample and Quality UI |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photos, annotated defects and CAPA | QC, buyer | Evidence and improvement | Inspection photo links with captions and JSON annotations, private attachment evidence, CAPA workflow with problem/root cause/corrective/preventive actions, status transitions, closure and audit trail |
| G-70 (implemented) | Test certificates and compliance docs attached to dispatch | Buyer, QC | Buyer compliance requirement | Structured certificates per delivery with type, number, issuer, issue/expiry dates, result and attachment; expiry/failure status; buyer visibility and portal download; audit trail and dispatch UI |
| G-71 (implemented) | Packing list, transporter details, e-way bill | Dispatch, buyer | Dispatch is not complete without them | Packing-list and challan PDFs with carrier, transporter name/GSTIN/ID/phone, vehicle, mode and distance; e-way bill number/date/status; buyer portal shipment visibility; validation; transport update API, audit trail and dispatch UI |
| G-72 (implemented) | Proof of delivery and shipment tracking | Buyer, dispatch | Closes the order loop | POD received-by/time/notes, delivered timestamps, tracking events, buyer notifications and portal timeline |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaints and returns analytics | Owner, QC | Repeat defects | Complaint workflow linked to customers, orders and returns with category, severity, owner, root cause, corrective action and resolution; analytics for complaint/return counts, dispositions, categories, severity and repeat customers; Quality UI |
| G-74 (implemented) | Delivery route planning / vehicle allocation | Dispatch | Larger units need it | Vehicle registry with capacity and driver, ordered multi-stop delivery runs, capacity and duplicate-routing checks, dispatch/complete/cancel statuses, route listing/detail, audit trail and dispatch UI |

### 5.9 Billing, finance and tax

| ID | Gap | Who feels it | Why it matters | Current state |
|---|---|---|---|---|
| G-75 (implemented) | GSTR-1/3B preparation and export | Accountant | Monthly compliance is mandatory | GSTR-1 JSON/CSV (B2B, B2C(S), HSN) plus GSTR-3B outward/ITC/net-payable working summary with CSV export and audited downloads; portal filing itself remains manual |
| G-76 (implemented) | E-invoice IRN/QR generation | Accountant | Required above turnover thresholds | Payload builder, provider readiness gate, queued submission with reference, signed HMAC provider callback storing IRN/ack/QR, retry/cancel and status history; live IRN requires a configured GSP |
| G-77 (implemented) | E-way bill generation | Dispatch, accountant | Moving goods without it is a risk | E-way bill payload with transport mode/vehicle/distance, queued submission, signed callback storing EWB number and validity, retry/cancel and invoice status view; live EWB requires a configured GSP |
| G-78 (implemented) | TDS/TCS and withholding | Accountant | Common in B2B and job work | Configurable TDS/TCS rules with thresholds, invoice TCS and supplier-bill TDS application, net payable, withholding register and audit |
| G-79 (implemented) | Bank reconciliation and statement import | Accountant | Cash reconciliation is manual | CSV import with account/period metadata, statement lines, automatic matching to receipts and expenses by amount/date, ignore and match status |
| G-80 (implemented) | Automatic receipt allocation from Razorpay/Stripe/PayPal webhooks | Accountant | Payment links create manual work | Paid payment attempts create a customer receipt, allocate to the invoice, update paid/partially paid status, emit `receipt.posted` and audit; idempotent per attempt |
| G-81 (implemented) | Dunning and payment reminder automation | Accountant, owner | DSO is a core outcome | Configurable before-due/on-due/overdue reminder stages, placeholder templates, hourly background worker, manual dry run and run, per-invoice idempotence, email outbox and in-app notifications, delivery log and Billing UI |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric attendance devices, punch ingest and CSV import | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-61 (implemented) | Cycle-count schedules and variance approval workflow | `0092_cycle_counts.sql`, `cycle_count_handlers.go`, `inventory_handlers.go`, Inventory counts UI |
| G-53 (implemented) | Lot expiry alerts, scheduled notifications and FEFO issue | `0091_lot_expiry.sql`, `lot_handlers.go`, `scheduler/expiry.go`, `LotExpiry.tsx` |
| G-58 (implemented) | Purchase returns with stock movement, supplier debit notes and bill application | `0090_purchase_returns.sql`, `purchase_return_handlers.go`, `PurchaseReturns.tsx` |
| G-55 (implemented) | Reorder suggestions with preferred suppliers and draft PO generation | `0089_reorder_automation.sql`, `reorder_handlers.go`, `ReorderSuggestions.tsx` |
| G-60 (implemented) | Supplier scorecards with OTIF, rejection, lead time and price trend | `supplier_scorecard_handlers.go`, `Reports.tsx` |
| G-82 (implemented) | Customer advances/prepayments and adjustment | Accountant | Common in custom manufacturing | Explicit advance receipts, unapplied-balance listing, apply-to-invoice with over-allocation guards, invoice paid/status updates, outbox events, audit trail and Billing UI |
| G-83 (implemented) | Multi-currency with FX gain/loss | Owner, accountant | Export buyers | Exchange-rate table, invoice/receipt FX rates and base amounts, multi-currency invoice entry and realized FX gain/loss report |
| G-84 (implemented) | Accounting export/integration (Tally, Zoho, QuickBooks) | Accountant | Accountants live in their ledger | Balanced double-entry ledger CSV and Tally XML for sales, receipts, purchases and payments; importable by Zoho/QuickBooks; live API connectors remain outside scope |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric attendance devices, punch ingest and CSV import | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-61 (implemented) | Cycle-count schedules and variance approval workflow | `0092_cycle_counts.sql`, `cycle_count_handlers.go`, `inventory_handlers.go`, Inventory counts UI |
| G-53 (implemented) | Lot expiry alerts, scheduled notifications and FEFO issue | `0091_lot_expiry.sql`, `lot_handlers.go`, `scheduler/expiry.go`, `LotExpiry.tsx` |
| G-58 (implemented) | Purchase returns with stock movement, supplier debit notes and bill application | `0090_purchase_returns.sql`, `purchase_return_handlers.go`, `PurchaseReturns.tsx` |
| G-55 (implemented) | Reorder suggestions with preferred suppliers and draft PO generation | `0089_reorder_automation.sql`, `reorder_handlers.go`, `ReorderSuggestions.tsx` |
| G-60 (implemented) | Supplier scorecards with OTIF, rejection, lead time and price trend | `supplier_scorecard_handlers.go`, `Reports.tsx` |
| G-82 (implemented) | Customer advance receipts and application to open invoices | `0088_customer_advances.sql`, `advance_handlers.go`, `CustomerAdvances.tsx` |
| G-81 (implemented) | Dunning rules, scheduled/manual reminder runs, email queue, in-app notifications and log | `0087_dunning.sql`, `internal/dunning/processor.go`, `scheduler/dunning.go`, `dunning_handlers.go`, `DunningSettings.tsx` |
| G-118 (implemented) | Multi-country tax regimes with invoice snapshots, VAT summary and tax profile settings | `0086_tax_regimes.sql`, `tax_regime_handlers.go`, `billing_handlers.go`, `TaxRegimeSettings.tsx` |
| G-119 (implemented) | en/hi/ta/gu interface localisation with persisted tenant locale and language picker | `i18n.tsx`, `LanguageSettings.tsx`, `tenant_config_handlers.go`, `scripts/check-i18n.mjs` |
| G-99 (implemented) | Global keyboard shortcuts with navigation, search, new-order, sidebar toggle and help dialog | `shortcuts.ts`, `ShortcutHelp.tsx`, `Workspace.tsx`, `scripts/check-shortcuts.mjs` |
| G-100 (implemented) | Shared loading/error/empty states, error boundary and offline/reconnect banners | `PageState.tsx`, `ErrorBoundary.tsx`, `PWA.tsx`, `scripts/check-page-states.mjs` |
| G-103 (implemented) | Hardware device registry, token ingest, barcode resolution, weighbridge readings and machine status capture | `0085_hardware_devices.sql`, `hardware_handlers.go`, `HardwareSettings.tsx` |
| G-104 (implemented) | Shopify / WooCommerce order import with dedupe and run history | `0084_commerce_integrations.sql`, `commerce_handlers.go`, `integrations/commerce.go`, `CommerceSettings.tsx` |
| G-102 (implemented) | Courier booking, tracking pulls and inbound tracking webhooks for Shiprocket/Delhivery/generic | `0083_courier_tracking.sql`, `courier_handlers.go`, `integrations/courier.go`, `CourierSettings.tsx`, Orders delivery actions |
| G-101 (implemented) | Zoho Books / QuickBooks journal connectors with mapping, dry run, dedupe and run history | `0081_accounting_connectors.sql`, `0082_accounting_integration_category.sql`, `accounting_connector_handlers.go`, `integrations/accounting.go`, `AccountingConnectorSettings.tsx` |
| G-108 (implemented) | Two-way Google/Outlook calendar write-back with local events and remote deletion | `0080_calendar_writeback.sql`, `calendar_writeback_handlers.go`, `integrations/calendar.go`, `LocalCalendarEvents.tsx` |
| G-105 (implemented) | Inbound email/WhatsApp/webhook channels creating or updating orders | `0079_inbound_channels.sql`, `inbound_channel_handlers.go`, `InboundChannelSettings.tsx` |
| G-120 (implemented) | Industry production-route templates applied as editable routes | `0078_vertical_templates.sql`, `vertical_template_handlers.go`, `VerticalTemplateSettings.tsx` |
| G-98 (implemented) | Dark mode, theme persistence, skip link, focus-visible styles and reduced-motion support | `theme.ts`, `ThemeToggle.tsx`, `styles.css`, `scripts/check-a11y.mjs` |
| G-107 (implemented) | Payment refunds and partial refunds with provider gate and paid-amount adjustment | `0077_payment_refunds.sql`, `payment_refund_handlers.go`, Billing invoice detail |
| G-116 (implemented) | Feature flags with plan targeting, percentage rollout, tenant overrides and evaluation API | `0076_feature_flags.sql`, `feature_flag_handlers.go`, Platform → Feature flags |
| G-90 (implemented) | Customer, product-line and order profitability drill-down with proportional cost allocation | `handleProfitabilityReport`, Reports → Operations → Profitability |
| G-88 (implemented) | Monthly sales budgets, actual vs target/budget variance and run-rate forecast | `0075_sales_budgets.sql`, `sales_performance_handlers.go`, Reports → Sales performance |
| G-87 (implemented) | Custom report builder with preview, aggregation, grouping and saved shared reports | `0074_custom_reports.sql`, `custom_report_handlers.go`, `CustomReportBuilder.tsx` |
| G-85 (implemented) | Invoice template designer / multiple templates | Owner | Brand and statutory variants | Multiple named templates with title, accent colour, footer, terms, bank/GSTIN toggles and default selection applied to invoice PDFs |
| G-86 (implemented) | Subscription invoices for tenants | Provider, accountant | Revenue compliance | Checkout and renewal subscription invoices with GST split, invoice list and detail, downloadable PDF, queued billing email, retry/payment history, delivery metadata and audit trail |

### 5.10 Reporting and decision support

| ID | Gap | Who feels it | Why it matters | Current state |
|---|---|---|---|---|
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric attendance devices, punch ingest and CSV import | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-61 (implemented) | Cycle-count schedules and variance approval workflow | `0092_cycle_counts.sql`, `cycle_count_handlers.go`, `inventory_handlers.go`, Inventory counts UI |
| G-53 (implemented) | Lot expiry alerts, scheduled notifications and FEFO issue | `0091_lot_expiry.sql`, `lot_handlers.go`, `scheduler/expiry.go`, `LotExpiry.tsx` |
| G-58 (implemented) | Purchase returns with stock movement, supplier debit notes and bill application | `0090_purchase_returns.sql`, `purchase_return_handlers.go`, `PurchaseReturns.tsx` |
| G-55 (implemented) | Reorder suggestions with preferred suppliers and draft PO generation | `0089_reorder_automation.sql`, `reorder_handlers.go`, `ReorderSuggestions.tsx` |
| G-60 (implemented) | Supplier scorecards with OTIF, rejection, lead time and price trend | `supplier_scorecard_handlers.go`, `Reports.tsx` |
| G-82 (implemented) | Customer advance receipts and application to open invoices | `0088_customer_advances.sql`, `advance_handlers.go`, `CustomerAdvances.tsx` |
| G-81 (implemented) | Dunning rules, scheduled/manual reminder runs, email queue, in-app notifications and log | `0087_dunning.sql`, `internal/dunning/processor.go`, `scheduler/dunning.go`, `dunning_handlers.go`, `DunningSettings.tsx` |
| G-118 (implemented) | Multi-country tax regimes with invoice snapshots, VAT summary and tax profile settings | `0086_tax_regimes.sql`, `tax_regime_handlers.go`, `billing_handlers.go`, `TaxRegimeSettings.tsx` |
| G-119 (implemented) | en/hi/ta/gu interface localisation with persisted tenant locale and language picker | `i18n.tsx`, `LanguageSettings.tsx`, `tenant_config_handlers.go`, `scripts/check-i18n.mjs` |
| G-99 (implemented) | Global keyboard shortcuts with navigation, search, new-order, sidebar toggle and help dialog | `shortcuts.ts`, `ShortcutHelp.tsx`, `Workspace.tsx`, `scripts/check-shortcuts.mjs` |
| G-100 (implemented) | Shared loading/error/empty states, error boundary and offline/reconnect banners | `PageState.tsx`, `ErrorBoundary.tsx`, `PWA.tsx`, `scripts/check-page-states.mjs` |
| G-103 (implemented) | Hardware device registry, token ingest, barcode resolution, weighbridge readings and machine status capture | `0085_hardware_devices.sql`, `hardware_handlers.go`, `HardwareSettings.tsx` |
| G-104 (implemented) | Shopify / WooCommerce order import with dedupe and run history | `0084_commerce_integrations.sql`, `commerce_handlers.go`, `integrations/commerce.go`, `CommerceSettings.tsx` |
| G-102 (implemented) | Courier booking, tracking pulls and inbound tracking webhooks for Shiprocket/Delhivery/generic | `0083_courier_tracking.sql`, `courier_handlers.go`, `integrations/courier.go`, `CourierSettings.tsx`, Orders delivery actions |
| G-101 (implemented) | Zoho Books / QuickBooks journal connectors with mapping, dry run, dedupe and run history | `0081_accounting_connectors.sql`, `0082_accounting_integration_category.sql`, `accounting_connector_handlers.go`, `integrations/accounting.go`, `AccountingConnectorSettings.tsx` |
| G-108 (implemented) | Two-way Google/Outlook calendar write-back with local events and remote deletion | `0080_calendar_writeback.sql`, `calendar_writeback_handlers.go`, `integrations/calendar.go`, `LocalCalendarEvents.tsx` |
| G-105 (implemented) | Inbound email/WhatsApp/webhook channels creating or updating orders | `0079_inbound_channels.sql`, `inbound_channel_handlers.go`, `InboundChannelSettings.tsx` |
| G-120 (implemented) | Industry production-route templates applied as editable routes | `0078_vertical_templates.sql`, `vertical_template_handlers.go`, `VerticalTemplateSettings.tsx` |
| G-98 (implemented) | Dark mode, theme persistence, skip link, focus-visible styles and reduced-motion support | `theme.ts`, `ThemeToggle.tsx`, `styles.css`, `scripts/check-a11y.mjs` |
| G-107 (implemented) | Payment refunds and partial refunds with provider gate and paid-amount adjustment | `0077_payment_refunds.sql`, `payment_refund_handlers.go`, Billing invoice detail |
| G-116 (implemented) | Feature flags with plan targeting, percentage rollout, tenant overrides and evaluation API | `0076_feature_flags.sql`, `feature_flag_handlers.go`, Platform → Feature flags |
| G-90 (implemented) | Customer, product-line and order profitability drill-down with proportional cost allocation | `handleProfitabilityReport`, Reports → Operations → Profitability |
| G-88 (implemented) | Monthly sales budgets, actual vs target/budget variance and run-rate forecast | `0075_sales_budgets.sql`, `sales_performance_handlers.go`, Reports → Sales performance |
| G-87 (implemented) | Custom report builder and saved report views | Owner, accountant | Every unit measures differently | Whitelisted sources/columns, row preview, count/sum/avg aggregation, grouping, private/shared saved reports and date filters |
| G-88 (implemented) | Sales vs target, budget and forecast | Owner | Goal tracking | Monthly budgets, actuals vs budget/target, variance and forecast using current run rate or trailing actuals |
| G-89 (implemented) | Cash-flow and payables calendar | Owner, accountant | Working capital is the top SMB concern | Daily inflow from invoice dues and outflow from supplier bills, payroll and expenses, with net and cumulative balances |
| G-90 (implemented) | Product/customer/order profitability drill-down | Owner | Margin visibility | Profitability report now returns customer, product-line and order drill-downs with revenue, proportional estimated cost, margin and cost ratio, rendered by the report viewer |
| G-91 (implemented) | Cohort/retention for buyers and repeat rate | Owner, merchandiser | Growth lever | Monthly first-order cohorts with M+0…M+6 retention matrix, repeat buyer count and repeat rate |
| G-92 (implemented) | Benchmarking and anomaly detection | Owner | “What is unusual?” is more useful than another chart | Current vs previous-period metrics (revenue, orders, AOV, invoicing, collections, output, rejection, expenses) with change %, direction and alert/watch severity |
| G-93 (implemented) | BI/warehouse export and scheduled email delivery | Owner, analyst | Enterprise expectation | Incremental NDJSON warehouse exports for customers/orders/invoices/production/receipts, plus scheduled exports can email the ready download link when SMTP is configured |

### 5.11 Admin UX, mobility and accessibility

| ID | Gap | Who feels it | Why it matters | Current state |
|---|---|---|---|---|
| G-94 | Global search and command palette | All staff | Fast navigation across modules | Module-by-module |
| G-95 (implemented) | Saved filters, bulk actions and column preferences | All staff | Daily repetition | Order board saved views plus per-user persisted column choices, row selection and bulk cancel with per-order results |
| G-96 (implemented) | Mobile-optimised admin tables and forms | Owner, supervisor | Owners work from phones | Automatic card-mode tables with column labels on phones, full-width touch forms and 44px controls, 16px inputs, bottom-sheet dialogs, scrollable tabs and mobile table-label observer |
| G-97 (implemented) | Native app or installable PWA | Owner, supervisor | Field use and notifications | Installable PWA with standalone display, app icons, install prompt, shortcuts and service-worker offline shell |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric attendance devices, punch ingest and CSV import | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-61 (implemented) | Cycle-count schedules and variance approval workflow | `0092_cycle_counts.sql`, `cycle_count_handlers.go`, `inventory_handlers.go`, Inventory counts UI |
| G-53 (implemented) | Lot expiry alerts, scheduled notifications and FEFO issue | `0091_lot_expiry.sql`, `lot_handlers.go`, `scheduler/expiry.go`, `LotExpiry.tsx` |
| G-58 (implemented) | Purchase returns with stock movement, supplier debit notes and bill application | `0090_purchase_returns.sql`, `purchase_return_handlers.go`, `PurchaseReturns.tsx` |
| G-55 (implemented) | Reorder suggestions with preferred suppliers and draft PO generation | `0089_reorder_automation.sql`, `reorder_handlers.go`, `ReorderSuggestions.tsx` |
| G-60 (implemented) | Supplier scorecards with OTIF, rejection, lead time and price trend | `supplier_scorecard_handlers.go`, `Reports.tsx` |
| G-82 (implemented) | Customer advance receipts and application to open invoices | `0088_customer_advances.sql`, `advance_handlers.go`, `CustomerAdvances.tsx` |
| G-81 (implemented) | Dunning rules, scheduled/manual reminder runs, email queue, in-app notifications and log | `0087_dunning.sql`, `internal/dunning/processor.go`, `scheduler/dunning.go`, `dunning_handlers.go`, `DunningSettings.tsx` |
| G-118 (implemented) | Multi-country tax regimes with invoice snapshots, VAT summary and tax profile settings | `0086_tax_regimes.sql`, `tax_regime_handlers.go`, `billing_handlers.go`, `TaxRegimeSettings.tsx` |
| G-119 (implemented) | en/hi/ta/gu interface localisation with persisted tenant locale and language picker | `i18n.tsx`, `LanguageSettings.tsx`, `tenant_config_handlers.go`, `scripts/check-i18n.mjs` |
| G-99 (implemented) | Global keyboard shortcuts with navigation, search, new-order, sidebar toggle and help dialog | `shortcuts.ts`, `ShortcutHelp.tsx`, `Workspace.tsx`, `scripts/check-shortcuts.mjs` |
| G-100 (implemented) | Shared loading/error/empty states, error boundary and offline/reconnect banners | `PageState.tsx`, `ErrorBoundary.tsx`, `PWA.tsx`, `scripts/check-page-states.mjs` |
| G-103 (implemented) | Hardware device registry, token ingest, barcode resolution, weighbridge readings and machine status capture | `0085_hardware_devices.sql`, `hardware_handlers.go`, `HardwareSettings.tsx` |
| G-104 (implemented) | Shopify / WooCommerce order import with dedupe and run history | `0084_commerce_integrations.sql`, `commerce_handlers.go`, `integrations/commerce.go`, `CommerceSettings.tsx` |
| G-102 (implemented) | Courier booking, tracking pulls and inbound tracking webhooks for Shiprocket/Delhivery/generic | `0083_courier_tracking.sql`, `courier_handlers.go`, `integrations/courier.go`, `CourierSettings.tsx`, Orders delivery actions |
| G-101 (implemented) | Zoho Books / QuickBooks journal connectors with mapping, dry run, dedupe and run history | `0081_accounting_connectors.sql`, `0082_accounting_integration_category.sql`, `accounting_connector_handlers.go`, `integrations/accounting.go`, `AccountingConnectorSettings.tsx` |
| G-108 (implemented) | Two-way Google/Outlook calendar write-back with local events and remote deletion | `0080_calendar_writeback.sql`, `calendar_writeback_handlers.go`, `integrations/calendar.go`, `LocalCalendarEvents.tsx` |
| G-105 (implemented) | Inbound email/WhatsApp/webhook channels creating or updating orders | `0079_inbound_channels.sql`, `inbound_channel_handlers.go`, `InboundChannelSettings.tsx` |
| G-120 (implemented) | Industry production-route templates applied as editable routes | `0078_vertical_templates.sql`, `vertical_template_handlers.go`, `VerticalTemplateSettings.tsx` |
| G-98 (implemented) | Dark mode and accessibility audit | All | Comfort and compliance | System/light/dark theme toggle with persistence and dark variable overrides, skip link, focus-visible styling, reduced-motion support and automated accessibility asset checks |
| G-99 (implemented) | Keyboard shortcuts and power-user flows | Accountant, merchandiser | Speed | Cmd/Ctrl-K and / search, g-prefixed page navigation, n for a new order, [ sidebar toggle, ? shortcut help dialog, Esc closing, editable-field guard and sidebar shortcut entry point |
| G-100 (implemented) | Consistent empty/error/loading states and offline banners | All | Perceived quality | Shared skeleton loading, retryable error and empty-state components adopted across orders, customers, inventory, production, reports, calendar and billing; app-wide error boundary; offline and reconnect banners with screen-reader announcements |

### 5.12 Integrations and ecosystem

| ID | Gap | Who feels it | Why it matters | Current state |
|---|---|---|---|---|
| G-101 (implemented) | Accounting connectors | Accountant | Avoids double entry | Zoho Books and QuickBooks Online journal push with account mapping, balanced voucher generation, duplicate-voucher skipping, dry-run readiness check, push history and connector settings UI; provider credentials still required |
| G-102 (implemented) | Logistics/courier and tracking APIs | Dispatch, buyer | Shipment visibility | Shiprocket, Delhivery and generic JSON courier booking, AWB/tracking-number persistence, tracking pulls with normalised scans, deduplicated inbound courier webhooks with token rotation, dispatch UI actions and audit/outbox events |
| G-103 (implemented) | Barcode/weighbridge/machine hardware | Store, floor | Data capture at source | Device registry with one-time tokens and rotation for barcode scanners, weighbridges, machine counters and generic sensors; public rate-limited ingest resolves material/product barcodes, validates weighbridge values, updates machine status and stores readings; Settings UI and readings history |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric attendance devices, punch ingest and CSV import | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-61 (implemented) | Cycle-count schedules and variance approval workflow | `0092_cycle_counts.sql`, `cycle_count_handlers.go`, `inventory_handlers.go`, Inventory counts UI |
| G-53 (implemented) | Lot expiry alerts, scheduled notifications and FEFO issue | `0091_lot_expiry.sql`, `lot_handlers.go`, `scheduler/expiry.go`, `LotExpiry.tsx` |
| G-58 (implemented) | Purchase returns with stock movement, supplier debit notes and bill application | `0090_purchase_returns.sql`, `purchase_return_handlers.go`, `PurchaseReturns.tsx` |
| G-55 (implemented) | Reorder suggestions with preferred suppliers and draft PO generation | `0089_reorder_automation.sql`, `reorder_handlers.go`, `ReorderSuggestions.tsx` |
| G-60 (implemented) | Supplier scorecards with OTIF, rejection, lead time and price trend | `supplier_scorecard_handlers.go`, `Reports.tsx` |
| G-82 (implemented) | Customer advance receipts and application to open invoices | `0088_customer_advances.sql`, `advance_handlers.go`, `CustomerAdvances.tsx` |
| G-81 (implemented) | Dunning rules, scheduled/manual reminder runs, email queue, in-app notifications and log | `0087_dunning.sql`, `internal/dunning/processor.go`, `scheduler/dunning.go`, `dunning_handlers.go`, `DunningSettings.tsx` |
| G-118 (implemented) | Multi-country tax regimes with invoice snapshots, VAT summary and tax profile settings | `0086_tax_regimes.sql`, `tax_regime_handlers.go`, `billing_handlers.go`, `TaxRegimeSettings.tsx` |
| G-119 (implemented) | en/hi/ta/gu interface localisation with persisted tenant locale and language picker | `i18n.tsx`, `LanguageSettings.tsx`, `tenant_config_handlers.go`, `scripts/check-i18n.mjs` |
| G-99 (implemented) | Global keyboard shortcuts with navigation, search, new-order, sidebar toggle and help dialog | `shortcuts.ts`, `ShortcutHelp.tsx`, `Workspace.tsx`, `scripts/check-shortcuts.mjs` |
| G-100 (implemented) | Shared loading/error/empty states, error boundary and offline/reconnect banners | `PageState.tsx`, `ErrorBoundary.tsx`, `PWA.tsx`, `scripts/check-page-states.mjs` |
| G-103 (implemented) | Hardware device registry, token ingest, barcode resolution, weighbridge readings and machine status capture | `0085_hardware_devices.sql`, `hardware_handlers.go`, `HardwareSettings.tsx` |
| G-104 (implemented) | Shopify/Amazon/WhatsApp commerce | Owner | Demand capture | Shopify and WooCommerce order import with customer/address creation, order and line creation, external-ID dedupe, import runs and errors, commerce settings UI; Amazon and live webhook capture still provider-specific |
| G-105 (implemented) | Inbound WhatsApp/email to create or update orders | Merchandiser | Buyers already message | Tokenised inbound email/WhatsApp/webhook channels create confirmed orders with customer and communication capture, append to an existing order when the order number is quoted, notify the team and audit each message |
| G-106 (implemented) | Zapier/webhooks for tenant events | Owner, integrator | Extensibility | Webhook subscriptions with event filters, HMAC-SHA256 signatures, delivery log, retries with backoff, test delivery and Settings UI |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric attendance devices, punch ingest and CSV import | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-61 (implemented) | Cycle-count schedules and variance approval workflow | `0092_cycle_counts.sql`, `cycle_count_handlers.go`, `inventory_handlers.go`, Inventory counts UI |
| G-53 (implemented) | Lot expiry alerts, scheduled notifications and FEFO issue | `0091_lot_expiry.sql`, `lot_handlers.go`, `scheduler/expiry.go`, `LotExpiry.tsx` |
| G-58 (implemented) | Purchase returns with stock movement, supplier debit notes and bill application | `0090_purchase_returns.sql`, `purchase_return_handlers.go`, `PurchaseReturns.tsx` |
| G-55 (implemented) | Reorder suggestions with preferred suppliers and draft PO generation | `0089_reorder_automation.sql`, `reorder_handlers.go`, `ReorderSuggestions.tsx` |
| G-60 (implemented) | Supplier scorecards with OTIF, rejection, lead time and price trend | `supplier_scorecard_handlers.go`, `Reports.tsx` |
| G-82 (implemented) | Customer advance receipts and application to open invoices | `0088_customer_advances.sql`, `advance_handlers.go`, `CustomerAdvances.tsx` |
| G-81 (implemented) | Dunning rules, scheduled/manual reminder runs, email queue, in-app notifications and log | `0087_dunning.sql`, `internal/dunning/processor.go`, `scheduler/dunning.go`, `dunning_handlers.go`, `DunningSettings.tsx` |
| G-118 (implemented) | Multi-country tax regimes with invoice snapshots, VAT summary and tax profile settings | `0086_tax_regimes.sql`, `tax_regime_handlers.go`, `billing_handlers.go`, `TaxRegimeSettings.tsx` |
| G-119 (implemented) | en/hi/ta/gu interface localisation with persisted tenant locale and language picker | `i18n.tsx`, `LanguageSettings.tsx`, `tenant_config_handlers.go`, `scripts/check-i18n.mjs` |
| G-99 (implemented) | Global keyboard shortcuts with navigation, search, new-order, sidebar toggle and help dialog | `shortcuts.ts`, `ShortcutHelp.tsx`, `Workspace.tsx`, `scripts/check-shortcuts.mjs` |
| G-100 (implemented) | Shared loading/error/empty states, error boundary and offline/reconnect banners | `PageState.tsx`, `ErrorBoundary.tsx`, `PWA.tsx`, `scripts/check-page-states.mjs` |
| G-103 (implemented) | Hardware device registry, token ingest, barcode resolution, weighbridge readings and machine status capture | `0085_hardware_devices.sql`, `hardware_handlers.go`, `HardwareSettings.tsx` |
| G-104 (implemented) | Shopify / WooCommerce order import with dedupe and run history | `0084_commerce_integrations.sql`, `commerce_handlers.go`, `integrations/commerce.go`, `CommerceSettings.tsx` |
| G-102 (implemented) | Courier booking, tracking pulls and inbound tracking webhooks for Shiprocket/Delhivery/generic | `0083_courier_tracking.sql`, `courier_handlers.go`, `integrations/courier.go`, `CourierSettings.tsx`, Orders delivery actions |
| G-101 (implemented) | Zoho Books / QuickBooks journal connectors with mapping, dry run, dedupe and run history | `0081_accounting_connectors.sql`, `0082_accounting_integration_category.sql`, `accounting_connector_handlers.go`, `integrations/accounting.go`, `AccountingConnectorSettings.tsx` |
| G-108 (implemented) | Two-way Google/Outlook calendar write-back with local events and remote deletion | `0080_calendar_writeback.sql`, `calendar_writeback_handlers.go`, `integrations/calendar.go`, `LocalCalendarEvents.tsx` |
| G-105 (implemented) | Inbound email/WhatsApp/webhook channels creating or updating orders | `0079_inbound_channels.sql`, `inbound_channel_handlers.go`, `InboundChannelSettings.tsx` |
| G-120 (implemented) | Industry production-route templates applied as editable routes | `0078_vertical_templates.sql`, `vertical_template_handlers.go`, `VerticalTemplateSettings.tsx` |
| G-98 (implemented) | Dark mode, theme persistence, skip link, focus-visible styles and reduced-motion support | `theme.ts`, `ThemeToggle.tsx`, `styles.css`, `scripts/check-a11y.mjs` |
| G-107 (implemented) | Payment refunds and partial captures | Accountant | Real payment operations | Refund records against paid attempts, partial refund limits, provider-gated submission, manual processed/failed settlement, invoice paid reduction and UI |
| G-108 (implemented) | Calendar write-back (Google/Outlook two-way) | Merchandiser | Push-only sync | Local calendar events plus two-way Google Calendar and Outlook/Microsoft 365 sync: pull remote events, push new/edited local events, remote deletion on local delete, conflict-aware pull updates, integration UI and calendar feed |

### 5.13 Platform, support and trust

| ID | Gap | Who feels it | Why it matters | Current state |
|---|---|---|---|---|
| G-109 (partial) | SOC 2 Type I/II, ISO 27001 or equivalent | Enterprise buyer | Procurement blocker | Trust-centre posture endpoint and control mapping; attestation still requires an independent auditor and observation window |
| G-110 (implemented) | DPA, subprocessor list and data-processing templates | Buyer, legal | Required for B2B SaaS | DPA template, in-app versioned acceptance with signatory/time/hashed IP, disclosed subprocessor list and platform review |
| G-111 (implemented) | Retention automation and legal hold | Auditor | Evidence and cost control | Active legal holds by tenant/audit/sessions/notifications/documents scope; retention worker pauses matching cleanup; place/release workflow with matter reference, reason, release notes, audit trail and Compliance UI |
| G-112 (implemented) | DSAR workflow: export/delete/anonymise by data subject | Buyer, legal | Privacy obligation | Staff-initiated requests for customers, buyer accounts, workers and staff; JSON export, anonymise/delete with statutory-retention note, audit trail, self-erase guard |
| G-113 (implemented) | Broader audit coverage (buyer access, exports, support impersonation) | Auditor | Who saw what | Adds buyer sign-in, staff exports, GSTR-1 export, DPA acceptance, DSAR lifecycle, support tickets and impersonation events |
| G-114 (implemented) | SIEM/alerts, status page and incident communication | Provider | Operational trust | Public status page, incident console, audit-based alert rules and events, alert acknowledgement/resolution, signed ALERT_WEBHOOK_URL delivery and platform security-event export for SIEM polling; paging/on-call rotation remains an operator process |
| G-115 | Backup/restore drill evidence and RPO/RTO | Auditor, owner | Availability commitment | Operator responsibility |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric attendance devices, punch ingest and CSV import | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-61 (implemented) | Cycle-count schedules and variance approval workflow | `0092_cycle_counts.sql`, `cycle_count_handlers.go`, `inventory_handlers.go`, Inventory counts UI |
| G-53 (implemented) | Lot expiry alerts, scheduled notifications and FEFO issue | `0091_lot_expiry.sql`, `lot_handlers.go`, `scheduler/expiry.go`, `LotExpiry.tsx` |
| G-58 (implemented) | Purchase returns with stock movement, supplier debit notes and bill application | `0090_purchase_returns.sql`, `purchase_return_handlers.go`, `PurchaseReturns.tsx` |
| G-55 (implemented) | Reorder suggestions with preferred suppliers and draft PO generation | `0089_reorder_automation.sql`, `reorder_handlers.go`, `ReorderSuggestions.tsx` |
| G-60 (implemented) | Supplier scorecards with OTIF, rejection, lead time and price trend | `supplier_scorecard_handlers.go`, `Reports.tsx` |
| G-82 (implemented) | Customer advance receipts and application to open invoices | `0088_customer_advances.sql`, `advance_handlers.go`, `CustomerAdvances.tsx` |
| G-81 (implemented) | Dunning rules, scheduled/manual reminder runs, email queue, in-app notifications and log | `0087_dunning.sql`, `internal/dunning/processor.go`, `scheduler/dunning.go`, `dunning_handlers.go`, `DunningSettings.tsx` |
| G-118 (implemented) | Multi-country tax regimes with invoice snapshots, VAT summary and tax profile settings | `0086_tax_regimes.sql`, `tax_regime_handlers.go`, `billing_handlers.go`, `TaxRegimeSettings.tsx` |
| G-119 (implemented) | en/hi/ta/gu interface localisation with persisted tenant locale and language picker | `i18n.tsx`, `LanguageSettings.tsx`, `tenant_config_handlers.go`, `scripts/check-i18n.mjs` |
| G-99 (implemented) | Global keyboard shortcuts with navigation, search, new-order, sidebar toggle and help dialog | `shortcuts.ts`, `ShortcutHelp.tsx`, `Workspace.tsx`, `scripts/check-shortcuts.mjs` |
| G-100 (implemented) | Shared loading/error/empty states, error boundary and offline/reconnect banners | `PageState.tsx`, `ErrorBoundary.tsx`, `PWA.tsx`, `scripts/check-page-states.mjs` |
| G-103 (implemented) | Hardware device registry, token ingest, barcode resolution, weighbridge readings and machine status capture | `0085_hardware_devices.sql`, `hardware_handlers.go`, `HardwareSettings.tsx` |
| G-104 (implemented) | Shopify / WooCommerce order import with dedupe and run history | `0084_commerce_integrations.sql`, `commerce_handlers.go`, `integrations/commerce.go`, `CommerceSettings.tsx` |
| G-102 (implemented) | Courier booking, tracking pulls and inbound tracking webhooks for Shiprocket/Delhivery/generic | `0083_courier_tracking.sql`, `courier_handlers.go`, `integrations/courier.go`, `CourierSettings.tsx`, Orders delivery actions |
| G-101 (implemented) | Zoho Books / QuickBooks journal connectors with mapping, dry run, dedupe and run history | `0081_accounting_connectors.sql`, `0082_accounting_integration_category.sql`, `accounting_connector_handlers.go`, `integrations/accounting.go`, `AccountingConnectorSettings.tsx` |
| G-108 (implemented) | Two-way Google/Outlook calendar write-back with local events and remote deletion | `0080_calendar_writeback.sql`, `calendar_writeback_handlers.go`, `integrations/calendar.go`, `LocalCalendarEvents.tsx` |
| G-105 (implemented) | Inbound email/WhatsApp/webhook channels creating or updating orders | `0079_inbound_channels.sql`, `inbound_channel_handlers.go`, `InboundChannelSettings.tsx` |
| G-120 (implemented) | Industry production-route templates applied as editable routes | `0078_vertical_templates.sql`, `vertical_template_handlers.go`, `VerticalTemplateSettings.tsx` |
| G-98 (implemented) | Dark mode, theme persistence, skip link, focus-visible styles and reduced-motion support | `theme.ts`, `ThemeToggle.tsx`, `styles.css`, `scripts/check-a11y.mjs` |
| G-107 (implemented) | Payment refunds and partial refunds with provider gate and paid-amount adjustment | `0077_payment_refunds.sql`, `payment_refund_handlers.go`, Billing invoice detail |
| G-116 (implemented) | Feature flags and staged rollout | Provider | Safe releases | Platform flags with default state, plan targeting, deterministic percentage rollout, tenant overrides, tenant evaluation endpoint and platform UI |
| G-117 | Data residency options | Enterprise buyer | Procurement requirement | Single deployment |

### 5.14 Internationalisation and vertical depth

| ID | Gap | Who feels it | Why it matters | Current state |
|---|---|---|---|---|
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric attendance devices, punch ingest and CSV import | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-61 (implemented) | Cycle-count schedules and variance approval workflow | `0092_cycle_counts.sql`, `cycle_count_handlers.go`, `inventory_handlers.go`, Inventory counts UI |
| G-53 (implemented) | Lot expiry alerts, scheduled notifications and FEFO issue | `0091_lot_expiry.sql`, `lot_handlers.go`, `scheduler/expiry.go`, `LotExpiry.tsx` |
| G-58 (implemented) | Purchase returns with stock movement, supplier debit notes and bill application | `0090_purchase_returns.sql`, `purchase_return_handlers.go`, `PurchaseReturns.tsx` |
| G-55 (implemented) | Reorder suggestions with preferred suppliers and draft PO generation | `0089_reorder_automation.sql`, `reorder_handlers.go`, `ReorderSuggestions.tsx` |
| G-60 (implemented) | Supplier scorecards with OTIF, rejection, lead time and price trend | `supplier_scorecard_handlers.go`, `Reports.tsx` |
| G-82 (implemented) | Customer advance receipts and application to open invoices | `0088_customer_advances.sql`, `advance_handlers.go`, `CustomerAdvances.tsx` |
| G-81 (implemented) | Dunning rules, scheduled/manual reminder runs, email queue, in-app notifications and log | `0087_dunning.sql`, `internal/dunning/processor.go`, `scheduler/dunning.go`, `dunning_handlers.go`, `DunningSettings.tsx` |
| G-118 (implemented) | Multi-country tax (VAT/GST variants) | Non-India buyer | Market expansion | Selectable India GST, UAE VAT, UK VAT, EU VAT, US sales tax and no-tax regimes; invoice-level regime snapshots, single VAT/sales-tax amount outside India, zero-tax mode, tax profile API, VAT-aware tax summary and Settings UI |
| G-119 (implemented) | Language localisation (Tamil, Hindi, Gujarati) | Floor and SMB staff | Adoption in the segment | English, Hindi, Tamil and Gujarati interface with persisted locale, translated navigation, workspace groups, search, shortcuts, shared loading/error text and a language picker; generated business documents remain template-driven |
| G-120 (implemented) | Vertical templates (knitting vs dyeing vs stitching) | New tenant | Faster time-to-value | Seeded knitting, dyeing, stitching, garment assembly and fabric processing route templates applied as editable routes from Settings |

---

## 6. Top 10 product bets (recommended order)

1. **Close the commercial loop.** Checkout, subscription invoices, renewals, dunning and coupon redemption. Without this, growth depends on manual sales operations.
2. **Make the storefront a real catalogue.** Product images, categories/search, stock/lead time, delivery address/PO and at least deposit payment.
3. **Finish the buyer portal.** Order detail, invoices, documents, notifications and password reset. The portal is a differentiator only if buyers can self-serve.
4. **India compliance pack.** GSTR-1 export, e-invoice and e-way bill. This is a hard gate for many units and their accountants.
5. **Shop-floor mode.** Worker login, assigned work, bulk/copy entry and an offline-tolerant PWA. Adoption is won or lost here.
6. **Communication layer.** Branded email/WhatsApp templates, delivery logs, retries and inbound replies tied to orders.
7. **Guided migration and adoption.** Column mapping, validation, rollback and a post-setup checklist with next-best actions.
8. **Admin speed.** Global search, saved views, bulk actions and mobile-first tables.
9. **Support operations.** Tenant health, tickets, safe impersonation and a status page.
10. **Trust operations.** Retention jobs, DSAR tooling, audit coverage, DPAs and a SOC 2 readiness programme.

---

## 7. Suggested roadmap

### Now (0–3 months) — make it sellable and adoptable

- G-01/02/03/04 subscription checkout, invoices, dunning, coupons.
- G-27/28/29/30/31 storefront media, search, stock/lead time, address/PO, deposit payment.
- G-32/33/34/35 buyer order detail, documents, notifications, password reset, company accounts.
- G-11/12 guided import mapping and post-setup checklist.
- G-42/43 worker login and bulk floor entry are implemented; offline PWA remains partial under G-47.
- G-75/76/77 GSTR-1, e-invoice, e-way bill.
- G-94/95 global search, saved views, bulk actions.
- G-07/08 support tickets (implemented) and safe impersonation (implemented); public status page remains open.

### Next (3–6 months) — deepen the operating system

- G-17/18/19/22/23 discounts, approvals, contacts/addresses, duplicate warning, customer PO.
- G-44/45/46 production plan, alerts, planned-vs-actual.
- G-51/55/56/57 barcode, reorder automation, RFQ, approval matrix.
- G-62/64/65 worker self-service, payslips, advances/deductions.
- G-68/69/71/72 AQL, inspection evidence, packing list/e-way/POD.
- G-79/80/84 bank reconciliation, gateway receipt posting, accounting export.
- G-87/89/90 report builder, cash-flow calendar, profitability drill-down.
- G-110/112/113 are implemented (DPA template/acceptance, DSAR workflow, broader audit); G-111 retention automation is in place. External legal sign-off and SOC 2 attestation remain operator tasks.
- G-106/107 public webhooks, refunds.

### Later (6–12 months) — differentiate and expand

- G-45/47 predictive delay alerts and offline PWA.
- G-101/102/103/104/105 accounting, logistics, hardware and commerce connectors.
- G-118/119/120 multi-country tax, localisation and vertical templates.
- G-117 data residency and enterprise procurement package.
- G-49/50 machine telemetry, computer-vision QC and advanced forecasting (only with clear customer pull).

---

## 8. What not to build yet

- A full statutory accounting ledger. Integrate with the accountant's tool instead.
- A general HRMS (recruitment, performance, benefits).
- A native mobile app before validating a PWA.
- A public marketplace of suppliers.
- Custom BI/report builder before fixing the top ten fixed reports.
- Machine telemetry or computer-vision QC without a paying design partner.
- Multi-country tax before the India compliance pack is complete.

---

## 9. Success metrics to instrument

**Activation**
- Signup → workspace activated within 24 hours.
- Time to first customer, first order, first invoice.
- Import success rate and rows rejected per import.

**Engagement**
- Weekly active tenants / weekly active staff.
- Work orders with at least one production entry.
- Storefront orders per active tenant.
- Buyer portal monthly active buyers.

**Commercial**
- Trial → paid conversion, MRR, ARPA, churn, expansion.
- Coupon redemption and checkout completion.
- Support tickets per tenant and resolution time.

**Operational outcomes**
- On-time delivery %, reject %, DSO, stock accuracy.
- Orders with complete spec, orders with invoice within X days.
- Buyer repeat rate and portal order share.

**Trust**
- % sensitive actions audited.
- DSAR turnaround.
- Failed-login alert coverage and incident MTTR.

---

## 10. Decisions needed from leadership

1. Who is the beachhead: 10–50 worker units or 100+ worker multi-unit groups?
2. Direct sales only, or partners/resellers in year one?
3. India-only for 12 months, or multi-country earlier?
4. Is the buyer portal a strategic differentiator or a supporting feature?
5. Do we build accounting or integrate deeply with Tally/Zoho?
6. Is offline floor entry a requirement for the target segment?
7. What is the pricing axis: users, locations, orders, storage, modules or outcome?
8. Which compliance milestone unlocks the most deals: SOC 2, DPDP/DSAR, or GST/e-invoice?
9. Do we support custom tenant domains and branded email in the base plan?
10. Which two verticals get templates first: knitting/winding or stitching/job work?

---

## 11. Evidence notes

- Plan, coupon and entitlement controls exist, but there is no checkout or subscription invoice flow.
- The storefront supports logo, cover and gallery images, but products have no image field or category/search UI.
- The central portal shows a combined order list, but order rows open the supplier catalogue; there is no portal order detail, invoice or document view.
- Customer addresses/contacts tables exist, but there is no management UI.
- GST invoices, credit notes and payment links exist; GSTR-1, e-invoice, e-way bill, TDS/TCS and bank reconciliation do not.
- Production entries, work orders and capacity exist; worker authentication and offline/bulk entry do not.
- Integrations include payments, calendar, webhook/WhatsApp and MCP; accounting, logistics, hardware and inbound messaging are absent.
- Security controls are implemented and documented, but there is no SOC 2 attestation, DPA set, retention automation or DSAR tooling.

---

## 12. Implementation progress

### Fixed in this pass

| Gap | What shipped | Evidence |
|---|---|---|
| G-12 | Post-setup adoption checklist in Settings → General with progress, per-step actions and next-best actions when complete | `web/src/AdoptionChecklist.tsx`, `Settings.tsx` |
| G-27 | Product-level images: upload on create, attach/replace from the product list, shown on the storefront and served through public media | `0040_product_image.sql`, `catalog_handlers.go`, `Inventory.tsx`, `Storefront.tsx` |
| G-28 | Storefront catalogue search, category chips, price sorting and filtered empty state | `Storefront.tsx`, `styles.css` |
| G-32 (implemented) | Central portal order detail with lines, totals, spec and invoice list (number, date, status, paid, outstanding) and scoped invoice PDF downloads | `portal_handlers.go`, `portal_invoice_pdf_handlers.go`, `Portal.tsx` |
| G-94 | Global search overlay (`⌘K` / `Ctrl+K`) across customers, orders, invoices, products, materials and suppliers with permission-filtered results | `search_handlers.go`, `GlobalSearch.tsx` |
| G-22 | Duplicate/overlap warnings on order creation (same customer PO or same customer/date/line), and duplicate customer PO blocked at public checkout | `sales_handlers.go` meta warnings, `storefront_handlers.go` |
| G-23 | Customer PO number, delivery address and shipping terms on sales orders, with admin form and detail | `0041_order_references.sql`, `Orders.tsx` |
| G-31 | Customer PO, delivery address and shipping terms captured at storefront checkout | `Storefront.tsx`, storefront order API |
| G-34 (partial) | Buyer forgot/reset password with hashed, single-use, expiring tokens and session revocation. Email delivery of the reset link still depends on an outbound email provider | `0042_customer_password_resets.sql`, `CustomerPortal.tsx` |
| G-111 | Retention worker removes expired staff/buyer/portal sessions, used reset tokens, read notifications older than 90 days and audit logs older than two years | `internal/scheduler/retention.go`, `retention_test.go` |
| G-29 | Product availability (`in stock`, `made to order`, `out of stock`) and per-product lead time, shown/filtered on the storefront and editable in the catalogue | `0043_buyer_experience.sql`, `catalog_handlers.go`, `Storefront.tsx`, `Inventory.tsx` |
| G-30 (partial) | Deposit percentage in storefront settings and a hosted deposit link for signed-in buyers after checkout/from portal order detail. Requires an enabled payment provider | `storefront_handlers.go`, `customer_portal_handlers.go`, `Storefront.tsx`, `CustomerPortal.tsx` |
| G-33 | In-app buyer notifications via an order-status trigger, unread state per buyer account, notification feed and mark-read | `0043_buyer_experience.sql`, `CustomerPortal.tsx`, `customer_portal_test.go` |
| G-35 (implemented) | Company buyer accounts with owner/buyer/viewer roles, team list, invitations, resend/revoke, invitation email status, role changes and removal | `0043_buyer_experience.sql`, `customer_team_handlers.go`, `CustomerPortal.tsx`. Invitation delivery requires SMTP configuration. |
| G-34/G-35 delivery | Buyer transactional email outbox and worker with templates for password reset, team invitation and order-status emails; storefront links open the reset/invite flow directly | `0044_buyer_email_outbox.sql`, `internal/notify/buyer_email.go`, `buyer_email_test.go` |
| G-01/G-04 (partial) | Self-service subscription checkout with plan selection, coupon-aware pricing, hosted provider checkout, zero-value activation and webhook-driven activation | `0045_subscription_checkout.sql`, `subscription_checkout_handlers.go`, Settings → Plan |
| G-02 (partial) | SaaS subscription invoices generated on activation and renewal, listed in Settings → Plan | `0046_subscription_invoices.sql`, `handleListSubscriptionInvoices` |
| G-03 (partial) | Renewal worker marks active subscriptions past due, issues renewal invoices, creates dunning notifications/events every three days; cancel-at-period-end and resume in Settings | `internal/scheduler/lifecycle.go`, `handleSubscriptionCancel/Resume` |
| G-43 (partial) | Copy-previous-production-day action that duplicates the latest posted day onto a chosen date | `handleCopyProductionDay`, Production toolbar |
| G-07 (implemented) | Support tickets, SLA policies, breach tracking and tenant/platform SLA reporting | `0122_support_sla.sql`, `support_handlers.go`, `Support.tsx`, status page |
| G-08 (implemented) | Time-boxed, reason-required, audited platform-admin impersonation with a session marker and exit flow | `identity.StartImpersonation`, `platform_impersonation_handlers.go`, Platform console, Workspace banner |
| G-109 (partial) | Trust-centre status endpoint, control mapping and honest `not_certified` state | `compliance_handlers.go`, Settings → Compliance |
| G-110 (implemented) | DPA template, versioned acceptance, subprocessor disclosure and platform review | `0050_trust_pack.sql`, `docs/DPA.md`, `docs/SUBPROCESSORS.md`, Settings → Compliance |
| G-112 (implemented) | Data-subject export/delete/anonymise workflow with audit and retention notes | `compliance_handlers.go`, `data_subject_requests`, Settings → Compliance |
| G-113 (implemented) | Audit coverage for buyer sign-in, staff exports, GSTR-1 export, DPAs, DSARs, support and impersonation | `audit_logs`, portal/export/GST handlers |
| G-114 (partial) | Public status page, component health, incident history and audited incident communication; platform console to publish incidents and updates | `0051_status_incidents.sql`, `status_incident_handlers.go`, `StatusPage.tsx`, Platform → Status & incidents |
| G-01/G-03/G-04 (implemented) | Automatic subscription charging with 1/3/7-day retry, charge-attempt history, manual retry, webhook settlement and invoice retry fields | `0052_subscription_charges.sql`, `internal/billing/charger.go`, `subscription_charge_handlers.go`, `lifecycle.go`, Settings → Plan |
| G-44 (implemented) | Production Gantt with drag scheduling and conflict detection | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-40 (implemented) | Storefront localisation and multi-currency display/checkout | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-62 (implemented) | Worker self-service attendance, assigned work and payslip summaries | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-67 (implemented) | Skill matrix and training records | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-45 (implemented) | Production bottleneck, delay and at-risk alerts | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-48 (implemented) | Rework cost, reason codes and root-cause analytics | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-50 (implemented) | Subcontract bill reconciliation and vendor quality report | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-111 (implemented) | Legal holds that pause retention deletion by scope | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-69 (implemented) | Inspection photo evidence, annotations and CAPA actions | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-56 (implemented) | RFQs and supplier quote comparison with award | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-68 (implemented) | AQL sampling plans and measurement capture | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-52 (implemented) | Warehouse bins, bin-level stock and directed put-away | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-59 (implemented) | Landed-cost entries and freight allocation by value or quantity | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-57 (implemented) | Amount-band purchase approval matrix with sequential steps | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-46 (implemented) | Planned-versus-actual production reporting by stage/product/machine/worker | `production_plan_actual_handlers.go`, Reports → Operations |
| G-96 (implemented) | Mobile card tables, touch-sized forms and bottom-sheet dialogs | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-73 (implemented) | Customer complaint workflow and return-quality analytics | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 (implemented) | Vehicle allocation and multi-stop delivery route planning | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-70 (implemented) | Dispatch test certificates and compliance documents with buyer portal download | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-63 (implemented) | Biometric attendance devices, punch ingest and CSV import | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-61 (implemented) | Cycle-count schedules and variance approval workflow | `0092_cycle_counts.sql`, `cycle_count_handlers.go`, `inventory_handlers.go`, Inventory counts UI |
| G-53 (implemented) | Lot expiry alerts, scheduled notifications and FEFO issue | `0091_lot_expiry.sql`, `lot_handlers.go`, `scheduler/expiry.go`, `LotExpiry.tsx` |
| G-58 (implemented) | Purchase returns with stock movement, supplier debit notes and bill application | `0090_purchase_returns.sql`, `purchase_return_handlers.go`, `PurchaseReturns.tsx` |
| G-55 (implemented) | Reorder suggestions with preferred suppliers and draft PO generation | `0089_reorder_automation.sql`, `reorder_handlers.go`, `ReorderSuggestions.tsx` |
| G-60 (implemented) | Supplier scorecards with OTIF, rejection, lead time and price trend | `supplier_scorecard_handlers.go`, `Reports.tsx` |
| G-82 (implemented) | Customer advance receipts and application to open invoices | `0088_customer_advances.sql`, `advance_handlers.go`, `CustomerAdvances.tsx` |
| G-81 (implemented) | Dunning rules, scheduled/manual reminder runs, email queue, in-app notifications and log | `0087_dunning.sql`, `internal/dunning/processor.go`, `scheduler/dunning.go`, `dunning_handlers.go`, `DunningSettings.tsx` |
| G-118 (implemented) | Multi-country tax regimes with invoice snapshots, VAT summary and tax profile settings | `0086_tax_regimes.sql`, `tax_regime_handlers.go`, `billing_handlers.go`, `TaxRegimeSettings.tsx` |
| G-119 (implemented) | en/hi/ta/gu interface localisation with persisted tenant locale and language picker | `i18n.tsx`, `LanguageSettings.tsx`, `tenant_config_handlers.go`, `scripts/check-i18n.mjs` |
| G-99 (implemented) | Global keyboard shortcuts with navigation, search, new-order, sidebar toggle and help dialog | `shortcuts.ts`, `ShortcutHelp.tsx`, `Workspace.tsx`, `scripts/check-shortcuts.mjs` |
| G-100 (implemented) | Shared loading/error/empty states, error boundary and offline/reconnect banners | `PageState.tsx`, `ErrorBoundary.tsx`, `PWA.tsx`, `scripts/check-page-states.mjs` |
| G-103 (implemented) | Hardware device registry, token ingest, barcode resolution, weighbridge readings and machine status capture | `0085_hardware_devices.sql`, `hardware_handlers.go`, `HardwareSettings.tsx` |
| G-104 (implemented) | Shopify / WooCommerce order import with dedupe and run history | `0084_commerce_integrations.sql`, `commerce_handlers.go`, `integrations/commerce.go`, `CommerceSettings.tsx` |
| G-102 (implemented) | Courier booking, tracking pulls and inbound tracking webhooks for Shiprocket/Delhivery/generic | `0083_courier_tracking.sql`, `courier_handlers.go`, `integrations/courier.go`, `CourierSettings.tsx`, Orders delivery actions |
| G-101 (implemented) | Zoho Books / QuickBooks journal connectors with mapping, dry run, dedupe and run history | `0081_accounting_connectors.sql`, `0082_accounting_integration_category.sql`, `accounting_connector_handlers.go`, `integrations/accounting.go`, `AccountingConnectorSettings.tsx` |
| G-108 (implemented) | Two-way Google/Outlook calendar write-back with local events and remote deletion | `0080_calendar_writeback.sql`, `calendar_writeback_handlers.go`, `integrations/calendar.go`, `LocalCalendarEvents.tsx` |
| G-105 (implemented) | Inbound email/WhatsApp/webhook channels creating or updating orders | `0079_inbound_channels.sql`, `inbound_channel_handlers.go`, `InboundChannelSettings.tsx` |
| G-120 (implemented) | Industry production-route templates applied as editable routes | `0078_vertical_templates.sql`, `vertical_template_handlers.go`, `VerticalTemplateSettings.tsx` |
| G-98 (implemented) | Dark mode, theme persistence, skip link, focus-visible styles and reduced-motion support | `theme.ts`, `ThemeToggle.tsx`, `styles.css`, `scripts/check-a11y.mjs` |
| G-107 (implemented) | Payment refunds and partial refunds with provider gate and paid-amount adjustment | `0077_payment_refunds.sql`, `payment_refund_handlers.go`, Billing invoice detail |
| G-116 (implemented) | Feature flags with plan targeting, percentage rollout, tenant overrides and evaluation API | `0076_feature_flags.sql`, `feature_flag_handlers.go`, Platform → Feature flags |
| G-90 (implemented) | Customer, product-line and order profitability drill-down with proportional cost allocation | `handleProfitabilityReport`, Reports → Operations → Profitability |
| G-88 (implemented) | Monthly sales budgets, actual vs target/budget variance and run-rate forecast | `0075_sales_budgets.sql`, `sales_performance_handlers.go`, Reports → Sales performance |
| G-87 (implemented) | Custom report builder with preview, aggregation, grouping and saved shared reports | `0074_custom_reports.sql`, `custom_report_handlers.go`, `CustomReportBuilder.tsx` |
| G-85 (implemented) | Invoice template designer with default template applied to PDFs | `0073_invoice_templates.sql`, `invoice_template_handlers.go`, `InvoiceTemplateSettings.tsx`, invoice PDF |
| G-92 (implemented) | Period-over-period metric anomaly report with severity | `anomaly_handlers.go`, Reports → Anomalies |
| G-93 (implemented) | NDJSON warehouse exports and email delivery of scheduled exports | `warehouse_export_handlers.go`, `scheduler/worker.go`, `settings_handlers.go`, Settings → Data |
| G-83 (implemented) | Exchange rates, FX invoice/receipt amounts and realized FX gain/loss | `0071_multicurrency.sql`, `currency_handlers.go`, Billing invoice form, Reports → FX gain / loss |
| G-91 (implemented) | Buyer retention cohorts and repeat rate report | `cohort_handlers.go`, Reports → Buyer cohorts |
| G-89 (implemented) | Cash-flow calendar from invoice dues, supplier bills, payroll and expenses | `cash_flow_handlers.go`, Reports → Cash flow |
| G-95 (implemented) | Per-user table column preferences, bulk selection and bulk order cancellation | `0070_table_preferences.sql`, `table_preference_handlers.go`, `Orders.tsx` |
| G-106 (implemented) | Tenant webhook subscriptions, signed delivery worker, retries and delivery log | `0069_webhooks.sql`, `internal/webhooks/worker.go`, `webhook_subscription_handlers.go`, `WebhookSettings.tsx` |
| G-80 (implemented) | Webhook-driven automatic receipts and invoice allocation | `0068_auto_receipts.sql`, `auto_receipt_handlers.go`, payment webhook |
| G-78 (implemented) | TDS/TCS rules, invoice TCS, supplier-bill TDS and withholding register | `0067_withholding.sql`, `withholding_handlers.go`, Billing invoice detail, Reports → Operations |
| G-84 (implemented) | Balanced accounting ledger CSV and Tally XML export with audited downloads | `accounting_export_handlers.go`, Reports → Accounting export |
| G-79 (implemented) | Bank statement CSV import, automatic receipt/expense matching and line ignore | `0066_bank_reconciliation.sql`, `bank_reconciliation_handlers.go`, Billing → Reconciliation |
| G-51 (implemented) | Barcode lookup, Code128 label printing and scan-based stock issue | `0065_barcodes.sql`, `barcode_handlers.go`, `Inventory.tsx` |
| G-65 (implemented) | Worker advances/loans, payroll adjustments, net recalculation and payslip breakdown | `0064_payroll_adjustments.sql`, `payroll_adjustment_handlers.go`, `Workforce.tsx` |
| G-64 (implemented) | Payslip PDF per payroll line and employee statement PDF across runs | `payroll_pdf_handlers.go`, `Workforce.tsx` |
| G-114 (implemented) | SIEM export, alert rules/events, signed alert webhook, status page and incident communication | `0063_alerting.sql`, `internal/alerts/worker.go`, `alert_handlers.go`, Platform → Security alerts |
| G-47/G-97 (implemented) | Installable PWA with manifest, icons, service worker, offline shell, offline banner, install prompt and worker queue | `web/public/manifest.webmanifest`, `sw.js`, `offline.html`, `src/PWA.tsx`, `scripts/check-pwa.mjs` |
| G-76/G-77 (implemented) | Provider-gated e-invoice/e-way bill submission lifecycle with callback tracking, retry, cancel and invoice UI | `0062_gst_submission_tracking.sql`, `gst_submission_handlers.go`, `Billing.tsx` |
| G-02 (implemented) | Plan-level GST, taxed checkout totals, CGST/SGST/IGST split on SaaS invoices, platform plan tax fields | `0061_plan_gst.sql`, `subscription_checkout_handlers.go`, `lifecycle.go`, Platform plan UI, Settings → Plan |
| G-15 (implemented) | Guided opening balances for stock, receivables and payables with draft, posting and opening stock transaction | `0060_opening_balances.sql`, `opening_balance_handlers.go`, `OpeningBalances.tsx` |
| G-16 (implemented) | Master-data quality dashboard with counts, samples and severity | `data_quality_handlers.go`, Reports → Data quality |
| G-13/G-14 (implemented) | Contextual help topics, role guides, completion tracking and optional sample customer/order | `0059_help_guides.sql`, `help_handlers.go`, `HelpPanel.tsx` |
| G-75 (implemented) | GSTR-3B outward tax, ITC split by supplier state, net payable and CSV export | `buildGSTR3B` in `gst_handlers.go`, Reports → GST / GSTR-1 |
| G-36 (implemented) | Saved carts, reorder and draft orders with staff notification | `0120_saved_carts.sql`, `portal_cart_handlers.go`, `PortalCarts.tsx` |
| G-37 (implemented) | Buyer change/cancel requests with staff decision, buyer notifications and audited cancellation | `0058_order_change_requests.sql`, `order_request_handlers.go`, `Portal.tsx`, `Orders.tsx` |
| G-26 (implemented) | Sales targets with rep/territory attribution, achieved revenue, commission and progress | `0057_sales_targets.sql`, `sales_target_handlers.go`, `Reports.tsx`, `Orders.tsx` |
| G-25 (implemented) | Order status board, list/board toggle and reusable private/shared saved views | `0056_saved_views.sql`, `saved_view_handlers.go`, `Orders.tsx` |
| G-39/G-72 (implemented) | Shipment tracking events, POD capture, packing-list PDF and buyer portal shipment timeline | `0055_shipment_tracking.sql`, `shipment_handlers.go`, `Orders.tsx`, `Portal.tsx` |
| G-38 (implemented) | Per-order buyer-supplier messaging with buyer portal thread, staff replies, notifications and audit | `0054_order_messages.sql`, `order_message_handlers.go`, `Portal.tsx`, `Orders.tsx` |
| G-19/G-20 (implemented) | Customer address and contact CRUD plus a communication/follow-up log in the customer drawer | `customer_profile_handlers.go`, `0053_customer_comms.sql`, `Customers.tsx` |
| G-24 (implemented) | Branded order confirmation PDF and buyer email queue with sent timestamp and communication entry | `order_confirmation_handlers.go`, `buyer_email.go`, `Orders.tsx` |
| G-42/G-43 (implemented) | Worker assigned-work portal, multi-row quick grid, transactional bulk production endpoint and offline queue flush | `0047_worker_portal.sql`, `handleBulkProductionEntries`, `Production.tsx`, `WorkerPortal.tsx` |
| G-42 (partial) | Worker PIN login with 12-hour sessions, stage assignment per worker, worker portal at `/worker`, assigned/open stage list and production entry | `0047_worker_portal.sql`, `worker_portal_handlers.go`, `WorkerPortal.tsx`, `Workforce.tsx`, `Production.tsx` |
| G-75/G-76/G-77 (partial) | GST tax split on invoices, GSTR-1 JSON/CSV export, period closing, e-invoice/e-way bill payloads with provider readiness gate and submission queue | `0048_gst_compliance.sql`, `gst_handlers.go`, Reports → GST / GSTR-1, Settings → Operations |

### Still open from the P0 list

- G-02/G-03: invoices, renewal invoices, dunning notifications and cancel/resume are in place; automatic payment retry and provider subscription charging remain open.
- G-30: deposit links are implemented but depend on each tenant having an enabled payment provider; buyer email/WhatsApp notifications are still open.
- G-34/G-35: buyer email verification and MFA remain open; transactional email delivery requires SMTP credentials.
- G-42/G-43: worker login, assigned work and bulk/offline production entry.
- G-75 to G-77: GSTR-1 (partial), e-invoice and e-way bill (partial); GSTR-3B filing, real IRN/QR and EWB generation need a configured GSP provider.
- G-07: public status page and SLA reporting remain; ticket threading is in place.
- G-08: implemented; consent capture at the tenant level can be added if required.
- G-110, G-112, G-113: DPA set, DSAR tooling and broader audit coverage (implemented).
- G-114: status page and incident communication implemented; external SIEM/on-call remains.
- The row-by-row ledger is `docs/GAP_AUDIT.md` (120 rows: 13/15/92 implemented/partial/open before the G-114 update).

These require either a larger schema/product decision (buyer company accounts, worker identity), statutory integrations (GST/e-invoice/e-way credentials), or operational processes (audit, DPAs, support) rather than a single code change.
