import { FormEvent, useEffect, useState } from "react";
import { ApiError, Delivery, DeliveryRun, deliveryRouteApi, Me, Vehicle } from "./api";
import { formatDate, formatMoney, todayISO } from "./format";

type Props = { me: Me; deliveries: Delivery[]; onClose: () => void; onChanged?: () => void };

export function DeliveryRoutes({ me, deliveries, onClose, onChanged }: Props) {
  const [vehicles, setVehicles] = useState<Vehicle[]>([]);
  const [runs, setRuns] = useState<DeliveryRun[]>([]);
  const [vehicleForm, setVehicleForm] = useState({ code: "", name: "", capacity_kg: "500", driver_name: "" });
  const [runForm, setRunForm] = useState({ run_date: todayISO(), vehicle_id: "", driver_name: "" });
  const [selected, setSelected] = useState<string[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canEdit = me.permissions.includes("dispatch.edit");

  async function load() {
    try {
      const [vehicleRes, runRes] = await Promise.all([deliveryRouteApi.vehicles(), deliveryRouteApi.runs()]);
      setVehicles(vehicleRes.data); setRuns(runRes.data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load routes."); }
  }
  useEffect(() => { void load(); }, []);

  async function createVehicle(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      await deliveryRouteApi.createVehicle(vehicleForm);
      setVehicleForm({ code: "", name: "", capacity_kg: "500", driver_name: "" });
      await load(); setNotice("Vehicle saved.");
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the vehicle."); }
  }

  function toggleDelivery(id: string) {
    setSelected((current) => current.includes(id) ? current.filter((value) => value !== id) : [...current, id]);
  }

  async function createRun(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    if (selected.length === 0) { setError("Select at least one delivery stop."); return; }
    try {
      const result = await deliveryRouteApi.createRun({
        ...runForm, stops: selected.map((deliveryID) => ({ delivery_id: deliveryID })),
      });
      setNotice(`Route ${result.data.run_number} planned with ${selected.length} stops (${formatMoney(result.data.total_weight)} kg).`);
      setSelected([]);
      await load(); onChanged?.();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not plan the route."); }
  }

  async function action(run: DeliveryRun, value: "dispatch" | "complete" | "cancel") {
    setError(null); setNotice(null);
    try { await deliveryRouteApi.runAction(run.id, value); await load(); setNotice(`Route ${run.run_number} ${value}d.`); onChanged?.(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update the route."); }
  }

  const routable = deliveries.filter((delivery) => delivery.status !== "delivered" && delivery.status !== "cancelled");

  return (
    <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <div className="modal-card route-modal" role="dialog" aria-modal="true" aria-label="Delivery route planning">
        <div className="card-head"><div><h3>Delivery route planning</h3><p className="muted">Allocate deliveries to vehicles, order stops and dispatch the run.</p></div><button className="icon-btn" onClick={onClose} aria-label="Close">×</button></div>
        {error && <div className="alert alert-error">{error}</div>}
        {notice && <div className="alert alert-success">{notice}</div>}
        <div className="subsection">
          <h4>Vehicles</h4>
          {vehicles.length === 0 ? <p className="muted">No vehicles configured.</p> : (
            <ul className="compact-list">{vehicles.map((vehicle) => (
              <li key={vehicle.id}><div><strong>{vehicle.name}</strong><span className="muted small"> · {vehicle.code} · capacity {vehicle.capacity_kg} kg · {vehicle.driver_name || "no driver"} · {vehicle.active ? "active" : "inactive"}</span></div></li>
            ))}</ul>
          )}
          {canEdit && (
            <form className="inline-form" onSubmit={createVehicle}>
              <label>Code<input value={vehicleForm.code} onChange={(event) => setVehicleForm({ ...vehicleForm, code: event.target.value })} required /></label>
              <label>Name<input value={vehicleForm.name} onChange={(event) => setVehicleForm({ ...vehicleForm, name: event.target.value })} required /></label>
              <label>Capacity kg<input value={vehicleForm.capacity_kg} onChange={(event) => setVehicleForm({ ...vehicleForm, capacity_kg: event.target.value })} /></label>
              <label>Driver<input value={vehicleForm.driver_name} onChange={(event) => setVehicleForm({ ...vehicleForm, driver_name: event.target.value })} /></label>
              <button className="btn btn-ghost btn-sm" type="submit">Add vehicle</button>
            </form>
          )}
        </div>

        <div className="subsection">
          <h4>Plan a route</h4>
          <form className="stack" onSubmit={createRun}>
            <div className="form-grid">
              <label>Run date<input type="date" value={runForm.run_date} onChange={(event) => setRunForm({ ...runForm, run_date: event.target.value })} required /></label>
              <label>Vehicle<select value={runForm.vehicle_id} onChange={(event) => setRunForm({ ...runForm, vehicle_id: event.target.value })}>
                <option value="">No vehicle</option>
                {vehicles.filter((vehicle) => vehicle.active).map((vehicle) => <option key={vehicle.id} value={vehicle.id}>{vehicle.name} · {vehicle.capacity_kg} kg</option>)}
              </select></label>
              <label>Driver<input value={runForm.driver_name} onChange={(event) => setRunForm({ ...runForm, driver_name: event.target.value })} placeholder="Defaults to vehicle driver" /></label>
            </div>
            <div className="table-wrap"><table>
              <thead><tr><th /><th>Delivery</th><th>Order</th><th>Customer</th><th>Date</th><th className="num">Weight</th></tr></thead>
              <tbody>{routable.map((delivery) => (
                <tr key={delivery.id}>
                  <td><input type="checkbox" checked={selected.includes(delivery.id)} onChange={() => toggleDelivery(delivery.id)} aria-label={`Include ${delivery.delivery_number}`} /></td>
                  <td className="mono">{delivery.delivery_number}</td><td className="mono">{delivery.order_number}</td>
                  <td>{delivery.customer_name}</td><td>{formatDate(delivery.delivery_date)}</td>
                  <td className="num">{delivery.carrier ? "—" : "—"}</td>
                </tr>
              ))}</tbody>
            </table></div>
            <p className="muted small">Stop order follows the order you select deliveries. Selected: {selected.length}.</p>
            {canEdit && <div className="form-actions"><button className="btn btn-primary" type="submit">Plan route</button></div>}
          </form>
        </div>

        <div className="subsection">
          <h4>Routes</h4>
          {runs.length === 0 ? <p className="muted">No routes planned.</p> : (
            <div className="table-wrap"><table>
              <thead><tr><th>Run</th><th>Date</th><th>Vehicle</th><th>Driver</th><th className="num">Stops</th><th className="num">Weight</th><th>Status</th><th /></tr></thead>
              <tbody>{runs.map((run) => (
                <tr key={run.id}>
                  <td className="mono">{run.run_number}</td><td>{formatDate(run.run_date)}</td>
                  <td>{run.vehicle_name || "—"}</td><td>{run.driver_name || "—"}</td>
                  <td className="num">{run.stops}</td><td className="num">{run.total_weight}</td>
                  <td><span className={`badge ${run.status === "completed" ? "badge-success" : run.status === "cancelled" ? "badge-danger" : "badge-warning"}`}>{run.status}</span></td>
                  <td className="row-actions">{canEdit && run.status === "planned" && <button className="link small" onClick={() => void action(run, "dispatch")}>Dispatch</button>}
                    {canEdit && run.status === "dispatched" && <button className="link small" onClick={() => void action(run, "complete")}>Complete</button>}
                    {canEdit && (run.status === "planned" || run.status === "dispatched") && <button className="link small" onClick={() => void action(run, "cancel")}>Cancel</button>}</td>
                </tr>
              ))}</tbody>
            </table></div>
          )}
        </div>
      </div>
    </div>
  );
}
