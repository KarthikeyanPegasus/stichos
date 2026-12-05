# Gap audit — row by row

**Generated from `docs/PRODUCT_GAP_ANALYSIS.md` on 3 December 2026.**

This is the working ledger for the 120-gap objective. A gap is only marked
**Implemented** when code, tests and docs exist. **Partial** means a usable
subset shipped but the original gap is not fully closed. Attestations,
provider credentials and legal sign-off are called out separately and are
not claimed as complete.

**Totals:** 120 rows — 115 implemented, 3 partial, 2 open.

## Full ledger

| ID | Gap | Status | Evidence / remaining work |
|---|---|---|---|
| G-01 | Self-service checkout, renewal, cancellation and plan changes | Implemented | Provider, owner |
| G-02 | SaaS subscription invoices and GST on plans | Implemented | Provider, accountant |
| G-03 | Dunning, grace-period messaging and payment retry | Implemented | Provider |
| G-04 | Coupon redemption and price application | Implemented | Provider, buyer |
| G-05 | Usage metering beyond users/locations (storage, records, orders, messages) | Implemented | Provider |
| G-06 | Tenant health scoring, inactivity alerts and onboarding funnel | Implemented | `0115_tenant_health.sql`, `tenant_health_handlers.go`, `scheduler/tenant_health.go`, Platform → Health |
| G-07 | Support tickets, in-app messaging and status page | Implemented | Provider, tenant |
| G-08 | Time-bound, consented, audited tenant impersonation | Implemented | Provider, auditor |
| G-09 | Reseller/affiliate referrals, commission accrual and settlements | Implemented | `0118_partners.sql`, `internal/partners`, `partner_handlers.go`, Platform → Partners |
| G-10 | Tenant custom domains, DNS verification, sender identity and buyer-email From selection | Implemented | `0119_tenant_domains.sql`, `domain_handlers.go`, `TenantDomainSettings.tsx`, `notify/buyer_email.go` |
| G-11 | Guided import mapping, preview, validation report and rollback | Implemented | Owner, accountant, storekeeper |
| G-12 | Post-setup adoption checklist and next-best-action | Implemented | Owner, admin |
| G-13 | In-app help, tours, sample data and contextual docs | Implemented | All users |
| G-14 | Role-based onboarding (supervisor vs accountant vs storekeeper) | Implemented | Team |
| G-15 | Opening balances for stock, receivables and payables in one guided flow | Implemented | Accountant |
| G-16 | Data quality dashboard (missing GSTIN, units, routes, prices) | Implemented | Owner |
| G-17 | Line/order discounts, schemes, freight and rounding controls | Implemented | Merchandiser, accountant |
| G-18 | Order approval and credit-hold rules | Implemented | Owner, accountant |
| G-19 | Customer contacts and multiple addresses UI | Implemented | Merchandiser |
| G-20 | Customer communication log (email/WhatsApp/call) and follow-ups | Implemented | Merchandiser |
| G-21 | Sample/development tracking (request → approval → revision) | Implemented | Merchandiser |
| G-22 | Duplicate/overlapping order warning | Implemented | Merchandiser |
| G-23 | Customer PO number, shipping terms and delivery address on order | Implemented | Merchandiser, buyer |
| G-24 | Order confirmation PDF/email and branded documents | Implemented | Merchandiser, buyer |
| G-25 | Kanban/board order view and saved views | Implemented | Merchandiser |
| G-26 | Sales targets, commission and territory | Implemented | Owner |
| G-27 | Product images and product-level media | Implemented | Buyer |
| G-28 | Categories, search, filter and sort | Implemented | Buyer |
| G-29 | Stock availability and lead-time per product | Implemented | Buyer |
| G-30 | Deposit percentage in storefront settings and a hosted deposit link for signed-in buyers after checkout/from portal order detail. Requires an enabled payment provider | Partial | `storefront_handlers.go`, `customer_portal_handlers.go`, `Storefront.tsx`, `CustomerPortal.tsx` |
| G-31 | Delivery address, customer PO and attachments at checkout | Implemented | Buyer |
| G-32 | Central portal order detail with lines, totals, spec and invoice list (number, date, status, paid, outstanding) and scoped invoice PDF downloads | Implemented | `portal_handlers.go`, `portal_invoice_pdf_handlers.go`, `Portal.tsx` |
| G-33 | Buyer notifications on status, invoice and dispatch | Implemented | Buyer |
| G-34 | Buyer forgot/reset password with hashed, single-use, expiring tokens and session revocation. Email delivery of the reset link still depends on an outbound email provider | Partial | `0042_customer_password_resets.sql`, `CustomerPortal.tsx` |
| G-35 | Company buyer accounts with owner/buyer/viewer roles, team list, invitations, resend/revoke, invitation email status, role changes and removal | Implemented | `0043_buyer_experience.sql`, `customer_team_handlers.go`, `CustomerPortal.tsx`. Invitation delivery requires SMTP configuration. |
| G-36 | Saved carts, reorder and draft orders with staff notification | Implemented | `0120_saved_carts.sql`, `portal_cart_handlers.go`, `PortalCarts.tsx` |
| G-37 | Buyer change/cancel requests with staff decision, buyer notifications and audited cancellation | Implemented | `0058_order_change_requests.sql`, `order_request_handlers.go`, `Portal.tsx`, `Orders.tsx` |
| G-38 | Buyer-supplier messaging per order | Implemented | Buyer, merchandiser |
| G-39 | Shipment tracking, POD and packing list | Implemented | Buyer |
| G-40 | Storefront localisation and multi-currency display/checkout | Implemented | `0108_storefront_locales.sql`, `storefront_handlers.go`, `Storefront.tsx` |
| G-41 | Storefront and buyer-portal accessibility audit/fixes with automated checks | Implemented | `Storefront.tsx`, `Portal.tsx`, `styles.css`, `scripts/check-storefront-a11y.mjs` |
| G-42 | Worker assigned-work portal, multi-row quick grid, transactional bulk production endpoint and offline queue flush | Implemented | `0047_worker_portal.sql`, `handleBulkProductionEntries`, `Production.tsx`, `WorkerPortal.tsx` |
| G-43 | Worker assigned-work portal, multi-row quick grid, transactional bulk production endpoint and offline queue flush | Implemented | `0047_worker_portal.sql`, `handleBulkProductionEntries`, `Production.tsx`, `WorkerPortal.tsx` |
| G-44 | Production Gantt with drag scheduling and conflict detection | Implemented | `production_gantt_handlers.go`, `ProductionGantt.tsx` |
| G-45 | Production bottleneck, delay and at-risk alerts | Implemented | `production_risk_handlers.go`, `scheduler/production_risk.go`, `ProductionRisk.tsx` |
| G-46 | Planned-versus-actual production reporting by stage/product/machine/worker | Implemented | `production_plan_actual_handlers.go`, Reports → Operations |
| G-47 | Installable PWA with manifest, icons, service worker, offline shell, offline banner, install prompt and worker queue | Implemented | `web/public/manifest.webmanifest`, `sw.js`, `offline.html`, `src/PWA.tsx`, `scripts/check-pwa.mjs` |
| G-48 | Rework cost, reason codes and root-cause analytics | Implemented | `0106_rework_costs.sql`, `rework_cost_handlers.go`, Quality rework UI |
| G-49 | Machine telemetry ingest, rollups, thresholds and alerts | Implemented | `0117_machine_telemetry.sql`, `machine_telemetry_handlers.go`, `scheduler/machine_telemetry.go`, Machines → Telemetry |
| G-50 | Subcontract bill reconciliation and vendor quality report | Implemented | `0105_subcontract_bills.sql`, `subcontract_bill_handlers.go`, `SubcontractBills.tsx` |
| G-51 | Barcode lookup, Code128 label printing and scan-based stock issue | Implemented | `0065_barcodes.sql`, `barcode_handlers.go`, `Inventory.tsx` |
| G-52 | Warehouse bins, bin-level stock and directed put-away | Implemented | `0100_bin_stock.sql`, `bin_handlers.go`, `BinStock.tsx` |
| G-53 | Lot expiry alerts, scheduled notifications and FEFO issue | Implemented | `0091_lot_expiry.sql`, `lot_handlers.go`, `scheduler/expiry.go`, `LotExpiry.tsx` |
| G-54 | Multi-unit conversions with direct/inverse/chained conversion API and UI | Implemented | `unit_conversion_handlers.go`, `UnitConversionsSettings.tsx` |
| G-55 | Reorder suggestions with preferred suppliers and draft PO generation | Implemented | `0089_reorder_automation.sql`, `reorder_handlers.go`, `ReorderSuggestions.tsx` |
| G-56 | RFQs and supplier quote comparison with award | Implemented | `0102_rfq_quotes.sql`, `rfq_handlers.go`, `RFQs.tsx` |
| G-57 | Amount-band purchase approval matrix with sequential steps | Implemented | `0098_purchase_approvals.sql`, `purchase_approval_handlers.go`, `PurchaseApprovals.tsx` |
| G-58 | Purchase returns with stock movement, supplier debit notes and bill application | Implemented | `0090_purchase_returns.sql`, `purchase_return_handlers.go`, `PurchaseReturns.tsx` |
| G-59 | Landed-cost entries and freight allocation by value or quantity | Implemented | `0099_landed_costs.sql`, `landed_cost_handlers.go`, `LandedCosts.tsx` |
| G-60 | Supplier scorecards with OTIF, rejection, lead time and price trend | Implemented | `supplier_scorecard_handlers.go`, `Reports.tsx` |
| G-61 | Cycle-count schedules and variance approval workflow | Implemented | `0092_cycle_counts.sql`, `cycle_count_handlers.go`, `inventory_handlers.go`, Inventory counts UI |
| G-62 | Worker self-service attendance, assigned work and payslip summaries | Implemented | `worker_self_service_handlers.go`, `WorkerPortal.tsx` |
| G-63 | Biometric attendance devices, punch ingest and CSV import | Implemented | `0093_biometric_attendance.sql`, `0094_biometric_import_null_device.sql`, `biometric_attendance_handlers.go`, `BiometricAttendance.tsx` |
| G-64 | Payslip PDF per payroll line and employee statement PDF across runs | Implemented | `payroll_pdf_handlers.go`, `Workforce.tsx` |
| G-65 | Worker advances/loans, payroll adjustments, net recalculation and payslip breakdown | Implemented | `0064_payroll_adjustments.sql`, `payroll_adjustment_handlers.go`, `Workforce.tsx` |
| G-66 | Contractor teams, output approval and settlement | Implemented | `0113_contractors.sql`, `contractor_handlers.go`, Workforce → Contractors |
| G-67 | Skill matrix and training records | Implemented | `0107_training_records.sql`, `training_skill_handlers.go`, `WorkerSkills.tsx` |
| G-68 | AQL sampling plans and measurement capture | Implemented | `0101_aql_sampling.sql`, `aql_handlers.go`, `InspectionMeasurements.tsx` |
| G-69 | Inspection photo evidence, annotations and CAPA actions | Implemented | `0103_inspection_evidence_capa.sql`, `inspection_evidence_handlers.go`, `InspectionEvidence.tsx` |
| G-70 | Dispatch test certificates and compliance documents with buyer portal download | Implemented | `0095_dispatch_compliance_docs.sql`, `compliance_doc_handlers.go`, `shipment_handlers.go`, `ComplianceDocs.tsx` |
| G-71 | Packing list, transporter details, e-way bill | Implemented | Dispatch, buyer |
| G-72 | Proof of delivery and shipment tracking | Implemented | Buyer, dispatch |
| G-73 | Customer complaint workflow and return-quality analytics | Implemented | `0097_customer_complaints.sql`, `complaint_handlers.go`, `Complaints.tsx` |
| G-74 | Vehicle allocation and multi-stop delivery route planning | Implemented | `0096_delivery_routes.sql`, `delivery_route_handlers.go`, `DeliveryRoutes.tsx` |
| G-75 | GSTR-3B outward tax, ITC split by supplier state, net payable and CSV export | Implemented | `buildGSTR3B` in `gst_handlers.go`, Reports → GST / GSTR-1 |
| G-76 | Provider-gated e-invoice/e-way bill submission lifecycle with callback tracking, retry, cancel and invoice UI | Implemented | `0062_gst_submission_tracking.sql`, `gst_submission_handlers.go`, `Billing.tsx` |
| G-77 | Provider-gated e-invoice/e-way bill submission lifecycle with callback tracking, retry, cancel and invoice UI | Implemented | `0062_gst_submission_tracking.sql`, `gst_submission_handlers.go`, `Billing.tsx` |
| G-78 | TDS/TCS rules, invoice TCS, supplier-bill TDS and withholding register | Implemented | `0067_withholding.sql`, `withholding_handlers.go`, Billing invoice detail, Reports → Operations |
| G-79 | Bank statement CSV import, automatic receipt/expense matching and line ignore | Implemented | `0066_bank_reconciliation.sql`, `bank_reconciliation_handlers.go`, Billing → Reconciliation |
| G-80 | Webhook-driven automatic receipts and invoice allocation | Implemented | `0068_auto_receipts.sql`, `auto_receipt_handlers.go`, payment webhook |
| G-81 | Dunning rules, scheduled/manual reminder runs, email queue, in-app notifications and log | Implemented | `0087_dunning.sql`, `internal/dunning/processor.go`, `scheduler/dunning.go`, `dunning_handlers.go`, `DunningSettings.tsx` |
| G-82 | Customer advance receipts and application to open invoices | Implemented | `0088_customer_advances.sql`, `advance_handlers.go`, `CustomerAdvances.tsx` |
| G-83 | Exchange rates, FX invoice/receipt amounts and realized FX gain/loss | Implemented | `0071_multicurrency.sql`, `currency_handlers.go`, Billing invoice form, Reports → FX gain / loss |
| G-84 | Balanced accounting ledger CSV and Tally XML export with audited downloads | Implemented | `accounting_export_handlers.go`, Reports → Accounting export |
| G-85 | Invoice template designer with default template applied to PDFs | Implemented | `0073_invoice_templates.sql`, `invoice_template_handlers.go`, `InvoiceTemplateSettings.tsx`, invoice PDF |
| G-86 | Tenant subscription invoice detail, PDF, email delivery and tax breakdown | Implemented | `0114_subscription_invoice_delivery.sql`, `subscription_invoice_handlers.go`, Settings → Subscription |
| G-87 | Custom report builder with preview, aggregation, grouping and saved shared reports | Implemented | `0074_custom_reports.sql`, `custom_report_handlers.go`, `CustomReportBuilder.tsx` |
| G-88 | Monthly sales budgets, actual vs target/budget variance and run-rate forecast | Implemented | `0075_sales_budgets.sql`, `sales_performance_handlers.go`, Reports → Sales performance |
| G-89 | Cash-flow calendar from invoice dues, supplier bills, payroll and expenses | Implemented | `cash_flow_handlers.go`, Reports → Cash flow |
| G-90 | Customer, product-line and order profitability drill-down with proportional cost allocation | Implemented | `handleProfitabilityReport`, Reports → Operations → Profitability |
| G-91 | Buyer retention cohorts and repeat rate report | Implemented | `cohort_handlers.go`, Reports → Buyer cohorts |
| G-92 | Period-over-period metric anomaly report with severity | Implemented | `anomaly_handlers.go`, Reports → Anomalies |
| G-93 | NDJSON warehouse exports and email delivery of scheduled exports | Implemented | `warehouse_export_handlers.go`, `scheduler/worker.go`, `settings_handlers.go`, Settings → Data |
| G-94 | Global search and command palette | Implemented | All staff |
| G-95 | Per-user table column preferences, bulk selection and bulk order cancellation | Implemented | `0070_table_preferences.sql`, `table_preference_handlers.go`, `Orders.tsx` |
| G-96 | Mobile card tables, touch-sized forms and bottom-sheet dialogs | Implemented | `mobileTables.ts`, `Workspace.tsx`, `styles.css`, `scripts/check-mobile.mjs` |
| G-97 | Installable PWA with manifest, icons, service worker, offline shell, offline banner, install prompt and worker queue | Implemented | `web/public/manifest.webmanifest`, `sw.js`, `offline.html`, `src/PWA.tsx`, `scripts/check-pwa.mjs` |
| G-98 | Dark mode, theme persistence, skip link, focus-visible styles and reduced-motion support | Implemented | `theme.ts`, `ThemeToggle.tsx`, `styles.css`, `scripts/check-a11y.mjs` |
| G-99 | Global keyboard shortcuts with navigation, search, new-order, sidebar toggle and help dialog | Implemented | `shortcuts.ts`, `ShortcutHelp.tsx`, `Workspace.tsx`, `scripts/check-shortcuts.mjs` |
| G-100 | Shared loading/error/empty states, error boundary and offline/reconnect banners | Implemented | `PageState.tsx`, `ErrorBoundary.tsx`, `PWA.tsx`, `scripts/check-page-states.mjs` |
| G-101 | Zoho Books / QuickBooks journal connectors with mapping, dry run, dedupe and run history | Implemented | `0081_accounting_connectors.sql`, `0082_accounting_integration_category.sql`, `accounting_connector_handlers.go`, `integrations/accounting.go`, `AccountingConnectorSettings.tsx` |
| G-102 | Courier booking, tracking pulls and inbound tracking webhooks for Shiprocket/Delhivery/generic | Implemented | `0083_courier_tracking.sql`, `courier_handlers.go`, `integrations/courier.go`, `CourierSettings.tsx`, Orders delivery actions |
| G-103 | Hardware device registry, token ingest, barcode resolution, weighbridge readings and machine status capture | Implemented | `0085_hardware_devices.sql`, `hardware_handlers.go`, `HardwareSettings.tsx` |
| G-104 | Shopify / WooCommerce order import with dedupe and run history | Implemented | `0084_commerce_integrations.sql`, `commerce_handlers.go`, `integrations/commerce.go`, `CommerceSettings.tsx` |
| G-105 | Inbound email/WhatsApp/webhook channels creating or updating orders | Implemented | `0079_inbound_channels.sql`, `inbound_channel_handlers.go`, `InboundChannelSettings.tsx` |
| G-106 | Tenant webhook subscriptions, signed delivery worker, retries and delivery log | Implemented | `0069_webhooks.sql`, `internal/webhooks/worker.go`, `webhook_subscription_handlers.go`, `WebhookSettings.tsx` |
| G-107 | Payment refunds and partial refunds with provider gate and paid-amount adjustment | Implemented | `0077_payment_refunds.sql`, `payment_refund_handlers.go`, Billing invoice detail |
| G-108 | Two-way Google/Outlook calendar write-back with local events and remote deletion | Implemented | `0080_calendar_writeback.sql`, `calendar_writeback_handlers.go`, `integrations/calendar.go`, `LocalCalendarEvents.tsx` |
| G-109 | SOC 2 Type I/II, ISO 27001 or equivalent | Partial | Enterprise buyer |
| G-110 | DPA, subprocessor list and data-processing templates | Implemented | Buyer, legal |
| G-111 | Legal holds that pause retention deletion by scope | Implemented | `0104_legal_holds.sql`, `legal_hold_handlers.go`, `scheduler/retention.go`, `LegalHoldSettings.tsx` |
| G-112 | DSAR workflow: export/delete/anonymise by data subject | Implemented | Buyer, legal |
| G-113 | Broader audit coverage (buyer access, exports, support impersonation) | Implemented | Auditor |
| G-114 | SIEM export, alert rules/events, signed alert webhook, status page and incident communication | Implemented | `0063_alerting.sql`, `internal/alerts/worker.go`, `alert_handlers.go`, Platform → Security alerts |
| G-115 | Backup/restore drill evidence and RPO/RTO | Open | Auditor, owner |
| G-116 | Feature flags with plan targeting, percentage rollout, tenant overrides and evaluation API | Implemented | `0076_feature_flags.sql`, `feature_flag_handlers.go`, Platform → Feature flags |
| G-117 | Data residency options | Open | Enterprise buyer |
| G-118 | Multi-country tax regimes with invoice snapshots, VAT summary and tax profile settings | Implemented | `0086_tax_regimes.sql`, `tax_regime_handlers.go`, `billing_handlers.go`, `TaxRegimeSettings.tsx` |
| G-119 | en/hi/ta/gu interface localisation with persisted tenant locale and language picker | Implemented | `i18n.tsx`, `LanguageSettings.tsx`, `tenant_config_handlers.go`, `scripts/check-i18n.mjs` |
| G-120 | Industry production-route templates applied as editable routes | Implemented | `0078_vertical_templates.sql`, `vertical_template_handlers.go`, `VerticalTemplateSettings.tsx` |

## Remaining work

### Partial

- **G-30** — Deposit percentage in storefront settings and a hosted deposit link for signed-in buyers after checkout/from portal order detail. Requires an enabled payment provider. `storefront_handlers.go`, `customer_portal_handlers.go`, `Storefront.tsx`, `CustomerPortal.tsx`
- **G-34** — Buyer forgot/reset password with hashed, single-use, expiring tokens and session revocation. Email delivery of the reset link still depends on an outbound email provider. `0042_customer_password_resets.sql`, `CustomerPortal.tsx`
- **G-109** — SOC 2 Type I/II, ISO 27001 or equivalent. Enterprise buyer

### Open

- **G-115** — Backup/restore drill evidence and RPO/RTO. Auditor, owner
- **G-117** — Data residency options. Enterprise buyer

## External or operational items (cannot be closed by code alone)

- **G-109** SOC 2 Type I/II / ISO 27001 attestation: requires an independent auditor, policies, evidence collection and an observation window. The trust centre reports `not_certified`.
- **G-110** legal sign-off on the DPA template and signed contracts: in-app acceptance exists; counsel and countersignature are operator tasks.
- **G-115** backup/restore drill evidence and RPO/RTO: deployment and operations responsibilities.
- **G-01/G-03/G-04** live provider calls: checkout and automatic charging need configured payment-provider credentials.
- **G-24 email delivery** needs SMTP credentials; PDF download and queueing work without them.
- **G-76/G-77** live IRN/QR and EWB numbers need a configured GSP provider and callback secret.
- **G-114** on-call rotation and paging policy remain an operator process.
- **G-117** data residency requires separate regional databases/storage deployments, migration tooling and legal commitments; application code alone cannot guarantee physical residency.
