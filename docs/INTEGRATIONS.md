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
