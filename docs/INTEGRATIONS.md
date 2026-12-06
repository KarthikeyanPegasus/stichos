# Integrations and MCP

All integration configuration lives in **Settings → Integrations** and is stored per tenant in
`tenant_integrations`. Sewio's own MCP server is configured separately under **Settings → MCP**. Credentials never leave the backend except as masked inputs; API keys for the
Sewio MCP server are stored only as SHA-256 hashes (`tenant_api_keys`).

Base URLs below assume the API is served at `https://api.example.com`. In development the API runs on
`http://localhost:8080`.

## Payment gateways

### Razorpay

Fields: `key_id`, `key_secret`, `webhook_secret`.

- Test connection calls `GET /v1/payments?count=1` with basic auth.
- **Payment link**: creates a Razorpay payment link for the invoice at
  `POST /v1/payment_links` and stores the returned `short_url`.
- Webhook: add `https://api.example.com/api/v1/webhooks/payments/razorpay` in the Razorpay dashboard
  with the same `webhook_secret`. Events `payment_link.paid` and `payment_link.expired` are handled.

### Stripe

Fields: `publishable_key`, `secret_key`, `webhook_secret`.

- Test connection calls `GET /v1/balance`.
- **Payment link**: creates a Stripe Checkout Session (`mode=payment`) and stores the hosted URL.
- Webhook: `https://api.example.com/api/v1/webhooks/payments/stripe`, signing secret in
  `webhook_secret`. `checkout.session.completed` marks the attempt paid.

### PayPal

Fields: `client_id`, `client_secret`, `mode` (`sandbox` or `live`).

- Test connection exchanges client credentials for an OAuth token.
- **Payment link**: creates a PayPal Order and returns the `approve` link.
- Webhook: `https://api.example.com/api/v1/webhooks/payments/paypal`. Set the dashboard webhook ID in
  `webhook_id`; verification is performed through PayPal's
  `/v1/notifications/verify-webhook-signature` API.

Payment attempts are recorded in `payment_attempts` with provider order ID, amount, currency, status,
checkout URL and the raw provider response.

### Platform plan payments (Razorpay)

SaaS plan purchases, upgrades and renewal checkouts use a **platform-owned** Razorpay account, not a
tenant integration. Configure it from **Platform console → Plans & pricing → Plan payments · Razorpay**:

- fields: `key_id`, `key_secret`, `webhook_secret`;
- credentials are sealed with `INTEGRATION_ENCRYPTION_KEY` and stored in
  `platform_payment_providers`;
- for local or early deployments the server also falls back to the `RAZORPAY_KEY_ID` and
  `RAZORPAY_KEY_SECRET` environment variables (`server/.env`) when the provider is not enabled
  in the console. `RAZORPAY_KEY_SECRET` is used only server-side and is never sent to the browser;
- the webhook URL is shown in the console and is normally
  `https://admin-sewio.<domain>/api/v1/webhooks/payments/razorpay`;
- subscribe to `payment_link.paid` in the Razorpay dashboard with the same webhook secret;
- on a valid webhook, the pending `subscription_checkout` is activated, the subscription moves to the
  purchased plan, a paid subscription invoice is created and the change is audited/outboxed.

#### Standard Checkout (in-app payment modal)

The Settings → Billing plan picker uses **Razorpay Standard Web Checkout** rather than redirecting to a
Payment Link:

1. `POST /api/v1/settings/subscription/razorpay/order` prices the plan (coupon + GST), creates a
   Razorpay order via `POST https://api.razorpay.com/v1/orders`, records a `payment_attempt` and
   returns `{checkout_id, order_id, amount, currency, key_id, ...}`. Zero-value checkouts activate
   immediately. The endpoint returns `401 RAZORPAY_AUTH_FAILED` for bad credentials and
   `400 AMOUNT_TOO_SMALL` when the total is below 100 paise.
2. The web app loads `https://checkout.razorpay.com/v1/checkout.js`, opens the modal with the returned
   `order_id`/`key_id`, and handles success, `payment.failed` and user dismissal.
3. `POST /api/v1/settings/subscription/razorpay/verify` verifies the HMAC-SHA256 signature
   (`order_id + "|" + payment_id` with the key secret). A mismatch returns
   `400 SIGNATURE_MISMATCH` and does **not** mark anything paid. On success the attempt is marked
   `paid`, the checkout is activated and the subscription switches plan.

The Payment Link webhook remains supported and can still settle a checkout independently if
configured, so Standard Checkout is additive.

Tenant Razorpay/Stripe/PayPal integrations remain for **tenant invoices, storefront deposits and
customer receipts**; they are not used for buying Sewio plans.

## Calendar sync

### Google Calendar

Fields: `client_id`, `client_secret`, `refresh_token`, `calendar_id` (defaults to `primary`).

- Create an OAuth client with the Calendar scope, authorize once, and store the refresh token.
- **Sync now** on the Google Calendar card pushes upcoming order promised-delivery dates and
  delivery dates (previous 7 days to next 90 days) into the calendar as all-day events.

### iCal feed

Saving the iCal integration generates a tenant feed token and displays a subscribe URL:

```
https://api.example.com/api/v1/calendar/feed/<feed_token>.ics
```

The feed contains the same order and delivery dates as Google Calendar sync. Use it in Google
Calendar, Apple Calendar or Outlook with "subscribe by URL". Regenerating the integration removes the
old token only when the row is deleted.

## Notifications

### Webhook

Fields: `url`, `secret`. Delivery workers POST notification payloads to the URL with
`Authorization: Bearer <secret>` when a secret is set. **Test connection** posts a sample
`sewio.test` event.

### WhatsApp

Fields: `phone_number_id`, `business_account_id` (informational), `access_token`, `api_version`
(defaults to `v19.0`). Messages are sent through the WhatsApp Business Cloud API
(`POST /{version}/{phone_number_id}/messages`) using the tenant credentials at delivery time.

Email/SMS delivery still uses the server-level SMTP/SMS sender configuration. The webhook channel can
be used for SMS gateways.

## Sewio MCP server

Sewio exposes its own MCP server so AI agents can read tenant data:

```
POST https://api.example.com/api/v1/mcp
Authorization: Bearer sewio_<key>
Content-Type: application/json
```

Create keys under **Settings → MCP → API keys**. Keys are shown once and are
stored hashed. Supported scopes:

| Scope | Tool |
|---|---|
| `customers.read` | `list_customers` |
| `orders.read` | `list_orders` |
| `dashboard.read` | `get_dashboard_summary` |
| `catalog.read` | `list_products` |

The endpoint implements JSON-RPC 2.0 MCP methods `initialize`, `ping`, `notifications/initialized`,
`tools/list` and `tools/call`, and returns `Mcp-Session-Id` for session continuity.

Example Claude Code registration:

```bash
claude mcp add --transport http sewio https://api.example.com/api/v1/mcp \
  --header "Authorization: Bearer sewio_xxx"
```

Revoking a key takes effect immediately because every request re-checks the hash, revocation time and
expiry.

## Security notes

- Integration credentials are stored as tenant data in `tenant_integrations.config` (JSONB). Encrypt
  that column at rest or move secrets to a KMS/secrets manager before processing live payment
  credentials.
- MCP API keys are hashed, never returned by list endpoints, and support expiry plus revocation.
- Payment webhooks verify provider signatures before changing any state.
- The iCal feed token is a bearer capability for calendar dates only; treat the URL as a secret.
