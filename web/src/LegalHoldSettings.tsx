import { FormEvent, useEffect, useState } from "react";
import { ApiError, LegalHold, legalHoldApi, Me } from "./api";

export function LegalHoldSettings({ me }: { me: Me }) {
  const [holds, setHolds] = useState<LegalHold[]>([]);
  const [form, setForm] = useState({ name: "", scope: "tenant", matter_ref: "", reason: "" });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canManage = me.permissions.includes("privacy.manage");

  async function load() {
    try { setHolds((await legalHoldApi.list()).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load legal holds."); }
  }
  useEffect(() => { void load(); }, []);

  async function create(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      await legalHoldApi.create(form);
      setForm({ ...form, name: "", reason: "", matter_ref: "" });
      setNotice("Legal hold placed; retention deletion is paused for its scope.");
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not place the hold."); }
  }

  async function release(hold: LegalHold) {
    const notes = window.prompt("Release notes", "Matter closed");
    if (notes === null) return;
    setError(null); setNotice(null);
    try { await legalHoldApi.release(hold.id, notes); setNotice("Legal hold released."); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not release the hold."); }
  }

  return (
    <section className="card">
      <div className="card-head"><div><h3>Legal holds</h3><p className="muted">A hold pauses automated retention deletion for its scope. Tenant-wide holds pause all retention cleanup.</p></div><span className={`badge ${holds.some((hold) => hold.status === "active") ? "badge-danger" : "badge-success"}`}>{holds.filter((hold) => hold.status === "active").length} active</span></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {holds.length === 0 ? <p className="muted">No legal holds placed.</p> : (
        <div className="table-wrap"><table>
          <thead><tr><th>Hold</th><th>Scope</th><th>Matter</th><th>Reason</th><th>Status</th><th>Placed</th><th /></tr></thead>
          <tbody>{holds.map((hold) => (
            <tr key={hold.id}>
              <td><strong>{hold.name}</strong><div className="muted small">{hold.placed_by || "—"}</div></td>
              <td>{hold.scope}</td><td className="mono small">{hold.matter_ref || "—"}</td>
              <td className="small">{hold.reason}</td>
              <td><span className={`badge ${hold.status === "active" ? "badge-danger" : "badge-neutral"}`}>{hold.status}</span></td>
              <td className="muted small">{new Date(hold.placed_at).toLocaleDateString()}</td>
              <td>{canManage && hold.status === "active" && <button className="link small" onClick={() => void release(hold)}>Release</button>}</td>
            </tr>
          ))}</tbody>
        </table></div>
      )}
      {canManage && (
        <form className="inline-form" onSubmit={create}>
          <label>Name<input value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} required /></label>
          <label>Scope<select value={form.scope} onChange={(event) => setForm({ ...form, scope: event.target.value })}>
            <option value="tenant">Tenant-wide</option><option value="audit">Audit logs</option><option value="sessions">Sessions and resets</option><option value="notifications">Notifications</option><option value="documents">Documents</option>
          </select></label>
          <label>Matter reference<input value={form.matter_ref} onChange={(event) => setForm({ ...form, matter_ref: event.target.value })} /></label>
          <label className="grow">Reason<input value={form.reason} onChange={(event) => setForm({ ...form, reason: event.target.value })} required /></label>
          <button className="btn btn-primary btn-sm" type="submit">Place hold</button>
        </form>
      )}
    </section>
  );
}
