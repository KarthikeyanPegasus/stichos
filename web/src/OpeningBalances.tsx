import { FormEvent, useEffect, useState } from "react";
import { api, ApiError, Customer, Material, Me, OpeningBalance, openingBalanceApi, opsApi, Supplier } from "./api";
import { formatDate, formatMoney, todayISO } from "./format";

type Props = { me: Me };

export function OpeningBalances({ me }: Props) {
  const [balance, setBalance] = useState<OpeningBalance | null>(null);
  const [materials, setMaterials] = useState<Material[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [suppliers, setSuppliers] = useState<Supplier[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [createForm, setCreateForm] = useState({ as_of_date: todayISO(), notes: "" });
  const [lineForm, setLineForm] = useState({
    category: "stock", material_id: "", customer_id: "", supplier_id: "",
    quantity: "", unit_cost: "", amount: "", reference: "", notes: "",
  });

  const canManage = me.permissions.includes("settings.manage");

  useEffect(() => {
    openingBalanceApi.current().then((result) => setBalance(result.data)).catch(() => undefined);
    opsApi.materials().then((result) => setMaterials(result.data)).catch(() => undefined);
    api.customers("?limit=200").then((result) => setCustomers(result.data)).catch(() => undefined);
    opsApi.suppliers().then((result) => setSuppliers(result.data)).catch(() => undefined);
  }, []);

  async function createBalance(event: FormEvent) {
    event.preventDefault();
    setSaving(true); setError(null); setNotice(null);
    try {
      setBalance((await openingBalanceApi.create(createForm.as_of_date, createForm.notes)).data);
      setNotice("Opening balance draft ready. Add stock, receivable and payable lines.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the balance.");
    } finally { setSaving(false); }
  }

  async function addLine(event: FormEvent) {
    event.preventDefault();
    if (!balance) return;
    setSaving(true); setError(null); setNotice(null);
    try {
      setBalance((await openingBalanceApi.addLine(balance.id, lineForm)).data);
      setLineForm({ ...lineForm, material_id: "", customer_id: "", supplier_id: "", quantity: "", unit_cost: "", amount: "", reference: "", notes: "" });
      setNotice("Line added.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the line.");
    } finally { setSaving(false); }
  }

  async function removeLine(lineID: string) {
    if (!balance) return;
    try {
      setBalance((await openingBalanceApi.deleteLine(balance.id, lineID)).data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not remove the line.");
    }
  }

  async function postBalance() {
    if (!balance) return;
    if (!window.confirm("Post these opening balances? Stock lines will create an opening stock transaction and cannot be edited.")) return;
    setSaving(true); setError(null); setNotice(null);
    try {
      setBalance((await openingBalanceApi.post(balance.id)).data);
      setNotice("Opening balances posted.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not post the balance.");
    } finally { setSaving(false); }
  }

  return (
    <section className="card">
      <div className="card-head"><div><h3>Opening balances</h3><p className="muted">Bring stock, receivables and payables across from your previous system.</p></div>{balance && <span className={`badge ${balance.status === "posted" ? "badge-success" : "badge-warning"}`}>{balance.status}</span>}</div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      {!balance ? (
        canManage && (
          <form className="stack" onSubmit={createBalance}>
            <div className="form-grid">
              <label>As of date<input type="date" value={createForm.as_of_date} onChange={(event) => setCreateForm({ ...createForm, as_of_date: event.target.value })} required /></label>
              <label>Notes<input value={createForm.notes} onChange={(event) => setCreateForm({ ...createForm, notes: event.target.value })} placeholder="Migration source" /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Start opening balance</button></div>
          </form>
        )
      ) : (
        <>
          <div className="kpi-grid">
            <div className="kpi"><span className="kpi-label">Stock</span><strong className="kpi-value">{formatMoney(balance.stock_total)}</strong><span className="kpi-hint">{formatDate(balance.as_of_date)}</span></div>
            <div className="kpi"><span className="kpi-label">Receivables</span><strong className="kpi-value">{formatMoney(balance.receivable_total)}</strong><span className="kpi-hint">Customer balances</span></div>
            <div className="kpi"><span className="kpi-label">Payables</span><strong className="kpi-value">{formatMoney(balance.payable_total)}</strong><span className="kpi-hint">Supplier balances</span></div>
          </div>
          {balance.lines.length > 0 && (
            <div className="table-wrap"><table>
              <thead><tr><th>Category</th><th>Party / material</th><th className="num">Quantity</th><th className="num">Unit cost</th><th className="num">Amount</th><th /></tr></thead>
              <tbody>{balance.lines.map((line) => (
                <tr key={line.id}>
                  <td>{line.category}</td>
                  <td>{line.material_name ?? line.customer_name ?? line.supplier_name ?? "—"}</td>
                  <td className="num">{Number(line.quantity).toLocaleString("en-IN")}</td>
                  <td className="num">{formatMoney(line.unit_cost)}</td>
                  <td className="num">{formatMoney(line.amount)}</td>
                  <td>{balance.status === "draft" && canManage && <button className="link small" onClick={() => void removeLine(line.id)}>Remove</button>}</td>
                </tr>
              ))}</tbody>
            </table></div>
          )}
          {balance.status === "draft" && canManage && (
            <>
              <form className="stack" onSubmit={addLine}>
                <div className="form-grid">
                  <label>Category<select value={lineForm.category} onChange={(event) => setLineForm({ ...lineForm, category: event.target.value })}><option value="stock">Stock</option><option value="receivable">Receivable</option><option value="payable">Payable</option></select></label>
                  {lineForm.category === "stock" ? (
                    <>
                      <label>Material<select value={lineForm.material_id} onChange={(event) => setLineForm({ ...lineForm, material_id: event.target.value })} required><option value="">Select material</option>{materials.map((material) => <option key={material.id} value={material.id}>{material.code} · {material.name}</option>)}</select></label>
                      <label>Quantity<input inputMode="decimal" value={lineForm.quantity} onChange={(event) => setLineForm({ ...lineForm, quantity: event.target.value })} required /></label>
                      <label>Unit cost<input inputMode="decimal" value={lineForm.unit_cost} onChange={(event) => setLineForm({ ...lineForm, unit_cost: event.target.value })} required /></label>
                    </>
                  ) : lineForm.category === "receivable" ? (
                    <>
                      <label>Customer<select value={lineForm.customer_id} onChange={(event) => setLineForm({ ...lineForm, customer_id: event.target.value })} required><option value="">Select customer</option>{customers.map((customer) => <option key={customer.id} value={customer.id}>{customer.name}</option>)}</select></label>
                      <label>Amount<input inputMode="decimal" value={lineForm.amount} onChange={(event) => setLineForm({ ...lineForm, amount: event.target.value })} required /></label>
                    </>
                  ) : (
                    <>
                      <label>Supplier<select value={lineForm.supplier_id} onChange={(event) => setLineForm({ ...lineForm, supplier_id: event.target.value })} required><option value="">Select supplier</option>{suppliers.map((supplier) => <option key={supplier.id} value={supplier.id}>{supplier.name}</option>)}</select></label>
                      <label>Amount<input inputMode="decimal" value={lineForm.amount} onChange={(event) => setLineForm({ ...lineForm, amount: event.target.value })} required /></label>
                    </>
                  )}
                  <label>Reference<input value={lineForm.reference} onChange={(event) => setLineForm({ ...lineForm, reference: event.target.value })} /></label>
                </div>
                <div className="form-actions"><button className="btn btn-ghost" type="submit" disabled={saving}>Add line</button></div>
              </form>
              <div className="form-actions"><button className="btn btn-primary" onClick={() => void postBalance()} disabled={saving || balance.lines.length === 0}>{saving ? "Posting…" : "Post opening balances"}</button></div>
            </>
          )}
          {balance.status === "posted" && canManage && (
            <div className="form-actions"><button className="btn btn-ghost" onClick={async () => {
              setError(null);
              try {
                setBalance((await openingBalanceApi.create(todayISO(), "New opening balance")).data);
              } catch (err) { setError(err instanceof ApiError ? err.message : "Could not start a new balance."); }
            }}>Start a new opening balance</button></div>
          )}
        </>
      )}
    </section>
  );
}
