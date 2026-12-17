# Backup & Restore Validation Report

- Release-candidate source commit: `5fb77da521b0cb1b4f555a18752042999d7eeb91`
- Date: 2026-12-17
- Environment: No authorized external staging environment or production host access used. Local ephemeral validation workspace only (`C:\Users\User\sewio-rc-toolkit`, PostgreSQL 16.6 local validation instance); no production secrets/data accessed.
- **Validation result: NOT RUN for the frozen release candidate.** Validation was stopped after discovering blocking financial idempotency defect `DEF-RC-01` in the frozen candidate (`docs/FINANCIAL_INTEGRITY_TEST_REPORT.md` section 10). In addition, no authorized external staging host/systemd/Cloudflare/upload storage exists to perform a staging deployment backup/restore drill. No backup timestamp, database size, checksum, restore duration, or row counts are fabricated for this pass.

## 1. Why no new drill was completed

1. Section 2 of the release-candidate task requires stopping validation and requesting authorization for a separate corrective commit when a code defect is found. `DEF-RC-01` (duplicate open reconciliation records on repeated compensation across state transition) was discovered during frozen-candidate validation; validation was stopped and the candidate was not modified.
2. No authorized external staging environment/systemd/Cloudflare/upload-storage host is provisioned; creating paid infrastructure requires approval. Production backup access is explicitly outside authorization.
3. A previous local/postgreSQL drill record dated 2026-12-16 exists in `docs/BACKUP_RESTORE.md` (local PG16 dump 921,086 bytes, SHA-256 `d143bedc9b6f36efd16122dae8e11306f9abb459639bd1e8c1d41c89adc88ce5`; prior production VPS record also historical), but those historical records were **not re-run against this frozen release candidate** and are not presented here as validation of `5fb77da`.

## 2. Required procedure (prepared, not executed on frozen candidate)

Repository runbook: `docs/BACKUP_RESTORE.md`; script: `scripts/backup-restore-drill.sh`.

For an authorized staging drill:
1. Record UTC timestamp, candidate commit SHA, database version/size, row counts of critical tables before backup.
2. Create PostgreSQL custom-format dump: `pg_dump --format=custom --no-owner --no-acl --file=<dump> "$STAGING_DATABASE_URL"`; compute SHA-256 and retain with dump.
3. Back up uploads directory (`tar` of `UPLOAD_DIR`), API binary + SHA-256, staging env file (secret handling via approved secret storage; never commit), systemd/container unit + Caddy/Prometheus/Alertmanager config, and migration state (`schema_migrations`).
4. Restore into a fresh isolated database (`createdb` + `pg_restore --no-owner --no-acl --exit-on-error --dbname=<restored_url> <dump>`); measure restore duration.
5. Compare row counts for critical tables: `tenants`, `users`, `crm_leads`, `notifications`, `notification_deliveries`, `notification_delivery_attempts`, `subscription_checkouts`, `payment_attempts`, `payment_reconciliations`, `subscription_invoices`, `audit_logs`, plus financial invariants (no duplicate `subscription_invoices.checkout_id`, coupon counters consistent).
6. Start the exact candidate API binary against restored DB (isolated port), verify `/health/live`, `/health/ready`, login/read of customer/order/invoice/notification data (synthetic staging accounts only); verify no duplicate records from startup workers.
7. Record RPO/RTO observations and limitations in this report; update checklist only after evidence exists.

## 3. Evidence fields (to be completed after authorization/drill)

| Field | Value |
|---|---|
| Backup timestamp (UTC) | NOT RUN |
| Candidate SHA | `5fb77da521b0cb1b4f555a18752042999d7eeb91` (not drilled due stop) |
| Database version/size | NOT RUN |
| Dump format/SHA-256 | NOT RUN |
| Restore duration | NOT RUN |
| Critical table row-count comparison | NOT RUN |
| Application startup/read validation on restored DB | NOT RUN |
| Uploads/binary/env/unit/migration-state backups | NOT RUN |
| RPO/RTO observations | NOT RUN |
| Result | **NOT RUN / OPEN GATE** |

## 4. Limitations and outstanding actions

- Production backup/restore readiness is **not established** for this release candidate by this pass. Existing historical records in `docs/BACKUP_RESTORE.md` should be re-verified/updated only with authorized operator access.
- Restore drill must be repeated against the frozen candidate (or authorized corrective candidate) in authorized staging with representative/sanitized data; production backup/restore requires separate written approval.
- Uploads/object backup, env/secret backup, systemd/container unit backup, migration-state export and post-restore application read checks have not been executed in this pass.
