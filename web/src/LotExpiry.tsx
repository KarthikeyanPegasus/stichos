import { FormEvent, useEffect, useState } from "react";
import { ApiError, ExpiryAlert, FEFOResult, lotApi, Material, MaterialLot, Me, Warehouse } from "./api";
import { formatDate, formatMoney, todayISO } from "./format";

type Props = { me: Me; materials: Material[]; warehouses: Warehouse[] };

export function LotExpiry({ me, materials, warehouses }: Props) {
  const [lots, setLots] = useState<MaterialLot[]>([]);
  const [alerts, setAlerts] = useState<ExpiryAlert[]>([]);
  const [lotForm, setLotForm] = useState({ material_id: "", lot_number: "", received_date: todayISO(), expiry_date: "", quality_status: "good" });
  const [fefoForm, setFefoForm] = useState({ material_id: "", location_id: "", quantity: "" });
  const [fefo, setFefo] = useState<FEFOResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canEdit = me.permissions.includes("inventory.edit");

  async function load() {
    try {
      const [lotRes, alertRes] = await Promise.all([lotApi.list(), lotApi.alerts(30)]);
      setLots(lotRes.data); setAlerts(alertRes.data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load lots."); }
  }
  useEffect(() => { void load(); }, []);

  async function createLot(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      await lotApi.create(lotForm);
      setLotForm({ ...lotForm, lot_number: "", expiry_date: "" });
      await load();
      setNotice("Lot saved.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the lot.");
    }
  }

  async function preview(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      setFefo((await lotApi.fefo(fefoForm.material_id, fefoForm.location_id, fefoForm.quantity)).data);
    } catch (err) {
      setFefo(null);
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not preview FEFO.");
    }
  }

  async function issue() {
    setError(null); setNotice(null);
    try {
      const result = await lotApi.fefoIssue(fefoForm);
      setNotice(`Issued ${result.data.quantity} using FEFO (${result.data.transaction_number}).`);
      setFefo(null);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not issue FEFO stock.");
    }
  }

  return (
    <div className="stack">
      <section className="card">
        <div className="card-head"><div><h3>Expiry alerts</h3><p className="muted">Lots with stock that expire within 30 days or are already expired.</p></div><span className={`badge ${alerts.length > 0 ? "badge-danger" : "badge-success"}`}>{alerts.length}</span></div>
        {error && <div className="alert alert-error">{error}</div>}
        {notice && <div className="alert alert-success">{notice}</div>}
        {alerts.length === 0 ? <p className="muted">No lots expiring in the next 30 days.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Material</th><th>Lot</th><th>Expiry</th><th className="num">Days left</th><th className="num">Available</th><th>Status</th></tr></thead>
            <tbody>{alerts.map((alert) => (
              <tr key={alert.id}>
                <td><strong>{alert.material_name}</strong><div className="muted small mono">{alert.material_code}</div></td>
                <td className="mono">{alert.lot_number}</td><td>{formatDate(alert.expiry_date)}</td>
                <td className="num">{alert.days_left}</td><td className="num">{alert.available}</td>
                <td><span className={`badge ${alert.status === "expired" ? "badge-danger" : "badge-warning"}`}>{alert.status}</span></td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>First-expiry-first-out</h3><p className="muted">Preview the oldest good-quality lots that will be issued first, then post the issue.</p></div></div>
        <form className="inline-form" onSubmit={preview}>
          <label>Material<select value={fefoForm.material_id} onChange={(event) => setFefoForm({ ...fefoForm, material_id: event.target.value })} required>
            <option value="">Select material</option>
            {materials.map((material) => <option key={material.id} value={material.id}>{material.code} · {material.name}</option>)}
          </select></label>
          <label>Warehouse<select value={fefoForm.location_id} onChange={(event) => setFefoForm({ ...fefoForm, location_id: event.target.value })} required>
            <option value="">Select warehouse</option>
            {warehouses.map((warehouse) => <option key={warehouse.id} value={warehouse.id}>{warehouse.name}</option>)}
          </select></label>
          <label>Quantity<input inputMode="decimal" value={fefoForm.quantity} onChange={(event) => setFefoForm({ ...fefoForm, quantity: event.target.value })} required /></label>
          <button className="btn btn-ghost btn-sm" type="submit">Preview</button>
        </form>
        {fefo && (
          <div className="subsection">
            <p className="muted small">Fulfilled {fefo.fulfilled_quantity} of {fefo.requested_quantity} requested. {fefo.fully_fulfilled ? "Fully available." : "Insufficient good stock."}</p>
            <div className="table-wrap"><table>
              <thead><tr><th>Lot</th><th>Expiry</th><th className="num">Available</th><th className="num">Take</th></tr></thead>
              <tbody>{fefo.lots.map((lot) => (
                <tr key={lot.lot_id}><td className="mono">{lot.lot_number}</td><td>{lot.expiry_date ? formatDate(lot.expiry_date) : "No expiry"}</td>
                  <td className="num">{lot.available}</td><td className="num">{lot.suggested_quantity}</td></tr>
              ))}</tbody>
            </table></div>
            {canEdit && fefo.fully_fulfilled && <div className="form-actions"><button className="btn btn-primary btn-sm" type="button" onClick={() => void issue()}>Issue using FEFO</button></div>}
          </div>
        )}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Lots</h3><p className="muted">Shelf-life and quality status per lot.</p></div><span className="badge badge-info">{lots.length}</span></div>
        {lots.length === 0 ? <p className="muted">No lots recorded.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Material</th><th>Lot</th><th>Received</th><th>Expiry</th><th className="num">Available</th><th>Quality</th><th>Expiry state</th></tr></thead>
            <tbody>{lots.map((lot) => (
              <tr key={lot.id}>
                <td><strong>{lot.material_name}</strong><div className="muted small mono">{lot.material_code}</div></td>
                <td className="mono">{lot.lot_number}</td><td>{lot.received_date ? formatDate(lot.received_date) : "—"}</td>
                <td>{lot.expiry_date ? formatDate(lot.expiry_date) : "—"}</td><td className="num">{formatMoney(lot.available)}</td>
                <td>{lot.quality_status}</td>
                <td><span className={`badge ${lot.expiry_status === "expired" ? "badge-danger" : lot.expiry_status === "expiring" ? "badge-warning" : "badge-neutral"}`}>{lot.expiry_status}</span></td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
        {canEdit && (
          <form className="inline-form" onSubmit={createLot}>
            <label>Material<select value={lotForm.material_id} onChange={(event) => setLotForm({ ...lotForm, material_id: event.target.value })} required>
              <option value="">Select material</option>
              {materials.map((material) => <option key={material.id} value={material.id}>{material.code} · {material.name}</option>)}
            </select></label>
            <label>Lot number<input value={lotForm.lot_number} onChange={(event) => setLotForm({ ...lotForm, lot_number: event.target.value })} required /></label>
            <label>Received<input type="date" value={lotForm.received_date} onChange={(event) => setLotForm({ ...lotForm, received_date: event.target.value })} /></label>
            <label>Expiry<input type="date" value={lotForm.expiry_date} onChange={(event) => setLotForm({ ...lotForm, expiry_date: event.target.value })} /></label>
            <label>Quality<select value={lotForm.quality_status} onChange={(event) => setLotForm({ ...lotForm, quality_status: event.target.value })}>
              <option value="good">Good</option><option value="hold">Hold</option><option value="rejected">Rejected</option>
            </select></label>
            <button className="btn btn-ghost btn-sm" type="submit">Save lot</button>
          </form>
        )}
      </section>
    </div>
  );
}
