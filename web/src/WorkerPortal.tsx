import { FormEvent, useEffect, useState } from "react";
import { ApiError, WorkerAttendanceRow, WorkerJob, WorkerPayslip, WorkerSession, WorkerWork, workerApi } from "./api";
import { sewioMark } from "./assets";
import { formatDate, todayISO } from "./format";

const QUEUE_KEY = "sewio.worker.queue";

function readQueue(): Record<string, unknown>[] {
  try {
    const raw = localStorage.getItem(QUEUE_KEY);
    const parsed = raw ? JSON.parse(raw) : [];
    return Array.isArray(parsed) ? parsed : [];
  } catch { return []; }
}

function writeQueue(items: Record<string, unknown>[]) {
  try { localStorage.setItem(QUEUE_KEY, JSON.stringify(items)); } catch { /* storage unavailable */ }
}

export function WorkerPortal() {
  const [session, setSession] = useState<WorkerSession | null>(null);
  const [work, setWork] = useState<WorkerWork | null>(null);
  const [attendance, setAttendance] = useState<WorkerAttendanceRow[]>([]);
  const [payslips, setPayslips] = useState<WorkerPayslip[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [queued, setQueued] = useState(0);
  const [syncing, setSyncing] = useState(false);
  const [selected, setSelected] = useState<WorkerJob | null>(null);
  const [login, setLogin] = useState({ tenant_slug: "", worker_code: "", pin: "" });
  const [entry, setEntry] = useState({
    production_date: todayISO(), input_quantity: "", good_quantity: "", reject_quantity: "",
    rework_quantity: "", hours_worked: "", unit: "pcs", notes: "",
  });

  useEffect(() => {
    setQueued(readQueue().length);
    const onOnline = () => { void flushQueue(); };
    window.addEventListener("online", onOnline);
    return () => window.removeEventListener("online", onOnline);
  }, []);

  useEffect(() => {
    workerApi.me()
      .then((result) => { setSession(result.data); return loadWork(); })
      .catch(() => setSession(null))
      .finally(() => setLoading(false));
  }, []);

  async function loadWork() {
    try {
      const [result, attendanceRes, payslipRes] = await Promise.all([
        workerApi.work(),
        workerApi.attendance(todayISO().slice(0, 8) + "01", todayISO()).catch(() => null),
        workerApi.payslips().catch(() => null),
      ]);
      setWork(result.data);
      setAttendance(attendanceRes?.data ?? []);
      setPayslips(payslipRes?.data ?? []);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) setSession(null);
      else setError(err instanceof ApiError ? err.message : "Could not load your work.");
    }
  }

  async function submitLogin(event: FormEvent) {
    event.preventDefault();
    setBusy(true); setError(null);
    try {
      const result = await workerApi.login(login.tenant_slug.trim(), login.worker_code.trim(), login.pin);
      setSession({ worker_id: result.data.worker_id, name: result.data.name, tenant: "", tenant_slug: result.data.tenant_slug });
      setLogin({ ...login, pin: "" });
      await loadWork();
      const me = await workerApi.me();
      setSession(me.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not sign in.");
    } finally { setBusy(false); }
  }

  function enqueue(entry: Record<string, unknown>) {
    const queue = readQueue();
    queue.push(entry);
    writeQueue(queue);
    setQueued(queue.length);
    setNotice("Saved offline on this device. It will sync when the connection returns.");
    setSelected(null);
  }

  async function flushQueue() {
    const queue = readQueue();
    if (queue.length === 0 || syncing || !navigator.onLine) return;
    setSyncing(true);
    setError(null);
    let remaining = [...queue];
    let synced = 0;
    for (const item of queue) {
      try {
        await workerApi.createEntry(item);
        remaining = remaining.slice(1);
        synced += 1;
        writeQueue(remaining);
        setQueued(remaining.length);
      } catch (err) {
        if (err instanceof ApiError && err.status >= 400 && err.status < 500) {
          // A rejected row will never succeed; drop it and surface the reason.
          remaining = remaining.slice(1);
          writeQueue(remaining);
          setQueued(remaining.length);
          setError(`Dropped an offline row: ${err.details?.[0]?.message ?? err.message}`);
          continue;
        }
        break;
      }
    }
    if (synced > 0) {
      setNotice(`${synced} offline row${synced === 1 ? "" : "s"} synced.`);
      await loadWork();
    }
    setSyncing(false);
  }

  async function signOut() {
    await workerApi.logout().catch(() => undefined);
    setSession(null); setWork(null); setSelected(null);
  }

  function openJob(job: WorkerJob) {
    setSelected(job);
    setError(null); setNotice(null);
    setEntry({ production_date: todayISO(), input_quantity: "", good_quantity: "", reject_quantity: "", rework_quantity: "", hours_worked: "", unit: "pcs", notes: "" });
  }

  async function submitEntry(event: FormEvent) {
    event.preventDefault();
    if (!selected) return;
    setBusy(true); setError(null); setNotice(null);
    try {
      const payload = {
        work_order_id: selected.work_order_id,
        work_order_stage_id: selected.stage_id,
        production_date: entry.production_date,
        input_quantity: entry.input_quantity,
        good_quantity: entry.good_quantity,
        reject_quantity: entry.reject_quantity,
        rework_quantity: entry.rework_quantity,
        hours_worked: entry.hours_worked,
        unit: entry.unit,
        notes: entry.notes,
      };
      if (!navigator.onLine) { enqueue(payload); return; }
      try {
        await workerApi.createEntry(payload);
      } catch (err) {
        if (err instanceof TypeError) { enqueue(payload); return; }
        throw err;
      }
      setNotice(`Production recorded for ${selected.order_number}.`);
      setSelected(null);
      await loadWork();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record production.");
    } finally { setBusy(false); }
  }

  if (loading) {
    return <div className="worker-shell worker-centered"><img src={sewioMark} alt="" /><p>Opening the floor portal…</p></div>;
  }

  if (!session) {
    return (
      <div className="worker-shell worker-centered">
        <form className="worker-login card" onSubmit={submitLogin}>
          <img src={sewioMark} alt="" className="worker-logo" />
          <span className="eyebrow">Sewio floor portal</span>
          <h1>Worker sign in</h1>
          <p className="muted">Use the company code and the PIN your supervisor set for you.</p>
          {error && <div className="alert alert-error">{error}</div>}
          <label>Company code<input value={login.tenant_slug} onChange={(event) => setLogin({ ...login, tenant_slug: event.target.value })} placeholder="your-company" required /></label>
          <label>Worker code<input value={login.worker_code} onChange={(event) => setLogin({ ...login, worker_code: event.target.value.toUpperCase() })} placeholder="WKR-0001" required /></label>
          <label>PIN<input type="password" inputMode="numeric" value={login.pin} onChange={(event) => setLogin({ ...login, pin: event.target.value })} required /></label>
          <button className="btn btn-primary" type="submit" disabled={busy}>{busy ? "Signing in…" : "Sign in"}</button>
        </form>
      </div>
    );
  }

  return (
    <div className="worker-shell">
      <header className="worker-header">
        <div className="worker-brand">
          <img src={sewioMark} alt="" />
          <div><strong>{session.tenant || "Floor portal"}</strong><small>{session.name} · worker</small></div>
        </div>
        <div className="worker-header-actions">
          {queued > 0 && <span className="badge badge-warning">{queued} queued</span>}
          {queued > 0 && <button type="button" className="btn btn-ghost btn-sm" onClick={() => void flushQueue()} disabled={syncing}>{syncing ? "Syncing…" : "Sync now"}</button>}
          <button type="button" className="btn btn-ghost btn-sm" onClick={() => void signOut()}>Sign out</button>
        </div>
      </header>

      <main className="worker-main">
        {error && <div className="alert alert-error">{error}</div>}
        {notice && <div className="alert alert-success">{notice}</div>}

        <section className="worker-hero">
          <div><span className="eyebrow">Today</span><h1>{session.name}</h1><p>{work?.jobs.filter((job) => job.assigned).length ?? 0} assigned stages · {work?.jobs.length ?? 0} open stages</p></div>
        </section>

        <div className="worker-grid">
          <section className="worker-card">
            <div className="card-head"><div><h2>Your work</h2><p className="muted">Stages assigned to you, plus unassigned open stages.</p></div></div>
            {!work || work.jobs.length === 0 ? (
              <div className="empty-state"><strong>No open stages</strong><p>Ask your supervisor to release a work order.</p></div>
            ) : (
              <ul className="worker-job-list">
                {work.jobs.map((job) => (
                  <li key={job.stage_id}>
                    <button type="button" className={`worker-job${job.assigned ? " assigned" : ""}`} onClick={() => openJob(job)}>
                      <div>
                        <strong>{job.order_number} · {job.stage_name}</strong>
                        <small>{job.description} · stage {job.sequence} · {job.order_status.replace(/_/g, " ")}</small>
                      </div>
                      <span className={`badge ${job.assigned ? "badge-success" : "badge-info"}`}>{job.assigned ? "Assigned" : "Open"}</span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </section>

          <section className="worker-card">
            <div className="card-head"><div><h2>Recent entries</h2><p className="muted">Your last recorded shifts.</p></div></div>
            {!work || work.recent.length === 0 ? (
              <p className="muted">No entries yet.</p>
            ) : (
              <ul className="worker-recent">
                {work.recent.map((item) => (
                  <li key={item.id}>
                    <div><strong>{item.order_number} · {item.stage_name || "Production"}</strong><small>{formatDate(item.production_date)} · {item.entry_number}</small></div>
                    <span>Good {Number(item.good_quantity).toLocaleString("en-IN")} · Reject {Number(item.reject_quantity).toLocaleString("en-IN")}</span>
                  </li>
                ))}
              </ul>
            )}
          </section>

          <section className="worker-card">
            <div className="card-head"><div><h2>My attendance</h2><p className="muted">This month's recorded days and hours.</p></div></div>
            {attendance.length === 0 ? <p className="muted">No attendance this month.</p> : (
              <ul className="worker-recent">{attendance.map((row) => (
                <li key={row.attendance_date}><div><strong>{formatDate(row.attendance_date)}</strong><small>{row.status.replace(/_/g, " ")}</small></div>
                  <span>{Number(row.hours).toLocaleString("en-IN")} h{Number(row.overtime_hours) > 0 ? ` · OT ${row.overtime_hours} h` : ""}</span></li>
              ))}</ul>
            )}
          </section>

          <section className="worker-card">
            <div className="card-head"><div><h2>My payslips</h2><p className="muted">Your recent payroll lines.</p></div></div>
            {payslips.length === 0 ? <p className="muted">No payslips yet.</p> : (
              <ul className="worker-recent">{payslips.map((slip) => (
                <li key={slip.id}><div><strong>{formatDate(slip.period_start)} → {formatDate(slip.period_end)}</strong><small>{slip.status} · {slip.paid_days} days</small></div>
                  <span>₹{Number(slip.amount).toLocaleString("en-IN")}</span></li>
              ))}</ul>
            )}
          </section>
        </div>
      </main>

      {selected && (
        <div className="worker-modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) setSelected(null); }}>
          <form className="worker-modal card" onSubmit={submitEntry}>
            <div className="card-head"><div><span className="eyebrow">{selected.order_number}</span><h2>{selected.stage_name}</h2><p className="muted">{selected.description}</p></div><button type="button" className="icon-btn" onClick={() => setSelected(null)} aria-label="Close">×</button></div>
            <div className="form-grid">
              <label>Date<input type="date" value={entry.production_date} onChange={(event) => setEntry({ ...entry, production_date: event.target.value })} required /></label>
              <label>Unit<select value={entry.unit} onChange={(event) => setEntry({ ...entry, unit: event.target.value })}><option value="pcs">Pieces</option><option value="kg">Kilograms</option><option value="rolls">Rolls</option></select></label>
              <label>Input<input inputMode="decimal" value={entry.input_quantity} onChange={(event) => setEntry({ ...entry, input_quantity: event.target.value })} /></label>
              <label>Good<input inputMode="decimal" value={entry.good_quantity} onChange={(event) => setEntry({ ...entry, good_quantity: event.target.value })} /></label>
              <label>Reject<input inputMode="decimal" value={entry.reject_quantity} onChange={(event) => setEntry({ ...entry, reject_quantity: event.target.value })} /></label>
              <label>Rework<input inputMode="decimal" value={entry.rework_quantity} onChange={(event) => setEntry({ ...entry, rework_quantity: event.target.value })} /></label>
              <label>Hours<input inputMode="decimal" value={entry.hours_worked} onChange={(event) => setEntry({ ...entry, hours_worked: event.target.value })} /></label>
              <label className="span-2">Notes<textarea rows={2} value={entry.notes} onChange={(event) => setEntry({ ...entry, notes: event.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={busy}>{busy ? "Saving…" : "Record production"}</button><button type="button" className="btn btn-ghost" onClick={() => setSelected(null)}>Cancel</button></div>
          </form>
        </div>
      )}
    </div>
  );
}
