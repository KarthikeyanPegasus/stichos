# Sewio CRM — Email Engagement, Signup Attribution & Coupon Management

This extends the existing Super Admin **Sales & CRM** module (see
[`CRM_MODULE.md`](CRM_MODULE.md)) with email delivery/engagement tracking,
signup attribution, coupon campaigns, engagement scoring and campaign analytics.
It reuses existing CRM leads/campaigns/email logs, tenant provisioning,
subscription checkout and audit logs — there is no disconnected marketing stack.

## 1. Architecture and data flow

### Data flow

```
CRM campaign activation (explicit admin action)
  → background crm.Worker selects due recipient
  → (optional) generate/lookup shared or unique coupon + assignment
  → render template variables (incl. coupon_*)
  → insert crm_email_logs with opaque tracking_token, tracking enabled flags
  → rewrite http(s) links to /api/v1/public/crm/track/click/{opaque token}
    (validated server-side, stored in crm_email_tracking_links)
  → build HTML body with links + optional 1×1 open pixel
  → provider sends email (Mailjet or SMTP via existing notify.Sender)
  → email_logs status='sent', delivery_status='accepted' (not delivered yet)

Provider webhook (HMAC + timestamp + replay receipt)
  → delivered / deferred / bounced / complained / opened / clicked
  → crm_email_events + crm_email_logs delivery fields + suppressions + timeline

Open pixel GET /public/crm/track/open/{token}.gif
  → insert opened event (total opens), update first/last_opened_at
  → flag suspected privacy proxy/automated scanner via user-agent heuristic
  → unique opens = distinct email_log_id with open event

Click redirect GET /public/crm/track/click/{token}
  → validate link expiry + stored destination URL
  → insert click row + clicked event (+ signup_page_visited for signup/coupon links)
  → update coupon assignment viewed/clicked_at when applicable
  → create opaque attribution token (satt), set HttpOnly cookie
  → 302 to validated destination with ?satt=... appended
  → event-driven automation: pricing click task, demo click rep notification

Signup POST /auth/register {attribution_token (satt), coupon_code}
  → normalize registration email
  → validate token expiry / attribution click window (configurable days)
  → match CRM lead by token + email; mismatches go to needs_review (never merged)
  → first/last touch computed from clicks inside attribution window
  → insert crm_signup_attributions + signup/trial campaign conversions
  → link real tenant to CRM lead, status converted, milestones, account_created
  → apply coupon at signup (application only: status applied, payment pending)
  → recalculate separate engagement score
  → (registration never fails because attribution/coupon failed)

Checkout POST /settings/subscription/checkout {coupon_code}
  → existing checkout flow extended: CRM coupon validated/priced server-side
  → subscription_checkouts stores crm_coupon_id/code/trial_extension_days
  → redemption row reused/updated (single pending application per tenant/coupon)
  → existing payment provider success calls activateSubscriptionCheckout
  → marks coupon redemption payment_completed/paid, increments redeemed_count,
    marks assignment redeemed, converts linked lead, milestones, payment activity,
    records campaign payment conversion revenue, recalculates engagement score
```

### Backend files

| File | Responsibility |
|---|---|
| `internal/crm/engagement.go` | URL validation, user-agent automation heuristic, HTML link builder/escaping, coupon code generation, decimal coupon pricing calculations, discount formatting. |
| `internal/crm/coupons.go` | Worker coupon resolution/generation, assignment creation, mark emailed, timeline activities. |
| `internal/crm/automation.go` | Worker no-engagement follow-up rule, queued internal notification delivery. |
| `internal/crm/worker.go` | Campaign sequence delivery extended with coupon variables, tracking token/links/pixel, HTML body, delivery_status lifecycle. |
| `internal/httpapi/crm_tracking_handlers.go` | Open pixel, click redirect, provider webhook (signature/replay), engagement score recalculation, click automation. |
| `internal/httpapi/crm_coupon_helpers.go` | Server-side coupon validation/pricing, transactional application, payment completion, lead conversion from payment, campaign revenue conversion. |
| `internal/httpapi/crm_coupon_handlers.go` | Coupon campaign CRUD, coupon generation, coupons/redemptions lists, public validate, engagement weights API. |
| `internal/httpapi/crm_attribution.go` | Signup attribution, first/last touch, identity matching, unmatched setting, manual reconciliation, payment attribution helpers. |
| `internal/httpapi/crm_analytics_handlers.go` | Campaign analytics API with filters, rates, denominators, estimated-open caveats; internal notifications list. |
| `internal/httpapi/auth_handlers.go`, `google_handlers.go` | Registration captures attribution token (body/cookie) + coupon code; OAuth state stores attribution/coupon and attributes newly provisioned Google signups. |
| `internal/httpapi/subscription_checkout_handlers.go` | Existing checkout/activation extended for CRM coupons and attributed payment conversions. |
| `internal/httpapi/platform_coupon_handlers.go` | Public legacy coupon endpoint falls back to active CRM coupons. |
| `internal/config/config.go` | `CRM_EMAIL_WEBHOOK_SECRET` configuration. |

### Frontend files

- `web/src/Crm.tsx`
  - New **Coupons & Promotions** section: coupon campaign creation (all config
    fields), validation tester, campaign list with stats/status actions,
    lead-specific coupon generation, campaign coupons/redemptions, all coupons
    revoke/reactivate, redemption tracking table, signup attribution and
    manual reconciliation.
  - **Email Campaigns**: optional linked coupon campaign, open/click tracking
    toggles per campaign, coupon campaign selector in template preview/test,
    new **Analytics** tab with filters, summary KPIs, per-campaign table and
    estimated-open caveats.
  - **CRM Settings**: attribution model/window, unmatched signup action,
    tracking TTL, global open-tracking switch, automation rules JSON,
    separate engagement scoring weights table.
  - **Leads / Lead profile**: fit score and engagement score displayed
    separately, signup attributions, coupon assignments/redemptions, and all
    new timeline event types.
- `web/src/AuthScreen.tsx`: reads `satt` and `coupon`/`coupon_code` query
  parameters (also sessionStorage fallback), pre-fills coupon field, supports
  `?signup=1`, passes tokens to `api.register` and Google SSO start URL.
- `web/src/api.ts`: CRM coupon/attribution/analytics/engagement API client.

## 2. Database migration

`server/internal/database/migrations/0128_crm_engagement_coupons.sql`

Extends existing tables:
- `crm_leads`: `engagement_score` (0–100), `engagement_score_updated_at`.
- `crm_scoring_weights`: `score_type` (`fit`/`engagement`); seeds 8 engagement
  factors (delivered 5, opened 3, pricing click 20, demo click 20, signup visit
  12, trial 20, coupon redeemed 25, payment 40).
- `crm_email_logs`: `tracking_token` (unique), `open_tracking_enabled`,
  `html_body`, `delivery_status` (`accepted/delivered/deferred/bounced/complained/failed`),
  `bounce_type`, `bounce_reason`, `provider_response`, `complained_at`,
  `first_opened_at`, `last_opened_at`; indexes on tracking token and provider
  message id.
- `crm_campaigns`: `coupon_campaign_id`, `open_tracking_enabled`,
  `click_tracking_enabled`.
- `crm_lead_activities`: extended activity-type constraint for delivery, open,
  click, bounce, deferral, complaint, coupon lifecycle, payment and signup.
- `oauth_states`: `attribution_token`, `coupon_code`.
- `subscription_checkouts`: `crm_coupon_id`, `crm_coupon_code`,
  `trial_extension_days`.
- `crm_settings`: attribution model (`last_touch` default), attribution window
  (30 days), unmatched signup action (`record_unattributed` default or
  `create_lead`), tracking link TTL (180 days), global open tracking flag,
  automation rules JSON.

New normalized tables:
- `crm_coupon_campaigns` — name, description, mode (`shared`/`unique`), prefix,
  discount type (`percentage`/`fixed`/`free_trial_extension`/`fixed_intro_price`),
  value, min purchase, max discount, applicable plans/billing frequencies JSON,
  start/expiry, max total/per-customer redemptions, eligible segments JSON,
  new/existing eligibility, one-time duration (recurring disabled), status.
- `crm_coupons` — generated shared/unique codes, lead/email campaign/email log
  association, expiry, status lifecycle (`active/assigned/emailed/viewed/applied/redeemed/expired/revoked`),
  redemption counters; unique code index; partial unique per campaign+lead for
  unique mode.
- `crm_coupon_assignments` — coupon↔lead/email/campaign assignment with
  assigned/emailed/clicked/applied/redeemed timestamps and status.
- `crm_coupon_redemptions` — coupon, lead, tenant, user, subscription, checkout,
  plan/frequency, original price, discount, final price, trial extension days,
  payment status (`pending/paid/failed/refunded/not_applicable`), redemption
  status (`applied/redeemed/payment_completed/cancelled/expired`), timestamps.
- `crm_email_events` — delivered/deferred/bounced/complained/opened/clicked/
  unsubscribed/signup_page_visited/coupon_link_clicked events with source
  (`provider_webhook/pixel/redirect/system/manual`), URL, user-agent, IP hash,
  suspected-automated flag, provider event id, metadata.
- `crm_email_tracking_links` — per-email validated destination URL, opaque
  token, coupon code, click counters/timestamps, expiry; unique per log+URL.
- `crm_email_clicks` — click rows tied to tracking link, email, lead, campaign,
  destination, user-agent, IP hash, automated suspicion.
- `crm_attribution_tokens` — opaque `satt` tokens with email/click/lead/campaign,
  coupon code, destination, expiry, used_at.
- `crm_signup_attributions` — tenant/user/email, lead, token lead, status
  (`attributed/unattributed/needs_review/manual`), match method, registration
  source, attribution model/window, first-touch and last-touch references,
  attributed campaign/email/click, coupon code, signup timestamp; unique per
  tenant.
- `crm_campaign_conversions` — signup/trial/payment conversions per attribution
  with attributed revenue, coupon code, timestamps; unique attribution+type.
- `crm_automation_log` — dedupe for event-driven/no-engagement automation rules.
- `crm_internal_notifications` — queued internal rep notifications (e.g. demo
  link clicked) delivered by the background worker.
- `crm_webhook_receipts` — webhook replay protection keyed by provider/event id.

## 3. API specification

All management endpoints are platform-admin-only under
`/api/v1/platform/crm/*`; public tracking/coupon/webhook endpoints are under
`/api/v1/public/crm/*`. Response envelope and error format follow existing
Sewio conventions; every route is documented in `docs/openapi.yaml`.

### Tracking & webhooks (public)
| Method | Path | Notes |
|---|---|---|
| GET | `/public/crm/track/open/{token}` | Unique 1×1 GIF open pixel; returns image even on unknown/expired token; records open event, UA, IP hash, automated suspicion; updates first/last open; returns `Cache-Control: no-store`. |
| GET | `/public/crm/track/click/{token}` | Validates link token/expiry/stored destination; records click/event/attribution token; sets HttpOnly `sewio_satt` cookie; redirects 302 to destination with `satt` param. Rejects invalid/expired tokens (404/410). |
| POST | `/public/crm/webhooks/email?provider=...` | Provider event ingestion. Requires `X-Sewio-Signature: t=<unix>,v1=<hex hmac-sha256(secret,"<t>.<raw body>")>` within ±5 min; replay-protected via receipt key (`X-Webhook-Id` or body+signature hash). Accepts `{events:[...]}` or single event; supports generic and Mailjet-style field names. Returns processed/unmatched/duplicate counts. |
| POST | `/public/crm/coupons/validate` | Server-side coupon validation/pricing: `{code, plan_code?, plan_id?, billing_frequency?, email?, tenant_id?}`; returns `valid`, reason, discount label, original/discount/final price, trial extension days, expiry. Rate-limited. |

### Coupons & attribution (Super Admin)
| Method | Path | Notes |
|---|---|---|
| GET/POST | `/platform/crm/coupon-campaigns` | List with stats or create; shared campaigns generate shared coupon immediately. |
| GET/PATCH | `/platform/crm/coupon-campaigns/{id}` | Detail/update; detail includes coupons and redemptions. |
| POST | `/platform/crm/coupon-campaigns/{id}/generate` | Generate/assign shared coupon or unique coupons for selected `lead_ids` (optional email campaign/log association). |
| GET | `/platform/crm/coupons` | List coupons with filters (`coupon_campaign_id`, `lead_id`, `status`, `q`). |
| PATCH | `/platform/crm/coupons/{id}` | Set status `active`, `revoked`, or `expired`. |
| GET | `/platform/crm/coupon-redemptions` | List redemptions with filters. |
| GET | `/platform/crm/attributions` | List signup attributions (filter by status). |
| POST | `/platform/crm/attributions/{id}/reconcile` | Manually link an attribution to a CRM lead, link tenant/conversion, record conversion; audited. |
| GET | `/platform/crm/analytics/campaigns` | Campaign analytics with filters: `campaign_id`, `from`, `to`, `city`, `state`, `business_category`, `lead_status`, `coupon_campaign_id`, `plan_code`, `assigned_to`. |
| GET/PUT | `/platform/crm/engagement-weights` | List/update engagement scoring weights and recalculate engagement scores. |
| GET | `/platform/crm/notifications` | Internal CRM notifications (e.g. demo click alerts). |

Extended existing endpoints:
- `GET/PUT /platform/crm/settings` accepts `attribution_model`,
  `attribution_window_days`, `signup_unmatched_action`,
  `tracking_link_ttl_days`, `open_tracking_enabled`, `automation_rules`.
- `POST /platform/crm/campaigns`, `PATCH /campaigns/{id}` accept
  `coupon_campaign_id`, `open_tracking_enabled`, `click_tracking_enabled`;
  activation rejects inactive/missing coupon campaigns and coupon-variable
  templates without a linked coupon campaign.
- `POST /platform/crm/email-templates/{id}/preview|test` accept
  `coupon_campaign_id`; preview shows assigned code for a lead or clearly
  sampled code for sample preview; test email fails if a real lead lacks an
  assigned unique coupon.
- `GET /platform/crm/scoring-weights` stays company-fit; settings response also
  includes `engagement_weights`.
- Lead detail returns `engagement_score`, `attributions`,
  `coupon_assignments`, `coupon_redemptions`.
- `POST /auth/register` accepts `attribution_token` and `coupon_code`;
  Google OIDC start/callback carry attribution/coupon through `oauth_states`.
- `POST /settings/subscription/checkout` applies CRM coupons (all four discount
  types) server-side and stores CRM coupon fields on the checkout; legacy
  `plan_coupons` continues to work when code is not in CRM coupons.
- `GET /api/v1/public/coupons/{code}` falls back to active CRM coupons.

## 4. Email tracking implementation

- Every campaign email log gets a random tracking token (24 random bytes hex)
  and tracking flags from campaign/global settings.
- Links in rendered plain-text/HTML bodies are matched, validated (`http`/`https`
  only, no userinfo, no `javascript:`/`data:`), stored per email+URL with a
  random opaque token and replaced with `{FRONTEND_URL}/api/v1/public/crm/track/click/{token}`.
  Unsubscribe links remain direct.
- HTML body is built from escaped text with clickable links; optional 1×1
  pixel appended when open tracking enabled. HTML + plain-text are sent through
  existing Mailjet/SMTP adapters (`notify.Message.HTMLBody`).
- **Opens are approximate**: repeated pixel requests create multiple open
  events (total opens) but unique opens count distinct email logs; UA heuristic
  flags privacy proxies/scanners as `is_suspected_automated`; timeline opens
  say "(estimated)" with caveat. Engagement score only awards open points for
  non-suspected opens, with a low default weight (3).
- Clicks record total and unique (distinct email log) counts, destination URL,
  campaign/lead/email association, timestamps and automated suspicion; tracking
  URLs contain only random tokens (no lead ID/email/PII). Redirect destination
  always comes from server-stored validated URL, never request input.

## 5. Provider webhook integration

Configure:
```dotenv
CRM_EMAIL_WEBHOOK_USER=mailjet
CRM_EMAIL_WEBHOOK_SECRET=<random secret>
```
Point provider webhook to `POST /api/v1/public/crm/webhooks/email?provider=mailjet`.

- **Direct Mailjet webhooks**: configure the callback URL with HTTP Basic auth using `CRM_EMAIL_WEBHOOK_USER` (default `mailjet`) and `CRM_EMAIL_WEBHOOK_SECRET` as the password, e.g. `https://mailjet:<secret>@api-sewio.<domain>/api/v1/public/crm/webhooks/email?provider=mailjet`. Mailjet recommends Basic auth and does not HMAC-sign callbacks; use HTTPS only.
- **Signing gateway alternative**: send `X-Sewio-Signature: t=<unix>,v1=<hex hmac-sha256(secret, "<unix>.<raw body>")>`. Missing/bad credentials or stale timestamp (>5 min) returns 401; secret unset returns 503.
- Provider-confirmed delivery limitation: Mailjet emits no `delivered` event,
  so acceptance-only logs remain `accepted`; delivered states require an event
  from a provider/gateway that emits `delivered`.
- Replay protection: `X-Webhook-Id` when supplied, otherwise `provider:sha256(raw body)`
  (signature/timestamp headers are not part of the key, so gateway re-signing on retry
  remains idempotent), stored in `crm_webhook_receipts` inside the same transaction as event processing;
  duplicate request returns 200 with `duplicate: true`. Independently, per-event
  `event_id`/`id` values are deduplicated by a unique index on
  `crm_email_events(email_log_id, event_type, provider_event_id)`, so the same provider
  event re-delivered in a different batch/body is counted under `duplicates` without
  mutating delivery state or business counters. If processing fails the transaction
  rolls back so provider can retry.
- Event types normalized from `type`/`event` (case-insensitive): `delivered`,
  `deferred`/`blocked`, `bounced` (hard/soft; Mailjet `hard_bounce` boolean and
  `error` fields supported), `complained`/`spam`, `opened`, `clicked`,
  `unsubscribed`/`unsub` (suppresses and opts out the lead). Matches email log
  by provider `MessageID`/`MessageUUID`, custom id/idempotency key, tracking
  token, or log id. Mailjet `sent` events are treated as provider acceptance
  already recorded and ignored for delivery confirmation. **Mailjet does not emit
  a `delivered` event**; delivered confirmation requires a provider that emits
  delivered events or a separate provider API poller.
- Delivery semantics: sending API acceptance only sets `delivery_status=accepted`;
  `delivered` is set only by provider delivery event. Bounces record
  temporary/permanent type and reason, add suppression, set lead bounced and
  stop active recipients. Complaints suppress/opt out. Deferred records
  temporary failure without suppressing. All events write lead timeline entries.

## 6. Signup attribution implementation

- Click redirect creates an opaque `crm_attribution_tokens` row bound to
  lead/campaign/email/click/coupon with expiry based on attribution window
  (default 30 days), appends `?satt=<token>` to the destination and sets an
  HttpOnly SameSite=Lax cookie. Frontend reads `satt` from URL (and refreshes
  from sessionStorage/cookie fallback) and sends `attribution_token` on
  registration; Google SSO stores it in server-side `oauth_states`.
- At registration, attribution runs in its own transaction and never blocks
  registration. It validates token expiry/unused and click within window,
  matches lead by verified registration email, compares with token lead email:
  - token lead email matches registration email → `attributed` (`token_email_match`)
  - token missing but email matches lead → `attributed` (`email_match`, source
    `lead_email_match`)
  - token lead email differs from registration email → `needs_review` and NOT
    merged; admin reconciles in UI/API
  - no lead match → per `signup_unmatched_action`: `record_unattributed` stores
    unattributed registration, or `create_lead` creates a CRM company/lead then
    links/converts it
- Touch points are read from clicks within the window (server-side persistence);
  first-touch and last-touch references are stored, and attributed campaign is
  selected according to `attribution_model` (`last_touch` default or
  `first_touch`). Direct signup with no campaign is recorded as direct/unattributed.
- Attributed signup links the real tenant to the lead, sets status `converted`,
  records `crm_conversions` (payment pending), `account_created` and
  `trial_started` milestones, signup/trial `crm_campaign_conversions`, stops
  prospecting recipients, and logs timeline events. No tenant/organization is
  created by attribution code; it uses the tenant provisioned by registration.
- Payment completion (coupon checkout or attributed non-coupon checkout) records
  `payment` campaign conversion/revenue, `first_payment_received` milestone,
  lead payment status paid, conversion status, timeline payment/conversion
  events, and recalculates engagement score.

## 7. Coupon generation and redemption

- **Coupon campaigns** support shared or unique mode, prefix, all four discount
  types, min purchase, max discount, applicable plan codes and billing
  frequencies, start/expiry, total and per-customer limits, eligible segments
  (business categories/cities/states), new/existing eligibility, one-time duration and status (recurring campaigns are rejected with `RECURRING_NOT_SUPPORTED` until renewal billing support exists).
- **Generation**: shared campaigns create one shared coupon with admin-specified
  code or crypto-random suffix; unique mode creates one crypto-random code
  (`PREFIX-XXXXX`, 32-char unambiguous alphabet, crypto/rand) per lead, and
  reuses it for the same lead/campaign; coupon assignments record lead/email
  campaign/email log and lifecycle timestamps.
- **Email integration**: templates support `{{coupon_code}}`,
  `{{coupon_discount}}`, `{{coupon_expiry}}`, `{{coupon_campaign}}`,
  `{{coupon_redemption_url}}`. Worker resolves/assigns coupon before sending;
  if coupon campaign is inactive/expired/assignment fails, recipient is stopped
  with `coupon_unavailable` and NO email is sent. Coupon method ensures unique
  generation serialized by locking coupon campaign row.
- **Validation**: server-side `checkCRMCoupon` verifies status, dates, plan,
  billing frequency, new/existing eligibility (based on paid invoices),
  segments, unique-coupon lead/email ownership, total redemption limit and
  per-customer limit, then computes pricing with decimal arithmetic (never trusts
  frontend amounts). Validation examples: percentage capped at max discount,
  fixed capped at plan price, intro price must not exceed plan price, trial
  extension whole days 1–3650.
- **Concurrency**: `applyCRMCouponTx` locks coupon+campaign rows (`FOR UPDATE`),
  re-checks limits, excludes the tenant's existing pending application when
  updating at checkout, and uses unique checkout redemption index. Coupon
  `redemption_count` reserved on application; `redeemed_count` incremented on
  payment completion. Race-safe total/per-customer limits are enforced from
  `crm_coupon_redemptions` inside the transaction.
- **Lifecycle tracking**: assigned → emailed → viewed/clicked link →
  applied → redeemed/payment_completed (with separate payment status,
  `trial_extension_days`, original/discount/final prices, plan, tenant, lead,
  subscription and checkout references). `free_trial_extension` extends trial
  on signup application or subscription period on checkout activation.
  `fixed_intro_price`/one-time discounts price the checkout. Recurring
  coupon campaigns are rejected by the API (`RECURRING_NOT_SUPPORTED`) and are
  not applied until renewal billing integration exists and renewal-invoice
  tests cover it.
- Coupon codes can be applied at registration (recorded as applied/pending, not
  paid) and at subscription checkout (existing checkout flow); invalid coupons
  never block registration and are ignored/logged; checkout returns validation
  error for invalid coupons.
- Paid checkout via existing Razorpay/webhook path calls existing
  `activateSubscriptionCheckout`, which marks redemption paid, links lead,
  updates analytics/revenue and timeline.

## 8. Analytics dashboard & engagement scoring

`GET /platform/crm/analytics/campaigns` (and Email Campaigns → Analytics tab):

- **Email performance**: attempted, delivered, bounced, deferred, failed,
  complained, accepted-not-delivered, total opens, unique opens, unique opens
  excluding suspected automated, suspected automated opens, total clicks,
  unique clicks, unsubscribed.
- **Rates and denominators** (returned in `definitions`):
  - delivery rate = delivered / attempted
  - delivery failure rate = (failed + bounced) / attempted
  - unique open rate = unique opens / delivered (estimated; excludes bounced/undeliverable)
  - click-through rate / unique click rate = unique clicks / delivered
  - click-to-open rate = unique clicks / unique opens (estimated)
  - unsubscribe rate = unsubscribed / delivered
  - campaign conversion rate = signup conversions / delivered
  - paying conversion rate = paying customers / signup conversions
  - average revenue per converted lead = attributed revenue / paying customers
- **Conversion performance**: signup conversions, trial registrations, paying
  customers, coupon assignments/emailed/viewed/applied/redemptions,
  successful coupon payments, attributed revenue.
- **Filters**: campaign, date range, city, state, business category/industry,
  lead status, coupon campaign, subscription plan, sales rep.
- Open metrics are explicitly flagged `estimated_open_metrics: true`,
  `open_metric_note`, UI asterisks and suspected automated count.
- **Engagement score** is a separate 0–100 field (`crm_leads.engagement_score`)
  with configurable engagement weights (8 factors; opens low weight; only
  non-suspected opens count). Company-fit score (`current_lead_score`) remains
  unchanged and both are shown separately in lead list/profile/settings.

## 9. Automated follow-ups

Configurable via `crm_settings.automation_rules` and Settings UI:
- `no_engagement_followup_enabled` / `no_engagement_followup_days` (default 3):
  delivered email with no open/click after N days and lead not replied/stopped/
  converted creates one follow-up task (deduped by automation log); wording
  explicitly says missing opens are not proof of being unread.
- `pricing_click_creates_task` (default true): click on pricing/plans URL
  creates a commercial-discussion follow-up task and timeline entry.
- `demo_click_notifies_rep` (default true): click on demo URL queues an internal
  notification emailed to assigned rep by background worker (and timeline entry).
- Signup completion / payment completion stop prospecting recipients; coupon
  redemption stops promotional recipient statuses; campaign approval still
  required before activation.

## 10. Security and privacy

- Tracking, attribution, coupon codes and tokens are cryptographically random
  (`crypto/rand`, 24–32 random bytes); no PII in public tracking URLs.
- Tracking link and attribution token expiry configurable (defaults 180 days
  links, 30-day attribution window); token click window enforced at signup.
- Open redirect protection: destinations validated on creation and redirect from
  stored server-side URL; protocol restricted to http/https; no userinfo.
- Webhook HMAC-SHA256 verification, timestamp window, replay receipts.
- All tracking/coupon validation server-side; no frontend-supplied discount.
- Coupon unique codes tied to assigned lead/email; redemption limits checked in
  transactions with row locks; unredeemable/revoked coupons rejected.
- Suppression/unsubscribe rules remain enforced in worker and signup coupon
  validation; bounce/complaint webhooks add suppressions & stop sequences.
- Public coupon validation rate-limited; management endpoints require platform
  admin; important coupon/attribution/reconciliation actions audited.
- No fingerprinting or invasive tracking; open tracking can be disabled per
  campaign and globally; user-agent heuristic is a stored “suspected” flag, not
  a certainty claim.
- IP addresses stored only as existing application IP hash.
- Retention: tracking/event tables are normalized and can be pruned by configurable
  policy (no automatic deletion job added yet; see limitations).

## 11. Automated tests

- `server/internal/crm/engagement_test.go` (unit): URL validation, automated UA
  detection, HTML escaping/linkify, all coupon discount types and caps/errors,
  coupon code randomness/format, query param append, coupon extraction, link
  classification.
- `server/internal/httpapi/crm_engagement_test.go` (PostgreSQL integration):
  - tracking campaign send, accepted-vs-delivered, HTML pixel/click rewriting,
    signed webhook delivery, bad signature, stale timestamp, replay protection,
    delivered event/activity dedupe, open pixel 1×1 GIF, total vs unique vs
    suspected automated opens, timeline once, engagement score progression,
    click redirect opaque Location/cookie, no PII in URL, click totals/uniques,
    signup-page event, pricing-click follow-up task, demo-click rep notification
    queued/emailed, deferred/bounced webhook + suppression + timeline,
    no-engagement follow-up deduped;
  - shared/unique coupon campaign creation, public validation/pricing/plan
    eligibility, unique code generation format, template preview coupon vars,
    draft coupon campaign activation rejection, coupon email variables and
    assignment emailed/viewed/status, delivered webhook, coupon redemption link
    click with satt, end-to-end signup attribution (token+email match, first/
    last touch, lead conversion, milestones, signup/trial conversions,
    coupon applied pending), checkout pricing (pending checkout), simulated
    payment activation → redemption payment_completed/paid, coupon/assignment
    redeemed, lead payment/conversion milestones, campaign payment revenue,
    engagement score 100 separate fit 20, analytics summary/rates/denominators,
    shared coupon max total limit, mismatched-email signup needs_review (no
    merge), manual reconciliation linking a lead;
  - coupon assignment failure (paused coupon campaign) prevents send and stops
    recipient with `coupon_unavailable`.
- Existing full backend suite continues to pass; frontend TypeScript/Vite build
  and bundle/i18n checks pass.

## 12. Deployment instructions

1. Deploy updated API/web code.
2. Start API normally; migration `0128_crm_engagement_coupons.sql` applies via
   the embedded migration runner. (Existing data is preserved; new columns have
   safe defaults; `delivery_status` defaults to `queued`, and pre-existing rows
  are backfilled from send status with legacy `sent` mapped to `accepted` only.)
3. Set `CRM_EMAIL_WEBHOOK_USER` (default `mailjet`) and `CRM_EMAIL_WEBHOOK_SECRET`
   in the API environment. For direct Mailjet delivery events configure the
   webhook URL as `https://mailjet:<secret>@api-sewio.<domain>/api/v1/public/crm/webhooks/email?provider=mailjet`
   (HTTPS only); or front it with a signing gateway sending `X-Sewio-Signature`.
   Mailjet does not send a `delivered` event; see limitations below.
4. Ensure Mailjet/SMTP env vars are configured (existing); ensure
   `FRONTEND_URL` points to the signup app so tracked links/attribution/coupon
   redemption URLs resolve and `sewio_satt` cookie matches the signup domain.
   Public signup route currently served by existing `AuthScreen`; links should
   target the app signup URL (e.g. `{FRONTEND_URL}/?signup=1`) or storefront
   signup URL registered in CRM templates.
5. Rebuild frontend (`npm run build`). Verify:
   - CRM → Coupons & Promotions: create shared/unique campaign, validate code.
   - Email Campaigns → create campaign with coupon/tracking options, preview,
     activate, send; click link and confirm redirect with `satt`; complete
     signup/checkout to see attribution + redemption + payment.
   - Email Campaigns → Analytics shows metrics/estimated-open caveat.
   - CRM Settings shows engagement weights/attribution/automation settings.
6. For production database security, existing RLS notes apply: new CRM tables
   are platform-scoped without `tenant_id` and accessible only through
   platform-admin endpoints; `crm_email_events` etc intentionally platform-level.

## 13. Environment variables

| Variable | Required | Purpose |
|---|---|---|
| `CRM_EMAIL_WEBHOOK_USER` | Recommended | Basic-auth username in the provider webhook URL (defaults to `mailjet`). |
| `CRM_EMAIL_WEBHOOK_SECRET` | Yes for provider delivery webhooks | Basic-auth password for direct Mailjet callbacks, or HMAC secret for `X-Sewio-Signature` gateways; unset returns 503. |
| `MAILJET_*` or `SMTP_*` | Yes for actual sending | Existing provider configuration; campaign/test/reminder emails use it. |
| `FRONTEND_URL` | Yes | Base URL for tracked links, unsubscribe footer, coupon redemption URL, `sewio_satt` cookie scope. |
| `DATABASE_URL` | Yes | Runs migration 0128. |
| `PLATFORM_ADMIN_EMAILS` | Recommended | CRM access/reminder recipients/sales rep accounts. |

No other new env vars; attribution model/window, TTL, open tracking defaults,
automation rules, coupon campaigns and engagement weights are configurable in
CRM Settings/database.

## 14. Known limitations and external dependencies

- **Provider webhook payload shape**: generic normalizer accepts Mailjet-style
  fields (`event`, `MessageID`, `CustomID`, `time` Unix seconds, `email`, `url`,
  `error`, etc.) and generic `{type, message_id, timestamp, ...}`; if a provider
  sends a materially different payload/signature scheme, add a thin adapter in
  `handleCRMEmailWebhook`/signature check. Webhook signature format must be
  implemented by the provider/proxy (or provider webhook forwarded through a
  signing gateway).
- **Email open accuracy**: pixels/proxies/scanners/prefetching make opens
  approximate; UI/API explicitly label estimates and suspected automated opens.
- **Recurring coupon billing**: disabled. The API rejects `discount_duration=recurring` at campaign create/update and validation refuses to apply a legacy recurring row (`RECURRING_NOT_SUPPORTED`). Re-enable only after the renewal billing engine safely re-applies discounts and renewal-invoice tests exist.
- **Pending redemption expiry**: `crm.Worker.ProcessCouponExpiryOnce` expires abandoned `applied`/`pending` redemptions older than configurable `crm_settings.coupon_pending_redemption_ttl_minutes` (default 1440) and atomically releases coupon `redemption_count` quota. It also closes the associated pending checkout and expires its pending provider attempts. Completed/paid redemptions are never expired. **Remediation correction:** a late successful payment for an expired/obsolete checkout is never activated and does not restore quota; the checkout/attempt is moved to `reconciliation_required` with an open `payment_reconciliations` row for operator reconciliation/refund, leaving invoices/subscription/counters unchanged. Duplicate paid callbacks are idempotent.
- **Unique coupon identity**: unique coupons bind fail-closed to the immutable `crm_coupons.assigned_to_email` snapshot. Missing or mismatched email input fails (`COUPON_IDENTITY_REQUIRED`/`ASSIGNED_TO_ANOTHER_CUSTOMER`); mutating `crm_leads.email` does not rebind a coupon. When the snapshot is blank, an explicit link between the coupon lead and redeeming tenant (`crm_conversions` or `crm_leads.conversion_tenant_id`) is required; otherwise redemption fails closed. Blank lead email never matches an arbitrary customer.

- **Coupon redemption link click vs application**: email click marks coupon
  assignment viewed, but coupon remains `applied` until checkout/signup applies
  it and `payment_completed` only after the existing payment activation path
  (Razorpay/webhook or zero-amount checkout) succeeds. Manually recording a
  paid external payment for a signup-applied coupon is not exposed as a separate
  admin endpoint (activation path is the integration point).
- **Provider webhooks for replies**: replies are still recorded via CRM
  “Mark replied” endpoint; inbound reply parsing from mailbox provider is not
  implemented (same as base CRM).
- **XLSX/multi-sheet** and other base CRM limitations remain from
  `CRM_MODULE.md`.
- **Retention job**: the existing six-hourly `scheduler.RetentionWorker` now
  purges old CRM telemetry when the tables exist and respects the `audit`
  legal-hold scope. Configurable CRM settings (days): `crm_event_retention_days`
  (default 180, events/clicks), `crm_tracking_link_grace_days` (default 30
  after link/attribution-token expiry), `crm_webhook_receipt_retention_days`
  (default 30), `crm_automation_log_retention_days` (default 365),
  `crm_internal_notification_retention_days` (default 90). Coupon redemptions,
  attributions and campaign conversions are financial/attribution records and
  are not deleted automatically.
- **Google SSO attribution**: carries satt/coupon via server-side oauth_states
  captured at start URL; if the user opens Google SSO directly without
  `satt`/coupon query/cookie, signup is recorded as direct/unattributed (per
  unmatched setting).
