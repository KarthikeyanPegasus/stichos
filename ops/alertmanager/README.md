# Alertmanager template and Prometheus alert rules

This directory contains the Alertmanager routing template for Sewio. The
Prometheus alert rules live at `ops/prometheus/sewio-alerts.yml`.

## Important: placeholders

`alertmanager.yml` is a **production-ready template**, not a tested live
configuration. It intentionally uses reserved `.invalid` placeholder URLs:

- `https://alerts.example.invalid/ops-webhook` (`ops-webhook` receiver)
- `https://alerts.example.invalid/oncall-webhook` (`critical-on-call` receiver)

Operators must replace these with real receiver endpoints before deploying and
inject authentication secrets (webhook bearer tokens, basic auth, SMTP
credentials, etc.) via a secret mount or secret manager. Never commit real
webhook URLs, tokens, email addresses, phone numbers, or SMTP credentials.

Receiver retry behavior relies on Alertmanager's built-in notifier defaults
(2xx success; transient failures retried with backoff). Make receivers
idempotent and use `send_resolved: true` to clear resolved incidents.

## Routing summary

- `critical` -> `critical-on-call`, fast `group_wait`, 1h repeat.
- `warning` -> `ops-webhook`, standard cadence, 4h repeat.
- `info` -> `ops-webhook`, batched low-noise cadence, 12h repeat.
- Inhibition: firing `critical` suppresses `warning`/`info` alerts with the
  same `alertname` (add shared context labels such as `worker`/`service` to
  `equal` if you want narrower suppression).

## Load the rules in Prometheus

Ensure the Prometheus configuration includes the rules file, for example:

```yaml
rule_files:
  - /etc/prometheus/sewio-alerts.yml
```

Mount `ops/prometheus/sewio-alerts.yml` at that path and reload Prometheus.

## Validation

Run from the repository root (tools may not be installed in every environment):

```sh
promtool check rules ops/prometheus/sewio-alerts.yml
amtool check-config ops/alertmanager/alertmanager.yml
```

If `promtool` or `amtool` is unavailable, report it explicitly and validate
YAML syntax with another YAML parser; do not claim Alertmanager/Prometheus
semantic validation was performed without the tool.

## Safe testing procedure

1. Validate YAML and config with the commands above in staging/CI.
2. Replace placeholders only in a staging environment with a staging receiver
   (or keep `.invalid` endpoints to confirm alerts fire without real delivery).
3. Use `amtool alert add` against the staging Alertmanager or `promtool test
   rules` with synthetic series to verify routing and inhibition.
4. Verify Prometheus shows the rule groups loaded and health `ok`.
5. Only after staging validation, configure production receivers/secrets.
   Real delivery has not been tested from this repository template.

## Worker liveness window notes

Per-worker absent-series liveness alerts use `for` windows larger than the
worker's ticker interval plus startup grace. Five of the six-hour workers
(`expiry`, `partner_commission`, `production_risk`, `tenant_health`,
`usage_meter`) do not run an initial cycle at process start (`retention` does
run `ProcessOnce` at startup, but the six-hour alert window is conservatively
kept for it too). The default fast-worker threshold is 15 minutes stale / 10m
absent grace; `machine_telemetry` (15m ticker) uses 35 minutes stale / 20m
absent grace; `dunning` (1h ticker) uses 75 minutes stale / 70m absent grace;
and 6-hour workers use 7 hours stale / 370m absent `for` window (absent-series
alert effective after about 6h25m for non-startup workers). Update these
thresholds if any worker interval changes. Inhibition currently matches only
the same `alertname`; differently named stale rules for a worker are not
suppressed by a liveness alert for the same worker.
