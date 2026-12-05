# Subprocessors

**Last reviewed:** 1 December 2026

Sewio discloses the categories of subprocessors that may process tenant data.
The authoritative list is stored in the `subprocessors` table and served by
`GET /api/v1/compliance/subprocessors`. Operator-selected providers must be
confirmed and given legal names before this list is published to customers.

| Provider (template) | Category | Purpose | Location | Status |
|---|---|---|---|---|
| Cloud hosting provider | Infrastructure | Application servers and network edge | Configured by operator | Active |
| Managed PostgreSQL provider | Infrastructure | Business data, audit logs and backups | Configured by operator | Active |
| Object storage / CDN | Infrastructure | Uploaded documents and storefront media | Configured by operator | Planned |
| Transactional email (SMTP) | Communications | Portal invites, password resets, order and support email | Configured by operator | Active |
| Razorpay | Payments | Subscription and buyer payments when connected | India | Active |
| Stripe | Payments | Subscription and buyer payments when connected | Global | Active |
| PayPal | Payments | Subscription and buyer payments when connected | Global | Active |
| WhatsApp Business API provider | Communications | Order and support notifications when configured | Configured by operator | Planned |
| SMS gateway | Communications | OTP and order notifications when configured | Configured by operator | Planned |
| Error monitoring provider | Operations | Scrubbed errors and traces without request bodies | Configured by operator | Planned |

## Rules

1. A subprocessor is only used for the purpose listed above.
2. Each subprocessor must have a data-processing agreement that flows down the
   tenant DPA obligations.
3. New subprocessors are added to the table and this document before they
   process production tenant data.
4. Retired subprocessors are marked `retired` rather than deleted so the
   historical disclosure remains reviewable.
5. Tenant data is never sold or used for advertising.

## Operator checklist

- [ ] Replace template names with the legal entity of each provider.
- [ ] Confirm hosting and database regions.
- [ ] Attach the provider DPA URL in the `dpa_url` column.
- [ ] Confirm which optional providers are actually enabled per deployment.
- [ ] Notify tenants of material changes.
