# Security Remediation Report

Date: 2026-12-16
Branch: `remediation/phases-1-3`
Remediation code commits: `8e082c76b93e2e5906ca8d7dd926347fd1f14f37` (initial remediation) and `a84b7183cf1d7d7501a1bb288dd4cbb77c3ef760` (independent re-audit financial edge-case fixes; security changes unchanged from initial commit)
Base: `stabilization/phase2-3` @ `7a6b163`
Scope: P1 security/abuse hardening from the Phases 1–3 NO-GO audit plus cross-reference to the P2 unique-coupon fail-closed identity remediation. No production access, secrets, provider reconfiguration, push, merge, or deployment was performed.

## 1. Findings remediated

### 1.1 Pre-auth CRM webhook metric label cardinality (P1)

**Problem:** CRM provider webhook handlers used the unauthenticated raw path `provider` value (or similarly attacker-controlled values) in metric labels/log fields before/around authentication. Arbitrary distinct/oversized provider strings could create unbounded Prometheus series and log/storage pressure (or in tests, prove pre-auth cardinality growth).

**Fix:** `server/internal/httpapi/crm_tracking_handlers.go` adds `normalizeCRMWebhookProvider` with a strict allowlist:
- `mailjet`
- `email`
- `gateway`
- everything else (including empty, mixed case, whitespace, oversized/garbage values) → `unknown`

All CRM webhook metrics and the processing-failure `slog` provider field use the normalized value. The raw provider is retained only for existing receipt/event-key processing and unchanged auth semantics. Unauthenticated input can therefore produce at most the fixed set of labels per metric family.

**Tests:** `server/internal/httpapi/crm_security_remediation_test.go` (new):
- 1,500 distinct arbitrary provider values produce bounded `/metrics` series and only allowlisted provider labels.
- 50 KB provider values create no new auth-failure series.
- Invalid Basic/HMAC auth increments fixed labels and returns 401.
- Valid Basic Mailjet and valid gateway HMAC return 200 and preserve `provider="mailjet"` / `provider="gateway"` metrics.
Targeted run and full backend suite passed.

### 1.2 Bounded in-memory rate-limit fallback, expiry/eviction, metrics and Redis log dedupe (P1)

**Problem:** `ratelimit.Memory` retained an unbounded number of keys (unauthenticated traffic/auth keys could grow memory without limit), and Redis-unavailable fallback warnings could flood logs on every request. Production limiters also lacked stable limiter names for bounded metric labels.

**Fix:** `server/internal/ratelimit/ratelimit.go` and call sites:
- `Memory` is bounded (default `DefaultMemoryMaxKeys = 10000`; `NewMemoryWithMaxKeys` for explicit cap; `Cap()`/`Len()` accessors). Keys are SHA-256 hashed before storage so arbitrary-length keys do not inflate map key memory and raw secrets/identifiers are not stored.
- LRU ordering via `container/list`; `Allow` prunes expired entries from the oldest tail, evicts capacity-oldest entries when full, and remains mutex-safe. Existing sliding-window rejection/allow behavior is preserved.
- Bounded-label observability metrics:
  - `sewio_ratelimit_fallback_total{limiter}`
  - `sewio_ratelimit_memory_evictions_total{limiter,reason="capacity|expired"}`
  - `sewio_ratelimit_memory_capacity_pressure_total{limiter}`
  - `sewio_ratelimit_memory_keys{limiter}`
- Redis fallback uses a `Memory` limiter configured with the same bounded behavior; fallback warnings are mutex-protected, rate-limited to one per minute, and include the suppressed count on the next warning (`redisFallbackWarningInterval`), preventing log floods.
- Added `WithName` and stable names: `auth` (`server/cmd/api/main.go`), `tracking_ip` and `tracking_token` (`server/internal/httpapi/api.go`). Metric label cardinality is static/fixed.

**Tests:** `server/internal/ratelimit/ratelimit_test.go` expanded. All passed (`go test ./internal/ratelimit -count=1` and `-count=20` stress run, 11 tests per iteration):
- `TestMemoryLimiter` / `TestMemoryLimiterRemovesExpiredEntries` — window/expiry behavior with fake clock.
- `TestMemoryLimiterCapsKeysAndEvictsOldest` — cap enforced; oldest/LRU eviction; bounded `Len()`.
- `TestMemoryLimiterLimitAndEvictionRemainSafe` — rejected/evicted keys cannot bypass limit.
- `TestMemoryLimiterHugeKeysAreHashedAndBounded` — huge keys remain capped/hashed.
- `TestMemoryLimiterConcurrent` — concurrent access safety (non-race instrumentation; see limitations).
- `TestMemoryLimiterMetricsExposeBoundedLabels` — only static limiter labels.
- `TestRedisLimiterDistributedWindow`, `TestRedisLimiterFallsBackToLocal`, `TestRedisLimiterFallbackLogsAreRateLimited` — distributed behavior/fallback and captured-slog warning dedupe with suppressed count.

### 1.3 Unique coupon blank-email fail-open binding (P2, security-relevant)

**Problem:** Unique coupons could be dynamically rebound using a mutable lead email or matched by blank email, allowing a coupon intended for one customer to be redeemed by another when lead email was blank.

**Fix:** `server/internal/httpapi/crm_coupon_helpers.go` now enforces fail-closed identity:
- Uses the immutable `crm_coupons.assigned_to_email` snapshot captured at generation.
- If snapshot present: missing input email → `COUPON_IDENTITY_REQUIRED`; mismatch → `ASSIGNED_TO_ANOTHER_CUSTOMER`; mutable `crm_leads.email` update does not rebind.
- If snapshot blank: requires an explicit `crm_conversions` row (or `crm_leads.conversion_tenant_id`) linking the coupon's lead to the redeeming tenant; missing/mismatched link fails closed (`ASSIGNED_TO_ANOTHER_CUSTOMER`) and no redemption row is created.
- Blank lead email never matches an arbitrary customer.
- Lead email updates do not rebind the snapshot.

**Tests:** `server/internal/httpapi/crm_unique_coupon_remediation_test.go` — 4 subtests passed (mismatch fail-closed; snapshot beats mutable lead email; missing input email fail-closed + matching snapshot succeeds; blank snapshot requires conversion link). Cross-reference: `docs/FINANCIAL_INTEGRITY_TEST_REPORT.md` section 5.

## 2. Verification evidence

| Check | Result |
|---|---|
| `go test ./internal/ratelimit -count=1 -v` | **PASS** (11 tests) |
| `go test ./internal/ratelimit -count=20 -v` | **PASS** (15.284s stress; all repeated passes) |
| Targeted webhook/cardinality tests via fresh PostgreSQL (`TestCRM.*Provider`, `TestCRMWebhookAuthBehavior`, existing `TestCRM.*Webhook`) | **PASS** (also in full suite) |
| Full backend `TEST_DATABASE_URL=... go test ./... -count=1` after follow-up fixes (`a84b718`) | **PASS** (all packages; `internal/httpapi` 366.914s) |
| Initial full backend suite (`8e082c7`) | **PASS** (all packages; `internal/httpapi` 383.064s) |
| `go vet ./...` | **PASS** |
| `go test -race` | **Not runnable locally**: `CGO_ENABLED=0` and available clang rejects `-mthreads` / lacks usable Windows cgo toolchain. Run with a working cgo toolchain in CI before production. |

## 3. Residual security risks / conditions

1. **Per-process memory limiter without Redis:** bounded at 10,000 keys per limiter per process with hashed keys and LRU/expiry eviction, but not globally coordinated across multiple API instances. Configure `REDIS_URL` in production for distributed enforcement; fallback is availability-first and will allow more aggregate auth attempts across instances during Redis outage.
2. **Metric/log cardinality:** CRM provider labels are allowlisted. Other pre-existing metrics/log keys should continue to be reviewed when adding endpoints; no new tenant/user/email identifiers were introduced here.
3. **Alertmanager template:** `ops/alertmanager/alertmanager.yml` contains `.invalid` placeholder receivers and no real secrets. Operators must inject production endpoints/tokens via secrets at deploy time; `promtool`/`amtool` validation and real delivery testing were not available/performed locally. See `docs/OBSERVABILITY_READINESS_REPORT.md`.
4. **Unique coupon identity operational handling:** coupons with blank snapshots require an explicit lead→tenant conversion link; operators should avoid generating unique coupons from leads lacking email unless they intentionally rely on that conversion link. No automatic binding is performed.
5. **No production deployment, migration, provider config or secret changes** were made; production rollout remains gated by explicit approval and the final report checklist.
