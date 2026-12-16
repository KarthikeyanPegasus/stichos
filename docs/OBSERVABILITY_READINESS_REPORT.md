# Observability Readiness Report

Date: 2026-12-16
Branch: `remediation/phases-1-3`
Remediation code commits: `8e082c76b93e2e5906ca8d7dd926347fd1f14f37` (initial remediation) and `a84b7183cf1d7d7501a1bb288dd4cbb77c3ef760` (independent re-audit financial edge-case fixes; observability code unchanged from initial commit)
Base: `stabilization/phase2-3` @ `7a6b163`
Scope: P1 alerting/liveness/metric-cardinality remediation and bounded rate-limit metrics from the Phases 1–3 NO-GO audit. Local verification only; no production monitoring/provider changes, no push/merge/deploy.

## 1. Implemented observability remediation

### 1.1 Worker instrumentation and liveness completeness

- `server/internal/scheduler/partner_commission.go` and `server/internal/scheduler/usage_meter.go` now run each cycle with `observability.WorkerContext("partner_commission"|"usage_meter")`, record `observability.RecordWorkerRun(...)` for every cycle (emitting `sewio_worker_runs_total{worker,status}` and `sewio_worker_last_success_timestamp_seconds{worker}`), and log errors with structured `slog.ErrorContext` + `correlation_id`.
- Audit of all worker `Run` loops found the other 15 workers already had `WorkerContext`/`RecordWorkerRun`; no other missing instrumentation was found. Instrumented worker names: `notification_engine`, `notification_queue`, `notification_delivery`, `buyer_email`, `crm`, `retention`, `scheduled_export`, `subscription_lifecycle`, `dunning`, `expiry`, `machine_telemetry`, `production_risk`, `tenant_health`, `partner_commission`, `usage_meter`, `alerts`, `webhooks`.

### 1.2 Prometheus alert rules (`ops/prometheus/sewio-alerts.yml`)

All existing rules were preserved. Added/remediated:
- **`SewioCRMInternalNotificationDeadLetters`**: `increase(sewio_crm_internal_notifications_total{status="dead_letter"}[15m]) > 0` (warning, 1m). Metric is emitted by `server/internal/crm/automation.go` when notifications dead-letter.
- **Per-worker absent-series liveness (`SewioWorkerLivenessMissing`)**: explicit rule per critical worker using `absent_over_time(sewio_worker_last_success_timestamp_seconds{worker="..."}[15m]) == 1` with `worker` label and critical severity. Prometheus `absent_over_time` cannot select one missing label value out of many via regex, so each worker has its own rule.
- **Interval-aware `for` windows / startup grace**: five of the six-hour workers (`expiry`, `partner_commission`, `production_risk`, `tenant_health`, `usage_meter`) do not run an initial cycle at process start; `retention` does run `ProcessOnce` once at startup, but is conservatively kept under the same six-hour window. Alerting non-startup workers with `for: 5m` would page on every restart before their first tick. Their absent-series `for` window is `370m`; combined with the 15m `absent_over_time` range, effective detection for a non-startup six-hour worker is about 6h25m. `machine_telemetry` (15m ticker) uses `for: 20m`; `dunning` (1h ticker) uses `for: 70m`; fast workers use `for: 10m` (their first success occurs well within 10m, resetting the alert). This prevents startup false positives while still detecting never-live/stuck workers.
- **`SewioWorkerError`**: `increase(sewio_worker_runs_total{status="error"}[15m]) > 0` (warning, 1m).
- **Stale-success rules split by interval**: `SewioWorkerStale` applies only to fast workers (`> 900s`, 5m); added `SewioMachineTelemetryWorkerStale` (`> 2100s`), `SewioHourlyWorkerStale` for `dunning` (`> 4500s`), and `SewioSixHourWorkerStale` for the six-hour workers (`> 25200s`, 7h). This avoids constant false stale alerts for long-interval workers and prevents the existing generic stale rule from firing every 15 minutes on them.
- Existing rules retained for notification queue/dead letters, delivery failure rate, CRM webhook auth/processing failures, send-limit saturation and tracking rate-limit spikes.

### 1.3 Alertmanager configuration template (`ops/alertmanager/`)

- `ops/alertmanager/alertmanager.yml` (new): placeholder-only configuration with `global.resolve_timeout: 5m`, routes for `critical` → `critical-on-call` (10s group wait, 2m group interval, 1h repeat), `warning` → `ops-webhook` (30s/5m/4h), `info` → `ops-webhook` (5m/30m/12h), default `ops-webhook`, `send_resolved: true`, two receivers using reserved `.invalid` endpoint URLs, and an inhibition rule where firing `critical` suppresses `warning`/`info` with the same `alertname`.
- `ops/alertmanager/README.md` (new): documents placeholders/secrets injection, routing summary, Prometheus `rule_files`, validation commands, safe staging/invalid-endpoint test procedure, and worker liveness window notes. It explicitly states this is a template, not a live-delivery-tested configuration.

### 1.4 Metric cardinality and rate-limiter metrics

- CRM webhook provider labels are normalized to the strict allowlist `mailjet|email|gateway|unknown` before all metrics/log fields; 1,500 distinct arbitrary values and 50 KB values were tested to produce bounded series only (see `docs/SECURITY_REMEDIATION_REPORT.md`).
- Bounded memory rate-limiter metrics added with static limiter names (`auth`, `tracking_ip`, `tracking_token`): `sewio_ratelimit_fallback_total{limiter}`, `sewio_ratelimit_memory_evictions_total{limiter,reason}`, `sewio_ratelimit_memory_capacity_pressure_total{limiter}`, `sewio_ratelimit_memory_keys{limiter}`. Memory limiter is capped at 10,000 keys by default with SHA-256 hashing, expiry pruning and LRU eviction. Redis fallback warning logs are deduped to one per minute with suppressed count.

## 2. Verification performed

| Check | Result |
|---|---|
| YAML syntax/schema parse via temporary Go validator using `gopkg.in/yaml.v3` | **PASS** — Prometheus rules: 2 groups, 30 rules, all rules have alert/expr; Alertmanager: top-level `global`/`route`/`receivers`/`inhibit_rules` present, 2 receivers, 1 inhibit rule |
| `promtool check rules ops/prometheus/sewio-alerts.yml` | **NOT AVAILABLE** — `promtool` is not installed in this environment; not semantically validated |
| `amtool check-config ops/alertmanager/alertmanager.yml` | **NOT AVAILABLE** — `amtool` is not installed; not semantically validated |
| Real Alertmanager notification delivery/routing/inhibition test | **NOT PERFORMED** — template contains `.invalid` placeholder endpoints; staging test procedure documented in README |
| Worker/queue/delivery metrics exposed in existing Phase 3 scenario tests (C/D/E) | **PASS** (initial full suite `8e082c7`: `internal/httpapi` 383.064s; follow-up final suite `a84b718`: **PASS** (all packages; `internal/httpapi` 366.914s)) |
| CRM webhook metric cardinality tests (1,500 provider values + 50 KB values + auth metrics) | **PASS** (`server/internal/httpapi/crm_security_remediation_test.go`) |
| Bounded memory limiter expiry/eviction/metrics/log-dedupe tests + `-count=20` stress | **PASS** (`server/internal/ratelimit`, 11 tests × 20 iterations, 15.284s) |
| `go vet ./...` | **PASS** |
| Race detector (`go test -race`) | **NOT RUNNABLE locally**: `CGO_ENABLED=0`; available clang rejects `-mthreads`/lacks usable Windows cgo toolchain. Non-race concurrent tests passed. Run with a working cgo toolchain in CI before production. |

## 3. Alert simulation / liveness analysis

- Simulated cardinality: arbitrary provider strings cannot create new label values (normalized before label use); rate-limiter labels are static code names only; memory key count is bounded at `maxKeys` with capacity/expiry eviction metrics.
- Simulated liveness startup timing against worker tickers: fast workers (5s–5m) report before the 10m `for` grace; `machine_telemetry` (15m) reports before 20m; `dunning` (1h) reports before 70m; 6-hour workers report before 370m. A worker that never reports or stalls beyond its interval triggers `SewioWorkerLivenessMissing`/`*WorkerStale`. If a worker interval changes, the README instructs updating these thresholds.
- Absent-series limitation: `absent_over_time` requires workers to be running under the same Prometheus scrape target; process/target-level outage is outside these rules (standard scrape `up` alerting should complement). Inhibition matches only the same `alertname`, so differently named stale alerts for a worker are not suppressed by that worker's liveness alert (such as `SewioWorkerLivenessMissing` vs `SewioSixHourWorkerStale`); operators may add shared context labels/equal rules if narrower suppression is desired. No `promtool test rules` was run because the tool is unavailable.
- Bounded metrics: `sewio_ratelimit_memory_keys` gauge is updated on construction/prune/insert/evict; multi-process deployments expose per-process values as expected.

## 4. Residual risks / operator conditions

1. **Alertmanager template is not deployable as-is**: replace `.invalid` webhook URLs with real receiver endpoints and inject secrets via secret mount/manager at deployment. No real alert delivery was tested locally.
2. **Prometheus/Alertmanager semantic validation pending**: run `promtool check rules ops/prometheus/sewio-alerts.yml` and `amtool check-config ops/alertmanager/alertmanager.yml` (plus `promtool test rules`/staging firing tests) in CI/staging where tools are installed before production. YAML syntax/schema passed only.
3. **Scrape/target-down alerting**: these rules detect worker series absence/staleness within the scrape; production should also alert on Prometheus target `up == 0` / Alertmanager availability (operator monitoring config).
4. **6-hour worker detection latency**: by design, a 6-hour worker that never runs triggers absent-series after ~6h10m and stale after ~7h; faster detection would require an initial startup cycle or separate heartbeat design (not changed to avoid altering business job scheduling).
5. **No production monitoring/provider/deployment changes** executed; rollout remains gated by explicit approval per final report.
