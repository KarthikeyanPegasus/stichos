import { FormEvent, useEffect, useState } from "react";
import { ApiError, LandedCostEntry, landedCostApi, Me } from "./api";
import { formatDate, formatMoney, todayISO } from "./format";

type Props = { me: Me; grnID: string; grnNumber: string; onClose: () => void };

export function LandedCosts({ me, grnID, grnNumber, onClose }: Props) {
  const [entries, setEntries] = useState<LandedCostEntry[]>([]);
  const [form, setForm] = useState({
    entry_date: todayISO(), cost_type: "freight", amount: "",
    allocation_method: "value", reference: "", notes: "",
  });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canEdit = me.permissions.includes("procurement.edit");

  async function load() {
    try { setEntries((await landedCostApi.list(grnID)).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load landed costs."); }
  }
  useEffect(() => { void load(); }, [grnID]);

  async function create(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      const result = await landedCostApi.create(grnID, form);
      setNotice(`Landed cost ${formatMoney(result.data.amount)} allocated.`);
      setForm({ ...form, amount: "", reference: "", notes: "" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the landed cost.");
    }
  }

  async function remove(entry: LandedCostEntry) {
    if (!window.confirm(`Delete ${entry.cost_type} cost of ${formatMoney(entry.amount)}?`)) return;
    try { await landedCostApi.remove(entry.id); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete the landed cost."); }
  }

  const total = entries.reduce((sum, entry) => sum + Number(entry.amount), 0);

  return (
    <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <div className="modal-card" role="dialog" aria-modal="true" aria-label={`Landed costs for ${grnNumber}`}>
        <div className="card-head"><div><h3>Landed costs · {grnNumber}</h3><p className="muted">Allocate freight, duty, insurance or handling across the receipt lines by value or quantity.</p></div><button className="icon-btn" onClick={onClose} aria-label="Close">×</button></div>
        {error && <div className="alert alert-error">{error}</div>}
        {notice && <div className="alert alert-success">{notice}</div>}
        <div className="kpi-grid">
          <div className="kpi"><span className="kpi-label">Entries</span><strong className="kpi-value">{entries.length}</strong></div>
          <div className="kpi"><span className="kpi-label">Total landed cost</span><strong className="kpi-value">{formatMoney(total)}</strong></div>
        </div>
        {entries.length === 0 ? <p className="muted">No landed costs recorded for this receipt.</p> : (
          <ul className="compact-list">{entries.map((entry) => (
            <li key={entry.id}>
              <div>
                <strong>{entry.cost_type}</strong> · {formatMoney(entry.amount)}
                <span className="muted small"> · {formatDate(entry.entry_date)} · allocated by {entry.allocation_method} · {entry.reference || "no reference"}</span>
                <ul className="muted small">{entry.allocations.map((allocation) => (
                  <li key={allocation.goods_receipt_line_id}>{allocation.material_name}: {formatMoney(allocation.allocated_cost)}</li>
                ))}</ul>
              </div>
              {canEdit && <button className="link small" onClick={() => void remove(entry)}>Delete</button>}
            </li>
          ))}</ul>
        )}
        {canEdit && (
          <form className="stack" onSubmit={create}>
            <div className="form-grid">
              <label>Date<input type="date" value={form.entry_date} onChange={(event) => setForm({ ...form, entry_date: event.target.value })} required /></label>
              <label>Cost type<select value={form.cost_type} onChange={(event) => setForm({ ...form, cost_type: event.target.value })}>
                <option value="freight">Freight</option><option value="duty">Duty</option><option value="insurance">Insurance</option><option value="handling">Handling</option><option value="other">Other</option>
              </select></label>
              <label>Amount<input inputMode="decimal" value={form.amount} onChange={(event) => setForm({ ...form, amount: event.target.value })} required /></label>
              <label>Allocate by<select value={form.allocation_method} onChange={(event) => setForm({ ...form, allocation_method: event.target.value })}>
                <option value="value">Value</option><option value="quantity">Quantity</option>
              </select></label>
              <label>Reference<input value={form.reference} onChange={(event) => setForm({ ...form, reference: event.target.value })} /></label>
              <label>Notes<input value={form.notes} onChange={(event) => setForm({ ...form, notes: event.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit">Add landed cost</button><button className="btn btn-ghost" type="button" onClick={onClose}>Close</button></div>
          </form>
        )}
      </div>
    </div>
  );
}
