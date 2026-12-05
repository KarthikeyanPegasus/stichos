import { FormEvent, useEffect, useState } from "react";
import { ApiError, GoodsReceipt, Material, Me, opsApi, PurchaseReturn, Supplier, SupplierBill, SupplierDebitNote, Warehouse } from "./api";
import { formatDate, formatMoney, todayISO } from "./format";

type Props = {
  me: Me; suppliers: Supplier[]; materials: Material[]; warehouses: Warehouse[];
  receipts: GoodsReceipt[]; bills: SupplierBill[]; onChanged?: () => void;
};

export function PurchaseReturns({ me, suppliers, materials, warehouses, receipts, bills, onChanged }: Props) {
  const [returns, setReturns] = useState<PurchaseReturn[]>([]);
  const [notes, setNotes] = useState<SupplierDebitNote[]>([]);
  const [form, setForm] = useState({
    supplier_id: "", grn_id: "", return_date: todayISO(), reason: "",
    material_id: "", location_id: "", quantity: "", unit_cost: "", tax_rate: "0",
  });
  const [billChoice, setBillChoice] = useState<Record<string, string>>({});
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canCreate = me.permissions.includes("procurement.create");
  const canEdit = me.permissions.includes("procurement.edit");

  async function load() {
    try {
      const [returnRes, noteRes] = await Promise.all([opsApi.purchaseReturns(), opsApi.debitNotes()]);
      setReturns(returnRes.data); setNotes(noteRes.data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load purchase returns."); }
  }
  useEffect(() => { void load(); }, []);

  function chooseGRN(grnID: string) {
    const grn = receipts.find((item) => item.id === grnID);
    const supplier = grn ? suppliers.find((item) => item.name === grn.supplier_name) : undefined;
    setForm({ ...form, grn_id: grnID, supplier_id: supplier?.id ?? form.supplier_id });
  }

  async function create(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      const result = await opsApi.createPurchaseReturn({
        supplier_id: form.supplier_id, grn_id: form.grn_id || undefined, return_date: form.return_date,
        reason: form.reason,
        lines: [{ material_id: form.material_id, location_id: form.location_id,
          quantity: form.quantity, unit_cost: form.unit_cost, tax_rate: form.tax_rate }],
      });
      setNotice(`Return ${result.data.return_number} created for ${result.data.grand_total}.`);
      setForm({ ...form, quantity: "", unit_cost: "", reason: "" });
      await load(); onChanged?.();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the return.");
    }
  }

  async function act(ret: PurchaseReturn, action: "post" | "cancel") {
    setError(null); setNotice(null);
    try {
      await opsApi.purchaseReturnAction(ret.id, action);
      setNotice(`Return ${ret.return_number} ${action === "post" ? "posted with a debit note" : "cancelled"}.`);
      await load(); onChanged?.();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update the return.");
    }
  }

  async function applyNote(note: SupplierDebitNote) {
    const billID = billChoice[note.id];
    if (!billID) { setError("Choose a bill to apply the debit note."); return; }
    setError(null); setNotice(null);
    try {
      await opsApi.applyDebitNote(note.id, billID);
      setNotice(`Debit note ${note.note_number} applied.`);
      await load(); onChanged?.();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not apply the debit note.");
    }
  }

  const supplierBills = (supplierID: string) => bills.filter((bill) => bill.supplier_id === supplierID && (bill.status === "approved" || bill.status === "partially_paid"));

  return (
    <div className="stack">
      <section className="card">
        <div className="card-head"><div><h3>Purchase returns</h3><p className="muted">Return rejected material to a supplier. Posting reduces stock and creates a supplier debit note.</p></div><span className="badge badge-info">{returns.length}</span></div>
        {error && <div className="alert alert-error">{error}</div>}
        {notice && <div className="alert alert-success">{notice}</div>}
        {returns.length === 0 ? <p className="muted">No purchase returns recorded.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Return</th><th>Supplier</th><th>Receipt</th><th className="num">Total</th><th>Status</th><th>Debit note</th><th /></tr></thead>
            <tbody>{returns.map((ret) => (
              <tr key={ret.id}>
                <td className="mono">{ret.return_number}<div className="muted small">{formatDate(ret.return_date)}</div></td>
                <td>{ret.supplier_name}</td><td className="mono small">{ret.grn_number ?? "—"}</td>
                <td className="num">{formatMoney(ret.grand_total)}</td>
                <td><span className={`badge ${ret.status === "posted" ? "badge-success" : ret.status === "cancelled" ? "badge-danger" : "badge-neutral"}`}>{ret.status}</span></td>
                <td className="mono small">{ret.debit_note_number ?? "—"}</td>
                <td className="row-actions">{canCreate && ret.status === "draft" && <>
                  <button className="link small" onClick={() => void act(ret, "post")}>Post</button>
                  <button className="link small" onClick={() => void act(ret, "cancel")}>Cancel</button>
                </>}</td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      {canCreate && (
        <section className="card">
          <div className="card-head"><div><h4>New return</h4><p className="muted">Returns against a posted goods receipt are checked against accepted quantities.</p></div></div>
          <form className="stack" onSubmit={create}>
            <div className="form-grid">
              <label>Goods receipt<select value={form.grn_id} onChange={(event) => chooseGRN(event.target.value)}>
                <option value="">No receipt</option>
                {receipts.filter((grn) => grn.status === "posted").map((grn) => <option key={grn.id} value={grn.id}>{grn.grn_number} · {grn.supplier_name}</option>)}
              </select></label>
              <label>Supplier<select value={form.supplier_id} onChange={(event) => setForm({ ...form, supplier_id: event.target.value })} required>
                <option value="">Select supplier</option>
                {suppliers.map((supplier) => <option key={supplier.id} value={supplier.id}>{supplier.name}</option>)}
              </select></label>
              <label>Return date<input type="date" value={form.return_date} onChange={(event) => setForm({ ...form, return_date: event.target.value })} required /></label>
              <label>Reason<input value={form.reason} onChange={(event) => setForm({ ...form, reason: event.target.value })} placeholder="Rejected after inspection" /></label>
              <label>Material<select value={form.material_id} onChange={(event) => setForm({ ...form, material_id: event.target.value })} required>
                <option value="">Select material</option>
                {materials.map((material) => <option key={material.id} value={material.id}>{material.name}</option>)}
              </select></label>
              <label>Warehouse<select value={form.location_id} onChange={(event) => setForm({ ...form, location_id: event.target.value })} required>
                <option value="">Select warehouse</option>
                {warehouses.map((warehouse) => <option key={warehouse.id} value={warehouse.id}>{warehouse.name}</option>)}
              </select></label>
              <label>Quantity<input inputMode="decimal" value={form.quantity} onChange={(event) => setForm({ ...form, quantity: event.target.value })} required /></label>
              <label>Unit cost<input inputMode="decimal" value={form.unit_cost} onChange={(event) => setForm({ ...form, unit_cost: event.target.value })} required /></label>
              <label>Tax %<input inputMode="decimal" value={form.tax_rate} onChange={(event) => setForm({ ...form, tax_rate: event.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit">Create draft return</button></div>
          </form>
        </section>
      )}

      <section className="card">
        <div className="card-head"><div><h3>Supplier debit notes</h3><p className="muted">Open debit notes reduce supplier bills when applied.</p></div><span className="badge badge-info">{notes.length}</span></div>
        {notes.length === 0 ? <p className="muted">No debit notes yet.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Note</th><th>Supplier</th><th className="num">Amount</th><th>Status</th><th>Bill</th><th /></tr></thead>
            <tbody>{notes.map((note) => (
              <tr key={note.id}>
                <td className="mono">{note.note_number}<div className="muted small">{formatDate(note.note_date)}</div></td>
                <td>{note.supplier_name}</td><td className="num">{formatMoney(note.amount)}</td>
                <td><span className={`badge ${note.status === "applied" ? "badge-success" : "badge-warning"}`}>{note.status}</span></td>
                <td className="mono small">{note.applied_bill_number ?? "—"}</td>
                <td className="row-actions">{canEdit && note.status === "open" && <>
                  <select value={billChoice[note.id] ?? ""} onChange={(event) => setBillChoice({ ...billChoice, [note.id]: event.target.value })}>
                    <option value="">Select bill</option>
                    {supplierBills(note.supplier_id).map((bill) => <option key={bill.id} value={bill.id}>{bill.bill_number} · {formatMoney(bill.outstanding)}</option>)}
                  </select>
                  <button className="link small" onClick={() => void applyNote(note)}>Apply</button>
                </>}</td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
      </section>
    </div>
  );
}
