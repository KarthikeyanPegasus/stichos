import { FormEvent, useEffect, useState } from "react";
import { ApiError, ComplianceStatus, complianceApi, DSAR, Me, Subprocessor } from "./api";
import { formatDate, humanize, statusTone } from "./format";

type Props = { me: Me };

import { LegalHoldSettings } from "./LegalHoldSettings";

export function ComplianceSettings({ me }: Props) {
  const [status, setStatus] = useState<ComplianceStatus | null>(null);
  const [subprocessors, setSubprocessors] = useState<Subprocessor[]>([]);
  const [requests, setRequests] = useState<DSAR[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [dpaForm, setDpaForm] = useState({ signatory_name: me.user.display_name, signatory_email: me.user.email, accepted: false });
  const [dsarForm, setDsarForm] = useState({ subject_type: "customer", subject_id: "", request_type: "export", reason: "" });
  const [expanded, setExpanded] = useState<string | null>(null);

  const canManage = me.permissions.includes("privacy.manage");
  const canView = me.permissions.includes("privacy.view");

  useEffect(() => { if (canView) void load(); }, [canView]);

  async function load() {
    setError(null);
    try {
      const [statusRes, subRes, dsarRes] = await Promise.all([
        complianceApi.status(), complianceApi.subprocessors(), complianceApi.dsars(),
      ]);
      setStatus(statusRes.data); setSubprocessors(subRes.data); setRequests(dsarRes.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load compliance information.");
    }
  }

  async function acceptDPA(event: FormEvent) {
    event.preventDefault();
    if (!status) return;
    setBusy(true); setError(null); setNotice(null);
    try {
      await complianceApi.acceptDPA({
        version: status.dpa.current_version, signatory_name: dpaForm.signatory_name,
        signatory_email: dpaForm.signatory_email, accepted: dpaForm.accepted,
      });
      setNotice("Data-processing agreement accepted and recorded.");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record acceptance.");
    } finally { setBusy(false); }
  }

  async function createDSAR(event: FormEvent) {
    event.preventDefault();
    setBusy(true); setError(null); setNotice(null);
    try {
      const result = await complianceApi.createDSAR(dsarForm);
      setNotice(`${result.data.request_number} opened. Execute it to produce the export or erase the subject.`);
      setDsarForm({ ...dsarForm, subject_id: "", reason: "" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not open the request.");
    } finally { setBusy(false); }
  }

  async function executeDSAR(request: DSAR) {
    setBusy(true); setError(null); setNotice(null);
    try {
      const result = await complianceApi.executeDSAR(request.id);
      setNotice(`${result.data.request_number} ${result.data.request_type} completed.`);
      setExpanded(request.id);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not execute the request.");
    } finally { setBusy(false); }
  }

  if (!canView) {
    return <section className="card"><p className="muted">You do not have permission to view compliance information.</p></section>;
  }

  return (
    <>
      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      <section className="card">
        <div className="card-head">
          <div><h3>Trust centre</h3><p className="muted">Security controls, data-processing agreement and privacy requests. SOC 2 is an audit attestation, not a switch we can turn on.</p></div>
          <span className={`badge ${status?.soc2.status === "not_certified" ? "badge-warning" : "badge-success"}`}>
            {status ? humanize(status.soc2.status) : "Loading"}
          </span>
        </div>
        {status && (
          <>
            <div className="kpi-grid">
              <Kpi label="SOC 2" value="Not certified" hint="Independent audit required" />
              <Kpi label="DPA" value={status.dpa.accepted ? "Accepted" : "Not accepted"} hint={status.dpa.accepted_version ? `Version ${status.dpa.accepted_version}` : "Action needed"} />
              <Kpi label="Subprocessors" value={String(status.subprocessors.active)} hint="Active, disclosed" />
              <Kpi label="DSARs" value={String(status.dsar.pending)} hint={`${status.dsar.completed} completed`} />
            </div>
            <p className="muted small">{status.soc2.note}</p>
            <div className="detail-grid compact">
              {status.controls.map((control) => (
                <div key={control.key} className="compliance-control">
                  <span>{control.label}</span>
                  <span className={`badge ${control.status === "implemented" ? "badge-success" : "badge-warning"}`}>{humanize(control.status)}</span>
                </div>
              ))}
            </div>
          </>
        )}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Data-processing agreement</h3><p className="muted">Acceptance is recorded with signatory, version, time and hashed IP.</p></div></div>
        {status?.dpa.accepted ? (
          <p className="muted">Accepted by <strong>{status.dpa.signatory}</strong> on {status.dpa.accepted_at ? formatDate(status.dpa.accepted_at.slice(0, 10)) : "—"}.</p>
        ) : canManage ? (
          <form className="stack" onSubmit={acceptDPA}>
            <div className="form-grid">
              <label>Signatory name<input value={dpaForm.signatory_name} onChange={(event) => setDpaForm({ ...dpaForm, signatory_name: event.target.value })} required /></label>
              <label>Signatory email<input type="email" value={dpaForm.signatory_email} onChange={(event) => setDpaForm({ ...dpaForm, signatory_email: event.target.value })} required /></label>
            </div>
            <label className="checkbox"><input type="checkbox" checked={dpaForm.accepted} onChange={(event) => setDpaForm({ ...dpaForm, accepted: event.target.checked })} /> I accept the data-processing agreement (version {status?.dpa.current_version}) on behalf of this workspace.</label>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={busy || !dpaForm.accepted}>{busy ? "Recording…" : "Accept DPA"}</button></div>
          </form>
        ) : <p className="muted">Only owners and managers can accept the DPA.</p>}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Subprocessors</h3><p className="muted">Providers that may process tenant data. Operator-selected infrastructure must be confirmed in the deployment runbook.</p></div><span className="badge badge-info">{subprocessors.length}</span></div>
        <div className="table-wrap"><table>
          <thead><tr><th>Provider</th><th>Category</th><th>Purpose</th><th>Location</th><th>Status</th></tr></thead>
          <tbody>{subprocessors.map((row) => (
            <tr key={row.id}>
              <td><strong>{row.name}</strong>{row.website && <div className="muted small">{row.website}</div>}</td>
              <td>{humanize(row.category)}</td><td>{row.purpose}</td><td>{row.location}</td>
              <td><span className={`badge ${row.status === "active" ? "badge-success" : "badge-info"}`}>{humanize(row.status)}</span></td>
            </tr>
          ))}</tbody>
        </table></div>
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Data-subject requests</h3><p className="muted">Export or erase a customer, buyer account, worker or staff member. Statutory financial records are retained with identifying fields removed.</p></div><span className="badge badge-info">{requests.length}</span></div>
        {canManage && (
          <form className="stack" onSubmit={createDSAR}>
            <div className="form-grid">
              <label>Subject type<select value={dsarForm.subject_type} onChange={(event) => setDsarForm({ ...dsarForm, subject_type: event.target.value })}>
                <option value="customer">Customer</option><option value="buyer_account">Buyer portal account</option>
                <option value="worker">Worker</option><option value="staff_user">Staff user</option>
              </select></label>
              <label>Request<select value={dsarForm.request_type} onChange={(event) => setDsarForm({ ...dsarForm, request_type: event.target.value })}>
                <option value="export">Export data</option><option value="anonymise">Erase / anonymise</option><option value="delete">Delete (anonymise + retain statutory)</option>
              </select></label>
              <label className="span-2">Subject id<input value={dsarForm.subject_id} onChange={(event) => setDsarForm({ ...dsarForm, subject_id: event.target.value })} placeholder="UUID from the customer, worker or team record" required /></label>
              <label className="span-2">Reason<textarea rows={2} value={dsarForm.reason} onChange={(event) => setDsarForm({ ...dsarForm, reason: event.target.value })} placeholder="Reference the request received from the data subject" required /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={busy || !dsarForm.subject_id || dsarForm.reason.trim().length < 5}>{busy ? "Opening…" : "Open request"}</button></div>
          </form>
        )}
        {requests.length === 0 ? <p className="muted">No data-subject requests yet.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Request</th><th>Subject</th><th>Type</th><th>Status</th><th>Opened</th><th /></tr></thead>
            <tbody>{requests.map((request) => (
              <FragmentRow key={request.id} request={request} busy={busy} canManage={canManage}
                expanded={expanded === request.id} onExecute={() => void executeDSAR(request)}
                onToggle={() => setExpanded(expanded === request.id ? null : request.id)} />
            ))}</tbody>
          </table></div>
        )}
      </section>
      <LegalHoldSettings me={me} />
    </>
  );
}

function FragmentRow({ request, busy, canManage, expanded, onExecute, onToggle }: {
  request: DSAR; busy: boolean; canManage: boolean; expanded: boolean;
  onExecute: () => void; onToggle: () => void;
}) {
  return (
    <>
      <tr>
        <td className="mono">{request.request_number}</td>
        <td>{humanize(request.subject_type)}<div className="muted small mono">{request.subject_id}</div></td>
        <td>{humanize(request.request_type)}</td>
        <td><span className={`badge ${statusTone(request.status)}`}>{humanize(request.status)}</span></td>
        <td>{formatDate(request.created_at.slice(0, 10))}</td>
        <td className="row-actions">
          {canManage && request.status === "pending" && <button className="link small" disabled={busy} onClick={onExecute}>Execute</button>}
          {request.result != null && <button className="link small" onClick={onToggle}>{expanded ? "Hide result" : "View result"}</button>}
        </td>
      </tr>
      {expanded && request.result && (
        <tr><td colSpan={6}><pre className="mono small compliance-result">{JSON.stringify(request.result, null, 2)}</pre></td></tr>
      )}
      {request.error_message && <tr><td colSpan={6}><div className="alert alert-error">{request.error_message}</div></td></tr>}
    </>
  );
}

function Kpi({ label, value, hint }: { label: string; value: string; hint: string }) {
  return (
    <div className="kpi">
      <span className="kpi-label">{label}</span>
      <strong className="kpi-value">{value}</strong>
      <span className="kpi-hint">{hint}</span>
    </div>
  );
}
