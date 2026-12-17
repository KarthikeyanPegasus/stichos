# Notification Management System

Spivio/Sewio now uses a centralized notification engine for staff and customer notifications. Business modules continue to emit `outbox_events` inside their existing transactions; the notification worker resolves policies, recipients, templates and channels, then queues delivery. No module performs its own SMTP or template work.

## Architecture

```
Business transaction (orders, billing, production, quality, ...)
  └─ outbox_events (same DB transaction)
       └─ notifications.Worker
            ├─ Load global event policy + organization override + legacy tenant rule
            ├─ Resolve role recipients + individually selected users (deduplicated)
            ├─ Apply mandatory policy / user notification_preferences
            ├─ Build real business data (order, lines, customer, invoice, receipt, work order)
            ├─ Render versioned HTML template in protected responsive layout
            ├─ Insert in-app notifications (visibility flag for email-only rows)
            ├─ Insert staff notification_deliveries (email/SMS/WhatsApp)
            └─ Insert customer notification_queue (email)
                 ├─ notify.DeliveryWorker -> staff external deliveries + retry/attempt log
                 └─ notifications.QueueWorker -> customer email queue, retry, backoff, dead letter, attempts
```

Key files:

| Path | Responsibility |
| --- | --- |
| `server/internal/database/migrations/0129_notification_management.sql` | Schema, indexes, constraints, seeded templates/events/branding |
| `server/internal/notifications/worker.go` | Central engine / outbox consumer |
| `server/internal/notifications/resolver.go` | Configuration hierarchy and event registry resolution |
| `server/internal/notifications/render.go` | Responsive HTML layout, variable validation/escaping, sanitization, order item table |
| `server/internal/notifications/data.go` | Real business data loading and per-event template data |
| `server/internal/notifications/queue.go` | Customer email queue worker, retries, rate limit, dead-letter, template override resolution |
| `server/internal/notify/providers.go` | SMTP/Mailjet/Webhook/WhatsApp adapters; SMTP and Mailjet support HTML multipart email |
| `server/internal/notify/resolver.go` | Sealed Super Admin provider configuration with environment fallback |
| `server/internal/notify/delivery.go` | Staff delivery worker with HTML content, retry and attempt history |
| `server/internal/httpapi/notification_platform_handlers.go` | Super Admin APIs |
| `server/internal/httpapi/notification_org_handlers.go` | Organization Admin APIs |
| `web/src/NotificationManagement.tsx` | Super Admin → Notification Management UI |
| `web/src/NotificationSettings.tsx` | Organization Settings → Notifications UI |
| `web/src/Notifications.tsx` | User in-app notification center |

## Configuration precedence

1. **Global mandatory policies** (`notification_events.mandatory`, `enabled`, `org_customizable`). A mandatory event cannot be disabled globally or by an organization. A globally disabled event cannot be enabled by an organization. A non-customizable event ignores all organization rows.
2. **Organization configuration** (`organization_notification_settings`, `notification_recipient_rules`, `notification_recipient_users`, `organization_customer_notifications`, optional `organization_notification_templates`). Legacy `notification_rules` rows remain supported when no new override exists, preserving existing deployments and tests.
3. **Global defaults** (`notification_events.default_channels`, `default_recipient_roles`, `default_template_key`, `default_customer_enabled`).
4. **Personal preferences** (`notification_preferences`) apply to non-mandatory events after organization/global policy resolution. Mandatory events ignore opt-outs. In-app and email preferences are evaluated independently; hidden email-only notification rows are excluded from the inbox.

Recipient roles and individually selected users are unioned and deduplicated in SQL. Only active memberships with active users are eligible. Organization API validation rejects roles or users that do not belong to the authenticated tenant.

## Database schema (migration 0129)

Existing tables extended in place (no duplicate notification store):

- `notifications`: added `link`, `category`, `delivered_in_app`; inbox index.
- `notification_deliveries`: added `template_key`, `rendered_subject`, `rendered_html`, `rendered_text`.

New tables:

- `notification_templates`, `notification_template_versions` — global templates, active flag, protected/customizable flags, version history.
- `notification_events` — registry + global policy/defaults per event.
- `organization_notification_settings` — nullable per-event enable/channels/template override and `recipients_customized`.
- `organization_customer_notifications` — independent customer enablement per event.
- `notification_recipient_rules`, `notification_recipient_users` — role-based and individual recipient selection.
- `organization_notification_templates` — optional organization body override; protected layout/footer is never overridable.
- `notification_provider_configs` — sealed provider credentials and sender identity.
- `notification_global_settings` — protected branding and delivery limits/retry policy.
- `notification_queue`, `notification_queue_attempts` — customer/staff queue, retry/dead-letter and attempt history.
- `notification_delivery_attempts` — staff delivery attempt history.
- `notification_audit_logs` — global and tenant-scoped configuration audit (never stores secrets).
- `notification_suppressions` — global or tenant email suppressions.

Seeded rich templates: `order_update`, `invoice_update`, `payment_update`, `production_update`, `inventory_alert`, `customer_welcome`, `dispatch_update`, `generic_update`. Customer notification defaults are intentionally **off** until an Organization Admin enables them for an event, avoiding unexpected customer emails or duplicates with existing buyer-portal emails on upgrade. Seeded events cover real outbox triggers in orders, customers, production, inventory, billing, payments, expenses, quality, machines, dispatch, support and workspace. Events with no real trigger (for example order approval/rejection, partial-payment event, refund-completed event) are intentionally not fabricated. New modules can register events through the API or `notification_events`.

## API endpoints

### Super Admin (platform admin only)

| Method | Path |
| --- | --- |
| GET | `/api/v1/platform/notifications/overview` |
| GET, POST | `/api/v1/platform/notifications/events` |
| PATCH | `/api/v1/platform/notifications/events/{key}` |
| GET, POST | `/api/v1/platform/notifications/templates` |
| GET, PATCH | `/api/v1/platform/notifications/templates/{id}` |
| POST | `/api/v1/platform/notifications/templates/{id}/duplicate` |
| POST | `/api/v1/platform/notifications/templates/{id}/activate` |
| POST | `/api/v1/platform/notifications/templates/{id}/preview` |
| POST | `/api/v1/platform/notifications/templates/{id}/test` |
| GET | `/api/v1/platform/notifications/templates/{id}/versions` |
| GET, PUT | `/api/v1/platform/notifications/settings` |
| POST | `/api/v1/platform/notifications/provider/test` |
| GET | `/api/v1/platform/notifications/deliveries` |
| POST | `/api/v1/platform/notifications/deliveries/{id}/retry` |
| GET | `/api/v1/platform/notifications/organizations` |
| GET | `/api/v1/platform/notifications/organizations/{tenantID}` |
| GET | `/api/v1/platform/notifications/analytics` |
| GET | `/api/v1/platform/notifications/audit` |
| GET, POST | `/api/v1/platform/notifications/suppressions` |
| DELETE | `/api/v1/platform/notifications/suppressions/{id}` |

### Organization Admin (`settings.notifications` for organization administration; `notifications.view/edit` for personal inbox/preferences, tenant from session)

| Method | Path |
| --- | --- |
| GET | `/api/v1/settings/notifications` |
| PUT | `/api/v1/settings/notifications/events/{key}` |
| PUT | `/api/v1/settings/notifications/customer/{key}` |
| PUT, DELETE | `/api/v1/settings/notifications/events/{key}/template` |
| POST | `/api/v1/settings/notifications/preview/{key}` |
| GET | `/api/v1/settings/notifications/history` |
| POST | `/api/v1/settings/notifications/history/{id}/retry` |

### User inbox / preferences (existing paths extended)

- `GET /api/v1/notifications?unread=true&category=order&page=1&limit=20` returns `data` plus `meta.unread_count`, `meta.total`, `meta.page`, `meta.limit`, `meta.has_more`.
- `POST /api/v1/notifications/{id}/read`, `POST /api/v1/notifications/read-all`.
- `GET/PATCH /api/v1/notification-preferences`.
- Legacy `notification-rules` and `notification-deliveries` endpoints remain, now validating mandatory/global-disabled policies before changing rules.

## Event registry

Seeded keys (all backed by real application triggers):

- Orders: `order.created`, `order.received.inbound`, `order.reordered`, `order.revised`, `order.cancelled`, `order.delivery_date_changed`
- Customers: `customer.created`, `customer.updated`, `customer.return.posted`
- Production: `production.work_order.released`, `production.work_order.completed`, `production.entry_posted`, `production.stage_handoff`
- Inventory: `goods_receipt.posted`, `inventory.production_consumed`
- Billing: `invoice.created`, `invoice.issued`, `payment.received`, `payment.advance_applied`, `payment.refund.requested`, `expense.submitted`, `expense.approved`, `expense.posted`
- Quality: `qc.passed`, `qc.failed`
- Machines: `machine.breakdown`
- Dispatch: `dispatch.created`, `delivery.confirmed`, `delivery.courier_booked`
- Support/workspace: `support.ticket.created`, `support.ticket.replied`, `tenant.onboarding.completed`, `tenant.subscription_changed`, `user.invited`

Mandatory seeded policies: `order.cancelled`, `qc.failed`, `machine.breakdown`, `tenant.subscription_changed` (mandatory and not organization-customizable).

Unregistered outbox events still use a safe generic fallback (`in_app`, owner/manager, `generic_update` template) so adding an outbox event cannot silently disappear before the registry is updated.

## Template rendering and security

- Variables use `{{ variable_name }}` syntax. `ValidateTemplate` rejects unknown variables on save and render. Subject values are stripped of CR/LF; HTML values are escaped with `html.EscapeString`; URLs are restricted to relative/http/https/mailto.
- `{{order_items}}` renders a structured table from actual `sales_order_lines`; `{{order_items_text}}` is the plain-text equivalent. The renderer never accepts pre-rendered line HTML from a module.
- Editable fragments are sanitized before rendering: `<script>`, `<style>`, `<iframe>`, `<object>`, `<embed>`, `<form>`, event-handler attributes (`on*`) and `javascript:` URLs are removed/replaced. Templates are additionally previewed inside a sandboxed iframe.
- Global templates are wrapped in a responsive, email-client-compatible table layout. The layout, organization name, branding, footer and legal text are protected from organization overrides. Templates can be marked `is_protected` or `customizable=false` to block organization overrides entirely.
- Secrets in `notification_provider_configs` are sealed with `INTEGRATION_ENCRYPTION_KEY`, never returned by the API and never included in audit logs. API audit records list only configuration keys, sender metadata and boolean state.
- All organization APIs derive tenant identity from the authenticated session principal, never from request input. Organization history and retries enforce `tenant_id`. Super Admin endpoints enforce `PlatformAdmin`.
- Organization-wide notification settings, recipient lists, customer policies, template overrides and tenant delivery history require the dedicated `settings.notifications` permission (owner and manager roles by default). Ordinary roles with `notifications.*` retain personal inbox/preference access only; they cannot alter organization notification policy.

## Provider integration and worker behavior

- Provider resolution order: enabled `notification_provider_configs` row for the channel; if any provider rows exist but none enabled, sending is intentionally disabled; otherwise process environment fallback (`SMTP_*` or `MAILJET_*`, `SMS_WEBHOOK_URL`, `WHATSAPP_WEBHOOK_URL`).
- SMTP builds multipart/alternative (`text/plain` + `text/html`) with base64 parts when HTML is present; plain-text callers remain unchanged. Mailjet sends `HTMLPart` and optional `ReplyTo`. `List-Unsubscribe` is supported by the message contract.
- Business transactions only write outbox rows. Worker delivery is asynchronous.
- Staff delivery worker: claims due rows, sends HTML/text via resolved sender, records provider message ID, logs success/retry/failure attempts, exponential backoff, maximum attempts, permanent SMTP 4xx/5xx classification (`IsPermanent`), and idempotent claim/update.
- Email delivery limit is shared end-to-end through `notification_send_windows` by the notification queue, staff/buyer delivery workers and CRM campaigns/reminders/internal notifications (`notification_global_settings.delivery.rate_limit_per_minute`, default 60). Rate-limited jobs reschedule to the next minute without consuming a retry attempt.
- Customer queue worker: claims due email rows, checks valid address and global/tenant suppression, acquires a shared email slot, retries transient failures with configurable exponential backoff (`make_interval`), moves permanent failures/max-attempt failures to `dead_letter`, logs every attempt in `notification_queue_attempts`, and never sends a `sent` row twice.
- CRM internal notifications retry with the same policy, exponential backoff and `dead_letter` state (`attempts`, `max_attempts`, `next_attempt_at`, `dead_letter_at`).
- Public CRM tracking open/click endpoints have dedicated per-IP and per-token rate limits (defaults 600/min and 120/min; Redis-backed when configured, memory fallback) returning 429.
- `/metrics` now exposes queue/delivery depth gauges, attempt/delivery outcome counters, CRM webhook auth/processing/event counters, send-limit rejections, coupon expiry and worker liveness metrics. Prometheus alert rules live in `ops/prometheus/sewio-alerts.yml`.
- Default global delivery policy: 60 emails/minute, 5 attempts, 60s base backoff, 1800s max backoff. Configurable by Super Admin.
- Customer email `idempotency_key` is `<outbox_event_id>:customer:email`; staff delivery idempotency is `<notification_id>:<channel>`. Outbox rows are marked `published` only after engine writes complete inside the same transaction.
- Retention cleanup never deletes a notification that has `notification_deliveries` rows, so delivery/attempt history is preserved; only old read in-app rows without external delivery history are purged.

## User interfaces

- **Super Admin → Notification Management**: Overview, Notification Events (registry create/edit), Email Templates (list/editor/preview/test/duplicate/activate/versions), Global Policies, Email Provider (provider credentials, branding, delivery limits, test email), Delivery Logs (filters + retry), Organizations (read-only inspect per-org config/audit), Analytics, Audit & Suppressions.
- **Organization Settings → Notifications**: Event Configuration (channels, template, roles, individual users, enablement), Recipient Management matrix, Customer Notifications (independent toggles), Notification Preferences (personal), Email Template Preview (with optional customization when permitted and protected notice), Notification History (filter + retry).
- **User inbox / bell**: category filter chips, unread filter, pagination, read/mark-all, deep links to modules (`/?page=orders&id=...` etc.), preferences table. Workspace interprets `?page=` on load so notification links land on the relevant module.

## Environment variables

No new mandatory environment variables. Existing variables used:

- `INTEGRATION_ENCRYPTION_KEY` — required in production; seals provider credentials.
- `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM` — environment fallback email provider (current production Brevo SMTP).
- `MAILJET_API_KEY`, `MAILJET_API_SECRET`, `MAILJET_FROM_EMAIL`, `MAILJET_FROM_NAME`, `MAILJET_SANDBOX_MODE`, `MAILJET_API_URL` — alternative fallback.
- `SMS_WEBHOOK_URL`/`SMS_TOKEN`, `WHATSAPP_WEBHOOK_URL`/`WHATSAPP_TOKEN` — optional channel fallbacks.
- `FRONTEND_URL` — base URL used for staff deep links and customer action links.

## Tests

Automated coverage added in:

- `server/internal/notifications/render_test.go` — structured order table rendering, HTML escaping, unknown-variable rejection, script/event-handler/javascript URL sanitization, subject CR/LF stripping, protected footer.
- `server/internal/httpapi/notification_management_test.go` — rich HTML staff delivery, role + individual deduplication, global mandatory policy enforcement, global-disabled -> org-enable rejection, user opt-out ignored for mandatory event, cross-tenant recipient/history/retry denial, organization audit, template CRUD/version/duplicate/activate/preview, provider credential masking/audit secrecy, protected template lock, org template sanitizer/escaping, customer queue success/retry/attempt history/no duplicate resend, invalid recipient dead-letter, suppression blocking, order business transaction unaffected.

Existing regression suites remain:

- `server/internal/httpapi/notification_test.go`
- `server/internal/httpapi/notification_delivery_test.go`
- Full `go test ./...` with `TEST_DATABASE_URL` pointing at fresh PostgreSQL 16.

## Deployment

1. Run `go test ./...` against a fresh PostgreSQL 16 test database with `TEST_DATABASE_URL`.
2. Build the Linux API binary (`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o sewio-api ./cmd/api`).
3. Backup `/opt/sewio/bin/api`, `/opt/sewio/.env` and database dump.
4. Install binary atomically and restart `sewio-api`; migration `0129_notification_management.sql` applies automatically on startup. Verify `/health/live`, `/health/ready`, expected tables/templates/events.
5. Deploy `web/dist` to Cloudflare Pages and verify all five domains serve the new hashed asset.
6. Super Admin → Notification Management should show provider rows (none until configured; environment SMTP fallback active), templates and events. Changing provider settings is optional; current Brevo SMTP environment configuration remains the fallback.

## Known limitations / intentionally out of scope

- **Channels**: In-app and email are fully implemented end-to-end. Existing staff delivery adapters for SMS and WhatsApp are wired through `notification_deliveries` and are configurable per event; however no mobile/SMS/WhatsApp provider is configured in production, and the customer queue worker currently processes email only. Push is reserved in schema/channel contracts but has no provider adapter or queue processing.
- **Direct scheduler notifications**: A few legacy scheduler jobs (`production.at_risk`, `inventory.expiry_alert`, `subscription.payment_due`, `report.export.ready`) still insert directly into `notifications` rather than outbox. They are not in the configurable registry and continue to work unchanged; migrating those jobs to outbox would be a follow-up.
- **Legacy tenant rules**: `/api/v1/notification-rules` remains for backwards compatibility. The new Organization Settings UI uses `/api/v1/settings/notifications`; when both exist, the new organization setting takes precedence for enabled/channels, while legacy rules remain the fallback when no new row exists.
- **Customer in-app inbox**: Existing buyer-notification triggers remain authoritative for the buyer portal inbox. The new engine adds configurable customer email and suppression handling; it does not replace the buyer portal's notification read-state APIs.
- **Unsubscribe for transactional email**: Suppression and bounce handling is implemented, and the message contract supports `List-Unsubscribe`, but there is no public self-service unsubscribe page for transactional operational notifications (marketing CRM unsubscribe remains separate). Global/tenant suppressions are managed by Super Admin.
- **Template customization UI**: Organizations can customize the editable content fragment for customizable, non-protected templates; they cannot edit protected layout/branding/legal content or protected templates by design.
- **Attachment support**: Rich HTML and structured order tables are supported; file attachments are not part of the notification payload.
- **CRM concurrent changes**: The repository may contain separate in-progress CRM engagement changes; this module only extends shared notification/provider paths and preserves them.

## Organization template change approvals, plan entitlement and env SMTP (2026-12-18)

- **Approval workflow:** organization administrators (business owners with `settings.notifications`) no longer write `organization_notification_templates` directly. `PUT/DELETE /api/v1/settings/notifications/events/{key}/template` creates or updates a single pending request in `organization_notification_template_changes` (migration `0133`), returns `status: "pending_approval"` and does **not** affect rendered notifications. Super Admin reviews requests under **Notification Management -> Template Approvals** (`GET /api/v1/platform/notifications/template-changes`, `POST .../{id}/approve`, `POST .../{id}/reject`). Approval applies the override (or reset) atomically, records reviewer/note/applied timestamps and audits `notification.organization_template_change_approved`; rejection leaves the live template unchanged and audits `notification.organization_template_change_rejected`. Resubmitting before review updates the same pending request.
- **Plan enforcement:** Super Admin controls which plans may request notification template edits through the plan entitlement `notifications.template_customization` (seeded `TRUE` for existing plans, toggle in **Platform -> Plans & pricing -> Edit plan**; also set on plan creation). Organization settings expose `template_editing_allowed` and `template_editing_plan_code`; `PUT/DELETE .../template` returns `403 PLAN_FEATURE_DISABLED` when the current subscription plan has the entitlement disabled. Existing live overrides remain active until a reset is requested and approved.
- **Environment SMTP reuse:** when `SMTP_HOST` and `SMTP_FROM` are configured, `notify.EmailSenderFromConfig` selects that SMTP transport first (ahead of Mailjet) and it is shared by the centralized notification worker/queue (sales, customer and staff events), buyer email worker (order/invoice emails), CRM worker (campaigns, reminders, internal notifications), CRM test email API, and Super Admin notification/provider tests. Mailjet remains the fallback only when SMTP is not configured. SMTP `FROM`/host/user/password/port remain read from the existing environment variables.
