import { FormEvent, useEffect, useState } from "react";
import { ApiError, Machine, MaintenanceDue, MaintenanceSchedule, Me, peopleApi } from "./api";
import { MachineTelemetry } from "./MachineTelemetry";
import { addDaysISO, formatDate, humanize, statusTone, todayISO } from "./format";

type Props = { me: Me };

export function Machines({ me }: Props) {
  const [tab, setTab] = useState<"machines" | "telemetry" | "maintenance">("machines");
  const [machines, setMachines] = useState<Machine[]>([]);
  const [schedules, setSchedules] = useState<MaintenanceSchedule[]>([]);
  const [due, setDue] = useState<MaintenanceDue[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [showForm, setShowForm] = useState(false);

  const [machineForm, setMachineForm] = useState({ name: "", machine_type: "", manufacturer: "", model: "", serial_number: "" });
  const [downtimeForm, setDowntimeForm] = useState({ machine_id: "", category: "breakdown", reason: "" });
  const [scheduleForm, setScheduleForm] = useState({ machine_id: "", frequency_days: "30", next_due: addDaysISO(30), checklist: "" });
  const [recordForm, setRecordForm] = useState({ machine_id: "", maintenance_date: todayISO(), technician: "", work_performed: "", cost: "0", next_due: addDaysISO(30) });

  const canView = me.permissions.includes("machines.view");
  const canCreate = me.permissions.includes("machines.create");
  const canEdit = me.permissions.includes("machines.edit");

  useEffect(() => { void load(); }, []);

  async function load() {
    setLoading(true); setError(null);
    try {
      const [machineRes, scheduleRes, dueRes] = await Promise.all([
        canView ? peopleApi.machines() : Promise.resolve(null),
        canView ? peopleApi.maintenanceSchedules() : Promise.resolve(null),
        canView ? peopleApi.maintenanceDue() : Promise.resolve(null),
      ]);
      setMachines(machineRes?.data ?? []);
      setSchedules(scheduleRes?.data ?? []);
      setDue(dueRes?.data ?? []);
      if (!downtimeForm.machine_id && machineRes?.data?.length) {
        setDowntimeForm((p) => ({ ...p, machine_id: machineRes.data[0].id }));
        setScheduleForm((p) => ({ ...p, machine_id: machineRes.data[0].id }));
        setRecordForm((p) => ({ ...p, machine_id: machineRes.data[0].id }));
      }
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load machines."); }
    finally { setLoading(false); }
  }

  async function createMachine(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try { await peopleApi.createMachine({ ...machineForm }); setNotice("Machine registered."); setShowForm(false); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create machine."); }
    finally { setSaving(false); }
  }

  async function reportDowntime(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try { await peopleApi.downtime(downtimeForm.machine_id, { category: downtimeForm.category, reason: downtimeForm.reason }); setNotice("Downtime recorded. Machine marked as breakdown."); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record downtime."); }
    finally { setSaving(false); }
  }

  async function createSchedule(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try { await peopleApi.createMaintenanceSchedule({ ...scheduleForm, frequency_days: Number(scheduleForm.frequency_days) || 30 }); setNotice("Maintenance schedule added."); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create schedule."); }
    finally { setSaving(false); }
  }

  async function completeMaintenance(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try { await peopleApi.createMaintenanceRecord({ ...recordForm, cost: recordForm.cost || "0" }); setNotice("Maintenance recorded; machine set available."); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record maintenance."); }
    finally { setSaving(false); }
  }

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="segmented">
          <button className={tab === "machines" ? "active" : ""} onClick={() => setTab("machines")}>Machines</button>
          <button className={tab === "telemetry" ? "active" : ""} onClick={() => setTab("telemetry")}>Telemetry</button>
          <button className={tab === "maintenance" ? "active" : ""} onClick={() => setTab("maintenance")}>Maintenance</button>
        </div>
        {tab === "machines" && canCreate && <button className="btn btn-primary" onClick={() => setShowForm((v) => !v)}>{showForm ? "Close" : "New machine"}</button>}
      </section>

      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {due.length > 0 && <div className="alert alert-warning"><strong>Maintenance due:</strong> {due.map((d) => `${d.machine_name} (${formatDate(d.next_due)}${d.overdue ? " · overdue" : ""})`).join(", ")}</div>}

      {tab === "machines" && showForm && (
        <section className="card">
          <div className="card-head"><div><h3>New machine</h3><p className="muted">Machine code is generated automatically.</p></div></div>
          <form className="stack" onSubmit={createMachine}>
            <div className="form-grid">
              <label>Name *<input value={machineForm.name} onChange={(e) => setMachineForm({ ...machineForm, name: e.target.value })} required /></label>
              <label>Type<input value={machineForm.machine_type} onChange={(e) => setMachineForm({ ...machineForm, machine_type: e.target.value })} placeholder="knitting, stitching…" /></label>
              <label>Manufacturer<input value={machineForm.manufacturer} onChange={(e) => setMachineForm({ ...machineForm, manufacturer: e.target.value })} /></label>
              <label>Model<input value={machineForm.model} onChange={(e) => setMachineForm({ ...machineForm, model: e.target.value })} /></label>
              <label>Serial number<input value={machineForm.serial_number} onChange={(e) => setMachineForm({ ...machineForm, serial_number: e.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Save machine</button></div>
          </form>
        </section>
      )}

      {tab === "telemetry" && <MachineTelemetry me={me} />}

      {tab === "machines" && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Machine register</h3><p className="muted">{machines.length} machine{machines.length === 1 ? "" : "s"}</p></div></div>
            {loading ? <p className="muted">Loading machines…</p> : machines.length === 0 ? <div className="empty-state"><strong>No machines yet</strong><p>Register knitting, stitching, winding and finishing equipment.</p></div> : (
              <div className="table-wrap"><table><thead><tr><th>Code</th><th>Machine</th><th>Type</th><th>Manufacturer</th><th>Status</th></tr></thead>
                <tbody>{machines.map((m) => <tr key={m.id}><td className="mono">{m.machine_code}</td><td><strong>{m.name}</strong></td><td>{m.machine_type ?? "—"}</td><td>{m.manufacturer ?? "—"}</td><td><span className={`badge ${statusTone(m.status)}`}>{humanize(m.status)}</span></td></tr>)}</tbody>
              </table></div>
            )}
          </section>
          {canEdit && machines.length > 0 && (
            <section className="card">
              <div className="card-head"><div><h3>Record downtime</h3><p className="muted">Records a breakdown event and marks the machine as unavailable.</p></div></div>
              <form className="inline-form" onSubmit={reportDowntime}>
                <label>Machine<select value={downtimeForm.machine_id} onChange={(e) => setDowntimeForm({ ...downtimeForm, machine_id: e.target.value })}>{machines.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}</select></label>
                <label>Category<input value={downtimeForm.category} onChange={(e) => setDowntimeForm({ ...downtimeForm, category: e.target.value })} /></label>
                <label className="grow">Reason<input value={downtimeForm.reason} onChange={(e) => setDowntimeForm({ ...downtimeForm, reason: e.target.value })} /></label>
                <button className="btn btn-primary" type="submit" disabled={saving}>Record downtime</button>
              </form>
            </section>
          )}
        </>
      )}

      {tab === "maintenance" && canEdit && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Preventive schedule</h3><p className="muted">Set a frequency and next due date for each machine.</p></div></div>
            <form className="inline-form" onSubmit={createSchedule}>
              <label>Machine<select value={scheduleForm.machine_id} onChange={(e) => setScheduleForm({ ...scheduleForm, machine_id: e.target.value })}>{machines.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}</select></label>
              <label>Frequency (days)<input type="number" value={scheduleForm.frequency_days} onChange={(e) => setScheduleForm({ ...scheduleForm, frequency_days: e.target.value })} /></label>
              <label>Next due<input type="date" value={scheduleForm.next_due} onChange={(e) => setScheduleForm({ ...scheduleForm, next_due: e.target.value })} /></label>
              <label className="grow">Checklist<input value={scheduleForm.checklist} onChange={(e) => setScheduleForm({ ...scheduleForm, checklist: e.target.value })} /></label>
              <button className="btn btn-primary" type="submit" disabled={saving}>Add schedule</button>
            </form>
          </section>
          <section className="card">
            <div className="card-head"><div><h3>Record completed maintenance</h3><p className="muted">Marks the machine available and advances the next due date.</p></div></div>
            <form className="stack" onSubmit={completeMaintenance}>
              <div className="form-grid">
                <label>Machine<select value={recordForm.machine_id} onChange={(e) => setRecordForm({ ...recordForm, machine_id: e.target.value })}>{machines.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}</select></label>
                <label>Date<input type="date" value={recordForm.maintenance_date} onChange={(e) => setRecordForm({ ...recordForm, maintenance_date: e.target.value })} /></label>
                <label>Technician<input value={recordForm.technician} onChange={(e) => setRecordForm({ ...recordForm, technician: e.target.value })} /></label>
                <label>Cost<input value={recordForm.cost} onChange={(e) => setRecordForm({ ...recordForm, cost: e.target.value })} /></label>
                <label>Next due<input type="date" value={recordForm.next_due} onChange={(e) => setRecordForm({ ...recordForm, next_due: e.target.value })} /></label>
                <label className="span-2">Work performed *<input value={recordForm.work_performed} onChange={(e) => setRecordForm({ ...recordForm, work_performed: e.target.value })} required /></label>
              </div>
              <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Record maintenance</button></div>
            </form>
          </section>
        </>
      )}

      {tab === "maintenance" && (
        <section className="card">
          <div className="card-head"><div><h3>Schedules</h3><p className="muted">{schedules.length} schedule{schedules.length === 1 ? "" : "s"}</p></div></div>
          {schedules.length === 0 ? <p className="muted">No maintenance schedules yet.</p> : (
            <div className="table-wrap"><table><thead><tr><th>Machine</th><th className="num">Frequency</th><th>Next due</th><th>Checklist</th><th>Status</th></tr></thead>
              <tbody>{schedules.map((s) => <tr key={s.id}><td><strong>{s.machine_name}</strong></td><td className="num">{s.frequency_days} days</td><td>{formatDate(s.next_due)}</td><td>{s.checklist ?? "—"}</td><td><span className={`badge ${statusTone(s.active ? "active" : "inactive")}`}>{s.active ? "Active" : "Inactive"}</span></td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}
    </div>
  );
}
