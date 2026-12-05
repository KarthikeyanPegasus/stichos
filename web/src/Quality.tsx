import { FormEvent, useEffect, useState } from "react";
import { ApiError, Customer, CustomerReturn, Defect, Inspection, Me, ReworkOrder, api, qualityApi } from "./api";
import { addDaysISO, formatDate, formatMoney, humanize, statusTone, todayISO } from "./format";
import { Complaints } from "./Complaints";
import { InspectionMeasurements } from "./InspectionMeasurements";
import { InspectionEvidence } from "./InspectionEvidence";
import { ReworkAnalytics, qualityApi as qcApi, ReworkReasonCode } from "./api";

type Props = { me: Me };
type Tab = "inspections" | "defects" | "rework" | "returns" | "complaints";

export function Quality({ me }: Props) {
  const [tab, setTab] = useState<Tab>("inspections");
  const [inspections, setInspections] = useState<Inspection[]>([]);
  const [defects, setDefects] = useState<Defect[]>([]);
  const [rework, setRework] = useState<ReworkOrder[]>([]);
  const [returns, setReturns] = useState<CustomerReturn[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [showForm, setShowForm] = useState(false);

  const [inspectionForm, setInspectionForm] = useState({ inspection_date: todayISO(), inspected_quantity: "", passed_quantity: "", failed_quantity: "0", result: "pass", inspector: "", notes: "", lot_size: "" });
  const [measurementInspection, setMeasurementInspection] = useState<Inspection | null>(null);
  const [evidenceInspection, setEvidenceInspection] = useState<Inspection | null>(null);
  const [defectForm, setDefectForm] = useState({ inspection_id: "", code: "", description: "", severity: "minor", quantity: "", disposition: "rework" });
  const [reworkForm, setReworkForm] = useState({ defect_id: "", quantity: "", due_date: addDaysISO(3), notes: "", reason_code: "", cost_per_unit: "" });
  const [reasonCodes, setReasonCodes] = useState<ReworkReasonCode[]>([]);
  const [reworkAnalytics, setReworkAnalytics] = useState<ReworkAnalytics | null>(null);
  const [returnForm, setReturnForm] = useState({ customer_id: "", return_date: todayISO(), reason: "", description: "", quantity: "1", disposition: "restock" });

  const canView = me.permissions.includes("quality.view");
  const canCreate = me.permissions.includes("quality.create");
  const canEdit = me.permissions.includes("quality.edit");
  const canDispatch = me.permissions.includes("dispatch.create");

  useEffect(() => { void load(); }, []);

  async function load() {
    setLoading(true); setError(null);
    try {
      const [insRes, defectRes, reworkRes, returnRes, customerRes] = await Promise.all([
        canView ? qualityApi.inspections() : Promise.resolve(null),
        canView ? qualityApi.defects() : Promise.resolve(null),
        canView ? qualityApi.rework() : Promise.resolve(null),
        qualityApi.returns().catch(() => null),
        api.customers("?limit=100"),
      ]);
      setInspections(insRes?.data ?? []);
      setDefects(defectRes?.data ?? []);
      setRework(reworkRes?.data ?? []);
      setReturns(returnRes?.data ?? []);
      qcApi.reworkReasonCodes().then((result) => setReasonCodes(result.data)).catch(() => undefined);
      qcApi.reworkAnalytics(addDaysISO(-90), todayISO()).then((result) => setReworkAnalytics(result.data)).catch(() => undefined);
      setCustomers(customerRes.data);
      if (!defectForm.inspection_id && insRes?.data?.length) setDefectForm((p) => ({ ...p, inspection_id: insRes.data[0].id }));
      if (!reworkForm.defect_id && defectRes?.data?.length) setReworkForm((p) => ({ ...p, defect_id: defectRes.data[0].id }));
      if (!returnForm.customer_id && customerRes.data.length) setReturnForm((p) => ({ ...p, customer_id: customerRes.data[0].id }));
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load quality data."); }
    finally { setLoading(false); }
  }

  async function createInspection(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try { await qualityApi.createInspection({ ...inspectionForm }); setNotice("Inspection recorded."); setShowForm(false); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record inspection."); }
    finally { setSaving(false); }
  }

  async function createDefect(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try { await qualityApi.createDefect({ ...defectForm }); setNotice("Defect recorded."); setShowForm(false); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record defect."); }
    finally { setSaving(false); }
  }

  async function createRework(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try { await qualityApi.createRework({ ...reworkForm }); setNotice("Rework order created."); setShowForm(false); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create rework."); }
    finally { setSaving(false); }
  }

  async function reworkAction(rw: ReworkOrder, action: "start" | "submit" | "accept" | "close" | "cancel") {
    setSaving(true); setError(null);
    try { await qualityApi.reworkAction(rw.id, action); setNotice(`Rework ${rw.rework_number} ${action}ed.`); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update rework."); }
    finally { setSaving(false); }
  }

  async function createReturn(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      await qualityApi.createReturn({ customer_id: returnForm.customer_id, return_date: returnForm.return_date, reason: returnForm.reason, lines: [{ description: returnForm.description, quantity: returnForm.quantity, disposition: returnForm.disposition }] });
      setNotice("Customer return created."); setShowForm(false); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create return."); }
    finally { setSaving(false); }
  }

  async function returnAction(ret: CustomerReturn, action: "receive" | "inspect" | "approve" | "post" | "reject") {
    setSaving(true); setError(null);
    try { await qualityApi.returnAction(ret.id, action); setNotice(`Return ${ret.return_number} ${action}ed.`); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update return."); }
    finally { setSaving(false); }
  }

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="segmented">
          <button className={tab === "inspections" ? "active" : ""} onClick={() => setTab("inspections")}>Inspections</button>
          <button className={tab === "defects" ? "active" : ""} onClick={() => setTab("defects")}>Defects</button>
          <button className={tab === "rework" ? "active" : ""} onClick={() => setTab("rework")}>Rework</button>
          <button className={tab === "returns" ? "active" : ""} onClick={() => setTab("returns")}>Returns</button>
          <button className={tab === "complaints" ? "active" : ""} onClick={() => setTab("complaints")}>Complaints & analytics</button>
        </div>
        {canCreate && tab !== "returns" && <button className="btn btn-primary" onClick={() => setShowForm((v) => !v)}>{showForm ? "Close" : `New ${tab === "rework" ? "rework order" : tab === "defects" ? "defect" : "inspection"}`}</button>}
        {canDispatch && tab === "returns" && <button className="btn btn-primary" onClick={() => setShowForm((v) => !v)}>{showForm ? "Close" : "New return"}</button>}
      </section>

      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      {tab === "inspections" && showForm && (
        <section className="card">
          <div className="card-head"><div><h3>New inspection</h3><p className="muted">Record inspected, passed and failed quantities.</p></div></div>
          <form className="stack" onSubmit={createInspection}>
            <div className="form-grid">
              <label>Date<input type="date" value={inspectionForm.inspection_date} onChange={(e) => setInspectionForm({ ...inspectionForm, inspection_date: e.target.value })} required /></label>
              <label>Inspector<input value={inspectionForm.inspector} onChange={(e) => setInspectionForm({ ...inspectionForm, inspector: e.target.value })} /></label>
              <label>Inspected quantity<input value={inspectionForm.inspected_quantity} onChange={(e) => setInspectionForm({ ...inspectionForm, inspected_quantity: e.target.value })} required /></label>
              <label>Lot size (AQL)<input value={inspectionForm.lot_size} onChange={(e) => setInspectionForm({ ...inspectionForm, lot_size: e.target.value })} placeholder="Auto-selects ISO 2859-1 AQL 2.5" /></label>
              <label>Passed<input value={inspectionForm.passed_quantity} onChange={(e) => setInspectionForm({ ...inspectionForm, passed_quantity: e.target.value })} /></label>
              <label>Failed<input value={inspectionForm.failed_quantity} onChange={(e) => setInspectionForm({ ...inspectionForm, failed_quantity: e.target.value })} /></label>
              <label>Result<select value={inspectionForm.result} onChange={(e) => setInspectionForm({ ...inspectionForm, result: e.target.value })}><option value="pass">Pass</option><option value="fail">Fail</option><option value="hold">Hold</option></select></label>
              <label className="span-2">Notes<input value={inspectionForm.notes} onChange={(e) => setInspectionForm({ ...inspectionForm, notes: e.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Record inspection</button></div>
          </form>
        </section>
      )}

      {tab === "defects" && showForm && (
        <section className="card">
          <div className="card-head"><div><h3>New defect</h3><p className="muted">Link a defect to an inspection and choose its disposition.</p></div></div>
          <form className="stack" onSubmit={createDefect}>
            <div className="form-grid">
              <label>Inspection<select value={defectForm.inspection_id} onChange={(e) => setDefectForm({ ...defectForm, inspection_id: e.target.value })}><option value="">None</option>{inspections.map((i) => <option key={i.id} value={i.id}>{i.inspection_number}</option>)}</select></label>
              <label>Code<input value={defectForm.code} onChange={(e) => setDefectForm({ ...defectForm, code: e.target.value.toUpperCase() })} required /></label>
              <label className="span-2">Description<input value={defectForm.description} onChange={(e) => setDefectForm({ ...defectForm, description: e.target.value })} required /></label>
              <label>Severity<select value={defectForm.severity} onChange={(e) => setDefectForm({ ...defectForm, severity: e.target.value })}><option value="minor">Minor</option><option value="major">Major</option><option value="critical">Critical</option></select></label>
              <label>Quantity<input value={defectForm.quantity} onChange={(e) => setDefectForm({ ...defectForm, quantity: e.target.value })} required /></label>
              <label>Disposition<select value={defectForm.disposition} onChange={(e) => setDefectForm({ ...defectForm, disposition: e.target.value })}><option value="rework">Rework</option><option value="scrap">Scrap</option><option value="hold">Hold</option><option value="accept">Accept</option></select></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Record defect</button></div>
          </form>
        </section>
      )}

      {tab === "rework" && showForm && (
        <section className="card">
          <div className="card-head"><div><h3>New rework order</h3><p className="muted">Assign defective quantity back to production.</p></div></div>
          <form className="stack" onSubmit={createRework}>
            <div className="form-grid">
              <label>Defect<select value={reworkForm.defect_id} onChange={(e) => setReworkForm({ ...reworkForm, defect_id: e.target.value })}><option value="">None</option>{defects.map((d) => <option key={d.id} value={d.id}>{d.code} · {d.description}</option>)}</select></label>
              <label>Quantity<input value={reworkForm.quantity} onChange={(e) => setReworkForm({ ...reworkForm, quantity: e.target.value })} required /></label>
              <label>Due date<input type="date" value={reworkForm.due_date} onChange={(e) => setReworkForm({ ...reworkForm, due_date: e.target.value })} /></label>
              <label>Reason<select value={reworkForm.reason_code} onChange={(e) => setReworkForm({ ...reworkForm, reason_code: e.target.value })}><option value="">Select reason</option>{reasonCodes.map((code) => <option key={code.code} value={code.code}>{code.name}</option>)}</select></label>
              <label>Cost per unit<input inputMode="decimal" value={reworkForm.cost_per_unit} onChange={(e) => setReworkForm({ ...reworkForm, cost_per_unit: e.target.value })} /></label>
              <label className="span-2">Notes<input value={reworkForm.notes} onChange={(e) => setReworkForm({ ...reworkForm, notes: e.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Create rework order</button></div>
          </form>
        </section>
      )}

      {tab === "returns" && showForm && (
        <section className="card">
          <div className="card-head"><div><h3>New customer return</h3><p className="muted">Returned goods are quarantined until inspected and approved.</p></div></div>
          <form className="stack" onSubmit={createReturn}>
            <div className="form-grid">
              <label>Customer<select value={returnForm.customer_id} onChange={(e) => setReturnForm({ ...returnForm, customer_id: e.target.value })} required>{customers.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}</select></label>
              <label>Return date<input type="date" value={returnForm.return_date} onChange={(e) => setReturnForm({ ...returnForm, return_date: e.target.value })} required /></label>
              <label className="span-2">Reason<input value={returnForm.reason} onChange={(e) => setReturnForm({ ...returnForm, reason: e.target.value })} required /></label>
              <label>Item description<input value={returnForm.description} onChange={(e) => setReturnForm({ ...returnForm, description: e.target.value })} required /></label>
              <label>Quantity<input value={returnForm.quantity} onChange={(e) => setReturnForm({ ...returnForm, quantity: e.target.value })} required /></label>
              <label>Disposition<select value={returnForm.disposition} onChange={(e) => setReturnForm({ ...returnForm, disposition: e.target.value })}><option value="restock">Restock</option><option value="rework">Rework</option><option value="scrap">Scrap</option></select></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Create return</button></div>
          </form>
        </section>
      )}

      {tab === "inspections" && (
        <section className="card">
          <div className="card-head"><div><h3>Inspections</h3><p className="muted">{inspections.length} inspection{inspections.length === 1 ? "" : "s"}</p></div></div>
          {loading ? <p className="muted">Loading inspections…</p> : inspections.length === 0 ? <div className="empty-state"><strong>No inspections yet</strong><p>Record pass/fail quantities at QC checkpoints.</p></div> : (
            <div className="table-wrap"><table><thead><tr><th>Inspection</th><th>Date</th><th>Inspector</th><th className="num">Inspected</th><th className="num">Passed</th><th className="num">Failed</th><th>Result</th><th>AQL</th><th /></tr></thead>
              <tbody>{inspections.map((i) => <tr key={i.id}><td className="mono">{i.inspection_number}</td><td>{formatDate(i.inspection_date)}</td><td>{i.inspector ?? "—"}</td><td className="num">{Number(i.inspected_quantity)}</td><td className="num">{Number(i.passed_quantity)}</td><td className="num">{Number(i.failed_quantity)}</td><td><span className={`badge ${statusTone(i.result)}`}>{i.result}</span></td><td>{i.sample_size ? `${i.sample_size} samples · Ac ${i.accept_number} / Re ${i.reject_number}` : "—"}</td><td>{canCreate && <button className="link small" onClick={() => setMeasurementInspection(i)}>Measurements</button>}<button className="link small" onClick={() => setEvidenceInspection(i)}>Evidence</button></td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "defects" && (
        <section className="card">
          <div className="card-head"><div><h3>Defects</h3><p className="muted">{defects.length} defect{defects.length === 1 ? "" : "s"}</p></div></div>
          {defects.length === 0 ? <p className="muted">No defects recorded.</p> : (
            <div className="table-wrap"><table><thead><tr><th>Code</th><th>Description</th><th>Severity</th><th className="num">Quantity</th><th>Disposition</th><th>Date</th></tr></thead>
              <tbody>{defects.map((d) => <tr key={d.id}><td className="mono">{d.code}</td><td>{d.description}</td><td><span className={`badge ${statusTone(d.severity)}`}>{d.severity}</span></td><td className="num">{Number(d.quantity)}</td><td>{humanize(d.disposition)}</td><td>{formatDate(d.created_at.slice(0, 10))}</td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "rework" && reworkAnalytics && (
        <section className="card">
          <div className="card-head"><div><h3>Rework cost · last 90 days</h3><p className="muted">Cost = rework quantity × cost per unit. Root causes use reason codes and defect codes.</p></div></div>
          <div className="kpi-grid">
            <div className="kpi"><span className="kpi-label">Rework orders</span><strong className="kpi-value">{reworkAnalytics.orders}</strong></div>
            <div className="kpi"><span className="kpi-label">Quantity</span><strong className="kpi-value">{reworkAnalytics.quantity}</strong></div>
            <div className="kpi"><span className="kpi-label">Total cost</span><strong className="kpi-value">{formatMoney(reworkAnalytics.total_cost)}</strong></div>
            <div className="kpi"><span className="kpi-label">Cost / unit</span><strong className="kpi-value">{formatMoney(reworkAnalytics.cost_per_unit)}</strong></div>
          </div>
          <div className="two-col">
            <div><h4>By reason</h4><ul className="compact-list">{reworkAnalytics.by_reason.map((row) => <li key={row.reason_code}><span>{row.name}</span><strong>{formatMoney(row.cost)}</strong></li>)}</ul></div>
            <div><h4>By defect code</h4><ul className="compact-list">{reworkAnalytics.by_defect.map((row) => <li key={row.defect_code}><span>{row.defect_code} · {row.description}</span><strong>{formatMoney(row.cost)}</strong></li>)}</ul></div>
          </div>
        </section>
      )}

      {tab === "rework" && (
        <section className="card">
          <div className="card-head"><div><h3>Rework orders</h3><p className="muted">{rework.length} rework order{rework.length === 1 ? "" : "s"}</p></div></div>
          {rework.length === 0 ? <p className="muted">No rework orders yet.</p> : (
            <div className="table-wrap"><table><thead><tr><th>Rework</th><th className="num">Quantity</th><th>Due</th><th>Status</th><th /></tr></thead>
              <tbody>{rework.map((rw) => <tr key={rw.id}><td className="mono">{rw.rework_number}</td><td className="num">{Number(rw.quantity)}</td><td>{formatDate(rw.due_date)}</td><td><span className={`badge ${statusTone(rw.status)}`}>{humanize(rw.status)}</span></td><td className="row-actions">
                {canEdit && rw.status === "open" && <button className="btn btn-ghost btn-sm" onClick={() => void reworkAction(rw, "start")}>Start</button>}
                {canEdit && rw.status === "in_progress" && <button className="btn btn-ghost btn-sm" onClick={() => void reworkAction(rw, "submit")}>Submit</button>}
                {canEdit && rw.status === "awaiting_inspection" && <button className="btn btn-primary btn-sm" onClick={() => void reworkAction(rw, "accept")}>Accept</button>}
                {canEdit && rw.status === "accepted" && <button className="btn btn-primary btn-sm" onClick={() => void reworkAction(rw, "close")}>Close</button>}
              </td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {evidenceInspection && (
        <InspectionEvidence me={me} inspectionID={evidenceInspection.id}
          inspectionNumber={evidenceInspection.inspection_number}
          onClose={() => setEvidenceInspection(null)} />
      )}

      {measurementInspection && (
        <InspectionMeasurements me={me} inspectionID={measurementInspection.id}
          inspectionNumber={measurementInspection.inspection_number}
          onClose={() => setMeasurementInspection(null)} />
      )}

      {tab === "complaints" && <Complaints me={me} />}

      {tab === "returns" && (
        <section className="card">
          <div className="card-head"><div><h3>Customer returns</h3><p className="muted">{returns.length} return{returns.length === 1 ? "" : "s"}</p></div></div>
          {returns.length === 0 ? <div className="empty-state"><strong>No returns recorded</strong><p>Record a customer return, then receive, inspect, approve and post it.</p></div> : (
            <div className="table-wrap"><table><thead><tr><th>Return</th><th>Customer</th><th>Date</th><th>Reason</th><th>Status</th><th /></tr></thead>
              <tbody>{returns.map((r) => <tr key={r.id}><td className="mono">{r.return_number}</td><td><strong>{r.customer_name}</strong></td><td>{formatDate(r.return_date)}</td><td>{r.reason}</td><td><span className={`badge ${statusTone(r.status)}`}>{humanize(r.status)}</span></td><td className="row-actions">
                {canEdit && r.status === "requested" && <button className="btn btn-ghost btn-sm" onClick={() => void returnAction(r, "receive")}>Receive</button>}
                {canEdit && r.status === "received" && <button className="btn btn-ghost btn-sm" onClick={() => void returnAction(r, "inspect")}>Inspect</button>}
                {canEdit && r.status === "inspected" && <button className="btn btn-primary btn-sm" onClick={() => void returnAction(r, "approve")}>Approve</button>}
                {canEdit && r.status === "approved" && <button className="btn btn-primary btn-sm" onClick={() => void returnAction(r, "post")}>Post</button>}
              </td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}
    </div>
  );
}
