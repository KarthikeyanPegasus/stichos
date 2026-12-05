import { FormEvent, useEffect, useState } from "react";
import { ApiError, HardwareDevice, HardwareReading, hardwareApi, Machine, Me, peopleApi } from "./api";

type Props = { me: Me };

const kinds = [
  { value: "barcode_scanner", label: "Barcode scanner" },
  { value: "weighbridge", label: "Weighbridge" },
  { value: "machine", label: "Machine / PLC counter" },
  { value: "generic", label: "Generic sensor" },
];

export function HardwareSettings({ me }: Props) {
  const [devices, setDevices] = useState<HardwareDevice[]>([]);
  const [readings, setReadings] = useState<HardwareReading[]>([]);
  const [machines, setMachines] = useState<Machine[]>([]);
  const [form, setForm] = useState({ name: "", kind: "barcode_scanner", machine_id: "" });
  const [token, setToken] = useState<{ token: string; endpoint: string } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canManage = me.permissions.includes("settings.manage");

  async function load() {
    try {
      const [deviceRes, readingRes, machineRes] = await Promise.all([
        hardwareApi.devices().catch(() => null),
        hardwareApi.readings().catch(() => null),
        peopleApi.machines().catch(() => null),
      ]);
      setDevices(deviceRes?.data ?? []);
      setReadings(readingRes?.data ?? []);
      setMachines(machineRes?.data ?? []);
    } catch { /* keep previous */ }
  }
  useEffect(() => { void load(); }, []);

  async function create(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null); setToken(null);
    try {
      const result = await hardwareApi.createDevice({ ...form, machine_id: form.kind === "machine" ? form.machine_id : "" });
      setToken({ token: result.data.token, endpoint: result.data.endpoint });
      setForm({ ...form, name: "" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not register the device.");
    }
  }

  return (
    <div className="subsection">
      <div className="card-head"><div><h4>Hardware devices</h4><p className="muted">Register scanners, weighbridges and machine counters. Each device posts readings to its own token URL.</p></div><span className="badge badge-info">{devices.length}</span></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {token && (
        <div className="alert alert-success">
          <div><strong>Device token</strong> — copy it now; it is not shown again.</div>
          <code className="mono">{token.token}</code>
          <div className="muted small mono">{token.endpoint}</div>
        </div>
      )}
      {devices.length === 0 ? <p className="muted">No hardware registered.</p> : (
        <ul className="compact-list">
          {devices.map((device) => (
            <li key={device.id}>
              <div>
                <strong>{device.name}</strong>
                <span className="badge badge-info">{device.kind.replace("_", " ")}</span>
                <span className="muted small"> · {device.enabled ? "enabled" : "disabled"} · token {device.token_prefix}…</span>
                {device.machine_name && <span className="muted small"> · {device.machine_name}</span>}
                <div className="muted small">{device.last_seen_at ? `Last reading ${new Date(device.last_seen_at).toLocaleString()}` : "No readings yet"}</div>
              </div>
              {canManage && (
                <div className="row-actions">
                  <button className="link small" onClick={async () => {
                    try { const result = await hardwareApi.rotateToken(device.id); setToken(result.data); setNotice("Device token rotated."); await load(); }
                    catch (err) { setError(err instanceof ApiError ? err.message : "Could not rotate the token."); }
                  }}>Rotate token</button>
                  <button className="link small" onClick={async () => {
                    try { await hardwareApi.updateDevice(device.id, { enabled: !device.enabled }); await load(); }
                    catch (err) { setError(err instanceof ApiError ? err.message : "Could not update the device."); }
                  }}>{device.enabled ? "Disable" : "Enable"}</button>
                  <button className="link small" onClick={async () => {
                    try { await hardwareApi.deleteDevice(device.id); await load(); setNotice("Device deleted."); }
                    catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete the device."); }
                  }}>Delete</button>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {canManage && (
        <form className="inline-form" onSubmit={create}>
          <label>Name<input value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} placeholder="Packing scanner" required /></label>
          <label>Kind<select value={form.kind} onChange={(event) => setForm({ ...form, kind: event.target.value })}>
            {kinds.map((kind) => <option key={kind.value} value={kind.value}>{kind.label}</option>)}
          </select></label>
          {form.kind === "machine" && (
            <label>Machine<select value={form.machine_id} onChange={(event) => setForm({ ...form, machine_id: event.target.value })} required>
              <option value="">Select machine</option>
              {machines.map((machine) => <option key={machine.id} value={machine.id}>{machine.name}</option>)}
            </select></label>
          )}
          <button className="btn btn-ghost btn-sm" type="submit">Register device</button>
        </form>
      )}
      {readings.length > 0 && (
        <div className="table-wrap"><table>
          <thead><tr><th>Device</th><th>Kind</th><th className="num">Value</th><th>Barcode / status</th><th>When</th></tr></thead>
          <tbody>{readings.slice(0, 20).map((reading) => (
            <tr key={reading.id}>
              <td>{reading.device_name}</td>
              <td>{reading.kind.replace("_", " ")}</td>
              <td className="num">{reading.value || "—"} {reading.unit}</td>
              <td className="mono small">{reading.barcode || reading.status || "—"}</td>
              <td className="muted small">{new Date(reading.recorded_at).toLocaleString()}</td>
            </tr>
          ))}</tbody>
        </table></div>
      )}
    </div>
  );
}
