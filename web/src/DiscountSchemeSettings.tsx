import { FormEvent, useEffect, useState } from "react";
import { ApiError, DiscountScheme, Me, discountSchemeApi } from "./api";

export function DiscountSchemeSettings({ me }: { me: Me }) {
  const [schemes, setSchemes] = useState<DiscountScheme[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [form, setForm] = useState({ code: "", name: "", discount_type: "percent", discount_value: "", min_subtotal: "0", active: true });
  const canManage = me.permissions.includes("orders.edit");

  async function load() {
    try { setSchemes((await discountSchemeApi.list()).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load discount schemes."); }
  }
  useEffect(() => { void load(); }, []);

  async function save(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      await discountSchemeApi.save(form);
      setNotice(`Scheme ${form.code.toUpperCase()} saved.`);
      setForm({ code: "", name: "", discount_type: "percent", discount_value: "", min_subtotal: "0", active: true });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the scheme.");
    }
  }

  async function remove(scheme: DiscountScheme) {
    try { await discountSchemeApi.remove(scheme.id); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete the scheme."); }
  }

  return (
    <div className="subsection">
      <div className="card-head"><div><h4>Discount schemes</h4><p className="muted">Reusable order-level schemes. Apply a scheme code when creating an order or invoice.</p></div><span className="badge badge-info">{schemes.length}</span></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {schemes.length > 0 && (
        <div className="table-wrap"><table>
          <thead><tr><th>Code</th><th>Name</th><th>Type</th><th className="num">Value</th><th className="num">Min subtotal</th><th>Active</th><th /></tr></thead>
          <tbody>{schemes.map((scheme) => (
            <tr key={scheme.id}><td>{scheme.code}</td><td>{scheme.name}</td><td>{scheme.discount_type}</td>
              <td className="num">{scheme.discount_value}{scheme.discount_type === "percent" ? "%" : ""}</td>
              <td className="num">{scheme.min_subtotal}</td><td>{scheme.active ? "Yes" : "No"}</td>
              <td>{canManage && <button className="link small" onClick={() => void remove(scheme)}>Delete</button>}</td></tr>
          ))}</tbody>
        </table></div>
      )}
      {canManage && (
        <form className="inline-form" onSubmit={save}>
          <label>Code<input value={form.code} onChange={(event) => setForm({ ...form, code: event.target.value })} placeholder="EARLY10" required /></label>
          <label>Name<input value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} placeholder="Early bird" required /></label>
          <label>Type<select value={form.discount_type} onChange={(event) => setForm({ ...form, discount_type: event.target.value })}>
            <option value="percent">Percent</option><option value="fixed">Fixed</option>
          </select></label>
          <label>Value<input inputMode="decimal" value={form.discount_value} onChange={(event) => setForm({ ...form, discount_value: event.target.value })} required /></label>
          <label>Min subtotal<input inputMode="decimal" value={form.min_subtotal} onChange={(event) => setForm({ ...form, min_subtotal: event.target.value })} /></label>
          <label className="checkbox"><input type="checkbox" checked={form.active} onChange={(event) => setForm({ ...form, active: event.target.checked })} /> Active</label>
          <button className="btn btn-primary btn-sm" type="submit">Save scheme</button>
        </form>
      )}
    </div>
  );
}
