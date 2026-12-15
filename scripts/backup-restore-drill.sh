#!/bin/sh
# Non-destructive PostgreSQL backup/restore drill.
# Usage: DATABASE_URL="postgres://user:pass@host:5432/db?sslmode=require" ./scripts/backup-restore-drill.sh
set -eu

: "${DATABASE_URL:?DATABASE_URL is required}"

for bin in pg_dump createdb psql dropdb; do
  command -v "$bin" >/dev/null 2>&1 || { echo "missing required tool: $bin" >&2; exit 2; }
done

base_url="${DATABASE_URL%%\?*}"
query="${DATABASE_URL#"$base_url"}"
# Strip query string from base for connection URL rewriting.
base_url="${DATABASE_URL%%\?*}"
db_name="${base_url##*/}"
prefix="${base_url%/*}"
stamp="$(date -u +%Y%m%d%H%M%S)"
temp_db="sewio_restore_drill_${stamp}_$$"
temp_url="${prefix}/${temp_db}${query}"

cleanup() {
  dropdb --if-exists --force --maintenance-db="$DATABASE_URL" "$temp_db" >/dev/null 2>&1 || true
}
trap cleanup EXIT

tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"; cleanup' EXIT

echo "[1/5] Dumping ${db_name} ..."
pg_dump --format=custom --no-owner --no-acl --file="$tmpdir/sewio.dump" "$DATABASE_URL"
dump_size="$(wc -c < "$tmpdir/sewio.dump" | tr -d ' ')"
checksum="$(sha256sum "$tmpdir/sewio.dump" | awk '{print $1}')"
echo "      dump_bytes=${dump_size} sha256=${checksum}"

echo "[2/5] Creating temporary database ${temp_db} ..."
createdb --maintenance-db="$DATABASE_URL" "$temp_db"

echo "[3/5] Restoring dump ..."
pg_restore --no-owner --no-acl --exit-on-error --dbname="$temp_url" "$tmpdir/sewio.dump"

echo "[4/5] Comparing row counts ..."
for table in tenants users sales_orders sales_invoices audit_logs; do
  src="$(psql "$DATABASE_URL" -Atqc "SELECT count(*) FROM ${table}")"
  dst="$(psql "$temp_url" -Atqc "SELECT count(*) FROM ${table}")"
  echo "      ${table}: source=${src} restored=${dst}"
  if [ "$src" != "$dst" ]; then
    echo "row count mismatch for ${table}" >&2
    exit 1
  fi
done

echo "[5/5] Drill passed; dropping temporary database."
