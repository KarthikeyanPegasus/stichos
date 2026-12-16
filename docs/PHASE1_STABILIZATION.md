# Phase 1 — Emergency Stabilization Deployment & Recovery Runbook

Scope: notification RBAC hardening, retention delivery-history protection, migration `0130_notification_admin_permissions.sql`. This release contains **no CRM engagement migration `0128`** and no Phase 2/3 feature work.

## 1. Included changes

- `settings.notifications` permission gates all organization-wide notification administration APIs and UI:
  - GET `/api/v1/settings/notifications`
  - PUT event / customer / template endpoints
  - DELETE template override
  - POST preview
  - GET tenant notification history and POST history retry
  - Legacy tenant `notification-rules` read/write and `notification-deliveries` read/retry
- Personal inbox and personal notification preferences remain governed by `notifications.view` / `notifications.edit`.
- Owner and manager roles receive `settings.notifications`; sales, accountant, storekeeper, production, quality and dispatch do not.
- `scheduler/retention.go`:
  - Stops deleting notifications that have `notification_deliveries` rows (avoids `ON DELETE CASCADE` loss of delivery and attempt history).
  - Purges only old hidden email-only notifications that have no delivery rows.
  - Keeps old unread notifications and recent read notifications.
  - Keeps audit-log retention at 730 days and respects legal-hold scopes.
  - CRM telemetry cleanup is guarded by `to_regclass(...)` and is a no-op until a Phase 2 CRM schema exists; default retention periods apply only once those tables exist.
- Migration `0130_notification_admin_permissions.sql` inserts the permission and grants it to existing `owner` and `manager` system roles. It is additive and idempotent (`ON CONFLICT DO NOTHING`).
- Frontend Settings → Notifications visibility/editing requires `settings.notifications`. Notification inbox/preferences remain available to users with their existing permissions.

## 2. Pre-deployment verification (all passed locally)

1. `go test ./... -count=1` on fresh PostgreSQL 16 (all packages; `internal/httpapi` full suite).
2. `go vet` on changed backend packages and `gofmt` clean.
3. `npm run build` and all eight frontend checks (`check:pwa`, `check:a11y`, `check:states`, `check:shortcuts`, `check:i18n`, `check:mobile`, `check:storefront-a11y`, `check:bundle`).
4. Phase 1 integration tests:
   - `TestPhase1OrganizationNotificationRBAC`: sales receives 200 on personal preference/inbox and 403 on every organization notification admin/legacy endpoint; owner and manager receive 200 on get/update/history.
   - `TestPhase1RetentionSafetyAndAuditCompatibility`: delivery-backed old read notification + delivery + attempt preserved; old read without delivery and old hidden email-only notification deleted safely; old unread and recent read preserved; 100-day audit kept and 800-day audit deleted; active `notifications` legal hold pauses deletion and release allows cleanup.
   - `TestOpenAPIDrift` passed.
5. Production-like migration drill on PostgreSQL 16:
   - Started previous production binary (`origin/main` = `e47cf35`) against a new database; registered a tenant, created a customer and sales order, added manager and sales users, and inserted an existing notification, delivery and audit log.
   - Snapshotted hashes of existing tables (`tenants`, `users`, `customers`, `sales_orders`, `notifications`, `notification_deliveries`, `audit_logs`, notification templates/events/global settings/provider configs).
   - Started the Phase 1 binary against the same database; it applied `0130` only (`0129` already present; `0128` absent).
   - Result: existing-table hash differences = **0**; existing tenant, order, notification and delivery preserved; `settings.notifications` permission present; owner grant = 1, manager grant = 1, sales grant = 0.
   - Live API checks on existing tenant: sales get settings **403**, sales put event **403**, sales patch personal preference **200**; manager get/put/history **200**; owner get/put/history **200**.
   - PostgreSQL `pg_dump -Fc` → `pg_restore` into a fresh database succeeded; row counts matched (tenants 1, users 3, orders 1, notifications 5, deliveries 1, settings.notifications permission 1).

## 3. Deployment steps (after explicit approval only)

> Do not deploy from the mixed CRM working tree. Use the reviewed Phase 1 commit/branch (`stabilization/phase1`) containing only the Phase 1 files.

1. **Announce maintenance/change window** and confirm approver.
2. **Back up production** (run as root/PostgreSQL service user as appropriate):
   ```bash
   stamp=$(date -u +%Y%m%dT%H%M%SZ)
   backup="/opt/sewio/backups/phase1-$stamp"
   install -d -m 0700 "$backup"
   cp -a /opt/sewio/bin/api "$backup/api"
   cp -a /opt/sewio/.env "$backup/env"
   runuser -u postgres -- pg_dump -Fc --no-owner --no-acl -f "$backup/pre-phase1.dump" sewio
   sha256sum "$backup/pre-phase1.dump" > "$backup/pre-phase1.dump.sha256"
   ```
   Confirm dump is non-empty and checksum exists before proceeding. Optionally back up uploads per `BACKUP_RESTORE.md`.
3. **Build Phase 1 Linux binary** from the reviewed clean worktree:
   ```powershell
   $env:GOOS='linux'; $env:GOARCH='amd64'; $env:CGO_ENABLED='0'
   go build -trimpath -ldflags='-s -w' -o sewio-api-phase1 ./cmd/api
   ```
   Record SHA-256.
4. **Install atomically**:
   - upload binary to a temporary path on the VPS;
   - `install -o sewio -g sewio -m 0750 <upload> /opt/sewio/bin/api.next`
   - `mv -f /opt/sewio/bin/api.next /opt/sewio/bin/api`
   - `systemctl restart sewio-api`.
5. **Verify service and migration**:
   ```bash
   systemctl is-active sewio-api
   curl -fsS http://127.0.0.1:8080/health/live
   curl -fsS http://127.0.0.1:8080/health/ready
   runuser -u postgres -- psql -X -d sewio -Atc \
     "SELECT name FROM schema_migrations WHERE name IN ('0129_notification_management.sql','0130_notification_admin_permissions.sql') ORDER BY name;"
   runuser -u postgres -- psql -X -d sewio -Atc \
     "SELECT code FROM permissions WHERE code='settings.notifications';"
   ```
   Verify `0130_notification_admin_permissions.sql` is recorded and `0129` remains recorded. `0128` is intentionally **not** expected in Phase 1.
6. **Verify application behaviour** with non-production or existing smoke accounts:
   - Sales/accountant/storekeeper/production/quality/dispatch user: GET `/api/v1/settings/notifications` → 403; PATCH `/api/v1/notification-preferences` → 200; GET `/api/v1/notifications` → 200.
   - Manager and owner: GET `/api/v1/settings/notifications` → 200; GET history → 200.
   - Existing login, order/customer read and notification inbox continue to work.
7. **Frontend deploy** only if approved: build from Phase 1 worktree `web/dist` and deploy via Cloudflare Pages; verify Settings → Notifications tab visibility matches permission.
8. **Monitor** at least 24 hours: API 5xx/401/403 rates, login/register, notification delivery/inbox activity, `journalctl -u sewio-api` for migration/error lines, retention worker log (`retention cleanup` entries), queue backlog.

## 4. Recovery / rollback steps

### A. Application rollback (migration already applied)

`0130` is additive. The previous binary ignores the extra permission row and grants.

1. Stop the service if needed.
2. Restore previous binary and environment from backup:
   ```bash
   cp -a "$backup/api" /opt/sewio/bin/api
   cp -a "$backup/env" /opt/sewio/.env
   chown sewio:sewio /opt/sewio/bin/api
   systemctl restart sewio-api
   ```
3. Verify `/health/live`, `/health/ready`, login, inbox and orders.
4. Leave `0130` applied (harmless to old binary) or schedule a reviewed cleanup later; do not edit `schema_migrations` manually during an incident.

### B. Full database restore (only if schema/data damage)

1. Stop API/workers (`systemctl stop sewio-api`) and restrict traffic.
2. Create a fresh recovery database and restore `pre-phase1.dump`:
   ```bash
   runuser -u postgres -- createdb sewio_restore
   runuser -u postgres -- pg_restore --no-owner --no-acl -d sewio_restore "$backup/pre-phase1.dump"
   ```
   Validate row counts/login against the restored DB before switching. Use the documented restore/switch procedure in `docs/BACKUP_RESTORE.md`; preserve the failed database for investigation if possible.
3. Restore `/opt/sewio/bin/api` and `.env`, point `DATABASE_URL` to the recovered DB only during a reviewed recovery cutover, restart and verify health.
4. Record incident timeline, backup path/checksum, restore time and validation results.

### C. Selective permission rollback (only on explicit DBA decision)

If only the new permission must be removed (not recommended during normal rollback because old binary ignores it):
```sql
DELETE FROM permissions WHERE code = 'settings.notifications';
```
This cascades `role_permissions` rows for that permission. Do not run while an audit/investigation needs the permission evidence; take a fresh backup first.

## 5. Approval gate

Phase 1 is verified locally and ready for review. **No production deployment has been performed.** Explicit approval is required before running the deployment steps above. Phase 2 must not begin until Phase 1 is reviewed and approved.
