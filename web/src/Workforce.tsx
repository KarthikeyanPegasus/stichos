import { FormEvent, useEffect, useState } from "react";
import { ApiError, Attendance, Me, PayrollAdjustment, PayrollRun, Worker, WorkerAdvance, payrollApi, peopleApi } from "./api";
import { addDaysISO, formatDate, formatMoney, humanize, statusTone, todayISO } from "./format";
import { BiometricAttendance } from "./BiometricAttendance";
import { WorkerSkills } from "./WorkerSkills";
import { Contractors } from "./Contractors";

type Props = { me: Me };

export function Workforce({ me }: Props) {
  const [tab, setTab] = useState<"workers" | "attendance" | "payroll" | "contractors">("workers");
  const [workers, setWorkers] = useState<Worker[]>([]);
  const [attendance, setAttendance] = useState<Attendance[]>([]);
  const [payrollRuns, setPayrollRuns] = useState<PayrollRun[]>([]);
  const [selectedPayroll, setSelectedPayroll] = useState<PayrollRun | null>(null);
  const [payrollForm, setPayrollForm] = useState({ period_start: addDaysISO(-30), period_end: todayISO() });
  const [payrollAdjustments, setPayrollAdjustments] = useState<PayrollAdjustment[]>([]);
  const [workerAdvances, setWorkerAdvances] = useState<WorkerAdvance[]>([]);
  const [adjustForm, setAdjustForm] = useState({ worker_id: "", type: "bonus", amount: "", advance_id: "", notes: "" });
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [showForm, setShowForm] = useState(false);

  const [workerForm, setWorkerForm] = useState({ name: "", phone: "", employment_type: "permanent", wage_type: "monthly", rate: "0", joining_date: todayISO(), pin: "" });
  const [attendanceForm, setAttendanceForm] = useState({ worker_id: "", attendance_date: todayISO(), status: "present", hours: "8", overtime_hours: "0", notes: "" });
  const [attendanceDate, setAttendanceDate] = useState(todayISO());
  const [skillWorker, setSkillWorker] = useState<Worker | null>(null);

  const canView = me.permissions.includes("workforce.view");
  const canEdit = me.permissions.includes("workforce.edit");
  const canCreate = me.permissions.includes("workforce.create");

  useEffect(() => { void load(); }, []);

  async function load(date = attendanceDate) {
    setLoading(true); setError(null);
    try {
      const [workerRes, attendanceRes, payrollRes] = await Promise.all([
        canView ? peopleApi.workers() : Promise.resolve(null),
        canView ? peopleApi.attendance(date ? `?date=${date}` : "") : Promise.resolve(null),
        canView ? payrollApi.runs().catch(() => null) : Promise.resolve(null),
      ]);
      setWorkers(workerRes?.data ?? []);
      setAttendance(attendanceRes?.data ?? []);
      setPayrollRuns(payrollRes?.data ?? []);
      if (!attendanceForm.worker_id && workerRes?.data?.length) setAttendanceForm((p) => ({ ...p, worker_id: workerRes.data[0].id }));
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load workforce data."); }
    finally { setLoading(false); }
  }

  async function createWorker(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      await peopleApi.createWorker({ ...workerForm });
      setNotice("Worker created."); setShowForm(false); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create worker."); }
    finally { setSaving(false); }
  }

  async function setWorkerPin(worker: Worker) {
    const pin = window.prompt(`Set a floor PIN for ${worker.name} (4–12 characters):`);
    if (!pin) return;
    setError(null);
    try {
      await peopleApi.updateWorker(worker.id, {
        worker_code: worker.worker_code, name: worker.name, phone: worker.phone ?? "",
        employment_type: worker.employment_type, wage_type: worker.wage_type, rate: worker.rate,
        joining_date: worker.joining_date ?? "", status: worker.status, notes: worker.notes ?? "", pin,
      });
      setNotice(`Floor PIN updated for ${worker.name}.`);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not set the PIN.");
    }
  }

  async function recordAttendance(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      await peopleApi.recordAttendance({ ...attendanceForm });
      setNotice("Attendance recorded."); await load(attendanceForm.attendance_date);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record attendance."); }
    finally { setSaving(false); }
  }

  async function createPayroll(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      const run = await payrollApi.create(payrollForm.period_start, payrollForm.period_end);
      setNotice(`Payroll run created for ${formatMoney(run.data.total_amount)}.`);
      setSelectedPayroll(run.data); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create payroll run."); }
    finally { setSaving(false); }
  }

  async function payrollAction(run: PayrollRun, action: "approve" | "post" | "cancel") {
    setSaving(true); setError(null);
    try {
      const result = await payrollApi.action(run.id, action);
      setSelectedPayroll(result.data); setNotice(`Payroll ${action}ed.`); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update payroll."); }
    finally { setSaving(false); }
  }

  function downloadPayroll(id: string) {
    fetch(`/api/v1/payroll/runs/${id}/export`, { credentials: "include" })
      .then((res) => { if (!res.ok) throw new Error("Export failed"); return res.blob(); })
      .then((blob) => {
        const url = URL.createObjectURL(blob);
        const link = document.createElement("a");
        link.href = url; link.download = `payroll-${id}.csv`; link.click();
        URL.revokeObjectURL(url);
      })
      .catch(() => setError("Could not export payroll."));
  }

  async function loadWorkerAdvances(workerID: string) {
    setWorkerAdvances(workerID ? (await payrollApi.workerAdvances(workerID)).data : []);
  }

  async function addAdjustment(event: FormEvent) {
    event.preventDefault();
    if (!selectedPayroll) return;
    setError(null);
    try {
      await payrollApi.addAdjustment(selectedPayroll.id, adjustForm);
      setSelectedPayroll((await payrollApi.run(selectedPayroll.id)).data);
      setPayrollAdjustments((await payrollApi.adjustments(selectedPayroll.id)).data);
      setAdjustForm({ ...adjustForm, amount: "", notes: "", advance_id: "" });
      if (adjustForm.worker_id) await loadWorkerAdvances(adjustForm.worker_id);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the adjustment."); }
  }

  async function removeAdjustment(adjustmentID: string) {
    if (!selectedPayroll) return;
    try {
      await payrollApi.deleteAdjustment(selectedPayroll.id, adjustmentID);
      setSelectedPayroll((await payrollApi.run(selectedPayroll.id)).data);
      setPayrollAdjustments((await payrollApi.adjustments(selectedPayroll.id)).data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not remove the adjustment."); }
  }

  async function addAdvance(worker: Worker) {
    const kind = window.prompt("Type advance or loan", "advance");
    if (!kind) return;
    const amount = window.prompt("Amount");
    if (!amount) return;
    try {
      await payrollApi.createAdvance(worker.id, { kind, amount });
      setNotice(`Advance recorded for ${worker.name}.`);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record the advance."); }
  }

  async function openPayroll(id: string) {
    try { setSelectedPayroll((await payrollApi.run(id)).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load payroll run."); }
  }

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="segmented">
          <button className={tab === "workers" ? "active" : ""} onClick={() => setTab("workers")}>Workers</button>
          <button className={tab === "attendance" ? "active" : ""} onClick={() => setTab("attendance")}>Attendance</button>
          <button className={tab === "payroll" ? "active" : ""} onClick={() => setTab("payroll")}>Payroll</button>
          <button className={tab === "contractors" ? "active" : ""} onClick={() => setTab("contractors")}>Contractors</button>
        </div>
        {tab === "workers" && canCreate && <button className="btn btn-primary" onClick={() => setShowForm((v) => !v)}>{showForm ? "Close" : "New worker"}</button>}
      </section>

      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      {tab === "workers" && showForm && (
        <section className="card">
          <div className="card-head"><div><h3>New worker</h3><p className="muted">Worker code is generated automatically.</p></div></div>
          <form className="stack" onSubmit={createWorker}>
            <div className="form-grid">
              <label>Name *<input value={workerForm.name} onChange={(e) => setWorkerForm({ ...workerForm, name: e.target.value })} required /></label>
              <label>Phone<input value={workerForm.phone} onChange={(e) => setWorkerForm({ ...workerForm, phone: e.target.value })} /></label>
              <label>Employment<select value={workerForm.employment_type} onChange={(e) => setWorkerForm({ ...workerForm, employment_type: e.target.value })}><option value="permanent">Permanent</option><option value="contract">Contract</option><option value="daily">Daily</option><option value="temporary">Temporary</option></select></label>
              <label>Wage type<select value={workerForm.wage_type} onChange={(e) => setWorkerForm({ ...workerForm, wage_type: e.target.value })}><option value="monthly">Monthly</option><option value="daily">Daily</option><option value="hourly">Hourly</option><option value="piece_rate">Piece rate</option></select></label>
              <label>Rate<input inputMode="decimal" value={workerForm.rate} onChange={(e) => setWorkerForm({ ...workerForm, rate: e.target.value })} /></label>
              <label>Joining date<input type="date" value={workerForm.joining_date} onChange={(e) => setWorkerForm({ ...workerForm, joining_date: e.target.value })} /></label>
              <label>Floor PIN<input type="password" inputMode="numeric" value={workerForm.pin} onChange={(e) => setWorkerForm({ ...workerForm, pin: e.target.value })} placeholder="4–12 characters" /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Save worker</button></div>
          </form>
        </section>
      )}

      {skillWorker && <WorkerSkills me={me} worker={skillWorker} onClose={() => setSkillWorker(null)} />}

      {tab === "workers" && (
        <section className="card">
          <div className="card-head"><div><h3>Workers</h3><p className="muted">{workers.length} worker{workers.length === 1 ? "" : "s"}</p></div></div>
          {loading ? <p className="muted">Loading workers…</p> : workers.length === 0 ? <div className="empty-state"><strong>No workers yet</strong><p>Add operators, helpers and supervisors to record attendance and output.</p></div> : (
            <div className="table-wrap"><table><thead><tr><th>Code</th><th>Worker</th><th>Contact</th><th>Employment</th><th>Wage</th><th className="num">Rate</th><th>Status</th><th /></tr></thead>
              <tbody>{workers.map((w) => <tr key={w.id}><td className="mono">{w.worker_code}</td><td><strong>{w.name}</strong></td><td>{w.phone ?? "—"}</td><td>{humanize(w.employment_type)}</td><td>{humanize(w.wage_type)}</td><td className="num">{Number(w.rate).toLocaleString("en-IN")}</td><td><span className={`badge ${statusTone(w.status)}`}>{w.status}</span></td><td className="row-actions"><button className="link" onClick={() => setSkillWorker(w)}>Skills & training</button><button className="link" onClick={() => void setWorkerPin(w)}>Set PIN</button><a className="link" href={`/api/v1/workers/${w.id}/statement`}>Statement</a><button className="link" onClick={() => void addAdvance(w)}>Advance</button></td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "contractors" && <Contractors me={me} />}
      {tab === "attendance" && <section className="card"><BiometricAttendance me={me} /></section>}

      {tab === "attendance" && canEdit && (
        <section className="card">
          <div className="card-head"><div><h3>Record attendance</h3><p className="muted">Saving the same worker and date updates that day's record.</p></div></div>
          <form className="stack" onSubmit={recordAttendance}>
            <div className="form-grid">
              <label>Worker<select value={attendanceForm.worker_id} onChange={(e) => setAttendanceForm({ ...attendanceForm, worker_id: e.target.value })} required><option value="">Select worker</option>{workers.map((w) => <option key={w.id} value={w.id}>{w.worker_code} · {w.name}</option>)}</select></label>
              <label>Date<input type="date" value={attendanceForm.attendance_date} onChange={(e) => setAttendanceForm({ ...attendanceForm, attendance_date: e.target.value })} required /></label>
              <label>Status<select value={attendanceForm.status} onChange={(e) => setAttendanceForm({ ...attendanceForm, status: e.target.value })}><option value="present">Present</option><option value="absent">Absent</option><option value="leave">Leave</option><option value="half_day">Half day</option></select></label>
              <label>Hours<input value={attendanceForm.hours} onChange={(e) => setAttendanceForm({ ...attendanceForm, hours: e.target.value })} /></label>
              <label>Overtime hours<input value={attendanceForm.overtime_hours} onChange={(e) => setAttendanceForm({ ...attendanceForm, overtime_hours: e.target.value })} /></label>
              <label>Notes<input value={attendanceForm.notes} onChange={(e) => setAttendanceForm({ ...attendanceForm, notes: e.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Record attendance</button></div>
          </form>
        </section>
      )}

      {tab === "attendance" && (
        <section className="card">
          <div className="card-head">
            <div><h3>Attendance</h3><p className="muted">{attendance.length} record{attendance.length === 1 ? "" : "s"}</p></div>
            <div className="toolbar-filters"><label className="inline-label">Date<input type="date" value={attendanceDate} onChange={(e) => { setAttendanceDate(e.target.value); void load(e.target.value); }} /></label></div>
          </div>
          {attendance.length === 0 ? <p className="muted">No attendance for this date.</p> : (
            <div className="table-wrap"><table><thead><tr><th>Worker</th><th>Date</th><th>Status</th><th className="num">Hours</th><th className="num">Overtime</th><th>Notes</th></tr></thead>
              <tbody>{attendance.map((a) => <tr key={a.id}><td><strong>{a.worker_name}</strong></td><td>{formatDate(a.attendance_date)}</td><td><span className={`badge ${statusTone(a.status)}`}>{humanize(a.status)}</span></td><td className="num">{Number(a.hours)}</td><td className="num">{Number(a.overtime_hours)}</td><td>{a.notes ?? "—"}</td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}
      {tab === "payroll" && canEdit && (
        <section className="card">
          <div className="card-head"><div><h3>Create payroll run</h3><p className="muted">Wages are calculated from attendance and production output; runs cannot overlap.</p></div></div>
          <form className="inline-form" onSubmit={createPayroll}>
            <label>Period start<input type="date" value={payrollForm.period_start} onChange={(e) => setPayrollForm({ ...payrollForm, period_start: e.target.value })} required /></label>
            <label>Period end<input type="date" value={payrollForm.period_end} min={payrollForm.period_start} onChange={(e) => setPayrollForm({ ...payrollForm, period_end: e.target.value })} required /></label>
            <button className="btn btn-primary" type="submit" disabled={saving}>Calculate payroll</button>
          </form>
        </section>
      )}

      {tab === "payroll" && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Payroll runs</h3><p className="muted">{payrollRuns.length} run{payrollRuns.length === 1 ? "" : "s"}</p></div></div>
            {payrollRuns.length === 0 ? <div className="empty-state"><strong>No payroll runs</strong><p>Create a run after recording attendance and production.</p></div> : (
              <div className="table-wrap"><table><thead><tr><th>Period</th><th>Status</th><th className="num">Total</th><th /></tr></thead>
                <tbody>{payrollRuns.map((run) => <tr key={run.id}><td>{formatDate(run.period_start)} → {formatDate(run.period_end)}</td><td><span className={`badge ${statusTone(run.status)}`}>{humanize(run.status)}</span></td><td className="num">{formatMoney(run.total_amount)}</td><td className="row-actions"><button className="link" onClick={() => void openPayroll(run.id)}>View</button></td></tr>)}</tbody>
              </table></div>
            )}
          </section>
          {selectedPayroll && (
            <section className="card">
              <div className="card-head"><div><h3>{formatDate(selectedPayroll.period_start)} → {formatDate(selectedPayroll.period_end)}</h3><p className="muted">{humanize(selectedPayroll.status)} · total {formatMoney(selectedPayroll.total_amount)}</p></div><div className="row-actions">
                {canEdit && selectedPayroll.status === "draft" && <button className="btn btn-primary btn-sm" onClick={() => void payrollAction(selectedPayroll, "approve")}>Approve</button>}
                {canEdit && selectedPayroll.status === "approved" && <button className="btn btn-primary btn-sm" onClick={() => void payrollAction(selectedPayroll, "post")}>Post</button>}
                <a className="btn btn-ghost btn-sm" href={`/api/v1/payroll/runs/${selectedPayroll.id}/export`} onClick={(e) => { e.preventDefault(); downloadPayroll(selectedPayroll.id); }}>Export statutory CSV</a>
                <button className="btn btn-ghost btn-sm" onClick={() => setSelectedPayroll(null)}>Close</button>
              </div></div>
              <div className="table-wrap"><table><thead><tr><th>Worker</th><th>Wage type</th><th className="num">Rate</th><th className="num">Days</th><th className="num">Hours</th><th className="num">Overtime</th><th className="num">Base</th><th className="num">Bonus</th><th className="num">Deductions</th><th className="num">Net</th><th /></tr></thead>
                <tbody>{(selectedPayroll.lines ?? []).map((line) => <tr key={line.id}><td><strong>{line.worker_name}</strong></td><td>{humanize(line.wage_type)}</td><td className="num">{Number(line.rate).toLocaleString("en-IN")}</td><td className="num">{Number(line.paid_days)}</td><td className="num">{Number(line.hours)}</td><td className="num">{Number(line.overtime_hours)}</td><td className="num">{formatMoney(line.base_amount)}</td><td className="num">{formatMoney(line.bonus)}</td><td className="num">{formatMoney(line.deductions)}</td><td className="num">{formatMoney(line.amount)}</td><td><a className="link small" href={`/api/v1/payroll/lines/${line.id}/payslip`}>Payslip</a></td></tr>)}</tbody>
              </table></div>
              {selectedPayroll.status === "draft" && canEdit && (
                <div className="subsection">
                  <h4>Payroll adjustments</h4>
                  {payrollAdjustments.length > 0 && (
                    <ul className="compact-list">{payrollAdjustments.map((adjustment) => (
                      <li key={adjustment.id}>
                        <div><strong>{adjustment.worker_name}</strong><span className="muted small"> · {adjustment.type.replace(/_/g, " ")} · {formatMoney(adjustment.amount)}</span>{adjustment.notes && <div className="muted small">{adjustment.notes}</div>}</div>
                        <button className="link small" onClick={() => void removeAdjustment(adjustment.id)}>Remove</button>
                      </li>
                    ))}</ul>
                  )}
                  <form className="inline-form" onSubmit={addAdjustment}>
                    <label>Worker<select value={adjustForm.worker_id} onChange={async (e) => { setAdjustForm({ ...adjustForm, worker_id: e.target.value, advance_id: "" }); await loadWorkerAdvances(e.target.value); }} required>
                      <option value="">Select worker</option>
                      {(selectedPayroll.lines ?? []).map((line) => <option key={line.worker_id} value={line.worker_id}>{line.worker_name}</option>)}
                    </select></label>
                    <label>Type<select value={adjustForm.type} onChange={(e) => setAdjustForm({ ...adjustForm, type: e.target.value })}>
                      <option value="bonus">Bonus</option><option value="deduction">Deduction</option><option value="arrears">Arrears</option><option value="advance_recovery">Advance recovery</option><option value="loan_repayment">Loan repayment</option>
                    </select></label>
                    {(adjustForm.type === "advance_recovery" || adjustForm.type === "loan_repayment") && (
                      <label>Advance<select value={adjustForm.advance_id} onChange={(e) => setAdjustForm({ ...adjustForm, advance_id: e.target.value })} required>
                        <option value="">Select</option>
                        {workerAdvances.filter((advance) => advance.status === "open").map((advance) => <option key={advance.id} value={advance.id}>{advance.kind} · balance {formatMoney(advance.balance)}</option>)}
                      </select></label>
                    )}
                    <label>Amount<input inputMode="decimal" value={adjustForm.amount} onChange={(e) => setAdjustForm({ ...adjustForm, amount: e.target.value })} required /></label>
                    <label className="grow">Notes<input value={adjustForm.notes} onChange={(e) => setAdjustForm({ ...adjustForm, notes: e.target.value })} /></label>
                    <button className="btn btn-ghost btn-sm" type="submit">Add</button>
                  </form>
                </div>
              )}
            </section>
          )}
        </>
      )}
    </div>
  );
}
