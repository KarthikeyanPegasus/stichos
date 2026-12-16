# Final Consolidated Production-Readiness Report & Approval Gate

Date: 2026-12-16
Branch: `stabilization/phase2-3` (local isolated worktree)
Baseline production branch: `main` / `origin/main` at `e47cf35` (notification system, migration `0129`). **No Phase 1, Phase 2 or Phase 3 artifact has been pushed, merged, deployed, or migrated in production.**

## 1. Release train

| Phase | Branch/commit(s) | Migration(s) | Report |
|---|---|---|---|
| Phase 1 — Notification RBAC & retention stabilization | `stabilization/phase1` @ `6fcbb74` | `0130_notification_admin_permissions.sql` (after `0129`) | `docs/PHASE1_STABILIZATION.md` |
| Phase 2 — CRM engagement, coupons & provider delivery | `stabilization/phase2-3` @ `f062f28`, report `36723da` | `0128_crm_engagement_coupons.sql` (order-compatible after `0130`) | `docs/PHASE2_CRM_ENGAGEMENT.md` |
| Phase 3 — Reliability, unified limits & observability | `stabilization/phase2-3` @ `0057672` (this report commit follows) | `0131_delivery_reliability_observability.sql` (after `0128`–`0130`) | `docs/PHASE3_RELIABILITY_OBSERVABILITY.md` |

Rationale: Phase 1 is isolated so the urgent RBAC/retention fix can be reviewed and released independently. Phase 2 and Phase 3 are kept on separate commits on the same branch so Phase 3 can be reviewed/released only after Phase 2 acceptance.

## 2. Local verification summary

All checks performed locally against PostgreSQL 16; no production access.

| Check | Result |
|---|---|
| Phase 1 full backend suite, migration drill over `0129`, restore drill, frontend build + 8 checks | PASS (see Phase 1 report) |
| Phase 2 full backend suite (`internal/httpapi` 302.316s), vet, targeted CRM/lifecycle tests, frontend build + 8 checks | PASS |
| Phase 2 migration ordering drill (`0128` applied after recorded `0129`+`0130`) | PASS; existing data preserved; legacy `sent` -> `accepted`, `failed` -> `failed` |
| Phase 3 full backend suite (`internal/httpapi` 317.870s) | PASS |
| Phase 3 `go vet ./...` | PASS |
| Phase 3 feature tests + scenarios A–E | PASS |
| Phase 3 frontend build + 8 checks | PASS |
| Phase 3 migration drill (`0131` over `0128`–`0130` with seeded legacy CRM rows) | PASS; legacy rows preserved; new columns/constraints/settings present |
| Prometheus alert YAML parse | PASS |

Key guarantees tested end-to-end:
- Provider API acceptance is never treated as delivered; `delivered` requires a provider-confirmed event; Mailjet `sent` ignored; duplicate event IDs/requests and out-of-order/delayed callbacks are safe.
- Mailjet-compatible Basic auth and signing-gateway HMAC paths work; bounce/complaint/unsubscribe map to suppression/opt-out.
- CRM internal notifications retry with backoff and dead-letter on permanent/exhausted failures; rate limits never consume retry attempts.
- One shared email rate limit spans customer queue, staff delivery, buyer email and CRM workers.
- Abandoned coupon redemptions expire idempotently and release quota; paid completions are preserved and late payment after expiry is honoured.
- Public tracking open/click endpoints have dedicated IP/token limits (429) and metrics.
- Prometheus metrics expose queue/delivery depth, attempts/outcomes, webhook failures/events, send-limit rejections, tracking abuse, coupon expiry and worker liveness; alerts file provided.
- Worker structured logs carry correlation IDs and worker names.
- Recurring coupon discounts are rejected in API/validation and removed from UI until renewal billing integration and renewal-invoice tests exist.

## 3. Known residual risks / limitations (explicit)

1. **Mailjet delivered confirmation (P1-2, open)**: Mailjet documents no `delivered` webhook and its message APIs do not expose a distinct delivered state. With direct Mailjet callbacks, logs remain `accepted` until a later provider event; delivered states/analytics only populate from providers/gateways emitting `delivered`. A Mailjet API poller or alternate provider is a separate integration and is not implemented.
2. **Recurring coupon renewal billing (P1-4, intentionally disabled)**: recurring campaigns rejected with `RECURRING_NOT_SUPPORTED`; renewal-invoice application/tests remain out of scope.
3. **Tracking rate limiting**: Redis-backed when `REDIS_URL` is configured; otherwise per-process memory fallback (bounded per instance, not globally coordinated without Redis).
4. **Other prior audit items not in this Phase 3 scope remain open**: legacy scheduler/dunning direct notification inserts, customer self-service unsubscribe/preferences, inbound reply ingestion, customer SMS/WhatsApp/Push delivery, full HTML sanitizer, RLS defense-in-depth, no automatic down migrations (forward-fix/backup restore). See `docs/POST_IMPLEMENTATION_AUDIT.md` on main for register.
5. **No production deployment or production migration has been executed.**

## 4. Approval gate — not approved yet

Production rollout is **BLOCKED until explicit written approval** from the release owner/approver covering:
- [ ] Review and approval of exact commit(s) to deploy (Phase 1 `6fcbb74`; optionally Phase 2 `f062f28` and/or Phase 3 commit).
- [ ] Approval to push/merge selected branch(es) to the deployment branch.
- [ ] Approval of a maintenance/change window and rollback plan.
- [ ] Production backup verified (`pg_dump -Fc` + SHA-256) and restore tested before migration.
- [ ] Confirmation of provider credentials/webhook configuration (Mailjet Basic auth URL with `CRM_EMAIL_WEBHOOK_USER`/`CRM_EMAIL_WEBHOOK_SECRET`, HTTPS only; secret must not be logged) before Phase 2 CRM webhooks go live.
- [ ] Confirmation of migration order: Phase 1 `0130`; Phase 2 `0128`; Phase 3 `0131`. The runner applies pending files in filename order inside transaction + advisory lock; production already has `0129`. Back up before deploy; no down migrations.
- [ ] Staging/internal smoke checks after deploy: `/health/live`, `/health/ready`, `/metrics` (auth/scrape), RBAC Phase 1 checks, CRM campaign -> webhook -> tracking -> coupon checkout -> payment smoke, queue/delivery retry/dead-letter behavior, coupon expiry job and alerts/worker liveness.
- [ ] Rollback decision authority and procedure (restore backup/pre-migration binary; additive migrations are ignored by old binary where compatible, but data created by new features should be evaluated before rollback).

Until every unchecked item is explicitly approved, do not push, merge, run production migrations, deploy binaries/frontend, or modify production providers/environment.
