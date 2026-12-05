import { useEffect, useState } from "react";
import { ApiError, TenantFunnel, TenantHealthResponse, TenantHealthRow, platformApi } from "./api";
import { formatDate, formatMoney, humanize, statusTone } from "./format";

const bands = ["", "critical", "at_risk", "watch", "healthy"];

export function TenantHealth() {
  const [health, setHealth] = useState<TenantHealthResponse | null>(null);
  const [funnel, setFunnel] = useState<TenantFunnel | null>(null);
  const [band, setBand] = useState("");
  const [status, setStatus] = useState("");
  const [selected, setSelected] = useState<TenantHealthRow | null>(null);
  const [error, setError] = useState<string | null>(null);

  async function load(nextBand = band, nextStatus = status) {
    setError(null);
    try {
      const [healthRes, funnelRes] = await Promise.all([
        platformApi.tenantHealth(nextBand, nextStatus), platformApi.tenantFunnel(),
      ]);
      setHealth(healthRes.data); setFunnel(funnelRes.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load tenant health.");
    }
  }
  useEffect(() => { void load("", ""); }, []);

  const summary = health?.summary;

  return (
    <>
      {error && <div className="alert alert-error" role="alert">{error}</div>}
      <section className="kpi-grid" aria-label="Tenant health summary">
        <Kpi label="Average score" value={summary ? String(summary.avg_score) : "—"} hint="0–100 across tenants" />
        <Kpi label="Healthy" value={summary ? String(summary.healthy) : "—"} hint="Score 75+" />
        <Kpi label="Watch" value={summary ? String(summary.watch) : "—"} hint="Score 50–74" />
        <Kpi label="At risk" value={summary ? String(summary.at_risk) : "—"} hint="Score 25–49" />
        <Kpi label="Critical" value={summary ? String(summary.critical) : "—"} hint="Score below 25" />
        <Kpi label="Inactive · 14d" value={summary ? String(summary.inactive) : "—"} hint="No recorded activity" />
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Tenant health</h3><p className="muted">Recency, onboarding, adoption, 30-day engagement and commercial status, scored out of 100.</p></div>
          <div className="inline-form">
            <select value={band} onChange={(event) => { setBand(event.target.value); void load(event.target.value, status); }}>
              {bands.map((value) => <option key={value} value={value}>{value ? humanize(value) : "All bands"}</option>)}
            </select>
            <select value={status} onChange={(event) => { setStatus(event.target.value); void load(band, event.target.value); }}>
              {["", "pending_setup", "trial", "active", "past_due", "suspended", "closed"].map((value) => <option key={value} value={value}>{value ? humanize(value) : "All statuses"}</option>)}
            </select>
            <button className="btn btn-ghost btn-sm" onClick={() => void load()}>Refresh</button>
          </div>
        </div>
        {!health || health.tenants.length === 0 ? <p className="muted">No tenants match this filter.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Tenant</th><th>Status</th><th className="num">Score</th><th>Band</th><th>Last activity</th><th className="num">Onboarding</th><th className="num">Orders 30d</th><th className="num">GMV 30d</th><th className="num">Users</th><th /></tr></thead>
            <tbody>{health.tenants.map((tenant) => (
              <tr key={tenant.tenant_id}>
                <td><strong>{tenant.name}</strong><div className="muted small">{tenant.slug}</div></td>
                <td><span className={`badge ${statusTone(tenant.status)}`}>{humanize(tenant.status)}</span></td>
                <td className="num">{tenant.score}</td>
                <td><span className={`badge ${statusTone(tenant.band)}`}>{humanize(tenant.band)}</span></td>
                <td>{formatDate(tenant.last_activity_at)}{tenant.days_inactive > 0 ? <div className="muted small">{tenant.days_inactive} days idle</div> : null}</td>
                <td className="num">{humanize(tenant.onboarding_status)}</td>
                <td className="num">{tenant.orders_30d}</td>
                <td className="num">{formatMoney(tenant.gmv_30d)}</td>
                <td className="num">{tenant.active_users}</td>
                <td><button className="link small" onClick={() => setSelected(tenant)}>Open</button></td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Onboarding and activation funnel</h3><p className="muted">How many tenants progress from signup to a converted subscription.</p></div><span className="muted small">{funnel?.total ?? 0} tenants</span></div>
        <div className="table-wrap"><table>
          <thead><tr><th>Stage</th><th className="num">Tenants</th><th className="num">% of signups</th><th>Conversion</th></tr></thead>
          <tbody>{(funnel?.stages ?? []).map((stage, index, list) => {
            const previous = index > 0 ? list[index - 1].count : stage.count;
            const conversion = previous > 0 ? (stage.count / previous) * 100 : 0;
            return <tr key={stage.stage}>
              <td>{humanize(stage.stage)}</td>
              <td className="num">{stage.count}</td>
              <td className="num">{stage.percent_of_total.toFixed(1)}%</td>
              <td><div className="funnel-bar" style={{ width: `${Math.max(2, Math.min(100, stage.percent_of_total))}%` }} /><span className="muted small">{conversion.toFixed(1)}% from previous</span></td>
            </tr>;
          })}</tbody>
        </table></div>
      </section>

      {selected && (
        <section className="card">
          <div className="card-head"><div><h3>{selected.name} · health detail</h3><p className="muted">{selected.slug} · {humanize(selected.status)} · {humanize(selected.subscription_status || "no subscription")}</p></div>
            <button className="btn btn-ghost btn-sm" onClick={() => setSelected(null)}>Close</button></div>
          <div className="detail-grid compact">
            <dt>Score</dt><dd>{selected.score} / 100 · {humanize(selected.band)}</dd>
            <dt>Last activity</dt><dd>{formatDate(selected.last_activity_at)} ({selected.days_inactive} days ago)</dd>
            <dt>Trial end</dt><dd>{selected.trial_end ? formatDate(selected.trial_end) : "—"}</dd>
            <dt>Onboarding</dt><dd>{humanize(selected.onboarding_status)}</dd>
            <dt>Customers</dt><dd>{selected.customers}</dd>
            <dt>Orders</dt><dd>{selected.orders} ({selected.orders_30d} in 30d)</dd>
            <dt>Invoices</dt><dd>{selected.invoices}</dd>
            <dt>GMV 30d</dt><dd>{formatMoney(selected.gmv_30d)}</dd>
            <dt>Active users</dt><dd>{selected.active_users}</dd>
          </div>
          <div className="table-wrap"><table>
            <thead><tr><th>Component</th><th className="num">Points</th></tr></thead>
            <tbody>{Object.entries(selected.components).map(([key, value]) => (
              <tr key={key}><td>{humanize(key)}</td><td className="num">{value}</td></tr>
            ))}</tbody>
          </table></div>
        </section>
      )}
    </>
  );
}

function Kpi({ label, value, hint }: { label: string; value: string; hint: string }) {
  return <article className="kpi"><span>{label}</span><strong>{value}</strong><small>{hint}</small></article>;
}
