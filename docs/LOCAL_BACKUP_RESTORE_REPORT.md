# Local Backup & Restore Validation Report — Sewio

- Date: 2026-12-17
- **Exact target commit:** `93ffb26aa287b1a1b086409d931da5d4a6347fa2` (validation branch `validation/local-docker-deployment` adds validation files/reports only)
- Environment: isolated local Docker Compose stack `sewio-validation`; disposable Dockerized PostgreSQL **16.16** (`postgres:16-alpine`) database `sewio_validation`; API image built from exact target commit; local host filesystem evidence store outside repository.
- Scope: local Docker database only. No production database, production backup, production credentials, staging host, or production storage was accessed. This drill does **not** establish production backup readiness.

## 1. Representative synthetic data seeded

All data below was synthetic/local-only in the disposable validation database:
- 2 tenants (`Validation Garments`, `Validation Textiles`), 2 owner users, 3 customers (`Validation Customer One`, `Two`, `Outage`).
- 1 sales order (`VAL-SO-0001` for buyer customer), 1 sales invoice (`VAL-INV-0001`).
- 1 CRM coupon campaign + 1 coupon (`VALSEED10`).
- 2 subscriptions (registration trial/plan rows), 1 paid subscription checkout (`order_val_seed_001`, `provider_checkout_id`), 1 payment attempt (`captured`, linked to checkout), 1 payment reconciliation (`validation_seed`, open, linked to checkout/provider order, idempotency key `validation-seed-recon-001`).
- 2 notification deliveries (synthetic customer created emails), plus notification outbox/audit rows; 134 applied migrations in `schema_migrations`.
- Mailpit capture DB separately persisted on named volume (not part of PostgreSQL dump; messages verified separately after restart).

### Critical row counts before backup

| Table | Count |
|---|---|
| tenants | 2 |
| users | 2 |
| customers | 3 |
| sales_orders | 1 |
| sales_invoices | 1 |
| crm_coupons | 1 |
| subscriptions | 2 |
| subscription_checkouts | 1 |
| payment_attempts | 1 |
| payment_reconciliations | 1 |
| notification_deliveries | 2 |
| schema_migrations | 134 |

Financial relationship check before backup (`orphan_recon, orphan_attempt, dup_invoice_checkout`): `0|0|0`.

## 2. Backup

- UTC timestamp: **2026-12-17T17:09:45Z**
- Method: inside disposable DB container:
  `pg_dump -U sewio -d sewio_validation -Fc --no-owner --no-acl -f /tmp/sewio_validation.dump`
  then copied out to local evidence store; `PG_DUMP_EXIT=0`.
- Dump size: **1,114,857 bytes**
- SHA-256: **`FCC60D4F561AC203EF7C052C637CF4B1CDBEEEEE973A2CA24A72B10F71ADAE94`**
- Backup file existence and SHA-256 were re-confirmed immediately before destructive testing (hash matched metadata: `BACKUP_CONFIRMED=True`).

## 3. Destruction and restore

Only after confirming the backup file existed with matching SHA-256:
1. Stopped `api` and `db` containers (`docker compose stop api db`).
2. Removed the disposable `db` container (`docker compose rm -f db`; `DB_CONTAINER_AFTER_RM=` empty).
3. Removed only the dedicated disposable named volume `sewio-validation_sewio-validation-db` (`VOLUME_AFTER_RM=` empty). No other volumes/data were deleted.
4. Recreated a brand-new `db` container and fresh empty named volume (`docker compose up -d db`; healthy).
5. Verified fresh database was empty: `to_regclass('public.tenants') = NULL`, `schema_migrations` table absent (`NULL|f`).
6. Copied verified dump into the new container and restored:
   `pg_restore -U sewio -d sewio_validation --no-owner --no-acl --exit-on-error /tmp/sewio_validation.dump`
   Result: **PG_RESTORE_EXIT=0**, restore duration **4,217 ms**.
7. Started the exact target API image against the restored database. It became **healthy**; `/health/ready` returned `200 {"data":{"status":"ready"}}`; login as synthetic owner succeeded **200** and customer list contained the original pre-backup customer ID (`LOGIN_AFTER_RESTART=200 customers_contains_original= True`). No migration errors were logged (all 134 migrations already recorded in restored `schema_migrations`).

Earlier in the drill, a mistaken attempt to remove the volume while the DB container was still running failed with "volume is in use" and the database was not destroyed; the restore was then repeated properly after actually stopping/removing the container and volume as documented above. Only the successful destruction-and-restore evidence above is used for validation.

### Row counts after restore

| Table | Before backup | After restore |
|---|---|---|
| tenants | 2 | 2 |
| users | 2 | 2 |
| customers | 3 | 3 |
| sales_orders | 1 | 1 |
| sales_invoices | 1 | 1 |
| crm_coupons | 1 | 1 |
| subscriptions | 2 | 2 |
| subscription_checkouts | 1 | 1 |
| payment_attempts | 1 | 1 |
| payment_reconciliations | 1 | 1 |
| notification_deliveries | 2 | 2 |
| schema_migrations | 134 | 134 |

### Financial relationship checks after restore

```text
orphan_recon = 0
orphan_attempt = 0
dup_invoice_checkout = 0
invoice_orphan = 0
```
No duplicate/missing financial references; restored payment reconciliation remains linked to the restored checkout and payment attempt.

## 4. Complete environment restart persistence

After restore, a complete Compose stop/start (`docker compose down` without `-v`, then `up -d`) was executed:
- All **8 named validation volumes** remained after `down`; all 9 service containers recreated and became **healthy** (`ALL_HEALTHY_AFTER_RESTART=True`).
- Restored PostgreSQL data persisted: `tenants/users/customers/payment_reconciliations/schema_migrations = 2/2/3/1/134`.
- Application login/customer read persisted through Caddy (`LOGIN_AFTER_RESTART=200 customers_contains_original= True`); `/health/ready` -> 200.
- Mailpit persisted messages on its named volume: total **3** messages after restart (two customer-created emails + one synthetic order confirmation from seeded order, not duplicate customer sends); `notification_deliveries` showed only 2 email deliveries both `sent` attempts=1, no duplicate resend.
- Redis AOF persistence was separately probed: `SET validation:restart-probe preserved` -> `SAVE` -> `docker compose restart redis` -> `GET` returned `preserved` after restart.

## 5. Local success vs production backup/restore readiness

This validates **only** that the PostgreSQL custom-format dump/restore procedure, checksum recording, disposable volume destruction/recreation, restored referential/financial relationships, and application startup work locally against synthetic data on PostgreSQL 16.16/16.6.

It does **not** establish production backup readiness:
- No production database or production backup was accessed or restored.
- Production RPO/RTO, backup storage durability/encryption/access controls, retention, point-in-time recovery (WAL archiving), off-host/off-region copies, parallel restore timing, secrets/infra config backup, uploads/object storage backup, DNS/TLS/proxy config recovery, and operator runbooks have not been exercised.
- A production-like restore drill must be performed in authorized staging (or approved production drill window) with an authorized sanitized/encrypted backup and documented RPO/RTO before production deployment. Existing historical drill records are not replaced by this local exercise.

## 6. Evidence

Local evidence files: `backup-metadata.txt`, `sewio_validation.dump`, `backup-rowcounts-before.txt`, `backup-rowcounts-after.txt`, `backup-financial-invariants-before.txt`, `backup-financial-invariants-after.txt`, `backup-fresh-empty.txt`, `backup-restore-pg_restore.log`, `backup-restore-app-check.log`, `restart-full-app-check.log` (under `C:\Users\User\AppData\Local\Temp\opencode\val-evidence`). Backup dump is a local synthetic validation artifact and must never be committed or treated as production data.
