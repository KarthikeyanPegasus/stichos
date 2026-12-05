import { FormEvent, useEffect, useState } from "react";
import { ApiError, AttendanceDevice, attendanceDeviceApi, Me } from "./api";

export function BiometricAttendance({ me }: { me: Me }) {
  const [devices, setDevices] = useState<AttendanceDevice[]>([]);
  const [form, setForm] = useState({ name: "", identifier: "" });
  const [token, setToken] = useState<{ token: string; endpoint: string } | null>(null);
  const [csv, setCsv] = useState("biometric_id,punch_time,direction\n");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canEdit = me.permissions.includes("workforce.edit");

  async function load() {
    try { setDevices((await attendanceDeviceApi.list()).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load attendance devices."); }
  }
  useEffect(() => { void load(); }, []);

  async function create(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      const result = await attendanceDeviceApi.create(form);
      setToken(result.data); setForm({ name: "", identifier: "" });
      setNotice("Attendance device registered."); await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not register the device.");
    }
  }

  async function importCSV() {
    setError(null); setNotice(null);
    try {
      const result = await attendanceDeviceApi.importRows({ csv });
      setNotice(`Imported ${result.data.imported}, skipped ${result.data.skipped}, failed ${result.data.failed}.`);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not import punches.");
    }
  }

  return (
    <div className="subsection">
      <div className="card-head"><div><h4>Biometric devices and punch import</h4><p className="muted">Register gate readers or import a CSV of punches. Punches are matched by worker biometric ID or worker code, then daily hours and overtime are rebuilt.</p></div></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {token && (
        <div className="alert alert-success">
          <div><strong>Device token</strong> — copy it now; it is not shown again.</div>
          <code className="mono">{token.token}</code><div className="muted small mono">{token.endpoint}</div>
        </div>
      )}
      {devices.length === 0 ? <p className="muted">No attendance devices registered.</p> : (
        <ul className="compact-list">{devices.map((device) => (
          <li key={device.id}>
            <div><strong>{device.name}</strong><span className="muted small"> · {device.identifier || "no identifier"} · {device.enabled ? "enabled" : "disabled"} · token {device.token_prefix}…</span>
              <div className="muted small">{device.last_seen_at ? `Last punch ${new Date(device.last_seen_at).toLocaleString()}` : "No punches yet"}</div></div>
            {canEdit && <div className="row-actions">
              <button className="link small" onClick={async () => { try { setToken((await attendanceDeviceApi.rotate(device.id)).data); setNotice("Device token rotated."); await load(); } catch (err) { setError(err instanceof ApiError ? err.message : "Could not rotate the token."); } }}>Rotate token</button>
              <button className="link small" onClick={async () => { try { await attendanceDeviceApi.update(device.id, { enabled: !device.enabled }); await load(); } catch (err) { setError(err instanceof ApiError ? err.message : "Could not update the device."); } }}>{device.enabled ? "Disable" : "Enable"}</button>
              <button className="link small" onClick={async () => { try { await attendanceDeviceApi.remove(device.id); await load(); setNotice("Device deleted."); } catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete the device."); } }}>Delete</button>
            </div>}
          </li>
        ))}</ul>
      )}
      {canEdit && (
        <form className="inline-form" onSubmit={create}>
          <label>Name<input value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} placeholder="Main gate reader" required /></label>
          <label>Identifier<input value={form.identifier} onChange={(event) => setForm({ ...form, identifier: event.target.value })} placeholder="GATE-01" /></label>
          <button className="btn btn-ghost btn-sm" type="submit">Register device</button>
        </form>
      )}
      {canEdit && (
        <div className="subsection">
          <h4>Import punches</h4>
          <p className="muted small">CSV columns: biometric_id (or worker code), punch_time (YYYY-MM-DD HH:MM:SS or RFC3339), direction (in/out/unknown).</p>
          <textarea rows={5} value={csv} onChange={(event) => setCsv(event.target.value)} />
          <div className="form-actions"><button className="btn btn-primary btn-sm" type="button" onClick={() => void importCSV()}>Import CSV</button></div>
        </div>
      )}
      <p className="muted small">Devices post to <code className="mono">/api/v1/webhooks/attendance/&lt;token&gt;</code> with a punch or punches array.</p>
    </div>
  );
}
