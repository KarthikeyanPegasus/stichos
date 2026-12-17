# Release Candidate Manifest — Sewio

Date: 2026-12-17
Status: Frozen release candidate for CI/staging validation; **not authorized for production deployment**.

## 1. Candidate identity

- Repository worktree: `C:\Users\User\AppData\Local\Temp\opencode\sewio-p23`
- Branch: `remediation/phases-1-3`
- **Exact HEAD SHA:** `5fb77da521b0cb1b4f555a18752042999d7eeb91`
- Parent commit: `a84b7183cf1d7d7501a1bb288dd4cbb77c3ef760`
- Git tree hash of HEAD: `e3edcab0a3fff31260e76fdaf6f5cd165ec8745d`
- Repository source archive (`git archive --format=tar 5fb77da...`, SHA-256): `8351884DF2F658D14FB00BFEB999F3E68CF084A49F4C816ED4676AE47AA424FD`
- Origin remote: `git@github.com:KarthikeyanPegasus/stichos.git`
- Dirty `main` worktree at `H:\Projects\stichos` remains at `e47cf35fe34423cf5503fe2b0a553cf80d9bad84` and was not modified. `origin/main` is also `e47cf35`.

All validation in this manifest was executed against an extracted snapshot of **exact commit `5fb77da521b0cb1b4f555a18752042999d7eeb91`** (created with `git archive` of HEAD and mirrored to the stable validation workspace `C:\Users\User\sewio-rc-snapshot` after temporary-path cleanup issues). Temporary validation harness files added only to that extracted snapshot for independent checks are explicitly identified in the validation reports and are not part of the candidate; the worktree HEAD and candidate source were not modified.

## 2. Commit lineage

| Commit | Description |
|---|---|
| `e47cf35` | `origin/main` baseline (notification management, migration `0129`) |
| `6fcbb74` | Phase 1 — notification RBAC & retention stabilization |
| `f062f28` | Phase 2 — CRM engagement, coupons & provider delivery tracking |
| `36723da` | Phase 2 acceptance report |
| `0057672` | Phase 3 — delivery reliability, shared send limits, observability |
| `7a6b163` | Final Phase 3 readiness report update (audited base `stabilization/phase2-3`) |
| `8e082c7` | Remediation initial commit (financial lifecycle, security/cardinality, bounded limiter, alerts/liveness, migration 0132, tests) |
| `a84b718` | Independent re-audit fixes (orphan provider-order reconciliation commit; reused coupon `applied_at` refresh) |
| `5fb77da` | Remediation reports and final readiness documentation (current frozen HEAD) |

Ancestry verified: `8e082c7`, `a84b718`, and `5fb77da` are all ancestors of HEAD; HEAD equals `5fb77da521b0cb1b4f555a18752042999d7eeb91`.

## 3. Migration files and SHA-256 checksums

Relevant release sequence (production already recorded `0129` per prior audit):

| File | SHA-256 |
|---|---|
| `server/internal/database/migrations/0128_crm_engagement_coupons.sql` | `B031E75C76D0C5F2C7AB698C20E60D4CCBF26035D7064E1B1D4FAD983E05F311` |
| `server/internal/database/migrations/0129_notification_management.sql` | `C40508117C16513A84961AD91325A721548F40A4C48C1F958C929F5CA68924B1` |
| `server/internal/database/migrations/0130_notification_admin_permissions.sql` | `E0E3E5E6F7F2214D1226EA34AD15DADD97051447A311B8FDEAB1B3F6295D096B` |
| `server/internal/database/migrations/0131_delivery_reliability_observability.sql` | `3C65FE0FF95DC25DBBF62CDF4A5AC3792558E39DF8AE574716ABC2684132D4C2` |
| `server/internal/database/migrations/0132_financial_lifecycle_remediation.sql` | `1D6218E6E7FC0C4607D4E3875ABED5E6B7ECFCB8E2F868CACC8E69EF4BAD16E5` |

Historical migrations `0128`/`0130`/`0131` are unchanged relative to `7a6b163`; only `0132_financial_lifecycle_remediation.sql` is new in the remediation lineage.

## 4. Build inputs / checksums

| Input | SHA-256 |
|---|---|
| `server/go.mod` | `56946EC1852FB4BD4E2A29676D252ED0B61960C1E057D96D83D9B7063481479E` |
| `server/go.sum` | `12F2C1ED409CE2AC98F607409BE89C1ACE486099DBBE1118A42D695E98AE9777` |
| `web/package-lock.json` | `65DB572ECCA5D202AED69B5B469FFBB7EC902A8DD316879520378437C7006AB2` |
| `web/package.json` | `A745D7F9FCE8431B8517831C095C45AF82F397605DCF5AB1F0C08DA145062B5A` |
| `ops/prometheus/sewio-alerts.yml` | `356C1422BCABDED9AF68115D0051FF9D0E91F751DBCD4423DBF02651DD87C14F` |
| `ops/alertmanager/alertmanager.yml` | `214BE547222459B08316D78EC0AFA6DA86B28DB3B94F1035A02FD3DF1F89CA0E` |
| Built Linux API binary (validation build, `CGO_ENABLED=0 GOOS=linux GOARCH=amd64`, `-trimpath -ldflags="-s -w"`) | `2E67CE8142C9274CB4BDD9C29FA530CEFBB5EE17312693DCE89716F9352DB7CF` |
| Built Windows API binary (local staging, same flags) | `42CF8378269CF781A564702292CF99B2F650C21EBC274A938363F887E1210CA8` |

## 5. Toolchain versions used

- Backend Go version: **go1.26.0** (`server/go.mod` `go 1.26.0`; host toolchain resolved to `go1.26.0 windows/amd64`; Go 1.26.0 linux/amd64 toolchain used inside Linux container attempt).
- Frontend validation (CI-aligned): **Node v22.12.0**, **npm 10.9.0** (matches `.github/workflows/ci.yml` `node-version: 22`; initial host validation also passed on Node v24.7.0/npm 11.5.1).
- Frontend lockfile: `web/package-lock.json` (lockfileVersion 3).
- Local validation database: PostgreSQL **16.6** (Windows x64 portable build).
- Local validation Redis: Redis **5.0.14.1** (Windows portable build; production target is Redis 7/managed Redis — see limitations; API protocol/distributed limiter behavior verified, production Redis 7 must be validated in actual staging).
- Prometheus tooling: **promtool 3.1.0** (Prometheus release v3.1.0 windows-amd64).
- Alertmanager tooling: **amtool/alertmanager 0.28.0**.
- Auxiliary local staging tools: Caddy 2.8.4, Mailpit 1.31.3 (local email capture only; not a provider), Python 3.13 (local webhook receiver simulation).

## 6. Build commands (from exact snapshot commit)

Backend:
```powershell
cd server
go vet ./...
go test ./... -count=1
go test -race ./... -count=1
go build -trimpath -ldflags="-s -w" -o ..\sewio-rc-api-windows-amd64.exe ./cmd/api
$env:CGO_ENABLED="0"; $env:GOOS="linux"; $env:GOARCH="amd64"
go build -trimpath -ldflags="-s -w" -o ..\sewio-rc-api-linux-amd64 ./cmd/api
```

Frontend (Node 22.12.0/npm 10.9.0):
```bash
cd web
npm ci
npm run build
npm run check:pwa
npm run check:a11y
npm run check:states
npm run check:shortcuts
npm run check:i18n
npm run check:mobile
npm run check:storefront-a11y
npm run check:bundle
```

## 7. Test commands

```bash
# backend
cd server
go vet ./...
go test ./... -count=1
go test -race ./... -count=1
# targeted financial lifecycle repeated runs (see docs/CI_RACE_TEST_REPORT.md)
go test ./internal/httpapi -run 'TestRemediationLatePaymentScenarios|TestRemediationFailedPaymentLifecycle|TestRemediationProviderOrderCreatedAfterCheckoutStateChanged|TestRemediationReusedCouponRedemptionRefreshesAppliedAt' -count=3

# infrastructure
promtool check rules ops/prometheus/sewio-alerts.yml
promtool test rules <validation-rule-test-file>
amtool check-config ops/alertmanager/alertmanager.yml
```

Exact feasible-command results, environment, dates, evidence and limitations are recorded in:
- `docs/CI_RACE_TEST_REPORT.md`
- `docs/STAGING_VALIDATION_REPORT.md`
- `docs/ALERTING_VALIDATION_REPORT.md`
- `docs/BACKUP_RESTORE_VALIDATION.md`
- `docs/FINANCIAL_INTEGRITY_TEST_REPORT.md`
- `docs/SECURITY_REMEDIATION_REPORT.md`
- `docs/OBSERVABILITY_READINESS_REPORT.md`

## 8. Required environment variables (names only)

Core/runtime (names only; values never committed):
- `APP_ENV`, `PORT`, `DATABASE_URL`, `REDIS_URL`, `CACHE_TTL_SECONDS`, `DB_MAX_CONNS`, `DB_MIN_CONNS`
- `FRONTEND_URL`, `STOREFRONT_URL`, `CORS_ALLOWED_ORIGINS`, `COOKIE_DOMAIN`, `COOKIE_SECURE`, `SESSION_TTL`, `ALLOW_SIGNUP`
- `TRUSTED_PROXY_CIDRS`, `METRICS_TOKEN`, `EXPOSE_DEV_TOKENS`, `DEV_LOGIN`
- `INTEGRATION_ENCRYPTION_KEY`, `PLATFORM_ADMIN_EMAILS`, `PLATFORM_GST_STATE_CODE`, `UPLOAD_DIR`, `MALWARE_SCAN_COMMAND`

Notifications/CRM/providers (names only):
- `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM`
- `MAILJET_API_KEY`, `MAILJET_API_SECRET`, `MAILJET_FROM_EMAIL`, `MAILJET_FROM_NAME`, `MAILJET_SANDBOX_MODE`, `MAILJET_API_URL`
- `CRM_EMAIL_WEBHOOK_USER`, `CRM_EMAIL_WEBHOOK_SECRET`
- `SMS_WEBHOOK_URL`, `SMS_TOKEN`, `WHATSAPP_WEBHOOK_URL`, `WHATSAPP_TOKEN`
- `ALERT_WEBHOOK_URL`, `ALERT_WEBHOOK_SECRET`
- `RAZORPAY_KEY_ID`, `RAZORPAY_KEY_SECRET` (test-mode only outside production; platform Razorpay webhook secret/config stored via platform configuration, not committed)
- `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_REDIRECT_URL`, `GOOGLE_ISSUER`, `GOOGLE_JWKS_URL`, `GOOGLE_TOKEN_URL`, `GOOGLE_AUTH_URL`
- Frontend build-time optional: `VITE_SITE_SUFFIX`, `VITE_API_BASE` (per `web/` source; verify before build if used).

## 9. Known limitations of this candidate / validation environment

- **No external authorized staging environment exists** in repository/environment inspection (no staging endpoints/env files, no staging credentials, no CI status API access); local ephemeral staging simulation was used and clearly labeled as such. External staging deployment/real-provider gates remain incomplete.
- **No Razorpay test-mode or Mailjet sandbox credentials** were available; actual external provider calls/real staging webhooks were not performed. Local synthetic signature/webhook/auth and mocked-provider lifecycle tests were performed; external provider gates remain OPEN.
- **Mailjet delivered confirmation limitation:** Mailjet `sent` is acceptance only; no distinct `delivered` event exists. Delivered analytics remain dependent on providers/gateways that emit confirmed delivery events.
- **Recurring coupon discounts intentionally disabled** (`RECURRING_NOT_SUPPORTED`) until renewal billing integration/tests exist.
- **Redis local validation used Redis 5.0.14.1 Windows portable**, not production Redis 7/managed Redis; API protocol behavior and distributed limits were exercised locally, but production Redis 7 topology/eviction/persistence must be validated in authorized staging.
- **Alertmanager production receivers are `.invalid` placeholders**; only local staging-simulation receiver delivery/routing/grouping/retry/resolution/inhibition was validated. Real external receiving/on-call delivery is not tested.
- **Blocking defect `DEF-RC-01` in frozen RC (found during release-candidate validation):** repeated compensation across a checkout state transition (`pending` -> non-pending) for the same checkout/provider order creates two open `payment_reconciliations` rows (different reasons/keys) and duplicate `payment.checkout_compensated` audit rows. Financial state (invoice/subscription/quota) was unchanged in the probe, but duplicate durable reconciliation rows for the same order risk duplicate operator action and violate repeated-reconciliation idempotency. Frozen candidate was not modified; proposed safe patch `docs/PROPOSED_RECONCILIATION_IDEMPOTENCY.patch` is unapplied and requires a separate authorized corrective commit and independent review. Full Go race run, repeated financial stress, migration preflight/drills and backup/restore drill on frozen candidate were not completed after validation stopped on this defect.
- **No production deployment, production migration, production backup access, push, merge, or provider/secret change** was performed. Production remains NO-GO pending explicit written authorization and completion of open gates in `docs/FINAL_PRODUCTION_APPROVAL_CHECKLIST.md`.
