# Security, SOC 2 and PII posture

**Last reviewed:** 14 December 2026

> **SOC 2 is an audit attestation, not a feature you can switch on.** This
> document maps the technical controls in Sewio to the AICPA Trust Services
> Criteria and records what an operator still has to do before an audit. Sewio
> does not claim to be SOC 2 certified by this document.

## 1. Data inventory and PII

| Data | Where it lives | Why we hold it | Notes |
|---|---|---|---|
| Staff account: email, name, phone, password hash, TOTP secret | `users` | Authentication and workspace access | Password hashes use bcrypt; TOTP secrets are sealed with AES-256-GCM when the encryption key is configured |
| Staff session: token hash, user agent, hashed IP | `sessions` | Session security and revocation | Raw tokens and raw IPs are never stored |
| Customer master: name, email, phone, GSTIN, credit terms | `customers` | Sales, billing, statutory records | GSTIN is business data; name/phone/email are PII |
| Customer portal account: email, bcrypt hash, display name | `customer_accounts` | Buyer sign-in and order history | Scoped per tenant |
| Buyer portal session: email, verified account IDs, token hash | `customer_sessions`, `portal_sessions` | Buyer authentication | Token is hashed; raw token only in an HttpOnly cookie |
| Sales orders, invoices, receipts, statements | `sales_orders`, `sales_invoices`, `customer_receipts` | Fulfilment, tax and accounting | Retained for statutory periods even after an account is deleted |
| Storefront content: copy, contact email/phone, images | `tenant_storefronts`, `attachments` | Public buyer portal | Contact details are intentionally public |
| Integration credentials (payment, calendar, notification) | `tenant_integrations.config` | Connecting provider accounts | **Encrypted at rest with AES-256-GCM** when `INTEGRATION_ENCRYPTION_KEY` is set; required in production |
| Uploaded documents and images | `attachments` + `UPLOAD_DIR` | Invoices, logos, QC evidence | Access requires authentication; public storefront images are allow-listed |
| Audit trail | `audit_logs` | Accountability for changes | Actor, action, entity, before/after, correlation id |
| Application logs | stdout / log collector | Operations and incident response | Request method, path, status, duration, correlation id; **no bodies or query strings with PII** |

### PII principles applied

- **Minimisation:** only fields needed for the workflow are collected. No buyer
  date of birth, national ID or payment card data is stored. Payments are
  handed to the provider; only provider references are kept.
- **Purpose limitation:** buyer contact details are used for the supplier's
  order relationship and portal authentication.
- **Access limitation:** tenant scoping, server-side RBAC, separate platform
  admin table and buyer sessions limited to their own customer record.
- **No PII in logs:** the access logger records the request path, not the query
  string or body. Error responses use generic messages; details are returned to
  the caller only where safe.
- **Erasure:** buyers can delete their portal account. Sign-in credentials,
  display name and email are tombstoned immediately; order and tax records stay
  with the supplier under their statutory retention obligation.
- **Export:** staff exports cover the core registers; customer statements and
  invoices print as PDFs. Data-subject requests can be fulfilled from these
  plus a documented operator runbook.

## 2. SOC 2 Trust Services Criteria mapping

### CC6 — Logical and physical access

| Criterion | Control in Sewio |
|---|---|
| CC6.1 logical access | Tenant-scoped queries, RLS policies, server-side permission checks on every staff route |
| CC6.2 registration/authorisation | Owner/member roles, invitations, per-tenant memberships, platform admins in a separate table |
| CC6.3 role-based access | Nine seeded roles plus custom roles; permissions enforced server-side, not just hidden in the UI |
| CC6.5 access removal | Membership suspension, session revocation on logout, account disable and buyer account deletion |
| CC6.6 external access | Split hosts (`auth`, `admin`, `superadmin`, `order`, `www`), CSRF double-submit, restrictive CORS |
| CC6.7 transmission | HTTPS/HSTS in production, Secure cookies, SameSite=Lax, HttpOnly session cookies |
| CC6.8 malicious software | Upload size limits, extension/MIME checks, optional malware-scan hook, raster-only public images |

### CC7 — System operations

| Criterion | Control in Sewio |
|---|---|
| CC7.1 detection | Correlation IDs, W3C trace IDs, Prometheus metrics, `/health/live` and `/health/ready` |
| CC7.2 monitoring | Structured JSON logs, rate-limit and cache fallbacks, integration connection checks |
| CC7.3 incident response | Runbook in this document; logs avoid PII so they can be shared with responders |
| CC7.4 response | Graceful shutdown, session revocation, no persistent plaintext credentials |

### CC8 — Change management

| Criterion | Control in Sewio |
|---|---|
| CC8.1 change control | Git history, CI for `go test`, `go vet`, `-race` (where configured), OpenAPI drift test and frontend build |
| CC8.2 change approval | Operator process responsibility; code review before merge |

### CC9 / A1 / C1 / P1

| Area | Control |
|---|---|
| Risk mitigation (CC9) | Tenant isolation tests, cross-tenant 404 tests, pessimistic stock/invoice checks |
| Availability (A1) | HTTP timeouts, graceful shutdown, Redis fallbacks, DB pool limits, cache for heavy aggregates |
| Confidentiality (C1) | Tenant scoping, encrypted integration credentials, private uploads, no public supplier directory |
| Privacy (P1) | Minimisation, erasure, export, public-contact transparency, retention guidance |

## 3. Controls added in this hardening pass

1. **Integration credentials and staff TOTP secrets encrypted at rest** with
   AES-256-GCM. Sealed values are versioned (`enc:v1:`) and legacy plaintext is
   still readable during migration. Production startup fails without
   `INTEGRATION_ENCRYPTION_KEY`.
2. **Per-email login throttling** on staff, storefront and central portal login,
   alongside the existing per-IP limiter.
3. **Hardened security headers**: CSP `default-src 'none'`, `frame-ancestors
   'none'`, HSTS in production, Permissions-Policy, COOP, CORP,
   X-Permitted-Cross-Domain-Policies and `Cache-Control: no-store` on API
   responses.
4. **Safer uploads and media**: only PNG/JPEG/GIF/WebP/AVIF render inline; SVG
   and other active formats are forced to download; public storefront media is
   restricted to images the storefront references and served with a sandbox CSP.
5. **Buyer account deletion** that revokes sessions and tombstones credentials
   while retaining statutory order history.
6. **Trusted-proxy-aware client IP handling**: `X-Forwarded-For` is ignored
   unless the immediate peer matches an operator-configured
   `TRUSTED_PROXY_CIDRS` network. The chain is walked from the proxy inward so
   client-supplied prefix values cannot spoof rate-limit or audit IPs. Leave
   this unset when the API is directly reachable.
7. **Patched dependencies**: Excelize and go-redis were upgraded to releases
   fixing reachable workbook denial-of-service flaws and a Redis advisory;
   `golang.org/x/net` was upgraded to address module advisories.
8. **Static-host security headers**: Cloudflare Pages publishes CSP, HSTS,
   `X-Frame-Options: DENY`, `frame-ancestors 'none'`, Referrer-Policy,
   Permissions-Policy and cross-origin policies from tracked `_headers`; the
   theme bootstrap is an external script so the CSP forbids inline scripts.
9. **Operations hardening**: `/metrics` rejects public proxied requests and
   accepts an explicit `METRICS_TOKEN`, platform-admin Bearer tokens, or direct
   loopback scrapes. Worker roles no longer receive broad `orders.view` access.
10. **Release gates**: the full PostgreSQL-backed Go suite is green on a fresh
    database, premium module/report routes return `402 FEATURE_DISABLED` on
    Starter, and CI runs the frontend build, static checks and a 500 kB entry
    bundle budget.
11. **Edge-aware rate limiting**: when the immediate peer is a configured
    trusted proxy, visitor identity prefers Cloudflare's `CF-Connecting-IP`
    (overwritten at the edge) before falling back to the `X-Forwarded-For`
    chain, so rotating edge addresses do not fragment login throttling keys.
    Cloudflare Web Analytics is explicitly allowed by the static-host CSP.
12. **Billing integrity**: direct plan changes via
    `/api/v1/settings/subscription/change` are restricted to platform
    administrators. Tenant owners must complete the paid checkout/activation
    flow; self-service upgrade/downgrade requests return `403 FORBIDDEN` and
    leave the subscription unchanged.
8. **Uploads excluded from source control** (`server/uploads/`) to avoid PII
   leaking through commits.
9. **Documented PII inventory and control mapping** (this file).

## 4. Configuration required for production

```env
APP_ENV=production
COOKIE_SECURE=true
COOKIE_DOMAIN=.example.com
INTEGRATION_ENCRYPTION_KEY=<openssl rand -base64 32>
DATABASE_URL=postgres://...?sslmode=require
REDIS_URL=rediss://...
FRONTEND_URL=https://admin-sewio.example.com
CORS_ALLOWED_ORIGINS=https://auth-sewio.example.com,https://admin-sewio.example.com,https://superadmin-sewio.example.com,https://sewio.example.com,https://order-sewio.example.com
PLATFORM_ADMIN_EMAILS=security@example.com
```

Also set `MALWARE_SCAN_COMMAND` where an antivirus binary is available,
`EXPOSE_DEV_TOKENS=false` (the default outside development), and real SMTP /
notification credentials.

## 5. Operator responsibilities (outside the application)

These are required for SOC 2 and cannot be provided by code alone:

- **TLS termination** with a modern cipher policy and automatic certificate
  renewal.
- **Disk and backup encryption** for Postgres, Redis and object storage.
- **Backups and restore drills** with documented RPO/RTO.
- **Secret management** for `INTEGRATION_ENCRYPTION_KEY`, database and Redis
  credentials; rotation procedure: decrypt with the old key, re-encrypt with the
  new key, deploy the new key, then destroy the old one.
- **A non-owner database role for the API** so PostgreSQL row-level security
  policies actually apply. A table owner bypasses RLS; migrations can run as the
  owner, but the serving role must not be the owner.
- **Access reviews** for platform admins, database access and cloud consoles.
- **Vulnerability management**: dependency scanning, container scanning, an
  annual penetration test and a remediation SLA.
- **Incident response**, breach notification and customer communication
  procedures.
- **Vendor management** and subprocessor list for hosting, email, SMS/WhatsApp
  and payment providers.
- **Log retention and a SIEM/alerts** for failed logins, 5xx spikes, rate-limit
  saturation and integration failures.
- **Retention jobs** for sessions, portal sessions, notifications, audit logs
  and stale uploads. Recommended starting points: staff sessions 7 days, buyer
  portal sessions 30 days, notifications 90 days, audit logs 12 months, order
  and tax records as required by local law (commonly 8 years in India).
- **Signed data-processing agreements** with each tenant and each subprocessor
  where PII is exchanged. The in-app template and acceptance record are
  available; legal review and countersignature remain an operator task.

## 5a. DPA, subprocessors and DSAR tooling

- **DPA:** template in `docs/DPA.md`. Owners/managers accept it in
  **Settings → Compliance**; version, signatory, time and hashed IP are stored in
  `tenant_dpa_acceptances`. Platform admins review acceptances via
  `GET /api/v1/platform/dpa-acceptances`.
- **Subprocessors:** disclosed in `docs/SUBPROCESSORS.md` and served from the
  `subprocessors` table via `GET /api/v1/compliance/subprocessors`.
- **DSAR workflow:** `POST /api/v1/compliance/dsar` opens an export, anonymise or
  delete request for a customer, buyer portal account, worker or staff user.
  `POST /api/v1/compliance/dsar/{id}/execute` produces a JSON export or erases
  identifying fields while retaining statutory financial records. Request
  numbers, reasons, results and completion metadata are stored in
  `data_subject_requests`.
  - Guard rails: self-erasure of the executing staff account is refused; only
    `privacy.manage` can execute; the requester and executor are audited.
  - Exports include customer/address/contact/order/invoice/portal data, worker
    attendance and payroll, or staff profile/memberships/sessions/audit trail.
- **Trust centre:** `GET /api/v1/compliance/status` reports SOC 2 status
  (honestly `not_certified`), DPA acceptance, active subprocessor count, DSAR
  counts and the implemented controls.

## 5b. Broader audit coverage

| Event | Action key |
|---|---|
| Staff data export | `data.exported` |
| GSTR-1 CSV export | `reports.exported` |
| Buyer portal sign-in | `buyer.session.started` |
| Platform impersonation | `platform.impersonation.started` / `.ended` |
| Support ticket lifecycle | `support.ticket.created` / `.replied` |
| DPA acceptance | `compliance.dpa.accepted` |
| DSAR lifecycle | `privacy.dsar.created` / `.exported` / `.erased` |

## 5c. Status page and incident communication

- Public status: `GET /api/v1/public/status` and the `/status` page show overall
  health, six component states, active incidents with their update timeline and
  incidents resolved in the last 30 days.
- Platform administrators publish incidents from **Platform → Status &
  incidents** (`POST /api/v1/platform/incidents`) and post audited updates
  (`POST /api/v1/platform/incidents/{id}/updates`).
- Audit actions: `incident.created`, `incident.updated`.
- Structured JSON logs, trace/correlation IDs and these audit rows are the
  integration point for an external SIEM. Shipping logs and paging on-call are
  deployment responsibilities.

## 6. Known gaps (honest list)

- No SOC 2 Type I/II report exists. An independent auditor, policies, evidence
  collection and an observation window are still required. The trust-centre
  endpoint reports `not_certified` rather than implying otherwise.
- The product ships a status page and audited incident communication, but no
  central SIEM, paging pipeline or on-call rotation. Operators must ship logs
  to their SIEM and configure paging.
- Not every PII column is field-level encrypted. Database and backup volume
  encryption are assumed; integration credentials and staff TOTP secrets are the
  application-level encrypted fields.
- Operational retention workers exist, but retention periods are not yet
  configurable per tenant; DSAR erasure is staff-initiated, not a scheduled
  anonymisation job.
- Uploads are stored on instance-local disk by default, not object storage with
  signed URLs.
- Background workers run inside the API process; at scale they need a separate
  deployment and leader election.
- No self-service change-password flow for buyer accounts yet (reset goes
  through the supplier); no buyer MFA.
- Account deletion retains the supplier's customer/order record by design; if a
  regulator requires full erasure, the operator needs an approved legal-retention
  review before deleting accounting records.
- No formal vulnerability disclosure policy or bug-bounty programme.

## 7. Verification

```bash
cd server
go test ./...                                  # includes tenant isolation, portal, storefront, encryption and OpenAPI drift
go vet ./...
cd ../web && npm run build
```

New tests in this pass cover AES-GCM round-trip/tamper rejection, legacy
plaintext migration, integration config encryption and buyer account deletion
with order retention.
