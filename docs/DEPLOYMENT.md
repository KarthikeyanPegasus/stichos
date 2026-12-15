# Deployment runbook

Sewio consists of two deployable units:

1. **Web SPA + `/api/*` proxy** — Cloudflare Pages project `sewio-web`.
2. **Go API + background workers** — production host `/opt/sewio/bin/api`, managed by
   `sewio-api.service` behind Caddy.

Deployment configuration is tracked in the repository:

- `web/wrangler.jsonc` — Pages project, output directory and `API_ORIGIN`.
- `web/functions/api/[[path]].ts` — same-origin proxy that forwards browser cookies,
  CSRF and Origin headers to the API origin.
- `web/public/_headers` — static-host CSP, HSTS, anti-framing, referrer,
  permissions and cross-origin policies. Do not re-introduce inline scripts in
  `index.html`; the theme bootstrap lives in `/theme-init.js`.
- `server/internal/database/migrations` — applied automatically by the API on startup.

## Pre-deploy checks

```powershell
# Backend (requires PostgreSQL test database)
cd server
$env:TEST_DATABASE_URL = "postgres://postgres:audit@localhost:55432/stitchos_test?sslmode=disable"
go test ./... -count=1
go vet ./...
go build ./...

# Frontend
cd ../web
npm ci
npm run build
npm run check:shortcuts
npm run check:storefront-a11y
npm run check:states
```

## API deployment (Windows build host → Linux VPS)

Build a static Linux binary and install it atomically with a rollback copy:

```powershell
cd server
$env:GOOS = "linux"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
go build -trimpath -ldflags="-s -w" -o ..\sewio-api-linux-amd64 ./cmd/api
Remove-Item Env:GOOS,Env:GOARCH,Env:CGO_ENABLED
```

Copy the binary to `/opt/sewio/bin/api.next`, run `systemctl restart sewio-api`,
and verify `/health/live`, `/health/ready` and the deployed binary SHA-256. Keep
the previous `/opt/sewio/bin/api` and `/opt/sewio/.env` in
`/opt/sewio/backups/<timestamp>/` for rollback. The service runs as `sewio`;
never place secrets in the repository or chat.

Production environment requirements:

- `APP_ENV=production`, `COOKIE_SECURE=true` (startup rejects false), strong
  `INTEGRATION_ENCRYPTION_KEY`.
- `TRUSTED_PROXY_CIDRS=127.0.0.1/32` when Caddy proxies to loopback. Leave unset
  if the API is directly reachable; forwarded headers are ignored otherwise.
- `METRICS_TOKEN` or a platform-admin Bearer token for external scrapers. Direct
  loopback scrapes without proxy headers remain allowed. Public proxied `/metrics`
  requests return `403`.
- Optional `CORS_ALLOWED_ORIGINS`, `FRONTEND_URL`, `STOREFRONT_URL`, `REDIS_URL`.

## Cloudflare Pages deployment

```powershell
cd web
npm run build
npx --yes wrangler@latest pages deploy dist --project-name sewio-web --branch main
```

Verify all product subdomains serve the new `assets/index-*.js` and that static
responses include `Content-Security-Policy`, `Strict-Transport-Security`,
`X-Frame-Options`, `Referrer-Policy` and `Permissions-Policy`. The CSP permits
the Razorpay checkout script/frames; revisit it when adding new third-party
scripts.

## Backup and restore

See [`BACKUP_RESTORE.md`](BACKUP_RESTORE.md) and `scripts/backup-restore-drill.sh`.
