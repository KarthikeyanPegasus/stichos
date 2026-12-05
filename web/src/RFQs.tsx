import { FormEvent, useEffect, useState } from "react";
import { ApiError, Material, Me, RFQ, rfqApi, RFQDetail, Supplier } from "./api";
import { formatDate, formatMoney, todayISO } from "./format";

type Props = { me: Me; suppliers: Supplier[]; materials: Material[]; onChanged?: () => void };

export function RFQs({ me, suppliers, materials, onChanged }: Props) {
  const [rfqs, setRfqs] = useState<RFQ[]>([]);
  const [selected, setSelected] = useState<RFQDetail | null>(null);
  const [comparison, setComparison] = useState<Record<string, string>>({});
  const [form, setForm] = useState({ title: "", due_date: todayISO(), material_id: "", quantity: "1", target_price: "" });
  const [quoteForm, setQuoteForm] = useState({ supplier_id: "", lead_time_days: "7", currency: "INR", rates: {} as Record<string, string> });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canCreate = me.permissions.includes("procurement.create");
  const canEdit = me.permissions.includes("procurement.edit");
  const canApprove = me.permissions.includes("procurement.approve");

  async function load() {
    try { setRfqs((await rfqApi.list()).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load RFQs."); }
  }
  useEffect(() => { void load(); }, []);

  async function open(rfq: RFQ) {
    setError(null);
    try {
      setSelected((await rfqApi.get(rfq.id)).data);
      const cmp = (await rfqApi.comparison(rfq.id)).data;
      setComparison(Object.fromEntries(cmp.lines.map((line) => [line.rfq_line_id, line.best_unit_rate])));
      setQuoteForm({ supplier_id: "", lead_time_days: "7", currency: "INR", rates: {} });
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load the RFQ."); }
  }

  async function create(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      const result = await rfqApi.create({ title: form.title, due_date: form.due_date,
        lines: [{ material_id: form.material_id, description: "RFQ material",
          quantity: form.quantity, target_price: form.target_price }] });
      setNotice(`RFQ ${result.data.rfq_number} created.`);
      setForm({ ...form, title: "", target_price: "" });
      await load(); onChanged?.();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the RFQ."); }
  }

  async function addQuote(event: FormEvent) {
    event.preventDefault();
    if (!selected) return;
    setError(null); setNotice(null);
    try {
      await rfqApi.quote(selected.id, { supplier_id: quoteForm.supplier_id, lead_time_days: Number(quoteForm.lead_time_days) || 0,
        currency: quoteForm.currency, lines: selected.lines.map((line) => ({
          rfq_line_id: line.id, unit_rate: quoteForm.rates[line.id] || "0", tax_rate: "0",
        })) });
      setNotice("Supplier quote recorded.");
      await open(selected as unknown as RFQ);
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the quote."); }
  }

  async function award(quoteID: string) {
    if (!selected) return;
    setError(null); setNotice(null);
    try { await rfqApi.award(selected.id, quoteID); setNotice("RFQ awarded."); await open(selected as unknown as RFQ); await load(); onChanged?.(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not award the quote."); }
  }

  return (
    <div className="stack">
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      <section className="card">
        <div className="card-head"><div><h3>RFQs</h3><p className="muted">{rfqs.length} request{rfqs.length === 1 ? "" : "s"} for quotation</p></div></div>
        {rfqs.length === 0 ? <p className="muted">No RFQs created.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>RFQ</th><th>Title</th><th>Due</th><th className="num">Lines</th><th className="num">Quotes</th><th>Status</th><th /></tr></thead>
            <tbody>{rfqs.map((rfq) => (
              <tr key={rfq.id}><td className="mono">{rfq.rfq_number}</td><td>{rfq.title}</td>
                <td>{formatDate(rfq.due_date)}</td><td className="num">{rfq.lines}</td><td className="num">{rfq.quotes}</td>
                <td><span className={`badge ${rfq.status === "awarded" ? "badge-success" : rfq.status === "cancelled" ? "badge-danger" : "badge-warning"}`}>{rfq.status}</span></td>
                <td><button className="link small" onClick={() => void open(rfq)}>Open</button></td></tr>
            ))}</tbody>
          </table></div>
        )}
        {canCreate && (
          <form className="inline-form" onSubmit={create}>
            <label>Title<input value={form.title} onChange={(event) => setForm({ ...form, title: event.target.value })} required /></label>
            <label>Due<input type="date" value={form.due_date} onChange={(event) => setForm({ ...form, due_date: event.target.value })} required /></label>
            <label>Material<select value={form.material_id} onChange={(event) => setForm({ ...form, material_id: event.target.value })} required>
              <option value="">Select material</option>{materials.map((material) => <option key={material.id} value={material.id}>{material.name}</option>)}
            </select></label>
            <label>Quantity<input value={form.quantity} onChange={(event) => setForm({ ...form, quantity: event.target.value })} required /></label>
            <label>Target price<input value={form.target_price} onChange={(event) => setForm({ ...form, target_price: event.target.value })} /></label>
            <button className="btn btn-primary btn-sm" type="submit">Create RFQ</button>
          </form>
        )}
      </section>

      {selected && (
        <section className="card">
          <div className="card-head"><div><h3>{selected.rfq_number} · {selected.title}</h3><p className="muted">Due {formatDate(selected.due_date)} · status {selected.status}</p></div><button className="btn btn-ghost btn-sm" onClick={() => setSelected(null)}>Close</button></div>
          <div className="table-wrap"><table>
            <thead><tr><th>Material</th><th className="num">Quantity</th><th className="num">Target</th><th className="num">Best rate</th></tr></thead>
            <tbody>{selected.lines.map((line) => (
              <tr key={line.id}><td>{line.material_name}<div className="muted small">{line.description}</div></td>
                <td className="num">{line.quantity} {line.unit}</td><td className="num">{formatMoney(line.target_price)}</td>
                <td className="num">{comparison[line.id] ? formatMoney(comparison[line.id]) : "—"}</td></tr>
            ))}</tbody>
          </table></div>
          <div className="subsection">
            <h4>Quotes</h4>
            {selected.quotes.length === 0 ? <p className="muted">No quotes received.</p> : (
              <div className="table-wrap"><table>
                <thead><tr><th>Supplier</th><th>Date</th><th className="num">Lead days</th><th>Terms</th><th className="num">Total</th><th>Status</th><th /></tr></thead>
                <tbody>{selected.quotes.map((quote) => (
                  <tr key={quote.id}><td>{quote.supplier_name}</td><td>{formatDate(quote.quote_date)}</td>
                    <td className="num">{quote.lead_time_days}</td><td>{quote.payment_terms || "—"}</td>
                    <td className="num">{formatMoney(quote.total)}</td><td>{quote.status}</td>
                    <td>{canApprove && quote.status === "received" && selected.status !== "awarded" && <button className="link small" onClick={() => void award(quote.id)}>Award</button>}</td></tr>
                ))}</tbody>
              </table></div>
            )}
          </div>
          {canEdit && selected.status !== "awarded" && selected.status !== "cancelled" && (
            <form className="stack" onSubmit={addQuote}>
              <div className="form-grid">
                <label>Supplier<select value={quoteForm.supplier_id} onChange={(event) => setQuoteForm({ ...quoteForm, supplier_id: event.target.value })} required>
                  <option value="">Select supplier</option>{suppliers.map((supplier) => <option key={supplier.id} value={supplier.id}>{supplier.name}</option>)}
                </select></label>
                <label>Lead days<input type="number" value={quoteForm.lead_time_days} onChange={(event) => setQuoteForm({ ...quoteForm, lead_time_days: event.target.value })} /></label>
                <label>Currency<input value={quoteForm.currency} onChange={(event) => setQuoteForm({ ...quoteForm, currency: event.target.value.toUpperCase() })} maxLength={3} /></label>
              </div>
              {selected.lines.map((line) => (
                <label key={line.id}>{line.material_name} unit rate
                  <input inputMode="decimal" value={quoteForm.rates[line.id] ?? ""} onChange={(event) => setQuoteForm({ ...quoteForm, rates: { ...quoteForm.rates, [line.id]: event.target.value } })} required />
                </label>
              ))}
              <div className="form-actions"><button className="btn btn-primary" type="submit">Add supplier quote</button></div>
            </form>
          )}
        </section>
      )}
    </div>
  );
}
