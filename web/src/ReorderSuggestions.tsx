import { useEffect, useState } from "react";
import { ApiError, Me, opsApi, ReorderSuggestion, Supplier } from "./api";
import { formatMoney } from "./format";

type Props = { me: Me; suppliers: Supplier[]; onGenerated?: () => void };

export function ReorderSuggestions({ me, suppliers, onGenerated }: Props) {
  const [suggestions, setSuggestions] = useState<ReorderSuggestion[]>([]);
  const [draft, setDraft] = useState<Record<string, { supplier_id: string; lead_time_days: string; last_unit_cost: string }>>({});
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const canCreate = me.permissions.includes("procurement.create");
  const canEdit = me.permissions.includes("procurement.edit");

  async function load() {
    try {
      const result = await opsApi.reorderSuggestions();
      setSuggestions(result.data);
      const next: Record<string, { supplier_id: string; lead_time_days: string; last_unit_cost: string }> = {};
      for (const item of result.data) {
        next[item.material_id] = {
          supplier_id: item.supplier_id,
          lead_time_days: String(item.lead_time_days || 7),
          last_unit_cost: item.unit_cost || "0",
        };
      }
      setDraft(next);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load reorder suggestions.");
    }
  }
  useEffect(() => { void load(); }, []);

  async function saveMapping(item: ReorderSuggestion) {
    const value = draft[item.material_id];
    if (!value?.supplier_id) { setError("Choose a supplier first."); return; }
    setError(null); setNotice(null);
    try {
      await opsApi.saveMaterialSupplier({
        material_id: item.material_id, supplier_id: value.supplier_id,
        lead_time_days: Number(value.lead_time_days) || 7,
        last_unit_cost: value.last_unit_cost, auto_reorder: true,
      });
      setNotice(`Preferred supplier saved for ${item.name}.`);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the supplier.");
    }
  }

  async function generate() {
    setBusy(true); setError(null); setNotice(null);
    try {
      const result = await opsApi.generateReorderOrders();
      const numbers = result.data.orders.map((order) => order.po_number).join(", ");
      setNotice(`Created ${result.data.orders_created} draft purchase order${result.data.orders_created === 1 ? "" : "s"}${numbers ? `: ${numbers}` : ""}. ${result.data.unmapped} material${result.data.unmapped === 1 ? "" : "s"} had no auto-reorder supplier.`);
      await load();
      onGenerated?.();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not generate purchase orders.");
    } finally { setBusy(false); }
  }

  const eligible = suggestions.filter((item) => item.supplier_id && item.auto_reorder).length;

  return (
    <section className="card">
      <div className="card-head">
        <div><h3>Reorder suggestions</h3><p className="muted">Low-stock materials after subtracting open purchase orders. Map a preferred supplier, then generate draft POs grouped by supplier.</p></div>
        {canCreate && <button className="btn btn-primary" type="button" disabled={busy || eligible === 0} onClick={() => void generate()}>{busy ? "Generating…" : `Generate ${eligible} draft PO${eligible === 1 ? "" : "s"}`}</button>}
      </div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {suggestions.length === 0 ? <p className="muted">No materials are below their reorder level.</p> : (
        <div className="table-wrap"><table>
          <thead><tr><th>Material</th><th className="num">Available</th><th className="num">On order</th><th className="num">Suggested</th><th>Supplier</th><th className="num">Lead days</th><th className="num">Unit cost</th><th /></tr></thead>
          <tbody>{suggestions.map((item) => {
            const value = draft[item.material_id] ?? { supplier_id: "", lead_time_days: "7", last_unit_cost: "0" };
            return (
              <tr key={item.material_id}>
                <td><strong>{item.name}</strong><div className="muted small mono">{item.code}</div></td>
                <td className="num">{item.available}<div className="muted small">level {item.reorder_level}</div></td>
                <td className="num">{item.on_order}</td>
                <td className="num"><strong>{item.suggested_quantity}</strong></td>
                <td><select value={value.supplier_id} disabled={!canEdit} onChange={(event) => setDraft({ ...draft, [item.material_id]: { ...value, supplier_id: event.target.value } })}>
                  <option value="">Select supplier</option>
                  {suppliers.map((supplier) => <option key={supplier.id} value={supplier.id}>{supplier.name}</option>)}
                </select></td>
                <td className="num"><input className="allocation-input" type="number" value={value.lead_time_days} disabled={!canEdit} onChange={(event) => setDraft({ ...draft, [item.material_id]: { ...value, lead_time_days: event.target.value } })} /></td>
                <td className="num"><input className="allocation-input" value={value.last_unit_cost} disabled={!canEdit} onChange={(event) => setDraft({ ...draft, [item.material_id]: { ...value, last_unit_cost: event.target.value } })} /></td>
                <td>{canEdit && <button className="link small" type="button" onClick={() => void saveMapping(item)}>Save supplier</button>}
                  <div className="muted small">Est. {formatMoney(Number(item.suggested_quantity) * Number(value.last_unit_cost || item.unit_cost))}</div></td>
              </tr>
            );
          })}</tbody>
        </table></div>
      )}
    </section>
  );
}
