import { useEffect, useState } from "react";
import { ApiError, Me, orderApprovalApi, OrderApprovalRule } from "./api";

export function OrderApprovalSettings({ me }: { me: Me }) {
  const [rules, setRules] = useState<OrderApprovalRule[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canManage = me.permissions.includes("orders.edit");

  async function load() {
    try { setRules((await orderApprovalApi.rules()).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load order approval rules."); }
  }
  useEffect(() => { void load(); }, []);

  async function save() {
    setError(null); setNotice(null);
    try {
      await orderApprovalApi.saveRules(rules.map((rule) => ({
        name: rule.name, min_amount: rule.min_amount, max_amount: rule.max_amount, active: rule.active,
      })));
      setNotice("Order approval rules saved."); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the rules."); }
  }

  return (
    <div className="subsection">
      <div className="card-head"><div><h4>Order approval and credit holds</h4><p className="muted">Orders matching an active amount band need approval. Orders above the customer credit limit are held even without a rule.</p></div></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {rules.length === 0 ? <p className="muted">No approval bands configured.</p> : (
        <div className="table-wrap"><table>
          <thead><tr><th>Name</th><th className="num">From</th><th className="num">To</th><th>Active</th></tr></thead>
          <tbody>{rules.map((rule, index) => (
            <tr key={rule.id}><td><input value={rule.name} disabled={!canManage} onChange={(event) => setRules(rules.map((row, i) => i === index ? { ...row, name: event.target.value } : row))} /></td>
              <td className="num"><input value={rule.min_amount} disabled={!canManage} onChange={(event) => setRules(rules.map((row, i) => i === index ? { ...row, min_amount: event.target.value } : row))} /></td>
              <td className="num"><input value={rule.max_amount} placeholder="No limit" disabled={!canManage} onChange={(event) => setRules(rules.map((row, i) => i === index ? { ...row, max_amount: event.target.value } : row))} /></td>
              <td><input type="checkbox" checked={rule.active} disabled={!canManage} onChange={(event) => setRules(rules.map((row, i) => i === index ? { ...row, active: event.target.checked } : row))} /></td></tr>
          ))}</tbody>
        </table></div>
      )}
      {canManage && (
        <div className="form-actions">
          <button className="btn btn-ghost btn-sm" type="button" onClick={() => setRules([...rules, { id: crypto.randomUUID(), name: "", min_amount: "0", max_amount: "", active: true }])}>Add rule</button>
          <button className="btn btn-primary btn-sm" type="button" onClick={() => void save()} disabled={rules.length === 0}>Save rules</button>
        </div>
      )}
    </div>
  );
}
