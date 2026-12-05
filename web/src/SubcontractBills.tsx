import { FormEvent, useEffect, useState } from "react";
import { ApiError, Me, OutsourcedOperation, SubcontractBill, SubcontractQuality, subcontractApi } from "./api";
import { addDaysISO, formatMoney, todayISO } from "./format";

export function SubcontractBills({ me }: { me: Me }) {
  const [operations, setOperations] = useState<OutsourcedOperation[]>([]);
  const [bills, setBills] = useState<SubcontractBill[]>([]);
  const [quality, setQuality] = useState<SubcontractQuality[]>([]);
  const [form, setForm] = useState({ outsourced_operation_id: "", bill_number: "", bill_date: todayISO(), invoice_quantity: "", invoice_amount: "", notes: "" });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canEdit = me.permissions.includes("procurement.edit");

  async function load() {
    try {
      const [opRes, billRes, qualityRes] = await Promise.all([
        subcontractApi.operations(), subcontractApi.bills(), subcontractApi.quality(addDaysISO(-90), todayISO()),
      ]);
      setOperations(opRes.data); setBills(billRes.data); setQuality(qualityRes.data.suppliers);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load subcontract data."); }
  }
  useEffect(() => { void load(); }, []);

  async function create(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      await subcontractApi.createBill(form);
      setNotice("Subcontract bill recorded.");
      setForm({ ...form, bill_number: "", invoice_quantity: "", invoice_amount: "", notes: "" });
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record the bill."); }
  }

  async function reconcile(bill: SubcontractBill) {
    setError(null); setNotice(null);
    try {
      const result = await subcontractApi.reconcile(bill.id);
      setNotice(`${bill.bill_number}: ${result.data.status}. Expected ${formatMoney(result.data.expected_amount)}, variance ${formatMoney(result.data.amount_variance)}.`);
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not reconcile the bill."); }
  }

  return (
    <div className="stack">
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      <section className="card">
        <div className="card-head"><div><h3>Subcontract vendor quality</h3><p className="muted">Rejection rate, turnaround and bill variance over the last 90 days.</p></div></div>
        {quality.length === 0 ? <p className="muted">No outsourced operations in this period.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Supplier</th><th className="num">Jobs</th><th className="num">Sent</th><th className="num">Accepted</th><th className="num">Rejection</th><th className="num">Turnaround</th><th className="num">Bill variance</th></tr></thead>
            <tbody>{quality.map((row) => (
              <tr key={row.supplier_id}><td><strong>{row.name}</strong><div className="muted small mono">{row.code}</div></td>
                <td className="num">{row.jobs}</td><td className="num">{row.sent_quantity}</td><td className="num">{row.accepted_quantity}</td>
                <td className="num">{row.rejection_percent}%</td><td className="num">{row.average_turnaround_days} d</td>
                <td className={`num ${Number(row.bill_variance) > 0 ? "text-danger" : ""}`}>{formatMoney(row.bill_variance)}<div className="muted small">{row.disputed_bills} disputed</div></td></tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Subcontract bills</h3><p className="muted">{bills.length} bill{bills.length === 1 ? "" : "s"} recorded</p></div></div>
        {bills.length === 0 ? <p className="muted">No subcontract bills yet.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Bill</th><th>Supplier</th><th className="num">Invoice qty</th><th className="num">Amount</th><th className="num">Expected</th><th className="num">Variance</th><th>Status</th><th /></tr></thead>
            <tbody>{bills.map((bill) => (
              <tr key={bill.id}><td className="mono">{bill.bill_number}<div className="muted small">{bill.work_order_number}</div></td>
                <td>{bill.supplier_name}</td><td className="num">{bill.invoice_quantity}</td><td className="num">{formatMoney(bill.invoice_amount)}</td>
                <td className="num">{formatMoney(bill.expected_amount)}</td>
                <td className={`num ${Number(bill.amount_variance) !== 0 ? "text-danger" : ""}`}>{formatMoney(bill.amount_variance)}</td>
                <td><span className={`badge ${bill.status === "matched" ? "badge-success" : bill.status === "disputed" ? "badge-danger" : "badge-warning"}`}>{bill.status}</span></td>
                <td>{canEdit && bill.status !== "approved" && <button className="link small" onClick={() => void reconcile(bill)}>Reconcile</button>}</td></tr>
            ))}</tbody>
          </table></div>
        )}
        {canEdit && (
          <form className="stack" onSubmit={create}>
            <div className="form-grid">
              <label>Outsourced operation<select value={form.outsourced_operation_id} onChange={(event) => setForm({ ...form, outsourced_operation_id: event.target.value })} required>
                <option value="">Select operation</option>{operations.map((op) => <option key={op.id} value={op.id}>{op.work_order_number} · {op.operation} · {op.supplier_name}</option>)}
              </select></label>
              <label>Bill number<input value={form.bill_number} onChange={(event) => setForm({ ...form, bill_number: event.target.value })} required /></label>
              <label>Bill date<input type="date" value={form.bill_date} onChange={(event) => setForm({ ...form, bill_date: event.target.value })} required /></label>
              <label>Invoice quantity<input value={form.invoice_quantity} onChange={(event) => setForm({ ...form, invoice_quantity: event.target.value })} required /></label>
              <label>Invoice amount<input value={form.invoice_amount} onChange={(event) => setForm({ ...form, invoice_amount: event.target.value })} required /></label>
              <label>Notes<input value={form.notes} onChange={(event) => setForm({ ...form, notes: event.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit">Record bill</button></div>
          </form>
        )}
      </section>
    </div>
  );
}
