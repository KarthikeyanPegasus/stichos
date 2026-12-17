# Local Database Migration Report — Sewio

- Date: 2026-12-17
- Target commit (exact): `93ffb26aa287b1a1b086409d931da5d4a6347fa2`
- Target branch: `fix/def-rc-01-reconciliation-idempotency`
- Validation worktree/branch: `validation/local-docker-deployment` based on `93ffb26` (validation-enablement files only; application source and migrations identical to the target commit)
- Environment: isolated local Docker Compose stack; PostgreSQL image `postgres:16-alpine` -> **PostgreSQL 16.16 on x86_64-pc-linux-musl**; API image built from the exact target source (`sewio-validation-api:local`); host Docker Desktop 4.103.0 / Docker Engine 29.10.2; container ports not exposed to the host except Caddy on loopback.
- No production database, production backup, production credentials, or production migration was accessed.

## 1. Migration runner and release sequence

The application applies embedded SQL files in filename order at API startup through `database.Migrate` (`server/internal/database/migrations.go`), taking PostgreSQL advisory lock `814723610`, applying each unapplied file inside a transaction, and recording it in `schema_migrations`. There is no down-migration runner.

Release-relevant migration files and SHA-256 (from the exact target `93ffb26`):

| Order | File | SHA-256 |
|---|---|---|
| 1 | `0128_crm_engagement_coupons.sql` | `B031E75C76D0C5F2C7AB698C20E60D4CCBF26035D7064E1B1D4FAD983E05F311` |
| 2 | `0129_notification_management.sql` | `C40508117C16513A84961AD91325A721548F40A4C48C1F958C929F5CA68924B1` |
| 3 | `0130_notification_admin_permissions.sql` | `E0E3E5E6F7F2214D1226EA34AD15DADD97051447A311B8FDEAB1B3F6295D096B` |
| 4 | `0131_delivery_reliability_observability.sql` | `3C65FE0FF95DC25DBBF62CDF4A5AC3792558E39DF8AE574716ABC2684132D4C2` |
| 5 | `0132_financial_lifecycle_remediation.sql` | `1D6218E6E7FC0C4607D4E3875ABED5E6B7ECFCB8E2F868CACC8E69EF4BAD16E5` |

The actual runner order is lexical filename order. On a fresh database the release sequence is `0128 -> 0129 -> 0130 -> 0131 -> 0132`. On an upgrade from the prior `0129` baseline it is `0130 -> 0131 -> 0132`; `0128` is already part of the earlier baseline lineage. Historical files are unchanged and additive; migration `0132` is forward-only.

## 2. Fresh-database validation

Disposable database `sewio_migration_fresh` was created inside the Dockerized PostgreSQL container. The exact target API image was started against it with `APP_ENV=production`, `COOKIE_SECURE=true`, and a local-only synthetic encryption key.

- Result: API container became **healthy** (startup migration completed, `/health/ready` 200).
- `schema_migrations` row count after startup: **134**.
- Release rows present in order: `0128_crm_engagement_coupons.sql`, `0129_notification_management.sql`, `0130_notification_admin_permissions.sql`, `0131_delivery_reliability_observability.sql`, `0132_financial_lifecycle_remediation.sql`.
- 0132 preflight duplicate checkout-invoice query returned **zero rows** (no duplicates) before/after migration.

### Schema verification (fresh database)

- `subscription_invoices_checkout_uq`: `CREATE UNIQUE INDEX ... ON subscription_invoices (checkout_id) WHERE (checkout_id IS NOT NULL)` — **present**.
- `payment_reconciliations` table **present** with:
  - `payment_reconciliations_idempotency_key_key`: `UNIQUE (idempotency_key)`.
  - `status` CHECK allowing `open`, `in_progress`, `refund_pending`, `refunded`, `resolved`, `dismissed`.
  - FKs: `tenant_id -> tenants(id) ON DELETE CASCADE`; `subscription_checkout_id -> subscription_checkouts(id) ON DELETE SET NULL`; `payment_attempt_id -> payment_attempts(id) ON DELETE SET NULL`.
  - indexes: `(tenant_id, status, created_at DESC)`, `(subscription_checkout_id)`, `(payment_attempt_id)`.
- `subscription_checkouts_status_check` allows `pending`, `paid`, `cancelled`, `expired`, `failed`, `superseded`, `reconciliation_required`.
- `subscription_invoices_checkout_id_fkey -> subscription_checkouts(id) ON DELETE SET NULL`; existing tenant/subscription/plan FKs preserved.
- Updated-at trigger `payment_reconciliations_set_updated_at` created by `0132`.

## 3. Existing-schema upgrade validation (`0129 -> 0132`)

Disposable database `sewio_migration_upgrade` was created. To reproduce the pre-release schema, migrations `0001` through `0129` were applied in filename order with `psql -1` and recorded in `schema_migrations` (131 rows, max `0129_notification_management.sql`). At that point:

- `payment_reconciliations` table: absent (`f`).
- `subscription_invoices_checkout_uq` index: absent (`f`).

The exact target API image was then started against this database. It acquired the migration lock and applied only the pending files:

- `0130_notification_admin_permissions.sql`
- `0131_delivery_reliability_observability.sql`
- `0132_financial_lifecycle_remediation.sql`

Result: container **healthy**; `schema_migrations` count **134**; both `payment_reconciliations` table and `subscription_invoices_checkout_uq` index present (`t|t`); release rows in order `0127..0132`.

### Migration idempotency

The API container against `sewio_migration_upgrade` was restarted against the already-migrated database:

- Result: container **healthy** on second start.
- Log scan for `run migrations` / `apply migration` / errors: **no migration errors**.
- `schema_migrations` count remained **134** (no duplicate records).

## 4. Migration `0132` preflight and duplicate-stop validation

Required preflight query executed against pre-0132 schemas:

```sql
SELECT checkout_id, count(*) FROM subscription_invoices
WHERE checkout_id IS NOT NULL
GROUP BY checkout_id
HAVING count(*) > 1;
```

- Fresh/upgrade databases: **no rows** (no duplicates).
- Negative disposable database `sewio_migration_dup`: migrations `0001..0131` applied (133 rows, max `0131`), then synthetic data seeded with two `subscription_invoices` rows sharing one `checkout_id` (`DUP-INV-1`, `DUP-INV-2`).
- Preflight query returned: `89798d27-6da1-4627-b963-e71f0c546949 count=2`.
- Starting the exact target API image against this database **failed safely**:

```text
exit code 1
ERROR run migrations: apply migration 0132_financial_lifecycle_remediation.sql:
ERROR: could not create unique index "subscription_invoices_checkout_uq" (SQLSTATE 23505)
```

- Post-failure state: `schema_migrations` count **133**, max `0131_delivery_reliability_observability.sql`; `0132` was **not** recorded; `payment_reconciliations` absent; unique checkout-invoice index absent; both synthetic duplicate invoice rows still present (count **2**). Migration `0132` transaction rolled back and no financial rows were deleted, merged, or silently repaired, satisfying the stop-and-reconcile requirement.

## 5. Existing-data compatibility

- No authorized production backup was available or accessed. Historical production-data compatibility therefore remains **unverified**.
- Synthetic representative data (tenants, users, customers, notification deliveries, sales order, sales invoice, coupon, subscription, checkout, payment attempt, payment reconciliation) was created only in the disposable validation database; live upgrade compatibility is covered by the `0129 -> 0132` synthetic upgrade drill above.
- Full backup/restore validation of the Dockerized database is recorded in `docs/LOCAL_BACKUP_RESTORE_REPORT.md`.

## 6. Evidence, failures and limitations

Evidence logs (local validation workspace, outside repository):
- `migration-fresh-api.log`, `migration-fresh-order.txt`, `migration-fresh-indexes.txt`, `migration-fresh-constraints.txt`
- `migration-upgrade-api.log`, `migration-upgrade-order.txt`, `migration-upgrade-preflight.txt`, `migration-second-start.log`
- `migration-dup-preflight.txt`, `migration-dup-api.log`, `migration-dup-postfail.txt`

Failures: the negative duplicate test intentionally failed migration `0132` and exited 1; this is the expected safe failure. All positive migration runs passed.

Limitations:
- The `0001..0129` baseline was reconstructed with `psql -1` rather than an older candidate binary; the exact target runner applied `0130..0132`. Historical migration checksums match the repository and prior candidate manifest.
- The upgrade drill used synthetic data only; no sanitized production snapshot was available.
- There are no automatic down migrations; rollback is backup/restore or forward-fix.
- Production must still run the duplicate preflight query on its own backup/read replica, reconcile any duplicates through financial operations, and take a verified backup before applying `0132`.
