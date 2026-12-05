import { FormEvent, useEffect, useState } from "react";
import { ApiError, PortalCart, PortalSummary, portalApi } from "./api";
import { formatMoney } from "./format";

export function PortalCarts({ summary }: { summary: PortalSummary }) {
  const [carts, setCarts] = useState<PortalCart[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [showForm, setShowForm] = useState(false);
  const [form, setForm] = useState({
    account_id: summary.suppliers[0]?.account_id ?? "", name: "Saved cart",
    description: "", quantity: "1", unit_price: "", tax_rate: "0",
  });

  async function load() {
    setError(null);
    try { setCarts((await portalApi.carts()).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load saved carts."); }
  }
  useEffect(() => { void load(); }, []);

  async function create(event: FormEvent) {
    event.preventDefault(); setBusy(true); setError(null); setNotice(null);
    try {
      await portalApi.createCart({
        account_id: form.account_id, name: form.name,
        lines: [{ description: form.description, quantity: form.quantity, unit_price: form.unit_price, tax_rate: form.tax_rate }],
      });
      setNotice("Cart saved.");
      setShowForm(false);
      setForm({ ...form, description: "", quantity: "1", unit_price: "", tax_rate: "0" });
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the cart."); }
    finally { setBusy(false); }
  }

  async function convert(cart: PortalCart) {
    setBusy(true); setError(null); setNotice(null);
    try {
      const result = await portalApi.convertCart(cart.id);
      setNotice(`Draft order ${result.data.order_number} created. The supplier will review it.`);
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the draft order."); }
    finally { setBusy(false); }
  }

  async function remove(cart: PortalCart) {
    if (!window.confirm(`Delete saved cart “${cart.name}”?`)) return;
    setBusy(true); setError(null);
    try { await portalApi.deleteCart(cart.id); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete the cart."); }
    finally { setBusy(false); }
  }

  return (
    <div className="page-stack">
      <section className="card">
        <div className="card-head">
          <div><h3>Saved carts</h3><p className="muted">Keep a repeat order ready and turn it into a draft order when you need it.</p></div>
          <button className="btn btn-primary" onClick={() => setShowForm((value) => !value)}>{showForm ? "Close" : "New cart"}</button>
        </div>
        {error && <div className="alert alert-error" role="alert">{error}</div>}
        {notice && <div className="alert alert-success">{notice}</div>}
        {showForm && (
          <form className="inline-form" onSubmit={create}>
            <label>Supplier<select value={form.account_id} onChange={(event) => setForm({ ...form, account_id: event.target.value })} required>
              {summary.suppliers.map((supplier) => <option key={supplier.account_id} value={supplier.account_id}>{supplier.display_name || supplier.business_name}</option>)}
            </select></label>
            <label>Cart name<input value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} required /></label>
            <label className="grow">Line description<input value={form.description} onChange={(event) => setForm({ ...form, description: event.target.value })} placeholder="Item or service" required /></label>
            <label>Qty<input inputMode="decimal" value={form.quantity} onChange={(event) => setForm({ ...form, quantity: event.target.value })} required /></label>
            <label>Unit price<input inputMode="decimal" value={form.unit_price} onChange={(event) => setForm({ ...form, unit_price: event.target.value })} /></label>
            <label>Tax %<input inputMode="decimal" value={form.tax_rate} onChange={(event) => setForm({ ...form, tax_rate: event.target.value })} /></label>
            <button className="btn btn-primary" type="submit" disabled={busy || !form.account_id}>Save cart</button>
          </form>
        )}
        {carts.length === 0 ? <p className="muted">No saved carts yet. You can save any previous order as a cart from its detail view.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Cart</th><th>Supplier</th><th className="num">Lines</th><th className="num">Estimated value</th><th>Status</th><th /></tr></thead>
            <tbody>{carts.map((cart) => (
              <tr key={cart.id}><td><strong>{cart.name}</strong>{cart.notes && <div className="muted small">{cart.notes}</div>}</td>
                <td>{cart.supplier_name}</td><td className="num">{cart.line_count}</td>
                <td className="num">{formatMoney(cart.subtotal, cart.currency)}</td>
                <td><span className={`badge ${cart.status === "ordered" ? "badge-success" : "badge-info"}`}>{cart.status}</span></td>
                <td className="row-actions">
                  {cart.status === "active" && <button className="link small" onClick={() => void convert(cart)} disabled={busy}>Create draft order</button>}
                  <button className="link small" onClick={() => void remove(cart)} disabled={busy}>Delete</button>
                </td></tr>
            ))}</tbody>
          </table></div>
        )}
      </section>
    </div>
  );
}
