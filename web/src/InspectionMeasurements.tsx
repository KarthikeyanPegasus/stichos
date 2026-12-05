import { FormEvent, useEffect, useState } from "react";
import { ApiError, InspectionMeasurement, Me, qualityApi } from "./api";

type Props = { me: Me; inspectionID: string; inspectionNumber: string; onClose: () => void };

export function InspectionMeasurements({ me, inspectionID, inspectionNumber, onClose }: Props) {
  const [measurements, setMeasurements] = useState<InspectionMeasurement[]>([]);
  const [form, setForm] = useState({ characteristic: "", unit: "", lower_limit: "", upper_limit: "", values: "" });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canCreate = me.permissions.includes("quality.create");

  async function load() {
    try { setMeasurements((await qualityApi.measurements(inspectionID)).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load measurements."); }
  }
  useEffect(() => { void load(); }, [inspectionID]);

  async function create(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    const values = form.values.split(/[,\s]+/).map((value) => value.trim()).filter(Boolean);
    if (values.length === 0) { setError("Enter at least one measurement value."); return; }
    try {
      const result = await qualityApi.createMeasurements(inspectionID, {
        characteristic: form.characteristic, unit: form.unit,
        lower_limit: form.lower_limit, upper_limit: form.upper_limit, values,
      });
      setNotice(`${result.data.samples} samples recorded: ${result.data.passed} passed, ${result.data.failed} failed.`);
      setForm({ ...form, values: "" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record measurements.");
    }
  }

  return (
    <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <div className="modal-card" role="dialog" aria-modal="true" aria-label={`Measurements for ${inspectionNumber}`}>
        <div className="card-head"><div><h3>Measurements · {inspectionNumber}</h3><p className="muted">Record sample values against lower and upper specification limits.</p></div><button className="icon-btn" onClick={onClose} aria-label="Close">×</button></div>
        {error && <div className="alert alert-error">{error}</div>}
        {notice && <div className="alert alert-success">{notice}</div>}
        {measurements.length === 0 ? <p className="muted">No measurements recorded.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Characteristic</th><th className="num">Sample</th><th className="num">Value</th><th>Limits</th><th>Result</th></tr></thead>
            <tbody>{measurements.map((measurement) => (
              <tr key={measurement.id}>
                <td>{measurement.characteristic}</td><td className="num">{measurement.sample_number}</td>
                <td className="num">{measurement.measured_value} {measurement.unit}</td>
                <td className="muted small">{measurement.lower_limit || "—"} … {measurement.upper_limit || "—"}</td>
                <td><span className={`badge ${measurement.passed ? "badge-success" : "badge-danger"}`}>{measurement.passed ? "pass" : "fail"}</span></td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
        {canCreate && (
          <form className="stack" onSubmit={create}>
            <div className="form-grid">
              <label>Characteristic<input value={form.characteristic} onChange={(event) => setForm({ ...form, characteristic: event.target.value })} required /></label>
              <label>Unit<input value={form.unit} onChange={(event) => setForm({ ...form, unit: event.target.value })} placeholder="cm, g, N" /></label>
              <label>Lower limit<input inputMode="decimal" value={form.lower_limit} onChange={(event) => setForm({ ...form, lower_limit: event.target.value })} /></label>
              <label>Upper limit<input inputMode="decimal" value={form.upper_limit} onChange={(event) => setForm({ ...form, upper_limit: event.target.value })} /></label>
              <label className="span-2">Values<input value={form.values} onChange={(event) => setForm({ ...form, values: event.target.value })} placeholder="100.1 99.8 101.2" required /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit">Record measurements</button><button className="btn btn-ghost" type="button" onClick={onClose}>Close</button></div>
          </form>
        )}
      </div>
    </div>
  );
}
