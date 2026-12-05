import { FormEvent, useEffect, useState } from "react";
import { advanceApi, ApiError, Customer, CustomerAdvance, Invoice, Me, salesApi } from "./api";
import { formatDate, formatMoney, todayISO } from "./format";

type Props = { me: Me; customers: Customer[] };

export function CustomerAdvances({ me, customers }: Props) {
  const [advances, setAdvances] = useState<CustomerAdvance[]>([]);
  const [form, setForm] = useState({ customer_id: "", receipt_date: todayISO(), amount: "", method: "bank_transfer", notes: "" });
  const [applyFor, setApplyFor] = useState<string | null>(null);
  const [applyInvoices, setApplyInvoices] = useState<Invoice[]>([]);
  const [applyForm, setApplyForm] = useState({ invoice_id: "", amount: "" });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canPost = me.permissions.includes("billing.post");

  const load = () => advanceApi.list().then((result) => setAdvances(result.data)).catch(() => undefined);
  useEffect(() => { void load(); }, []);

  async function create(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      await salesApi.createReceipt({ ...form, advance: true });
      setForm({ ...form, amount: "", notes: "" });
      await load();
      setNotice("Advance recorded.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record the advance.");
    }
  }

  async function openApply(advance: CustomerAdvance) {
    setError(null); setNotice(null); setApplyFor(advance.id); setApplyForm({ invoice_id: "", amount: advance.available });
    try {
      const result = await salesApi.invoices(`?customer_id=${advance.customer_id}&limit=100`);
      setApplyInvoices(result.data.filter((invoice) => Number(invoice.outstanding ?? 0) > 0));
    } catch {
      setApplyInvoices([]);
    }
  }

  async function apply(advance: CustomerAdvance) {
    setError(null); setNotice(null);
    try {
      const result = await advanceApi.apply(advance.id, applyForm.invoice_id, applyForm.amount);
      setNotice(`Applied ${formatMoney(result.data.applied)}. Invoice paid ${formatMoney(result.data.invoice_paid)}.`);
      setApplyFor(null);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not apply the advance.");
    }
  }

  return (
    <section className="card">
      <div className="card-head"><div><h3>Customer advances</h3><p className="muted">Prepayments with an unapplied balance. Apply them to open invoices when work is billed.</p></div><span className="badge badge-info">{advances.length}</span></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {advances.length === 0 ? <p className="muted">No unapplied customer advances.</p> : (
        <ul className="compact-list">
          {advances.map((advance) => (
            <li key={advance.id}>
              <div>
                <strong>{advance.customer_name}</strong>
                <span className="muted small"> · {advance.receipt_number} · {formatDate(advance.receipt_date)}</span>
                <div className="muted small">Received {formatMoney(advance.amount)} · available <strong>{formatMoney(advance.available)}</strong></div>
                {applyFor === advance.id && (
                  <div className="inline-form">
                    <label>Invoice<select value={applyForm.invoice_id} onChange={(event) => setApplyForm({ ...applyForm, invoice_id: event.target.value })}>
                      <option value="">Select open invoice</option>
                      {applyInvoices.map((invoice) => <option key={invoice.id} value={invoice.id}>{invoice.invoice_number} · outstanding {formatMoney(invoice.outstanding)}</option>)}
                    </select></label>
                    <label>Amount<input inputMode="decimal" value={applyForm.amount} onChange={(event) => setApplyForm({ ...applyForm, amount: event.target.value })} /></label>
                    <button className="btn btn-primary btn-sm" type="button" disabled={!applyForm.invoice_id || !applyForm.amount} onClick={() => void apply(advance)}>Apply</button>
                    <button className="btn btn-ghost btn-sm" type="button" onClick={() => setApplyFor(null)}>Cancel</button>
                  </div>
                )}
              </div>
              {canPost && applyFor !== advance.id && <button className="link small" onClick={() => void openApply(advance)}>Apply to invoice</button>}
            </li>
          ))}
        </ul>
      )}
      {canPost && (
        <form className="inline-form" onSubmit={create}>
          <label>Customer<select value={form.customer_id} onChange={(event) => setForm({ ...form, customer_id: event.target.value })} required>
            <option value="">Select customer</option>
            {customers.map((customer) => <option key={customer.id} value={customer.id}>{customer.name}</option>)}
          </select></label>
          <label>Date<input type="date" value={form.receipt_date} onChange={(event) => setForm({ ...form, receipt_date: event.target.value })} required /></label>
          <label>Amount<input inputMode="decimal" value={form.amount} onChange={(event) => setForm({ ...form, amount: event.target.value })} required /></label>
          <label>Method<select value={form.method} onChange={(event) => setForm({ ...form, method: event.target.value })}>
            <option value="bank_transfer">Bank transfer</option><option value="upi">UPI</option><option value="cash">Cash</option><option value="cheque">Cheque</option><option value="card">Card</option><option value="other">Other</option>
          </select></label>
          <label className="grow">Notes<input value={form.notes} onChange={(event) => setForm({ ...form, notes: event.target.value })} /></label>
          <button className="btn btn-ghost btn-sm" type="submit">Record advance</button>
        </form>
      )}
    </section>
  );
}
