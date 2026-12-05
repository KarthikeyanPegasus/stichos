import { FormEvent, useEffect, useState } from "react";
import { ApiError, binApi, BinStockRow, Material, Me, PutAwaySuggestion, StorageBin, Warehouse } from "./api";

type Props = { me: Me; warehouse: Warehouse; materials: Material[]; onClose: () => void };

export function BinStock({ me, warehouse, materials, onClose }: Props) {
  const [bins, setBins] = useState<StorageBin[]>([]);
  const [stock, setStock] = useState<BinStockRow[]>([]);
  const [suggestions, setSuggestions] = useState<PutAwaySuggestion[]>([]);
  const [binForm, setBinForm] = useState({ code: "", name: "", capacity_quantity: "100", default_material_id: "" });
  const [putForm, setPutForm] = useState({ material_id: "", bin_id: "", quantity: "" });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canEdit = me.permissions.includes("inventory.edit");

  async function load() {
    try {
      const [binRes, stockRes] = await Promise.all([binApi.list(warehouse.id), binApi.stock(warehouse.id)]);
      setBins(binRes.data); setStock(stockRes.data);
      if (!putForm.bin_id && binRes.data.length > 0) setPutForm((value) => ({ ...value, bin_id: binRes.data[0].id }));
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load bins."); }
  }
  useEffect(() => { void load(); }, [warehouse.id]);

  async function preview() {
    if (!putForm.material_id || !putForm.quantity) { setSuggestions([]); return; }
    try { setSuggestions((await binApi.suggestions(warehouse.id, putForm.material_id, putForm.quantity)).data.bins); }
    catch { setSuggestions([]); }
  }

  async function createBin(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      await binApi.create(warehouse.id, binForm);
      setBinForm({ ...binForm, code: "", name: "" });
      await load(); setNotice("Bin created.");
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the bin."); }
  }

  async function putAway(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      await binApi.putAway(warehouse.id, putForm);
      setNotice("Stock put away."); setSuggestions([]);
      setPutForm({ ...putForm, quantity: "" });
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not put stock away."); }
  }

  async function remove(bin: StorageBin) {
    if (!window.confirm(`Delete bin ${bin.code}?`)) return;
    try { await binApi.remove(warehouse.id, bin.id); await load(); setNotice("Bin deleted."); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not delete the bin."); }
  }

  return (
    <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <div className="modal-card" role="dialog" aria-modal="true" aria-label={`Bins for ${warehouse.name}`}>
        <div className="card-head"><div><h3>Bins · {warehouse.name}</h3><p className="muted">Define storage bins, see bin-level stock and place received material using directed put-away.</p></div><button className="icon-btn" onClick={onClose} aria-label="Close">×</button></div>
        {error && <div className="alert alert-error">{error}</div>}
        {notice && <div className="alert alert-success">{notice}</div>}
        <div className="subsection">
          <h4>Bins</h4>
          {bins.length === 0 ? <p className="muted">No bins defined.</p> : (
            <div className="table-wrap"><table>
              <thead><tr><th>Bin</th><th className="num">Capacity</th><th className="num">Used</th><th className="num">Available</th><th>Preferred material</th><th /></tr></thead>
              <tbody>{bins.map((bin) => (
                <tr key={bin.id}>
                  <td><strong>{bin.code}</strong><div className="muted small">{bin.name}</div></td>
                  <td className="num">{bin.capacity_quantity || "—"}</td><td className="num">{bin.used_quantity}</td>
                  <td className="num">{bin.available_capacity}</td><td>{bin.default_material_name || "—"}</td>
                  <td>{canEdit && <button className="link small" onClick={() => void remove(bin)}>Delete</button>}</td>
                </tr>
              ))}</tbody>
            </table></div>
          )}
          {canEdit && (
            <form className="inline-form" onSubmit={createBin}>
              <label>Code<input value={binForm.code} onChange={(event) => setBinForm({ ...binForm, code: event.target.value })} required /></label>
              <label>Name<input value={binForm.name} onChange={(event) => setBinForm({ ...binForm, name: event.target.value })} required /></label>
              <label>Capacity<input inputMode="decimal" value={binForm.capacity_quantity} onChange={(event) => setBinForm({ ...binForm, capacity_quantity: event.target.value })} /></label>
              <label>Preferred material<select value={binForm.default_material_id} onChange={(event) => setBinForm({ ...binForm, default_material_id: event.target.value })}>
                <option value="">None</option>{materials.map((material) => <option key={material.id} value={material.id}>{material.name}</option>)}
              </select></label>
              <button className="btn btn-ghost btn-sm" type="submit">Add bin</button>
            </form>
          )}
        </div>

        <div className="subsection">
          <h4>Directed put-away</h4>
          <form className="inline-form" onSubmit={putAway}>
            <label>Material<select value={putForm.material_id} onChange={(event) => { setPutForm({ ...putForm, material_id: event.target.value }); setSuggestions([]); }} required>
              <option value="">Select material</option>{materials.map((material) => <option key={material.id} value={material.id}>{material.name}</option>)}
            </select></label>
            <label>Quantity<input inputMode="decimal" value={putForm.quantity} onChange={(event) => setPutForm({ ...putForm, quantity: event.target.value })} onBlur={() => void preview()} required /></label>
            <label>Bin<select value={putForm.bin_id} onChange={(event) => setPutForm({ ...putForm, bin_id: event.target.value })} required>
              <option value="">Select bin</option>{bins.map((bin) => <option key={bin.id} value={bin.id}>{bin.code} · {bin.available_capacity} free</option>)}
            </select></label>
            <button className="btn btn-primary btn-sm" type="submit" disabled={!putForm.bin_id}>Put away</button>
          </form>
          {suggestions.length > 0 && (
            <div className="table-wrap"><table>
              <thead><tr><th>Suggested bin</th><th className="num">Free</th><th className="num">Suggested</th><th /></tr></thead>
              <tbody>{suggestions.map((suggestion) => (
                <tr key={suggestion.bin_id}>
                  <td>{suggestion.preferred ? "★ " : ""}{suggestion.code} · {suggestion.name}</td>
                  <td className="num">{suggestion.available_capacity}</td><td className="num">{suggestion.suggested_quantity}</td>
                  <td><button className="link small" onClick={() => setPutForm({ ...putForm, bin_id: suggestion.bin_id })}>Use bin</button></td>
                </tr>
              ))}</tbody>
            </table></div>
          )}
        </div>

        <div className="subsection">
          <h4>Bin stock</h4>
          {stock.length === 0 ? <p className="muted">No stock placed in bins.</p> : (
            <div className="table-wrap"><table>
              <thead><tr><th>Bin</th><th>Material</th><th>Lot</th><th className="num">Quantity</th></tr></thead>
              <tbody>{stock.map((row) => (
                <tr key={`${row.bin_id}-${row.material_id}-${row.lot_id}`}><td className="mono">{row.bin_code}</td>
                  <td>{row.material_name}</td><td className="mono small">{row.lot_number || "—"}</td><td className="num">{row.quantity}</td></tr>
              ))}</tbody>
            </table></div>
          )}
        </div>
      </div>
    </div>
  );
}
