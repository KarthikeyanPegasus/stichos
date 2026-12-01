import { FormEvent, useEffect, useState } from "react";
import { ApiError, configApi, Holiday, LeaveType, Me, peopleApi, Worker, WorkerLeave, WorkingDay } from "./api";
import { addDaysISO, formatDate, humanize, statusTone, todayISO } from "./format";

type Props = { me: Me };

const dayNames = ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"];

export function WorkforceSettings({ me }: Props) {
  const canManage = me.permissions.includes("settings.manage") || me.permissions.includes("workforce.manage");
  const [hours, setHours] = useState<WorkingDay[]>([]);
  const [holidays, setHolidays] = useState<Holiday[]>([]);
  const [leaveTypes, setLeaveTypes] = useState<LeaveType[]>([]);
  const [leaves, setLeaves] = useState<WorkerLeave[]>([]);
  const [workers, setWorkers] = useState<Worker[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const [holidayForm, setHolidayForm] = useState({ name: "", date: todayISO(), end_date: "", is_paid: true, notes: "" });
  const [leaveTypeForm, setLeaveTypeForm] = useState({ code: "", name: "", is_paid: false, annual_quota: "12" });
  const [leaveForm, setLeaveForm] = useState({ worker_id: "", leave_type_id: "", start_date: todayISO(), end_date: addDaysISO(1), reason: "" });

  useEffect(() => { void load(); }, []);

  async function load() {
    setLoading(true); setError(null);
    try {
      const [hoursRes, holidayRes, typeRes, leaveRes, workerRes] = await Promise.all([
        configApi.workingHours().catch(() => null),
        configApi.holidays().catch(() => null),
        configApi.leaveTypes().catch(() => null),
        configApi.workerLeaves().catch(() => null),
        peopleApi.workers().catch(() => null),
      ]);
      setHours(hoursRes?.data ?? []);
      setHolidays(holidayRes?.data ?? []);
      setLeaveTypes(typeRes?.data ?? []);
      setLeaves(leaveRes?.data ?? []);
      setWorkers(workerRes?.data ?? []);
      if (leaveRes?.data?.length) {
        setLeaveForm((current) => ({
          ...current,
          worker_id: current.worker_id || workerRes?.data?.[0]?.id || "",
          leave_type_id: current.leave_type_id || typeRes?.data?.[0]?.id || "",
        }));
      } else {
        setLeaveForm((current) => ({
          ...current,
          worker_id: current.worker_id || workerRes?.data?.[0]?.id || "",
          leave_type_id: current.leave_type_id || typeRes?.data?.[0]?.id || "",
        }));
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load workforce settings.");
    } finally {
      setLoading(false);
    }
  }

  function updateHour(index: number, patch: Partial<WorkingDay>) {
    setHours((current) => current.map((day, i) => i === index ? { ...day, ...patch } : day));
  }

  async function saveHours(event: FormEvent) {
    event.preventDefault(); setError(null);
    try {
      await configApi.saveWorkingHours(hours);
      setNotice("Working hours saved.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save working hours.");
    }
  }

  async function addHoliday(event: FormEvent) {
    event.preventDefault(); setError(null);
    try {
      await configApi.createHoliday({ ...holidayForm, end_date: holidayForm.end_date || undefined });
      setHolidays((await configApi.holidays()).data);
      setHolidayForm({ name: "", date: todayISO(), end_date: "", is_paid: true, notes: "" });
      setNotice("Holiday added.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the holiday.");
    }
  }

  async function removeHoliday(holiday: Holiday) {
    if (!window.confirm(`Delete holiday ${holiday.name}?`)) return;
    try {
      await configApi.deleteHoliday(holiday.id);
      setHolidays((await configApi.holidays()).data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete the holiday."); }
  }

  async function addLeaveType(event: FormEvent) {
    event.preventDefault(); setError(null);
    try {
      await configApi.createLeaveType({ ...leaveTypeForm, annual_quota: leaveTypeForm.annual_quota || "0" });
      setLeaveTypes((await configApi.leaveTypes()).data);
      setLeaveTypeForm({ code: "", name: "", is_paid: false, annual_quota: "12" });
      setNotice("Leave type added.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the leave type.");
    }
  }

  async function removeLeaveType(type: LeaveType) {
    if (!window.confirm(`Delete leave type ${type.name}?`)) return;
    try {
      await configApi.deleteLeaveType(type.id);
      setLeaveTypes((await configApi.leaveTypes()).data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete the leave type."); }
  }

  async function addLeave(event: FormEvent) {
    event.preventDefault(); setError(null);
    try {
      await configApi.createWorkerLeave({ ...leaveForm });
      setLeaves((await configApi.workerLeaves()).data);
      setLeaveForm((current) => ({ ...current, start_date: todayISO(), end_date: addDaysISO(1), reason: "" }));
      setNotice("Leave recorded as pending.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record the leave.");
    }
  }

  async function setLeaveStatus(leave: WorkerLeave, status: string) {
    try {
      await configApi.updateWorkerLeave(leave.id, { status });
      setLeaves((await configApi.workerLeaves()).data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not update the leave."); }
  }

  async function removeLeave(leave: WorkerLeave) {
    if (!window.confirm("Delete this leave record?")) return;
    try {
      await configApi.deleteWorkerLeave(leave.id);
      setLeaves((await configApi.workerLeaves()).data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete the leave."); }
  }

  if (loading) return <p className="muted">Loading workforce settings…</p>;

  return (
    <div className="settings-stack">
      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      <section className="card">
        <div className="card-head"><div><h3>Working hours</h3><p className="muted">Standard working days and hours per week.</p></div></div>
        <form className="stack" onSubmit={saveHours}>
          <div className="working-hours">
            {hours.map((day, index) => (
              <div className="working-day" key={day.day_of_week}>
                <label className="checkbox"><input type="checkbox" checked={day.is_working_day} onChange={(e) => updateHour(index, { is_working_day: e.target.checked })} disabled={!canManage} /> <strong>{dayNames[day.day_of_week - 1]}</strong></label>
                <input type="time" value={day.start_time} onChange={(e) => updateHour(index, { start_time: e.target.value })} disabled={!canManage || !day.is_working_day} aria-label={`${dayNames[day.day_of_week - 1]} start`} />
                <span className="muted">to</span>
                <input type="time" value={day.end_time} onChange={(e) => updateHour(index, { end_time: e.target.value })} disabled={!canManage || !day.is_working_day} aria-label={`${dayNames[day.day_of_week - 1]} end`} />
              </div>
            ))}
          </div>
          {canManage && <div className="form-actions"><button className="btn btn-primary" type="submit">Save working hours</button></div>}
        </form>
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Holidays</h3><p className="muted">Company holidays, optional date ranges and paid status.</p></div><span className="badge badge-info">{holidays.length}</span></div>
        {holidays.length > 0 && (
          <div className="table-wrap"><table><thead><tr><th>Holiday</th><th>Date</th><th>Paid</th><th /></tr></thead>
            <tbody>{holidays.map((holiday) => (
              <tr key={holiday.id}><td><strong>{holiday.name}</strong>{holiday.notes && <div className="muted small">{holiday.notes}</div>}</td><td>{formatDate(holiday.date)}{holiday.end_date ? ` → ${formatDate(holiday.end_date)}` : ""}</td><td><span className={`badge ${holiday.is_paid ? "badge-success" : "badge-neutral"}`}>{holiday.is_paid ? "Paid" : "Unpaid"}</span></td><td className="row-actions">{canManage && <button className="link" onClick={() => void removeHoliday(holiday)}>Delete</button>}</td></tr>
            ))}</tbody>
          </table></div>
        )}
        {canManage && (
          <form className="inline-form" onSubmit={addHoliday}>
            <label className="grow">Name<input value={holidayForm.name} onChange={(e) => setHolidayForm({ ...holidayForm, name: e.target.value })} required /></label>
            <label>Date<input type="date" value={holidayForm.date} onChange={(e) => setHolidayForm({ ...holidayForm, date: e.target.value })} required /></label>
            <label>End date<input type="date" value={holidayForm.end_date} min={holidayForm.date} onChange={(e) => setHolidayForm({ ...holidayForm, end_date: e.target.value })} /></label>
            <label className="checkbox"><input type="checkbox" checked={holidayForm.is_paid} onChange={(e) => setHolidayForm({ ...holidayForm, is_paid: e.target.checked })} /> Paid</label>
            <button className="btn btn-primary" type="submit">Add holiday</button>
          </form>
        )}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Leave types</h3><p className="muted">Casual, paid and other leave categories with annual quotas.</p></div></div>
        <ul className="compact-list">
          {leaveTypes.map((type) => (
            <li key={type.id}>
              <div><strong>{type.name}</strong><span className="muted small"> · {type.is_paid ? "Paid" : "Unpaid"} · {Number(type.annual_quota)} days/year</span></div>
              {canManage && <button className="link" onClick={() => void removeLeaveType(type)}>Delete</button>}
            </li>
          ))}
        </ul>
        {canManage && (
          <form className="inline-form" onSubmit={addLeaveType}>
            <label>Code<input value={leaveTypeForm.code} onChange={(e) => setLeaveTypeForm({ ...leaveTypeForm, code: e.target.value })} placeholder="casual" required /></label>
            <label className="grow">Name<input value={leaveTypeForm.name} onChange={(e) => setLeaveTypeForm({ ...leaveTypeForm, name: e.target.value })} required /></label>
            <label>Quota (days)<input inputMode="decimal" value={leaveTypeForm.annual_quota} onChange={(e) => setLeaveTypeForm({ ...leaveTypeForm, annual_quota: e.target.value })} /></label>
            <label className="checkbox"><input type="checkbox" checked={leaveTypeForm.is_paid} onChange={(e) => setLeaveTypeForm({ ...leaveTypeForm, is_paid: e.target.checked })} /> Paid</label>
            <button className="btn btn-primary" type="submit">Add leave type</button>
          </form>
        )}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Leave records</h3><p className="muted">Assign leave to workers and approve or reject requests.</p></div><span className="badge badge-info">{leaves.length}</span></div>
        {leaves.length > 0 && (
          <div className="table-wrap"><table><thead><tr><th>Worker</th><th>Type</th><th>Dates</th><th className="num">Days</th><th>Status</th><th /></tr></thead>
            <tbody>{leaves.map((leave) => (
              <tr key={leave.id}>
                <td><strong>{leave.worker_name}</strong></td>
                <td>{leave.leave_type_name}<span className="muted small"> · {leave.is_paid ? "Paid" : "Unpaid"}</span></td>
                <td>{formatDate(leave.start_date)} → {formatDate(leave.end_date)}</td>
                <td className="num">{Number(leave.days)}</td>
                <td><span className={`badge ${statusTone(leave.status)}`}>{humanize(leave.status)}</span></td>
                <td className="row-actions">
                  {canManage && leave.status === "pending" && <><button className="link" onClick={() => void setLeaveStatus(leave, "approved")}>Approve</button><button className="link" onClick={() => void setLeaveStatus(leave, "rejected")}>Reject</button></>}
                  {canManage && <button className="link" onClick={() => void removeLeave(leave)}>Delete</button>}
                </td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
        {canManage && workers.length > 0 && leaveTypes.length > 0 && (
          <form className="inline-form" onSubmit={addLeave}>
            <label>Worker<select value={leaveForm.worker_id} onChange={(e) => setLeaveForm({ ...leaveForm, worker_id: e.target.value })} required><option value="">Select</option>{workers.map((worker) => <option key={worker.id} value={worker.id}>{worker.worker_code} · {worker.name}</option>)}</select></label>
            <label>Leave type<select value={leaveForm.leave_type_id} onChange={(e) => setLeaveForm({ ...leaveForm, leave_type_id: e.target.value })} required><option value="">Select</option>{leaveTypes.map((type) => <option key={type.id} value={type.id}>{type.name}</option>)}</select></label>
            <label>From<input type="date" value={leaveForm.start_date} onChange={(e) => setLeaveForm({ ...leaveForm, start_date: e.target.value })} required /></label>
            <label>To<input type="date" value={leaveForm.end_date} min={leaveForm.start_date} onChange={(e) => setLeaveForm({ ...leaveForm, end_date: e.target.value })} required /></label>
            <label className="grow">Reason<input value={leaveForm.reason} onChange={(e) => setLeaveForm({ ...leaveForm, reason: e.target.value })} /></label>
            <button className="btn btn-primary" type="submit">Record leave</button>
          </form>
        )}
        {workers.length === 0 && <p className="muted small">Add workers first to record leave.</p>}
      </section>
    </div>
  );
}
