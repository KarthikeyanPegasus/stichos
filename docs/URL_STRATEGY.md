# URL strategy

Sewio is one SPA that changes mode based on the hostname. In production every
host points at the same static build; the API stays on its own origin (or is
proxied under the same hosts).

| Host | Purpose |
|---|---|
| `www.<domain>` | Marketing landing page and links into the product |
| `auth.<domain>` | Sign in, registration, password reset, invitation and verification flows |
| `admin.<domain>` | The business workspace (orders, production, billing, settings) |
| `admin.<domain>/<company-slug>` | Opens the workspace for a specific company the signed-in user belongs to |
| `superadmin.<domain>` | Separate platform-admin console and sign-in |
| `order.<domain>/<company-slug>` | Public, branded storefront where buyers place orders |
| `order.<domain>` | Central buyer portal: one sign-in, every supplier and order |

The plain host (no subdomain) keeps the legacy paths working for local
development: `/`, `/admin` and `/<company-slug>`.

## Sessions across subdomains

A session created on `auth.<domain>` has to be usable on `admin.<domain>`.
In production set:

```env
COOKIE_DOMAIN=.example.com
```

The session and CSRF cookies are then issued for the parent domain. If the
cookie is not shared, `admin.<domain>` falls back to an inline sign-in form
after one redirect instead of looping. That fallback is also what makes
`*.localhost` development work, because browsers reject `Domain=.localhost`.

## Local development

`*.localhost` resolves to `127.0.0.1` in Chromium and Safari. With the Vite
dev server on port 5173:

- `http://www.localhost:5173`
- `http://auth.localhost:5173`
- `http://admin.localhost:5173`
- `http://superadmin.localhost:5173`
- `http://order.localhost:5173/<company-slug>`

Vite is configured to accept `.localhost` hosts. The admin host shows an inline
sign-in in development so no cross-subdomain cookie is required.

## Storefront

Storefronts are configured in **Settings → Storefront**:

- publish toggle and a shareable address (`order.<domain>/<slug>`)
- colours, font family and corner radius
- headline, subheadline, about copy, contact details and footer note
- custom logo and cover image, plus a gallery of up to eight photos
- minimum order value and lead time
- up to eight content sections
- live preview beside the editor
- a large "Powered by Sewio" footer on the public page

Public buyers see the tenant's active catalogue (products with a sale rate).
Submitting an order creates or matches a customer by email/phone and writes a
**draft** sales order with the contact details in the notes. The team then
confirms it in Orders as usual.

Buyers can also create an account on the storefront. The account is scoped to
that supplier and lets them sign in, see previous orders, follow each order's
status, open line-level detail and update their name and phone. Orders placed
while signed in are attached to the linked customer record automatically. A
buyer can keep separate sessions with different suppliers on the same
`order.<domain>` host.

There is no public supplier directory. `order.<domain>/` is a central buyer
portal instead: the buyer signs in with the email and password they used on
their supplier pages, and sees every supplier account that matches those
credentials together with a combined order history and per-supplier status
counts. Each supplier card links back to that supplier's catalogue. Only
accounts whose password matched at sign-in are exposed by the portal session.

## Deployment checklist

1. Point `www`, `auth`, `admin`, `superadmin` and `order` at the SPA.
2. Set `COOKIE_DOMAIN=.yourdomain.com` on the API.
3. Add every public origin to `CORS_ALLOWED_ORIGINS` if the API is on a
   different origin.
4. Set `FRONTEND_URL` to the admin origin for links in emails.
5. Enable the storefront per tenant in Settings → Storefront.
