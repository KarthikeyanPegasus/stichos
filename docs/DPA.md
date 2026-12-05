# Data-processing agreement (DPA) template and acceptance

**Version:** 2026-12-01 · **Status:** template for operator/legal review

> This is a working DPA template shipped with the product. It is not legal
> advice. The operator must have counsel review it and sign the final version
> with each tenant. The application records acceptance of this version and the
> signatory; it does not replace a signed contract where one is required.

## 1. Parties

- **Processor:** the Sewio operator that hosts the workspace (name, address and
  registration details supplied by the operator).
- **Controller:** the tenant named in the workspace business profile.

## 2. Subject matter and duration

The processor processes personal data on behalf of the controller to provide the
Sewio manufacturing and order-management service, for the term of the
subscription and the retention periods described in section 7.

## 3. Nature and purpose of processing

- Staff account management, authentication, MFA and audit logging.
- Customer, buyer-portal and worker records used for orders, production,
  billing, payroll and support.
- Transactional email and notifications initiated by the controller.
- Payment collection through the payment provider selected by the controller.

## 4. Categories of data subjects and personal data

| Data subject | Personal data |
|---|---|
| Controller staff | Name, email, phone, password hash, TOTP secret, session metadata, audit events |
| Buyers / customer contacts | Name, email, phone, address, portal account, order and invoice metadata |
| Workers | Name, phone, worker code, attendance, wage type/rate, payroll amounts |
| Storefront visitors | Contact details they submit in an enquiry or order |

No payment card data, national identifiers or special-category data are
intended to be stored.

## 5. Processor obligations

1. Process personal data only on documented instructions from the controller.
2. Ensure personnel are bound by confidentiality.
3. Implement the technical and organisational measures described in
   `docs/SECURITY_COMPLIANCE.md`.
4. Assist with data-subject requests through the DSAR workflow described below.
5. Notify the controller without undue delay after becoming aware of a personal
   data breach.
6. Engage subprocessors only as disclosed in `docs/SUBPROCESSORS.md`, with
   equivalent obligations.
7. Delete or return personal data at the end of the service, subject to
   statutory retention.
8. Make available information necessary to demonstrate compliance and allow
   audits subject to reasonable confidentiality.

## 6. Subprocessors

The current list is served by `GET /api/v1/compliance/subprocessors` and
documented in `docs/SUBPROCESSORS.md`. The controller is notified of material
changes through the operator's normal release communication.

## 7. Retention and erasure

Statutory order, invoice, tax and payroll records are retained for the period
required by law. When a DSAR erasure is executed, identifying fields are removed
from the customer, contact, address, portal-account and worker records while the
financial records are retained in anonymised form.

## 8. Acceptance

An owner or manager accepts this DPA in **Settings → Compliance**. The platform
records:

- DPA version,
- signatory name and email,
- accepting user,
- timestamp,
- hashed source IP.

Platform administrators can review acceptances through
`GET /api/v1/platform/dpa-acceptances`. Acceptance is per tenant and per version;
a new version must be accepted again.

## 9. Operator checklist before relying on this template

- [ ] Legal review of this template for the operator's jurisdiction.
- [ ] Fill in processor legal entity, address and contact.
- [ ] Confirm the subprocessor list matches the deployment.
- [ ] Confirm breach-notification contact and timelines.
- [ ] Confirm the statutory retention period with the operator's accountant.
