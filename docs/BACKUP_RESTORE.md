# Backup and restore runbook

## PostgreSQL

The API database is the system of record for tenants, users, audit logs, outbox
events and all business data. Uploaded files live under `UPLOAD_DIR` (production:
`/opt/sewio/uploads`) and must be backed up with the database so attachment
metadata and objects stay paired.

### Backup

```bash
stamp=$(date -u +%Y%m%dT%H%M%SZ)
umask 077
mkdir -p /opt/sewio/backups/db/$stamp
pg_dump --format=custom --no-owner --no-acl \
  "$DATABASE_URL" > "/opt/sewio/backups/db/$stamp/sewio.dump"
sha256sum "/opt/sewio/backups/db/$stamp/sewio.dump" \
  > "/opt/sewio/backups/db/$stamp/sewio.dump.sha256"
tar -C /opt/sewio -czf "/opt/sewio/backups/db/$stamp/uploads.tar.gz" uploads
```

Retain encrypted off-host copies according to the retention policy. A backup is
not considered valid until a restore drill succeeds.

### Restore drill (safe, non-destructive to production)

`scripts/backup-restore-drill.sh` dumps the source database, restores it into a
temporary database on the same PostgreSQL server, compares key table counts and
drops the temporary database. It never writes to the source database.

```bash
DATABASE_URL="postgres://..." ./scripts/backup-restore-drill.sh
```

The script refuses to run without a PostgreSQL URL and a clean temporary database
name, uses `ON_ERROR_STOP=1`, and always drops the temporary database on exit.
For a disaster restore, restore the dump with `pg_restore --clean --if-exists`
into a freshly created database during a reviewed maintenance window, then point
the API at it and verify `/health/ready`, login, and representative order/invoice
reads before switching traffic.

### Evidence log

Record each drill in the operations log with: date/time (UTC), source database
size, dump checksum, restore duration, row-count comparison for
`tenants/users/sales_orders/sales_invoices/audit_logs`, operator and result.
The repository includes the reproducible script and this runbook; store the
production drill record with the restricted operations evidence (not in Git).

**Drill record — 2026-12-16 (local PostgreSQL 16, non-production):** dump
921,086 bytes, SHA-256 `d143bedc9b6f36efd16122dae8e11306f9abb459639bd1e8c1d41c89adc88ce5`;
restore succeeded into a temporary database; row counts matched for tenants
(8→8), users (8→8), sales_orders (3→3), sales_invoices (3→3) and audit_logs
(29→29); temporary database dropped automatically.

**Drill record — 2026-12-16 (production VPS PostgreSQL 18, non-destructive):**
dump 1,079,847 bytes, SHA-256 `48970d8dc4258fb5f5a3a65d7babfd1aaf603a5aa1f51199d5e9339b0c75784b`;
restore into a temporary database succeeded as the PostgreSQL service user;
row counts matched for tenants (3→3), users (5→5), sales_orders (5→5),
sales_invoices (4→4) and audit_logs (88→88); temporary database dropped
automatically. On a same-host VPS where the application role lacks `CREATEDB`,
run the drill as the PostgreSQL OS user with peer connection:
`runuser -u postgres -- env DATABASE_URL='postgresql:///sewio?host=/var/run/postgresql' sh scripts/backup-restore-drill.sh`.
