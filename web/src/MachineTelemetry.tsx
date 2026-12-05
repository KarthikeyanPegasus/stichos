import { FormEvent, useEffect, useState } from "react";
import { ApiError, MachineTelemetryDetail, MachineTelemetryOverviewRow, Me, machineTelemetryApi } from "./api";
import { formatDate, humanize, statusTone } from "./format";

export function MachineTelemetry({ me }: { me: Me }) {
  const [rows, setRows] = useState<MachineTelemetryOverviewRow[]>([]);
  const [detail, setDetail] = useState<MachineTelemetryDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [ruleForm, setRuleForm] = useState({ min_value: "", max_value: "", idle_after_minutes: 30, enabled: true });
  const canEdit = me.permissions.includes("machines.edit");

  async function load() {
    setError(null);
    try { setRows((await machineTelemetryApi.overview()).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load machine telemetry."); }
  }
  useEffect(() => { void load(); }, []);

  async function open(row: MachineTelemetryOverviewRow) {
    setError(null);
    try {
      const result = (await machineTelemetryApi.detail(row.machine_id)).data;
      setDetail(result);
      setRuleForm({
        min_value: result.rule.min_value ?? "", max_value: result.rule.max_value ?? "",
        idle_after_minutes: result.rule.idle_after_minutes, enabled: result.rule.enabled,
      });
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not open machine telemetry."); }
  }

  async function saveRule(event: FormEvent) {
    event.preventDefault();
    if (!detail) return;
    setBusy(true); setError(null); setNotice(null);
    try {
      await machineTelemetryApi.saveRule(detail.machine.id, ruleForm);
      setNotice("Telemetry thresholds saved.");
      const refreshed = (await machineTelemetryApi.detail(detail.machine.id)).data;
      setDetail(refreshed);
      setRuleForm({
        min_value: refreshed.rule.min_value ?? "", max_value: refreshed.rule.max_value ?? "",
        idle_after_minutes: refreshed.rule.idle_after_minutes, enabled: refreshed.rule.enabled,
      });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save telemetry thresholds.");
    } finally { setBusy(false); }
  }

  return (
    <>
      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      <section className="card">
        <div className="card-head"><div><h3>Machine telemetry</h3><p className="muted">Live readings from linked IoT devices, 24-hour activity and machine state.</p></div><button className="btn btn-ghost btn-sm" onClick={() => void load()}>Refresh</button></div>
        {rows.length === 0 ? <p className="muted">No machines registered yet.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Machine</th><th>Status</th><th>Telemetry</th><th className="num">Latest</th><th className="num">Readings 24h</th><th className="num">Avg 24h</th><th>Last reading</th><th /></tr></thead>
            <tbody>{rows.map((row) => (
              <tr key={row.machine_id}>
                <td><strong>{row.name}</strong><div className="muted small">{row.machine_code}</div></td>
                <td><span className={`badge ${statusTone(row.machine_status)}`}>{humanize(row.machine_status)}</span></td>
                <td><span className={`badge ${statusTone(row.telemetry_state)}`}>{humanize(row.telemetry_state)}</span></td>
                <td className="num">{row.last_value ? `${row.last_value} ${row.last_unit ?? ""}` : "—"}</td>
                <td className="num">{row.readings_24h}</td>
                <td className="num">{row.avg_24h ?? "—"}</td>
                <td>{row.last_reading_at ? formatDate(row.last_reading_at) : "—"}</td>
                <td><button className="link small" onClick={() => void open(row)}>Open</button></td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      {detail && (
        <section className="card">
          <div className="card-head"><div><h3>{detail.machine.name} · telemetry</h3><p className="muted">{detail.machine.code} · {humanize(detail.machine.status)} · {detail.range.from} to {detail.range.to}</p></div><button className="btn btn-ghost btn-sm" onClick={() => setDetail(null)}>Close</button></div>
          <div className="detail-grid compact">
            <dt>Readings</dt><dd>{detail.summary.readings}</dd>
            <dt>Average</dt><dd>{detail.summary.avg}</dd>
            <dt>Minimum</dt><dd>{detail.summary.min}</dd>
            <dt>Maximum</dt><dd>{detail.summary.max}</dd>
          </div>
          {canEdit && (
            <form className="inline-form" onSubmit={saveRule}>
              <label>Minimum value<input inputMode="decimal" value={ruleForm.min_value} onChange={(event) => setRuleForm({ ...ruleForm, min_value: event.target.value })} placeholder="No minimum" /></label>
              <label>Maximum value<input inputMode="decimal" value={ruleForm.max_value} onChange={(event) => setRuleForm({ ...ruleForm, max_value: event.target.value })} placeholder="No maximum" /></label>
              <label>Offline after (min)<input inputMode="numeric" value={ruleForm.idle_after_minutes} onChange={(event) => setRuleForm({ ...ruleForm, idle_after_minutes: Number(event.target.value) || 30 })} /></label>
              <label className="checkbox"><input type="checkbox" checked={ruleForm.enabled} onChange={(event) => setRuleForm({ ...ruleForm, enabled: event.target.checked })} /> Alerts enabled</label>
              <button className="btn btn-primary" type="submit" disabled={busy}>Save thresholds</button>
            </form>
          )}
          <h4>Daily rollups</h4>
          {detail.daily.length === 0 ? <p className="muted small">No rollups in this window yet.</p> : (
            <div className="table-wrap"><table>
              <thead><tr><th>Day</th><th className="num">Readings</th><th className="num">Running</th><th className="num">Idle</th><th className="num">Breakdown</th><th className="num">Avg</th><th className="num">Min</th><th className="num">Max</th></tr></thead>
              <tbody>{detail.daily.map((day) => (
                <tr key={day.day}><td>{formatDate(day.day)}</td><td className="num">{day.readings}</td>
                  <td className="num">{day.running_readings}</td><td className="num">{day.idle_readings}</td>
                  <td className="num">{day.breakdown_readings}</td><td className="num">{day.avg_value ?? "—"}</td>
                  <td className="num">{day.min_value ?? "—"}</td><td className="num">{day.max_value ?? "—"}</td></tr>
              ))}</tbody>
            </table></div>
          )}
          <h4>Recent readings</h4>
          <div className="table-wrap"><table>
            <thead><tr><th>Recorded</th><th className="num">Value</th><th>Unit</th><th>Status</th></tr></thead>
            <tbody>{detail.readings.slice(0, 20).map((reading) => (
              <tr key={reading.id}><td>{formatDate(reading.recorded_at)}</td><td className="num">{reading.value ?? "—"}</td>
                <td>{reading.unit ?? "—"}</td><td>{reading.status ? humanize(reading.status) : "—"}</td></tr>
            ))}</tbody>
          </table></div>
        </section>
      )}
    </>
  );
}
