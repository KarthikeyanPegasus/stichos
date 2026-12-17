# CI & Race Detector Verification Report

- Release-candidate source commit: `5fb77da521b0cb1b4f555a18752042999d7eeb91` (validated from exact `git archive` snapshot)
- Date: 2026-12-17
- Environment: Windows x64 host; Go **go1.26.0** (module `go 1.26.0`; host auto-resolved toolchain `go1.26.0 windows/amd64`); MinGW-w64 GCC **14.2.0** (`x86_64-ucrt-posix-seh`) for CGO/race; local PostgreSQL **16.6**; local Redis **5.0.14.1**; Node **v22.12.0** / npm **10.9.0** for frontend; Prometheus promtool 3.1.0; Alertmanager amtool 0.28.0. Tool paths: stable local validation workspace `C:\Users\User\sewio-rc-toolkit` and candidate snapshot `C:\Users\User\sewio-rc-snapshot`.
- Test candidate was not modified. Temporary validation harness `server/internal/httpapi/rc_validation_temp_test.go` was added only to the extracted snapshot for adversarial scenario checks; it is not part of the candidate and does not alter candidate source.

## 1. Go race detector

### 1.1 Working CGO/race setup verified

Command/environment:
```powershell
$env:PATH = "C:\Users\User\sewio-rc-toolkit\mingw\mingw64\bin;$env:PATH"
$env:CC = "C:\Users\User\sewio-rc-toolkit\mingw\mingw64\bin\gcc.exe"
$env:CGO_ENABLED = "1"
$env:REDIS_TEST_URL = "redis://127.0.0.1:16380/0"
go test -race ./internal/ratelimit -count=1 -v
```
Result: **PASS** (exit 0; 2.715s Go runtime / 8.195s wall from host wrapper). All 11 rate-limiter tests passed under the race detector, including concurrent access, bounded key eviction, expiry, huge keys, metrics labels, Redis distributed/fallback and warning dedupe.
Evidence log: `C:\Users\User\AppData\Local\Temp\opencode\rc-race-ratelimit.log`.

### 1.2 Full `go test -race ./...`

**NOT COMPLETED / GATE OPEN.**
- Initial Docker-based attempt using `golang:1.24-bookworm` + Go 1.26.0 Linux toolchain failed when Docker Desktop's VM became degraded (`RACE_EXIT=125`, `error waiting for container: unexpected EOF`) after partial package progress; not a code/test failure but not a passing race run.
- A later host MinGW attempt on Windows failed during build because the temporary extracted compiler path disappeared (`RACE_FULL_EXIT=1`, build failed on all packages) before the stable toolkit path was used.
- After restarting with the stable toolkit path, the race setup was proven with `internal/ratelimit` above, but the full `go test -race ./...` was **not completed** before validation was stopped due to the newly discovered financial idempotency defect `DEF-RC-01` in the frozen candidate (see `docs/FINANCIAL_INTEGRITY_TEST_REPORT.md` section 10). No substitute claim is made: full race verification remains an **OPEN** gate.

Required re-run once a corrected candidate is authorized: `CGO_ENABLED=1 go test -race -count=1 ./...` against fresh PostgreSQL 16 (and Redis where configured), especially checkout activation/webhook/expiry/coupon quota/reconciliation/rate-limit tests.

## 2. `go vet ./...`

Command:
```powershell
go vet ./...
```
Result: **PASS** (exit 0, no findings) on the exact candidate snapshot using Go 1.26.0 (executed in the isolated Linux Go container before the Docker VM failure; later stable toolkit snapshot build/vet was not changed by validation harness source—only temp test file added to snapshot). Evidence: `VET_EXIT=0` in session logs.

## 3. Full backend tests (`go test ./... -count=1`, non-race)

Environment: host Go 1.26.0; `APP_ENV=test`; `TEST_DATABASE_URL=postgres://postgres@127.0.0.1:15441/stitchos_test?sslmode=disable`; `REDIS_TEST_URL=redis://127.0.0.1:16380/0`; local PostgreSQL 16.6 + Redis 5.0.14.1.

Command/result:
```powershell
go test ./... -count=1
FULL_TEST_EXIT=0 duration_ms=431826
ok  github.com/sewio/sewio/internal/httpapi  430.387s
# all other packages ok / no test files
```
**PASS** — all packages passed, including the full `internal/httpapi` suite (existing Phase 1–3 regression tests, remediation tests, unique coupon tests, security tests, and temporary validation harness). Evidence log: `C:\Users\User\AppData\Local\Temp\opencode\rc-full-test.log`.

## 4. Repeated financial lifecycle tests

Targeted command against a fresh PostgreSQL 16 database:
```powershell
go test ./internal/httpapi -run 'TestRCValidation|TestRemediationLatePaymentScenarios|TestRemediationFailedPaymentLifecycle|TestRemediationProviderOrderCreatedAfterCheckoutStateChanged|TestRemediationReusedCouponRedemptionRefreshesAppliedAt' -count=1 -v
TARGETED_EXIT=0 duration_ms=70228
```
**PASS** for all targeted tests/subtests (A–J, 1–11, follow-up state-change/reused-coupon, temporary scenarios 7/16 and audit-dedup probes), **but** the audit-dedup cross-state probe exposed `DEF-RC-01` (two reconciliation rows after repeated compensation across state change). See financial report section 10.
- Repeated `-count=3` full financial lifecycle stress run was **not completed** because validation was stopped after discovering `DEF-RC-01`. Unit-level limiter stress `go test ./internal/ratelimit -count=20` passed earlier in the remediation validation (and race detector passed `internal/ratelimit` once here).

## 5. Frontend CI verification

Commands (Node 22.12.0/npm 10.9.0 against exact snapshot):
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
Result: **PASS** — `npm ci` exit 0; build exit 0; all 8 checks exit 0 (`check:pwa=0`, `check:a11y=0`, `check:states=0`, `check:shortcuts=0`, `check:i18n=0`, `check:mobile=0`, `check:storefront-a11y=0`, `check:bundle=0`). Evidence log: `C:\Users\User\AppData\Local\Temp\opencode\rc-frontend-node22.log` (and initial host Node v24.7.0/npm 11.5.1 run `rc-frontend.log` also passed).

## 6. Exit / gate status

| CI gate | Status |
|---|---|
| Candidate SHA/branch frozen and verified | PASS |
| `go vet ./...` | PASS |
| Full backend `go test ./... -count=1` | PASS (431.826s total; httpapi 430.387s) |
| Targeted financial/adversarial tests | PASS for assertions, but exposed `DEF-RC-01` defect on repeat-compensation cross-state probe |
| `go test -race ./internal/ratelimit` with CGO | PASS (compiler setup verified) |
| Full `go test -race ./...` | **OPEN / NOT COMPLETED** |
| Repeated financial lifecycle stress (`-count=3`) | **NOT RUN** (validation stopped on defect) |
| Frontend `npm ci` + build + 8 checks on Node 22 | PASS |

**Overall CI/race gate: NOT PASSED** — full race run and repeated financial stress are incomplete, and a blocking financial idempotency defect was found in the frozen candidate. A separate authorized corrective commit and independent review are required before re-running complete CI.
