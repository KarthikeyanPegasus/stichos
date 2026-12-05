import { useEffect, useState } from "react";
import { ApiError, DunningLog, DunningRule, dunningApi, Me } from "./api";

type Props = { me: Me };

export function DunningSettings({ me }: Props) {
  const [rules, setRules] = useState<DunningRule[]>([]);
  const [log, setLog] = useState<DunningLog[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const canEdit = me.permissions.includes("billing.edit");

  async function load() {
    try {
      const [ruleRes, logRes] = await Promise.all([dunningApi.rules(), dunningApi.log()]);
      setRules(ruleRes.data); setLog(logRes.data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load reminder rules."); }
  }
  useEffect(() => { void load(); }, []);

  async function save() {
    setError(null); setNotice(null);
    try {
      const saved = await dunningApi.saveRules(rules.map((rule) => ({
        name: rule.Name, days_offset: Number(rule.DaysOffset), enabled: rule.Enabled,
        template_subject: rule.TemplateSubject, template_body: rule.TemplateBody,
      })));
      setRules(saved.data);
      setNotice("Reminder rules saved.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save reminder rules.");
    }
  }

  async function run(dryRun: boolean) {
    setBusy(true); setError(null); setNotice(null);
    try {
      const result = await dunningApi.run(dryRun);
      setNotice(dryRun
        ? `Dry run: ${result.data.considered} reminder${result.data.considered === 1 ? "" : "s"} would be queued.`
        : `Queued ${result.data.queued} reminder${result.data.queued === 1 ? "" : "s"} across ${result.data.rules} rule${result.data.rules === 1 ? "" : "s"}.`);
      if (!dryRun) setLog((await dunningApi.log()).data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not run reminders.");
    } finally { setBusy(false); }
  }

  return (
    <div className="subsection">
      <div className="card-head"><div><h4>Payment reminders</h4><p className="muted">Reminder stages run relative to the invoice due date. Each invoice receives a stage once; emails queue for delivery and in-app notifications go to the invoice owner.</p></div></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      <div className="table-wrap"><table>
        <thead><tr><th>Stage</th><th className="num">Days vs due</th><th>Enabled</th><th>Subject</th><th>Body</th></tr></thead>
        <tbody>{rules.map((rule, index) => (
          <tr key={rule.ID || rule.Name}>
            <td><input value={rule.Name} disabled={!canEdit} onChange={(event) => setRules(rules.map((row, i) => i === index ? { ...row, Name: event.target.value } : row))} /></td>
            <td className="num"><input type="number" value={rule.DaysOffset} disabled={!canEdit} onChange={(event) => setRules(rules.map((row, i) => i === index ? { ...row, DaysOffset: Number(event.target.value) } : row))} /></td>
            <td><input type="checkbox" checked={rule.Enabled} disabled={!canEdit} onChange={(event) => setRules(rules.map((row, i) => i === index ? { ...row, Enabled: event.target.checked } : row))} /></td>
            <td><input value={rule.TemplateSubject} disabled={!canEdit} onChange={(event) => setRules(rules.map((row, i) => i === index ? { ...row, TemplateSubject: event.target.value } : row))} /></td>
            <td><textarea rows={2} value={rule.TemplateBody} disabled={!canEdit} onChange={(event) => setRules(rules.map((row, i) => i === index ? { ...row, TemplateBody: event.target.value } : row))} /></td>
          </tr>
        ))}</tbody>
      </table></div>
      <p className="muted small">Placeholders: <code className="mono">{"{{invoice_number}}, {{customer_name}}, {{amount}}, {{due_date}}, {{days_overdue}}"}</code></p>
      {canEdit && (
        <div className="form-actions">
          <button className="btn btn-primary btn-sm" type="button" onClick={() => void save()}>Save rules</button>
          <button className="btn btn-ghost btn-sm" type="button" onClick={() => void run(true)} disabled={busy}>Dry run</button>
          <button className="btn btn-ghost btn-sm" type="button" onClick={() => void run(false)} disabled={busy}>{busy ? "Running…" : "Run reminders now"}</button>
        </div>
      )}
      {log.length > 0 && (
        <div className="table-wrap"><table>
          <thead><tr><th>Invoice</th><th>Customer</th><th>Stage</th><th>Channel</th><th>Status</th><th>When</th></tr></thead>
          <tbody>{log.map((entry) => (
            <tr key={entry.id}>
              <td className="mono">{entry.invoice_number}</td><td>{entry.customer_name}</td>
              <td>{entry.rule_name}</td><td>{entry.channel}</td>
              <td><span className={`badge ${entry.status === "failed" ? "badge-danger" : entry.status === "queued" ? "badge-warning" : "badge-success"}`}>{entry.status}</span></td>
              <td className="muted small">{new Date(entry.created_at).toLocaleString()}</td>
            </tr>
          ))}</tbody>
        </table></div>
      )}
    </div>
  );
}
