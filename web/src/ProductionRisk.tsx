import { useEffect, useState } from "react";
import { ApiError, ProductionRisk as Risk, productionRiskApi } from "./api";
import { formatDate } from "./format";

export function ProductionRisk() {
  const [risk, setRisk] = useState<Risk | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    productionRiskApi.get().then((result) => setRisk(result.data))
      .catch((err) => setError(err instanceof ApiError ? err.message : "Could not load production risk."));
  }, []);

  if (error) return <div className="alert alert-error">{error}</div>;
  if (!risk) return <p className="muted">Loading risk signals…</p>;

  return (
    <div className="stack">
      <section className="card">
        <div className="card-head"><div><h3>At-risk production</h3><p className="muted">Overdue orders, low-progress orders due within 14 days, delayed stages and bottlenecks.</p></div></div>
        <div className="kpi-grid">
          <div className="kpi"><span className="kpi-label">Overdue</span><strong className="kpi-value">{risk.summary.overdue_orders}</strong></div>
          <div className="kpi"><span className="kpi-label">At risk</span><strong className="kpi-value">{risk.summary.at_risk_orders}</strong></div>
          <div className="kpi"><span className="kpi-label">Delayed stages</span><strong className="kpi-value">{risk.summary.delayed_stages}</strong></div>
          <div className="kpi"><span className="kpi-label">Bottlenecks</span><strong className="kpi-value">{risk.summary.bottlenecks}</strong></div>
        </div>
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Orders needing attention</h3></div></div>
        {risk.orders.length === 0 ? <p className="muted">No orders in the risk window.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Order</th><th>Customer</th><th>Due</th><th className="num">Days</th><th className="num">Progress</th><th>Reason</th><th>Severity</th></tr></thead>
            <tbody>{risk.orders.map((order) => (
              <tr key={order.id}>
                <td><strong className="mono">{order.order_number}</strong><div className="muted small">{order.description}</div></td>
                <td>{order.customer_name || "—"}</td><td>{formatDate(order.planned_end)}</td>
                <td className="num">{order.days_left}</td><td className="num">{order.progress_percent}%</td>
                <td>{order.reason}</td><td><span className={`badge ${order.severity === "high" ? "badge-danger" : "badge-warning"}`}>{order.severity}</span></td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Delayed stages</h3></div></div>
        {risk.stages.length === 0 ? <p className="muted">No delayed stages.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Order</th><th>Stage</th><th>Worker</th><th>Planned end</th><th className="num">Days late</th><th className="num">Progress</th><th /></tr></thead>
            <tbody>{risk.stages.map((stage) => (
              <tr key={stage.id}><td className="mono">{stage.order_number}</td><td>{stage.name}</td>
                <td>{stage.assigned_worker}</td><td>{formatDate(stage.planned_end)}</td>
                <td className="num">{stage.days_late}</td><td className="num">{stage.progress_percent}%</td>
                <td><span className={`badge ${stage.severity === "high" ? "badge-danger" : "badge-warning"}`}>{stage.severity}</span></td></tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Bottlenecks</h3></div></div>
        {risk.bottlenecks.length === 0 ? <p className="muted">No bottlenecks detected.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Stage</th><th className="num">Active stages</th><th className="num">WIP quantity</th><th className="num">Delayed</th></tr></thead>
            <tbody>{risk.bottlenecks.map((row) => (
              <tr key={row.name}><td><strong>{row.name}</strong></td><td className="num">{row.active_stages}</td>
                <td className="num">{row.wip_quantity}</td><td className="num">{row.delayed_stages}</td></tr>
            ))}</tbody>
          </table></div>
        )}
      </section>
    </div>
  );
}
