import { FormEvent, useEffect, useState } from "react";
import { ApiError, Customer, Me, Quotation, api, billingExtrasApi } from "./api";
import { addDaysISO, formatDate, formatMoney, humanize, statusTone, todayISO } from "./format";
import { Attachments } from "./Attachments";
import { UnitSelect } from "./UnitSelect";

type Props = {
  me: Me;
  onNavigate: (page: "overview" | "orders" | "quotations" | "calendar" | "customers" | "billing" | "settings") => void;
};

type LineDraft = { description: string; quantity: string; unit: string; unit_rate: string; tax_rate: string };

const newLine = (): LineDraft => ({ description: "", quantity: "1", unit: "pcs", unit_rate: "", tax_rate: "18" });

export function Quotations({ me, onNavigate }: Props) {
  const [quotes, setQuotes] = useState<Quotation[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [showForm, setShowForm] = useState(false);
  const [selected, setSelected] = useState<Quotation | null>(null);
  const [saving, setSaving] = useState(false);

  const [form, setForm] = useState({
    customer_id: "",
    quote_date: todayISO(),
    valid_until: addDaysISO(14),
    notes: "",
  });
  const [lines, setLines] = useState<LineDraft[]>([newLine()]);
  const [receivedDate, setReceivedDate] = useState(todayISO());
  const [promisedDate, setPromisedDate] = useState(addDaysISO(10));

  const canCreate = me.permissions.includes("quotations.create");
  const canEdit = me.permissions.includes("quotations.edit");
  const canOrder = me.permissions.includes("orders.create");

  useEffect(() => {
    void load();
  }, []);

  async function load() {
    setLoading(true);
    setError(null);
    try {
      const [quoteRes, customerRes] = await Promise.all([
        billingExtrasApi.quotations(),
        api.customers("?limit=100"),
      ]);
      setQuotes(quoteRes.data);
      setCustomers(customerRes.data);
      if (!form.customer_id && customerRes.data.length > 0) {
        setForm((prev) => ({ ...prev, customer_id: customerRes.data[0].id }));
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load quotations.");
    } finally {
      setLoading(false);
    }
  }

  async function createQuote(event: FormEvent) {
    event.preventDefault();
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const result = await billingExtrasApi.createQuotation({
        ...form,
        lines,
      });
      setNotice(`Quotation ${result.data.quote_number} created.`);
      setShowForm(false);
      setLines([newLine()]);
      await load();
      setSelected(result.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the quotation.");
    } finally {
      setSaving(false);
    }
  }

  async function openQuote(id: string) {
    try {
      const result = await billingExtrasApi.quotation(id);
      setSelected(result.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load the quotation.");
    }
  }

  async function action(quote: Quotation, next: "send" | "accept" | "reject") {
    setSaving(true);
    setError(null);
    try {
      const result = await billingExtrasApi.quotationAction(quote.id, next);
      setSelected(result.data);
      setNotice(`Quotation ${quote.quote_number} marked ${result.data.status}.`);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update the quotation.");
    } finally {
      setSaving(false);
    }
  }

  async function convert(event: FormEvent) {
    event.preventDefault();
    if (!selected) return;
    setSaving(true);
    setError(null);
    try {
      const result = await billingExtrasApi.convertQuotation(selected.id, receivedDate, promisedDate);
      setNotice(`Quotation ${selected.quote_number} converted to order ${result.data.order_number}.`);
      await openQuote(selected.id);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not convert the quotation.");
    } finally {
      setSaving(false);
    }
  }

  function updateLine(index: number, key: keyof LineDraft, value: string) {
    setLines(lines.map((line, i) => (i === index ? { ...line, [key]: value } : line)));
  }

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="toolbar-filters">
          <button className="btn btn-ghost" onClick={() => onNavigate("orders")}>Sales orders</button>
          <button className="btn btn-ghost" onClick={() => onNavigate("calendar")}>Calendar</button>
        </div>
        {canCreate && <button className="btn btn-primary" onClick={() => setShowForm((v) => !v)}>{showForm ? "Close" : "New quotation"}</button>}
      </section>

      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      {showForm && canCreate && (
        <section className="card">
          <div className="card-head">
            <div>
              <h3>New quotation</h3>
              <p className="muted">Prepare pricing and validity, then send, accept and convert to an order.</p>
            </div>
          </div>
          {customers.length === 0 ? (
            <div className="empty-state">
              <strong>Add a customer first</strong>
              <button className="btn btn-primary" onClick={() => onNavigate("customers")}>Go to customers</button>
            </div>
          ) : (
            <form className="stack" onSubmit={createQuote}>
              <div className="form-grid">
                <label>
                  Customer *
                  <select value={form.customer_id} onChange={(e) => setForm({ ...form, customer_id: e.target.value })} required>
                    {customers.map((customer) => <option key={customer.id} value={customer.id}>{customer.name} ({customer.code})</option>)}
                  </select>
                </label>
                <label>
                  Quote date *
                  <input type="date" value={form.quote_date} onChange={(e) => setForm({ ...form, quote_date: e.target.value })} required />
                </label>
                <label>
                  Valid until *
                  <input type="date" value={form.valid_until} min={form.quote_date} onChange={(e) => setForm({ ...form, valid_until: e.target.value })} required />
                </label>
                <label className="span-2">
                  Notes
                  <textarea rows={2} value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} />
                </label>
              </div>

              <div className="line-editor">
                <div className="line-editor-head">
                  <strong>Quotation lines</strong>
                  <button className="btn btn-ghost btn-sm" type="button" onClick={() => setLines([...lines, newLine()])}>Add line</button>
                </div>
                {lines.map((line, index) => (
                  <div className="line-row" key={index}>
                    <label className="grow">
                      Description
                      <input value={line.description} onChange={(e) => updateLine(index, "description", e.target.value)} required />
                    </label>
                    <label>
                      Qty
                      <input inputMode="decimal" value={line.quantity} onChange={(e) => updateLine(index, "quantity", e.target.value)} required />
                    </label>
                    <label>
                      Unit
                      <UnitSelect value={line.unit} onChange={(value) => updateLine(index, "unit", value)} />
                    </label>
                    <label>
                      Rate
                      <input inputMode="decimal" value={line.unit_rate} onChange={(e) => updateLine(index, "unit_rate", e.target.value)} required />
                    </label>
                    <label>
                      Tax %
                      <input inputMode="decimal" value={line.tax_rate} onChange={(e) => updateLine(index, "tax_rate", e.target.value)} />
                    </label>
                    <button className="btn btn-ghost btn-sm" type="button" onClick={() => setLines(lines.length > 1 ? lines.filter((_, i) => i !== index) : [newLine()])}>Remove</button>
                  </div>
                ))}
              </div>

              <div className="form-actions">
                <button className="btn btn-primary" type="submit" disabled={saving}>{saving ? "Creating…" : "Create quotation"}</button>
                <button className="btn btn-ghost" type="button" onClick={() => setShowForm(false)}>Cancel</button>
              </div>
            </form>
          )}
        </section>
      )}

      {selected && (
        <section className="card">
          <div className="card-head">
            <div>
              <h3>{selected.quote_number} · {selected.customer_name}</h3>
              <p className="muted">
                {formatDate(selected.quote_date)} · valid until {formatDate(selected.valid_until)} ·
                <span className={`badge ${statusTone(selected.display_status)}`}>{humanize(selected.display_status)}</span>
              </p>
            </div>
            <div className="row-actions">
              <a className="btn btn-ghost btn-sm" href={`/api/v1/quotations/${selected.id}/pdf`}>PDF</a>
              <button className="btn btn-ghost btn-sm" onClick={() => setSelected(null)}>Close</button>
            </div>
          </div>

          <div className="detail-grid compact">
            <dt>Total</dt><dd>{formatMoney(selected.grand_total)}</dd>
            <dt>Notes</dt><dd>{selected.notes || "—"}</dd>
            {selected.converted_order_number && <><dt>Converted order</dt><dd className="mono">{selected.converted_order_number}</dd></>}
          </div>

          <div className="table-wrap">
            <table>
              <thead><tr><th>Description</th><th className="num">Qty</th><th className="num">Rate</th><th className="num">Tax</th><th className="num">Total</th></tr></thead>
              <tbody>
                {(selected.lines ?? []).map((line) => (
                  <tr key={line.id}>
                    <td>{line.description}</td>
                    <td className="num">{Number(line.quantity).toLocaleString("en-IN")} {line.unit}</td>
                    <td className="num">{formatMoney(line.unit_rate)}</td>
                    <td className="num">{Number(line.tax_rate)}%</td>
                    <td className="num">{formatMoney(line.line_total)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          {canEdit && (
            <div className="action-panel">
              <div className="row-actions">
                {selected.status === "draft" && <button className="btn btn-primary" onClick={() => void action(selected, "send")} disabled={saving}>Send to customer</button>}
                {selected.status === "sent" && (
                  <>
                    <button className="btn btn-primary" onClick={() => void action(selected, "accept")} disabled={saving}>Mark accepted</button>
                    <button className="btn btn-danger-ghost" onClick={() => void action(selected, "reject")} disabled={saving}>Mark rejected</button>
                  </>
                )}
                {selected.status === "converted" && <button className="btn btn-ghost" onClick={() => onNavigate("orders")}>Open orders</button>}
              </div>
            </div>
          )}

          <Attachments me={me} entityType="quotation" entityId={selected.id} />

          {canEdit && canOrder && ["draft", "sent", "accepted"].includes(selected.status) && (
            <div className="subsection">
              <div className="card-head">
                <div>
                  <h4>Convert to sales order</h4>
                  <p className="muted">Creates a confirmed order with the quotation lines and totals.</p>
                </div>
              </div>
              <form className="inline-form" onSubmit={convert}>
                <label>
                  Received date
                  <input type="date" value={receivedDate} onChange={(e) => setReceivedDate(e.target.value)} required />
                </label>
                <label>
                  Promised delivery
                  <input type="date" value={promisedDate} min={receivedDate} onChange={(e) => setPromisedDate(e.target.value)} required />
                </label>
                <button className="btn btn-primary" type="submit" disabled={saving}>Convert to order</button>
              </form>
            </div>
          )}
        </section>
      )}

      <section className="card">
        <div className="card-head">
          <div>
            <h3>Quotations</h3>
            <p className="muted">{quotes.length} quotation{quotes.length === 1 ? "" : "s"}</p>
          </div>
        </div>
        {loading ? (
          <p className="muted">Loading quotations…</p>
        ) : quotes.length === 0 ? (
          <div className="empty-state">
            <strong>No quotations yet</strong>
            <p>Price a job, set validity, then convert accepted quotes into orders.</p>
            {canCreate && <button className="btn btn-primary" onClick={() => setShowForm(true)}>New quotation</button>}
          </div>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr><th>Quote</th><th>Customer</th><th>Date</th><th>Valid until</th><th>Status</th><th className="num">Amount</th><th /></tr>
              </thead>
              <tbody>
                {quotes.map((quote) => (
                  <tr key={quote.id}>
                    <td className="mono">{quote.quote_number}</td>
                    <td><strong>{quote.customer_name}</strong></td>
                    <td>{formatDate(quote.quote_date)}</td>
                    <td>{formatDate(quote.valid_until)}</td>
                    <td><span className={`badge ${statusTone(quote.display_status)}`}>{humanize(quote.display_status)}</span></td>
                    <td className="num">{formatMoney(quote.grand_total)}</td>
                    <td className="row-actions"><button className="link" onClick={() => void openQuote(quote.id)}>View</button></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}
