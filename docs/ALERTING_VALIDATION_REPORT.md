# Alerting Validation Report

- Release-candidate source commit: `5fb77da521b0cb1b4f555a18752042999d7eeb91`
- Date: 2026-12-17
- Environment: local Windows host validation environment (`promtool` 3.1.0 windows-amd64 from Prometheus v3.1.0; `amtool`/`alertmanager` 0.28.0 windows-amd64; local Python HTTP sink; local ephemeral Alertmanager on `127.0.0.1:19093`). No production monitoring or real on-call destinations were contacted.
- Evidence sources: `rc-prom-rules-test.yml`, `rc-alert-sink.jsonl`, `rc-alertmanager-staging.yml`, `rc-staging-caddy.log` (temporary validation files under `C:\Users\User\AppData\Local\Temp\opencode\`).

## 1. Prometheus rules

Rule file under test (exact candidate file): `ops/prometheus/sewio-alerts.yml` (SHA-256 `356C1422BCABDED9AF68115D0051FF9D0E91F751DBCD4423DBF02651DD87C14F`).

### 1.1 Semantic validation (`promtool check rules`)

Command:
```powershell
promtool check rules ops/prometheus/sewio-alerts.yml
```
Actual result:
```text
Checking ...\ops\prometheus\sewio-alerts.yml
  SUCCESS: 30 rules found
CHECK_RULES_EXIT=0
```
All 30 rules across 2 groups parse and type-check successfully (metric selectors, PromQL expressions, alert expressions, durations/thresholds syntax).

### 1.2 Rule behavior tests (`promtool test rules`)

Because no rule-unit-test file is tracked in the frozen candidate (and the candidate must not be modified), a temporary validation test file was created outside the repository and executed against the exact candidate rule file:
```powershell
promtool test rules C:\Users\User\AppData\Local\Temp\opencode\rc-prom-rules-test.yml
# result:
  SUCCESS
TEST_RULES_EXIT=0
```
Test cases and observed behavior:
- `SewioCRMWebhookProcessingFailures`: `increase(sewio_crm_webhook_processing_failures_total{provider="mailjet"}[5m]) > 0` fires as critical after `for: 1m` with expected labels (`severity=critical`, `provider=mailjet`) and annotations.
- `SewioCRMInternalNotificationDeadLetters`: `increase(sewio_crm_internal_notifications_total{status="dead_letter"}[15m]) > 0` fires (warning) with preserved `status=dead_letter`/`error_code` labels and expected annotations.
- `SewioWorkerError`: `increase(sewio_worker_runs_total{status="error"}[15m]) > 0` fires (warning) for `worker=crm` with templated summary/description.
- `SewioWorkerStale`: `time() - sewio_worker_last_success_timestamp_seconds > 900` fires for fast worker `webhooks` after threshold with expected labels/annotations.
- `SewioWorkerLivenessMissing` absent-series: with fresh timestamp series present for the other workers and no `webhooks` series, the explicit `absent_over_time(...{worker="webhooks"}[15m]) == 1` rule fires (critical) after its `for: 10m` grace with `worker=webhooks`.
- Metric names and label names in the rules match emitted metrics (`sewio_crm_internal_notifications_total{status,error_code}`, `sewio_worker_runs_total{worker,status}`, `sewio_worker_last_success_timestamp_seconds{worker}`, webhook/queue/send-limit/tracking metrics as inspected in candidate source).

### 1.3 Coverage review (worker liveness)

All 17 registered workers have explicit absent-series `SewioWorkerLivenessMissing` rules (`notification_engine`, `notification_queue`, `notification_delivery`, `buyer_email`, `crm`, `retention`, `scheduled_export`, `subscription_lifecycle`, `dunning`, `expiry`, `machine_telemetry`, `production_risk`, `tenant_health`, `partner_commission`, `usage_meter`, `alerts`, `webhooks`).
- Stale-success rules are split by interval: fast workers (`>900s`), `machine_telemetry` (`>2100s`), `dunning` (`>4500s`), six-hour workers (`>25200s`); `retention` runs once at startup, other six-hour workers do not.
- Absent-grace `for` windows: fast workers `10m`, `machine_telemetry` `20m`, `dunning` `70m`, 6-hour workers `370m` (effective ~6h25m with 15m range for non-startup workers). This prevents startup false pages while still detecting never-started/stuck workers.
- Limitation: absent-series rules rely on the Prometheus scrape/process being alive and on workers sharing the scrape target; pair with target `up`/Alertmanager availability alerting in production. Inhibition in the provided template matches only the same `alertname`, so differently named stale alerts for a worker are not suppressed by that worker's liveness alert (noise risk noted).
- Additional worker runtime check: local staging API `/metrics` exposed `sewio_worker_runs_total` and `sewio_worker_last_success_timestamp_seconds`; API logs showed `notification_engine` outbox batch cycles with `correlation_id`/`worker`; automated scenario tests (Phase 3 scenarios C/D/E) verify tracking/queue metrics and worker correlation IDs.

## 2. Alertmanager configuration validation

Candidate template under test: `ops/alertmanager/alertmanager.yml` (SHA-256 `214BE547222459B08316D78EC0AFA6DA86B28DB3B94F1035A02FD3DF1F89CA0E`).

Command:
```powershell
amtool check-config ops/alertmanager/alertmanager.yml
```
Actual result:
```text
Checking '...\ops\alertmanager\alertmanager.yml'  SUCCESS
Found:
 - global config
 - route
 - 1 inhibit rules
 - 2 receivers
 - 0 templates
AMTOOL_CHECK_CONFIG_EXIT=0
```
The template uses reserved `.invalid` placeholder URLs (`ops-webhook`, `critical-on-call`) and no real secrets; configuration syntax/schema and routing/inhibition structure are valid. Production receivers/secrets were not configured.

## 3. Local staging-simulation alert delivery

A dedicated temporary staging Alertmanager configuration (`rc-alertmanager-staging.yml`) routed `warning` to a local webhook receiver `/ops`, `critical` to `/critical`, with `send_resolved: true`, grouping by `alertname`/`worker`, and inhibition `critical` suppresses `warning` with equal `alertname`,`worker`. It was run with Alertmanager 0.28.0 against a local Python HTTP sink that recorded each delivery in `rc-alert-sink.jsonl`. This is an isolated local test receiver, not an external paging destination.

| Verification | Procedure | Observed actual result |
|---|---|---|
| Receiver delivery + route matching | POST warning alert (`StagingDedupTest`, `worker=test_worker`) to Alertmanager v2 API | Delivered to `/ops` (`receiver:"local-ops"`, `status:"firing"`); `/critical` not used for warning |
| Retry | Local sink returned HTTP 500 for first `/ops` delivery | Alertmanager retried; sink recorded second `/ops` delivery with `status_sent:200` and same alert/fingerprint (automatic retry verified) |
| Deduplication | POST same warning alert payload three times quickly | No duplicate firing notification group beyond the failed attempt + retry; Alertmanager kept one alert group/fingerprint |
| Resolution | Alert sent with/default resolution behavior | Sink received `status:"resolved"` notification (`endsAt` populated, same fingerprint) because `send_resolved: true`; resolved notification delivered |
| Grouping | POST two alerts with same `alertname`/`worker`, different `instance` (a,b) | One `/ops` webhook contained both alerts in `alerts` array (`groupLabels` shared; `truncatedAlerts:0`) |
| Critical routing | POST critical alert (`StagingInhibitTest2`) | Delivered to `/critical` (`receiver:"local-critical"`, `status:"firing"`), not `/ops` |
| Inhibition | POST critical then warning with same `alertname`/`worker`, different severity/instance | Critical delivered to `/critical`; warning was **not** delivered to `/ops`; Alertmanager debug log recorded `Notifications will not be sent for muted alerts ... reason=inhibition` |
| Resolution/repeat cadence | Alertmanager repeat interval configured 5s for critical in temporary config | Repeated critical deliveries observed; no secret data in payload/logs |

Evidence file `rc-alert-sink.jsonl` recorded the actual HTTP receiver requests (timestamps, paths `/ops`/`/critical`, statuses 500/200, JSON bodies). Candidate template itself was not modified; only the dedicated staging config used local endpoints.

## 4. Outstanding alerting gates / limitations

1. **Real external staging Alertmanager receiver delivery is NOT verified** because no authorized external staging Alertmanager/receiver exists and no external on-call destinations were approved/contacted. Only local staging-simulation delivery was verified.
2. **`.invalid` receiver placeholders must be replaced in authorized staging/production** with secret-injected real endpoints, and delivery/routing/inhibition re-verified there before production.
3. **Production Prometheus scrape configuration was not available/provisioned**; local `/metrics` scraped from API and `promtool` validation were performed; actual production scrape target/alertmanager deployment is operator-owned and remains a gate.
4. **Mailjet `sent` remains non-delivery confirmation** (application alerts/analytics are unaffected; no delivered-state claim is made from Mailjet acceptance).
5. Semantic and rule behavior validations passed with promtool 3.1.0/amtool 0.28.0, but tools/versions in production CI/staging must be pinned/confirmed by operators.
