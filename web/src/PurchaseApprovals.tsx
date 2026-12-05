import { useEffect, useState } from "react";
import { ApiError, Me, opsApi, PurchaseApprovalRule, PurchaseApprovalStep, PurchaseOrder, purchaseApprovalApi } from "./api";
import { formatMoney } from "./format";

type Props = { me: Me; orders: PurchaseOrder[]; onChanged?: () => void };

export function PurchaseApprovals({ me, orders, onChanged }: Props) {
  const [rules, setRules] = useState<PurchaseApprovalRule[]>([]);
  const [steps, setSteps] = useState<Record<string, PurchaseApprovalStep[]>>({});
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canApprove = me.permissions.includes("procurement.approve");

  async function load() {
    try {
      const ruleRes = await purchaseApprovalApi.rules();
      setRules(ruleRes.data);
      const pending = orders.filter((order) => order.status === "pending_approval");
      const entries = await Promise.all(pending.map(async (order) => [order.id, (await purchaseApprovalApi.steps(order.id).catch(() => ({ data: [] }))).data] as const));
      setSteps(Object.fromEntries(entries));
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load approval data."); }
  }
  useEffect(() => { void load(); }, [orders]);

  async function saveRules() {
    setError(null); setNotice(null);
    try {
      await purchaseApprovalApi.saveRules(rules.map((rule) => ({
        name: rule.name, min_amount: rule.min_amount, max_amount: rule.max_amount,
        min_approvals: Number(rule.min_approvals), active: rule.active,
      })));
      setNotice("Approval matrix saved.");
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the matrix."); }
  }

  async function approve(order: PurchaseOrder) {
    setError(null); setNotice(null);
    try {
      const result = await opsApi.purchaseOrderAction(order.id, "approve");
      const status = (result.data as PurchaseOrder).status;
      setNotice(`Approval recorded for ${order.po_number}: ${status === "approved" ? "fully approved" : "waiting for another approver"}.`);
      await load(); onChanged?.();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not approve the purchase order."); }
  }

  function addRule() {
    setRules([...rules, { id: crypto.randomUUID(), name: "", min_amount: "0", max_amount: "", min_approvals: 1, active: true }]);
  }

  const pending = orders.filter((order) => order.status === "pending_approval");

  return (
    <div className="stack">
      <section className="card">
        <div className="card-head"><div><h3>Approval matrix</h3><p className="muted">Purchase orders matching a band require the configured number of sequential approvals.</p></div>{canApprove && <button className="btn btn-ghost btn-sm" type="button" onClick={addRule}>Add rule</button>}</div>
        {error && <div className="alert alert-error">{error}</div>}
        {notice && <div className="alert alert-success">{notice}</div>}
        {rules.length === 0 ? <p className="muted">No approval bands configured. Purchase orders keep the single-approval flow.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Name</th><th className="num">From</th><th className="num">To</th><th className="num">Approvals</th><th>Active</th></tr></thead>
            <tbody>{rules.map((rule, index) => (
              <tr key={rule.id}>
                <td><input value={rule.name} disabled={!canApprove} onChange={(event) => setRules(rules.map((row, i) => i === index ? { ...row, name: event.target.value } : row))} /></td>
                <td className="num"><input value={rule.min_amount} disabled={!canApprove} onChange={(event) => setRules(rules.map((row, i) => i === index ? { ...row, min_amount: event.target.value } : row))} /></td>
                <td className="num"><input value={rule.max_amount} placeholder="No limit" disabled={!canApprove} onChange={(event) => setRules(rules.map((row, i) => i === index ? { ...row, max_amount: event.target.value } : row))} /></td>
                <td className="num"><input type="number" min={1} max={5} value={rule.min_approvals} disabled={!canApprove} onChange={(event) => setRules(rules.map((row, i) => i === index ? { ...row, min_approvals: Number(event.target.value) } : row))} /></td>
                <td><input type="checkbox" checked={rule.active} disabled={!canApprove} onChange={(event) => setRules(rules.map((row, i) => i === index ? { ...row, active: event.target.checked } : row))} /></td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
        {canApprove && rules.length > 0 && <div className="form-actions"><button className="btn btn-primary btn-sm" type="button" onClick={() => void saveRules()}>Save matrix</button></div>}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Pending purchase approvals</h3><p className="muted">{pending.length} order{pending.length === 1 ? "" : "s"} awaiting approval.</p></div></div>
        {pending.length === 0 ? <p className="muted">No purchase orders are waiting for approval.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Order</th><th>Supplier</th><th className="num">Total</th><th>Steps</th><th /></tr></thead>
            <tbody>{pending.map((order) => {
              const orderSteps = steps[order.id] ?? [];
              const approved = orderSteps.filter((step) => step.status === "approved").length;
              return (
                <tr key={order.id}>
                  <td className="mono">{order.po_number}</td><td>{order.supplier_name}</td>
                  <td className="num">{formatMoney(order.grand_total)}</td>
                  <td>{orderSteps.length === 0 ? "Single approval" : `${approved}/${orderSteps.length} approved`}</td>
                  <td>{canApprove && <button className="btn btn-primary btn-sm" onClick={() => void approve(order)}>Approve next step</button>}</td>
                </tr>
              );
            })}</tbody>
          </table></div>
        )}
      </section>
    </div>
  );
}
