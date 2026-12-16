# Sewio Sales & CRM (Super Admin Module)

> Extension: email engagement tracking, signup attribution, coupon campaigns
> and campaign analytics are documented in
> [`CRM_ENGAGEMENT_COUPONS.md`](CRM_ENGAGEMENT_COUPONS.md).

The Sales & CRM module is a platform-scoped capability inside the existing Sewio
Super Admin console. It manages the full acquisition lifecycle from an imported
prospect workbook to a converted, paying Sewio tenant, without duplicating the
existing tenant, onboarding, subscription or billing models.

## 1. Architecture

| Layer | Files | Notes |
|---|---|---|
| Domain logic | `server/internal/crm/logic.go` | Phone/email/company/feature normalization, validation, lead scoring, template rendering, quiet-hours/timezone helpers, unsubscribe footer, stop-status rules. |
| Background worker | `server/internal/crm/worker.go` | `crm.Worker` processes due campaign sequence emails and internal follow-up reminders. Started from `server/cmd/api/main.go`; does not depend on an open dashboard. |
| Database migrations | `server/internal/database/migrations/0126_crm.sql`, `0127_crm_config_seeds.sql` | All CRM tables, indexes, constraints, seeded pipeline stages, scoring weights, email templates and settings. |
| HTTP API | `server/internal/httpapi/crm_common.go`, `crm_import_handlers.go`, `crm_lead_handlers.go`, `crm_sales_handlers.go`, `crm_email_handlers.go`, `crm_overview_handlers.go` | Every `/api/v1/platform/crm/*` handler begins with `requirePlatformAdmin` (existing `platform_admins` table / `Principal.PlatformAdmin`), except the public unsubscribe confirmation link. |
| Routes | `server/internal/httpapi/api.go` | 66 routes under `/api/v1/platform/crm/*` plus public unsubscribe. Documented in `docs/openapi.yaml`. |
| Frontend | `web/src/Crm.tsx`, `web/src/AdminConsole.tsx`, `web/src/api.ts` | New **Sales & CRM** top-level Super Admin section with all 10 sub-sections, wired through `crmApi`. |
| Tests | `server/internal/crm/logic_test.go`, `server/internal/httpapi/crm_test.go` | Unit tests for pure logic; PostgreSQL-backed integration tests for imports, dedupe, lifecycle, scoring, offers, meetings, follow-ups, campaigns, suppression, reminders and conversion. |

### Security and reliability

- **Access control**: only authenticated platform admins (`platform_admins`) can
  call CRM endpoints. Non-admins receive `403 FORBIDDEN`. The public unsubscribe
  link only accepts an opaque random token.
- **Tenant isolation preserved**: CRM tables are platform-scoped and do not
  carry `tenant_id` (so existing tenant RLS policies are untouched). Conversion
  references the real `tenants(id)` via `crm_leads.conversion_tenant_id` and
  `crm_conversions.tenant_id`; the CRM never creates tenants or subscriptions.
- **Audit logs**: important actions write to the existing append-only
  `audit_logs` table with `action` prefixed `crm.` (lead create/update/status,
  score changes, replies, sequence pause/resume, imports, offers, meetings,
  follow-ups, templates, campaigns, suppressions, conversions, settings,
  scoring weights, pipeline stages). Viewable in **Reports** and **CRM Settings**.
- **Transactions**: imports are confirmed in one transaction with `FOR UPDATE`
  on the import row and duplicate re-checks; conversion is transactional;
  status history and activity rows are written with each change.
- **Credentials**: email provider credentials remain in environment variables
  and existing `notify` provider adapters. They are never stored in CRM tables,
  returned by CRM endpoints, or logged by CRM code.
- **Background processing**: campaign delivery and reminders run in the API
  process via `crm.Worker` on a 30-second ticker. Sending does not depend on a
  browser timer. Multiple API instances are safe: sends are claimed through the
  unique `crm_email_logs.idempotency_key` (`campaign:lead:step`), and reminder
  deliveries through `UNIQUE(follow_up_id, kind, recipient_email)`.
- **Retries and idempotency**: failed sends keep the same log row and retry up
  to 3 attempts with backoff while leaving the lead at the same step; once sent
  the log prevents duplicate delivery. Terminal failures stop the recipient.
- **Validation**: emails, phones, dates, enums, UUIDs, prices, discounts,
  schedule steps, quiet hours, timezones, templates and settings are validated
  server-side. Request bodies use `decodeJSON` (1 MB limit, unknown fields
  rejected). Imports are capped at 10 MB / 5,000 rows and read only the first
  worksheet of an XLSX.
- **Rate limiting**: outbound email is governed by per-campaign daily send
  limits, quiet hours and suppression rules; existing login/register rate
  limiters are unchanged. CRM management endpoints are authenticated
  platform-admin-only.
- **Privacy / consent**: unsubscribe links are appended automatically to every
  campaign email. Unsubscribe and bounce records go to `crm_unsubscribes` and
  `crm_suppressions`, set the lead opt-out/bounce flags and stop active
  recipients. Import never initiates an email campaign.

## 2. Database schema and migrations

Migrations run automatically on API startup through the existing embedded
migration runner (`server/internal/database/migrations.go`).

### `0126_crm.sql`

| Table | Purpose / key constraints |
|---|---|
| `crm_pipeline_stages` | Configurable stages (`code` unique, `sort_order`, `is_terminal`, `is_default`, `active`). Seeds 14 defaults. Lead status references `code`. |
| `crm_companies` | Normalized company records with `dedupe_key = normalized_name|normalized_city` unique; location, category, size, employee count, notes. |
| `crm_leads` | Lead/contact fields, scores (`original_lead_score`, `current_lead_score`, `manual_score`, `score_source`), discovery JSONB + verified map, assignment, stage, priority, qualification, sequence flags, milestones JSONB, conversion reference (`converted_tenant_id`, plan, value, payment status, source). Partial unique indexes on lower(email) and `phone_normalized` where not merged. Indexes on company, status, assignee, score, created, next follow-up. |
| `crm_contacts` | Additional/primary contacts per company, linked to lead. |
| `crm_lead_activities` | Communication/timeline entries (note, call, email, meeting, WhatsApp, research, task, offer, import, sequence, status, reply, conversion). |
| `crm_lead_status_history` | Who changed stage, from/to, reason, timestamp. |
| `crm_lead_imports` | Upload metadata, status, counts (total/valid/invalid/duplicate/skipped/imported/updated), columns, mapping, duplicate strategy, user, timestamps. |
| `crm_lead_import_rows` | Every uploaded row preserved with source JSON, normalized JSON, status, error, duplicate reason/details and duplicate lead reference. |
| `crm_follow_up_tasks` | Type, title, notes, assignee, due, reminder_at, reminder_schedule, status, outcome, completion user/time. |
| `crm_meetings` | Demo/meeting schedule, platform/URL, assignee, notes, outcome, next action, linked auto-created follow-up. |
| `crm_feature_requests` | Central feature catalogue (`normalized_name` unique), description, justification, priority, effort, status, availability flags. |
| `crm_lead_feature_requests` | Many-to-many link with per-lead description/justification/priority; unique `(lead_id, feature_request_id)`. |
| `crm_offers` | Custom offers with prices, discount amount/percentage, billing frequency, trial, users, branches, modules JSONB, custom commitments, validity, notes, status timestamps. |
| `crm_email_templates` | Configurable subject/body templates with unique key, category, active/system flags. Seeds 12 templates (introduction, 3 follow-ups, demo invitation/confirmation, post-demo, trial invitation/expiry, custom offer, offer expiry, re-engagement). |
| `crm_campaigns` | Name, status, timezone, daily limit, quiet hours, sequence steps JSONB, audience filter, approval/activation metadata. |
| `crm_campaign_recipients` | Enrolment per campaign/lead with unique `(campaign_id, lead_id)`, status, current step, next send time, stop reason. |
| `crm_email_logs` | Unified delivery log with unique `idempotency_key`, provider message ID, attempts, error, scheduled/sent/delivered/bounced timestamps, ordered status values. |
| `crm_unsubscribes` | Unique email unsubscribe token record and opt-out reason. Token rows are created at first send; `isSuppressed` only treats rows with a reason as opted out. |
| `crm_suppressions` | Email/phone suppression list with reason (`unsubscribe`, `bounce`, `complaint`, `manual`). |
| `crm_conversions` | One conversion reference per lead linking the actual tenant, plan, value, payment status, acquisition source. |
| `crm_scoring_weights` | Configurable factor weights (0–100) and enabled flag; seeds 9 factors totalling 100. |
| `crm_settings` | JSONB settings: timezone, quiet hours, daily send limit, reminder lead time, default sequence, discovery field definitions, website variable. |
| `crm_reminder_deliveries` | Deduplicated reminder delivery records per follow-up, kind (`upcoming`/`overdue`) and recipient. |

### `0127_crm_config_seeds.sql`

Removes user foreign keys from the three platform configuration tables
(`crm_email_templates`, `crm_scoring_weights`, `crm_settings`) so seeded
configuration survives user maintenance/truncation, and idempotently re-inserts
any missing seed rows. Existing tenant data is untouched.

## 3. API endpoints

All responses use the existing envelope `{ "data": ..., "meta": ... }` and error
format `{ "error": { "code", "message", "details", "correlation_id" } }`.
Full request/response documentation is registered in `docs/openapi.yaml`.

### Dashboard, reports, settings
- `GET /api/v1/platform/crm/overview` — KPIs, email metrics, breakdowns by city/industry/stage/month, all core filters.
- `GET /api/v1/platform/crm/filter-options` — cities, states, categories, sources, stages, reps, tenants, plans.
- `GET /api/v1/platform/crm/reports/export?format=csv|xlsx` — filtered lead export.
- `GET /api/v1/platform/crm/audit-logs`
- `GET|PUT /api/v1/platform/crm/settings`
- `GET|POST /api/v1/platform/crm/pipeline-stages`, `PATCH /api/v1/platform/crm/pipeline-stages/{code}`
- `GET|PUT /api/v1/platform/crm/scoring-weights`

### Imports
- `POST /api/v1/platform/crm/imports` — multipart XLSX/CSV upload; parses, auto-suggests mapping, validates & previews.
- `GET /api/v1/platform/crm/imports`, `GET /api/v1/platform/crm/imports/{id}`
- `PATCH /api/v1/platform/crm/imports/{id}/mapping` — remap columns, choose duplicate strategy, revalidate/preview.
- `POST /api/v1/platform/crm/imports/{id}/confirm` — transactional import/re-import.
- `POST /api/v1/platform/crm/imports/{id}/cancel`

### Leads, companies, conversion
- `GET|POST /api/v1/platform/crm/leads` — search/filter/paginate; create lead.
- `GET|PATCH /api/v1/platform/crm/leads/{id}` — detailed profile and update.
- `POST /api/v1/platform/crm/leads/{id}/status` — manual stage change with history.
- `POST /api/v1/platform/crm/leads/{id}/activities`
- `POST /api/v1/platform/crm/leads/{id}/score` — `auto` or `manual`.
- `POST /api/v1/platform/crm/leads/{id}/reply` — records reply, stops sequences, sets milestone.
- `POST /api/v1/platform/crm/leads/{id}/sequence` — `pause` / `resume`.
- `POST /api/v1/platform/crm/leads/{id}/convert`, `PUT /api/v1/platform/crm/leads/{id}/conversion`
- `POST /api/v1/platform/crm/leads/{id}/feature-requests`, `DELETE /api/v1/platform/crm/leads/{id}/feature-requests/{linkID}`
- `GET /api/v1/platform/crm/companies`, `GET /api/v1/platform/crm/companies/{id}`

### Follow-ups, meetings, offers, feature requests
- `GET|POST /api/v1/platform/crm/follow-ups`, `PATCH /api/v1/platform/crm/follow-ups/{id}`, `POST /api/v1/platform/crm/follow-ups/{id}/complete`
- `GET|POST /api/v1/platform/crm/meetings`, `PATCH /api/v1/platform/crm/meetings/{id}`, `POST /api/v1/platform/crm/meetings/{id}/complete`
- `GET|POST /api/v1/platform/crm/offers`, `PATCH /api/v1/platform/crm/offers/{id}`, `POST /api/v1/platform/crm/offers/{id}/status`
- `GET|POST /api/v1/platform/crm/feature-requests`, `PATCH /api/v1/platform/crm/feature-requests/{id}`

### Email templates, campaigns, logs, suppression
- `GET|POST /api/v1/platform/crm/email-templates`, `PATCH|DELETE /api/v1/platform/crm/email-templates/{id}`
- `POST /api/v1/platform/crm/email-templates/{id}/preview` — renders variables, optional lead context.
- `POST /api/v1/platform/crm/email-templates/{id}/test` — sends a test through the configured provider.
- `GET|POST /api/v1/platform/crm/campaigns`, `GET|PATCH /api/v1/platform/crm/campaigns/{id}`
- `POST /api/v1/platform/crm/campaigns/{id}/activate|pause|cancel` (also matched by `{action}`)
- `GET /api/v1/platform/crm/email-logs`, `POST /api/v1/platform/crm/email-logs/{id}/bounce|delivered`
- `GET|POST /api/v1/platform/crm/suppressions`, `DELETE /api/v1/platform/crm/suppressions/{id}`
- `GET|POST /api/v1/public/crm/unsubscribe/{token}` — public opt-out link (returns HTML).

## 4. Background jobs and schedules

`crm.Worker` runs in `server/cmd/api/main.go` alongside the existing scheduler
and notification workers. Default tick is 30 seconds. Each tick runs:

1. **`ProcessCampaignsOnce`**
   - Selects `active` campaigns, skips while inside campaign quiet hours
     (`quiet_hours_start`/`quiet_hours_end` in campaign timezone).
   - Enforces per-campaign `daily_limit` using sends logged since local midnight.
   - Claims due `active` recipients (`next_send_at <= now`) with unique
     idempotency key `<campaign_id>:<lead_id>:<step_no>`.
   - Stops/suppresses when the lead is converted/not interested/lost, replied,
     opted out, bounced, on the suppression list/unsubscribed, missing email;
     pauses when `sequence_paused` or while an upcoming meeting is scheduled.
   - Renders template variables, appends unsubscribe footer, sends via configured
     provider, logs delivery, records activity and `first_contacted` milestone,
     advances recipient to the next step or completes it. Campaign auto-completes
     when no pending/active/paused recipients remain.
   - Retries transient failures up to 3 times with increasing backoff; never
     duplicates a sent step.
2. **`ProcessRemindersOnce`**
   - Finds open follow-ups whose `reminder_at <= now` or (when unset) within
     `reminder_hours_before` of `due_at`.
   - Emails active platform admins an "Upcoming follow-up" or "Overdue follow-up"
     reminder, deduplicated per follow-up/kind/admin by `crm_reminder_deliveries`
     and logged in `crm_email_logs`.

There is no external queue dependency; the same worker is restarted with the
API process. For higher throughput, multiple API instances can run the worker
safely because sends are idempotently claimed in the database.

## 5. Email provider configuration required

The CRM reuses the existing `internal/notify` sender abstraction and existing
Mailjet → SMTP fallback:

```dotenv
# Preferred: Mailjet
MAILJET_API_KEY=...
MAILJET_API_SECRET=...
MAILJET_FROM_EMAIL=no-reply@your-verified-domain.com
MAILJET_FROM_NAME=Sewio
MAILJET_SANDBOX_MODE=false
# Optional override
MAILJET_API_URL=https://api.mailjet.com/v3.1/send

# Fallback: SMTP
SMTP_HOST=
SMTP_PORT=587
SMTP_USER=
SMTP_PASS=
SMTP_FROM=
```

If neither is configured, campaign emails fail with `provider_not_configured`
(and `POST /email-templates/{id}/test` returns `503 EMAIL_NOT_CONFIGURED`), so
configuration/template work can still be done safely without sending.

Test messages are sent synchronously by the API process (`emailSenderFromConfig`)
using the same credentials; scheduled campaign emails and reminders are sent by
the background `crm.Worker`.

## 6. Environment variables required

No CRM-specific environment variables were added. Existing variables used:

| Variable | Purpose |
|---|---|
| `DATABASE_URL` | PostgreSQL connection; migrations 0126/0127 apply on startup. |
| `PLATFORM_ADMIN_EMAILS` | Comma-separated emails promoted to `platform_admins`; grants CRM access and receives reminders. |
| `FRONTEND_URL` | Base URL used for unsubscribe links and default website variable. |
| `MAILJET_*` or `SMTP_*` | Outbound email provider for campaigns, test emails and reminders. |
| `INTEGRATION_ENCRYPTION_KEY` | Required in production by existing config (existing feature). |
| `APP_ENV`, `COOKIE_SECURE`, `CORS_ALLOWED_ORIGINS` etc. | Existing application configuration. |

CRM timezone (default `Asia/Kolkata`), quiet hours, sending limits, reminder lead
time, default sequence, discovery fields, templates and scoring weights live in
`crm_settings` / CRM tables and are editable in **Sales & CRM → CRM Settings**.

## 7. Deployment and migration instructions

1. Pull the code and run `cd server && go build ./...` to verify.
2. Run the API (`make api` or deploy normally). Startup applies migrations
   `0126_crm.sql` and `0127_crm_config_seeds.sql` inside the existing advisory
   lock; existing tables/data are untouched.
3. Ensure at least one platform admin email is configured via
   `PLATFORM_ADMIN_EMAILS` (or insert into `platform_admins`) so the **Sales & CRM**
   console and reminder emails work.
4. Configure Mailjet or SMTP (see section 5), restart the API, and verify
   `POST /api/v1/platform/crm/email-templates/{id}/test` from the console.
5. Build the web client (`cd web && npm run build`). The Super Admin console now
   shows **Platform** and **Sales & CRM** navigation.
6. For production, connect the API with a non-owner database role as before;
   CRM tables are platform-scoped without `tenant_id` and are intentionally not
   covered by tenant RLS. Access is controlled by `requirePlatformAdmin`.
7. Back up the database before/after deployment following existing procedures.

## 8. Test results

- `go test ./internal/crm` — unit tests for phone/email/company normalization,
  verified-only scoring, score clamping, template rendering, quiet hours/timezone
  conversion, stop statuses and unsubscribe footer. **Pass.**
- `go test ./internal/httpapi -run TestCRM` — integration tests against
  PostgreSQL covering:
  - authorization (non-admin 403), settings/stages/scoring,
  - XLSX/CSV import preview, column mapping, validation, in-file and existing
    duplicate detection, skip/update strategies, re-import without duplicates,
    preserved source URL / original score / notes, import history and audit logs,
    no campaign auto-created,
  - lead create/search/filter, verified-only scoring, manual vs auto score,
    configurable weights, status history, configurable stage, feature-request
    grouping, offers and discount math, offer acceptance not changing
    subscriptions, follow-up views/completion, meetings and auto follow-up,
    milestones, reply, conversion linking existing tenant with no duplicate
    organization, conversion rejection cases, overview KPIs/filters, CSV export
    and audit logs,
  - campaign draft creation (no sends before activation), activation approval,
    sequence delivery, idempotency, reply/not-interested stop, suppression,
    public unsubscribe token opt-out, pause/resume sequence, meeting pause,
    quiet hours, daily send limit, campaign cancellation, reminder emails with
    dedupe, bounce handling and delivery logs. **Pass.**
- Full backend suite `go test ./...` with `TEST_DATABASE_URL` against PostgreSQL
  16: **all packages pass** (including existing tests).
- `go vet ./...`: **clean**.
- `go test ./internal/httpapi -run TestOpenAPIDrift`: **pass** (new routes
  documented in `docs/openapi.yaml`).
- Frontend `npm run build` (TypeScript strict + Vite): **pass**.
- `npm run check:bundle`, `npm run check:i18n`: **pass**.

## 9. Incomplete functionality and external dependencies

- **Inbound email events (provider webhooks)**: replies, bounces and delivery
  confirmations are recorded through admin endpoints (`/leads/{id}/reply`,
  `/email-logs/{id}/bounce`, `/email-logs/{id}/delivered`) and the public
  unsubscribe link. Automatic ingestion of provider webhooks (Mailjet event
  callbacks) is not wired yet because it depends on provider account setup and
  webhook signature configuration; the schema/log fields already support it.
- **Offer "Viewed" status**: supported as a manual status; automatic tracking
  depends on provider open/click webhook data and is not wired.
- **XLSX import** reads the first worksheet only, as the existing Sewio importer
  does. Multi-sheet workbooks should be exported/arranged with a single data sheet.
- **Bulk UI actions** apply stage/assignment by calling the single-lead API
  sequentially; for very large selections a dedicated batch endpoint would be
  faster.
- **Prospect workbook**: the repository does not contain the user's Excel/CSV
  file, so tests use representative CSV fixtures (including XLSX/CSV parsing via
  the existing `excelize`/CSV reader code).
- **External delivery**: actual email delivery and reminder delivery require
  valid Mailjet or SMTP credentials and verified sender/domain. No live provider
  calls are made in tests (a fake sender is injected for worker tests).
- **Reminder channels**: reminders are delivered by email and surfaced on the
  dashboard/Follow-ups views; in-app notifications for the separate tenant
  notification inbox are not duplicated for platform admins.
- **Engagement/coupons extension**: see
  [`CRM_ENGAGEMENT_COUPONS.md`](CRM_ENGAGEMENT_COUPONS.md) for the added
  tracking, attribution, coupon, analytics and privacy implementation and its
  known limitations.
