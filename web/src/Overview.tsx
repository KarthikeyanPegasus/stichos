import { useEffect, useState } from "react";
import { ApiError, DashboardAgingBucket, DashboardSalesDay, DashboardSalesStage, DashboardSummary, DashboardTopCustomer, Me, salesApi } from "./api";
import { formatMoney } from "./format";

type Props = {
  me: Me;
  onNavigate: (page: "overview" | "orders" | "calendar" | "customers" | "billing" | "settings") => void;
};

const stageColors = ["#0a84ff", "#34c759", "#ff9f0a", "#ff375f", "#5e5ce6", "#8e8e93", "#00c7be"];

const agingMeta: Record<string, { label: string; color: string }> = {
  current: { label: "Not due yet", color: "#0a84ff" },
  "1-15": { label: "1–15 days overdue", color: "#ff9f0a" },
  "16-30": { label: "16–30 days overdue", color: "#ff6b22" },
  "31-60": { label: "31–60 days overdue", color: "#ff375f" },
  "60+": { label: "60+ days overdue", color: "#d70015" },
};

export function Overview({ me, onNavigate }: Props) {
  const [summary, setSummary] = useState<DashboardSummary | null>(null);
  const [error, setError] = useState<string | null>(null);

  const canViewDashboard = me.permissions.includes("dashboard.view");

  useEffect(() => {
    void load();
  }, []);

  async function load() {
    try {
      const dashboard = canViewDashboard ? await salesApi.dashboard() : null;
      setSummary(dashboard?.data ?? null);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load the overview.");
    }
  }

  const insights = summary?.insights;

  return (
    <div className="page-stack">
      {error && <div className="alert alert-error" role="alert">{error}</div>}

      <section className="kpi-grid kpi-grid-primary" aria-label="Key metrics">
        <Kpi label="Open orders" value={summary ? String(summary.open_orders) : "—"} hint={summary ? `${summary.due_soon_orders} due in 7 days` : "Orders in progress"} />
        <Kpi label="Outstanding" value={summary ? formatMoney(summary.outstanding) : "₹0"} hint={summary ? `${summary.overdue_invoices} overdue invoice(s)` : "Receivables"} />
        <Kpi label="Invoiced this month" value={summary ? formatMoney(summary.invoiced_this_month) : "₹0"} hint="Issued and paid invoices" />
        <Kpi label="Received this month" value={summary ? formatMoney(summary.received_this_month) : "₹0"} hint={summary ? `${summary.customers} active customers` : "Customer receipts"} />
      </section>

      {summary && (
        <section className="metric-strip card" aria-label="More metrics">
          <div><span>Due in 7 days</span><strong>{summary.due_soon_orders}</strong></div>
          <div><span>Overdue orders</span><strong>{summary.overdue_orders}</strong></div>
          <div><span>Open invoices</span><strong>{summary.open_invoices}</strong></div>
          <div><span>Overdue invoices</span><strong>{summary.overdue_invoices}</strong></div>
          <div><span>Pipeline value</span><strong>{formatMoney(summary.pipeline_value)}</strong></div>
        </section>
      )}

      {canViewDashboard && summary && (
        <section className="dashboard-charts" aria-label="Sales charts">
          <SalesByDayChart days={summary.sales_by_day ?? []} />
          <SalesByStageChart stages={summary.sales_by_status ?? []} />
        </section>
      )}

      {canViewDashboard && insights && (
        <>
          <section className="overview-insights" aria-label="Business insights">
            <div className="card insights-card">
              <div className="card-head">
                <div>
                  <h3>Business insights</h3>
                  <p className="muted">How the unit is actually running, beyond what is booked.</p>
                </div>
                <span className="badge badge-neutral">Rolling 90 days</span>
              </div>
              <div className="insights-grid">
                <Insight
                  label="Revenue growth"
                  value={signedPercent(insights.revenue_growth_percent)}
                  hint={`${formatMoney(insights.last_month_invoiced)} last month`}
                  trend={insights.revenue_growth_percent > 0 ? "up" : insights.revenue_growth_percent < 0 ? "down" : "flat"}
                />
                <Insight
                  label="Average order value"
                  value={formatMoney(insights.average_order_value)}
                  hint={`${countLabel(insights.orders_last_90_days, "order")} received`}
                />
                <Insight
                  label="On-time delivery"
                  value={insights.deliveries_last_90_days > 0 ? `${insights.on_time_delivery_percent}%` : "—"}
                  hint={`${countLabel(insights.deliveries_last_90_days, "delivery", "deliveries")} completed`}
                />
                <Insight
                  label="Collection rate"
                  value={hasMoney(insights.invoiced_last_90_days) ? `${insights.collection_rate_percent}%` : "—"}
                  hint={`${formatMoney(insights.received_last_90_days)} collected of ${formatMoney(insights.invoiced_last_90_days)}`}
                />
                <Insight
                  label="Days sales outstanding"
                  value={hasMoney(insights.invoiced_last_90_days) ? `${insights.days_sales_outstanding} days` : "—"}
                  hint="Outstanding against daily billing"
                />
                <Insight
                  label="Repeat customers"
                  value={insights.invoiced_customers_last_90_days > 0 ? `${insights.repeat_customer_percent}%` : "—"}
                  hint={`of ${countLabel(insights.invoiced_customers_last_90_days, "invoiced customer")}`}
                />
                <Insight
                  label="Reject rate"
                  value={hasMoney(insights.production_input_last_30_days) ? `${insights.reject_rate_percent}%` : "—"}
                  hint={`${formatQuantity(insights.production_input_last_30_days)} units logged in 30 days`}
                  trend={!hasMoney(insights.production_input_last_30_days) ? "flat" : insights.reject_rate_percent > 3 ? "down" : "up"}
                />
                <Insight
                  label="Overdue receivables"
                  value={formatMoney(insights.overdue_amount)}
                  hint={`${countLabel(summary.overdue_invoices, "invoice")} past due`}
                  trend={hasMoney(insights.overdue_amount) ? "down" : "flat"}
                />
              </div>
            </div>

            <TopCustomersCard customers={insights.top_customers ?? []} onViewAll={() => onNavigate("customers")} />
          </section>

          <ReceivablesAgingCard buckets={insights.receivables_aging ?? []} onViewBilling={() => onNavigate("billing")} />
        </>
      )}
    </div>
  );
}

function Insight({ label, value, hint, trend = "flat" }: { label: string; value: string; hint: string; trend?: "up" | "down" | "flat" }) {
  return (
    <div className="insight">
      <span className="insight-label">{label}</span>
      <strong className={`insight-value tone-${trend}`}>{value}</strong>
      <span className="insight-hint">{hint}</span>
    </div>
  );
}

function TopCustomersCard({ customers, onViewAll }: { customers: DashboardTopCustomer[]; onViewAll: () => void }) {
  const max = Math.max(...customers.map((customer) => Number(customer.revenue)), 0);
  const total = customers.reduce((sum, customer) => sum + Number(customer.revenue), 0);

  return (
    <div className="card top-customers-card">
      <div className="card-head">
        <div>
          <h3>Top customers</h3>
          <p className="muted">By invoiced value, last 90 days</p>
        </div>
        <button type="button" className="btn btn-ghost btn-sm" onClick={onViewAll}>View all</button>
      </div>
      {customers.length === 0 ? (
        <p className="chart-empty">No invoices raised in the last 90 days.</p>
      ) : (
        <ul className="top-customer-list">
          {customers.map((customer, index) => {
            const share = total > 0 ? (Number(customer.revenue) / total) * 100 : 0;
            const width = max > 0 ? Math.max((Number(customer.revenue) / max) * 100, 3) : 0;
            return (
              <li key={customer.customer_id}>
                <span className="top-customer-rank">{index + 1}</span>
                <div className="top-customer-body">
                  <div className="top-customer-line">
                    <strong>{customer.name}</strong>
                    <span>{formatMoney(customer.revenue)}</span>
                  </div>
                  <div className="top-customer-meta">
                    <span className="top-customer-bar" aria-hidden="true"><span style={{ width: `${width}%` }} /></span>
                    <small>{share.toFixed(1)}% · {countLabel(customer.invoices, "invoice")}</small>
                  </div>
                </div>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

function ReceivablesAgingCard({ buckets, onViewBilling }: { buckets: DashboardAgingBucket[]; onViewBilling: () => void }) {
  const total = buckets.reduce((sum, bucket) => sum + Number(bucket.amount), 0);
  const hasAmount = buckets.some((bucket) => Number(bucket.amount) > 0);

  return (
    <div className="card aging-card">
      <div className="card-head">
        <div>
          <h3>Receivables ageing</h3>
          <p className="muted">Where unpaid invoices are sitting across due dates</p>
        </div>
        <button type="button" className="btn btn-ghost btn-sm" onClick={onViewBilling}>Open billing</button>
      </div>
      {!hasAmount ? (
        <p className="chart-empty">Nothing outstanding — every invoice is settled.</p>
      ) : (
        <>
          <div className="aging-bar" role="img" aria-label="Outstanding amount by ageing bucket">
            {buckets.map((bucket) => {
              const share = total > 0 ? (Number(bucket.amount) / total) * 100 : 0;
              if (share <= 0) return null;
              return (
                <span
                  key={bucket.bucket}
                  style={{ width: `${share}%`, background: agingMeta[bucket.bucket]?.color ?? "#8e8e93" }}
                  title={`${agingMeta[bucket.bucket]?.label ?? bucket.bucket}: ${formatMoney(bucket.amount)}`}
                />
              );
            })}
          </div>
          <ul className="aging-legend">
            {buckets.map((bucket) => {
              const share = total > 0 ? (Number(bucket.amount) / total) * 100 : 0;
              return (
                <li key={bucket.bucket}>
                  <span className="legend-swatch" style={{ background: agingMeta[bucket.bucket]?.color ?? "#8e8e93" }} />
                  <div>
                    <strong>{agingMeta[bucket.bucket]?.label ?? bucket.bucket}</strong>
                    <small>{countLabel(bucket.invoices, "invoice")} · {share.toFixed(1)}%</small>
                  </div>
                  <span className="aging-amount">{formatMoney(bucket.amount)}</span>
                </li>
              );
            })}
          </ul>
        </>
      )}
    </div>
  );
}

function SalesByDayChart({ days }: { days: DashboardSalesDay[] }) {
  const [hovered, setHovered] = useState<number | null>(null);
  const max = Math.max(...days.map((day) => Number(day.net_sales)), 0);
  const total = days.reduce((sum, day) => sum + Number(day.net_sales), 0);
  const invoiceCount = days.reduce((sum, day) => sum + day.invoices, 0);
  const hasData = days.some((day) => Number(day.net_sales) > 0);

  return (
    <div className="card chart-card">
      <div className="card-head">
        <div>
          <h3>Net sales</h3>
          <p className="muted">Last 7 days · hover a bar for details</p>
        </div>
        <div className="chart-head-total">
          <strong>{formatMoney(String(total))}</strong>
          <span className="muted small">{invoiceCount} invoice{invoiceCount === 1 ? "" : "s"}</span>
        </div>
      </div>
      <div className="bar-chart" role="img" aria-label={`Net sales for the last 7 days, total ${formatMoney(String(total))}`}>
        {days.map((day, index) => {
          const value = Number(day.net_sales);
          const height = max > 0 ? Math.max((value / max) * 100, value > 0 ? 4 : 0) : 0;
          return (
            <div className="bar-col" key={day.date}>
              {hovered === index && (
                <div className="bar-tooltip" role="status">
                  <strong>{dayLabel(day.date, true)}</strong>
                  <dl>
                    <dt>Net sales</dt><dd>{formatMoney(day.net_sales)}</dd>
                    <dt>Invoices</dt><dd>{day.invoices}</dd>
                    <dt>Customers</dt><dd>{day.customers}</dd>
                  </dl>
                </div>
              )}
              <div
                className="bar-track"
                tabIndex={0}
                onMouseEnter={() => setHovered(index)}
                onMouseLeave={() => setHovered(null)}
                onFocus={() => setHovered(index)}
                onBlur={() => setHovered(null)}
              >
                <div className="bar-fill" style={{ height: `${height}%` }} />
              </div>
              <span className="bar-label">{dayLabel(day.date)}</span>
            </div>
          );
        })}
        {!hasData && <p className="chart-empty">No invoices in the last 7 days.</p>}
      </div>
    </div>
  );
}

function SalesByStageChart({ stages }: { stages: DashboardSalesStage[] }) {
  const total = stages.reduce((sum, stage) => sum + Number(stage.value), 0);
  let cursor = 0;
  const segments = stages.map((stage, index) => {
    const share = total > 0 ? (Number(stage.value) / total) * 100 : 0;
    const start = cursor;
    cursor += share;
    return `${stageColors[index % stageColors.length]} ${start}% ${cursor}%`;
  });
  const gradient = total > 0 ? `conic-gradient(${segments.join(", ")})` : "conic-gradient(#e5e7eb 0 100%)";

  return (
    <div className="card chart-card">
      <div className="card-head">
        <div>
          <h3>Order value by stage</h3>
          <p className="muted">Where the current order book sits</p>
        </div>
        <div className="chart-head-total">
          <strong>{formatMoney(String(total))}</strong>
          <span className="muted small">{stages.length} stage{stages.length === 1 ? "" : "s"}</span>
        </div>
      </div>
      {stages.length === 0 ? (
        <p className="chart-empty">No orders yet.</p>
      ) : (
        <div className="donut-layout">
          <div className="donut" style={{ background: gradient }} role="img" aria-label="Order value by stage">
            <div className="donut-hole">
              <strong>{formatMoney(String(total))}</strong>
              <span>total value</span>
            </div>
          </div>
          <ul className="donut-legend">
            {stages.map((stage, index) => {
              const share = total > 0 ? (Number(stage.value) / total) * 100 : 0;
              return (
                <li key={stage.status}>
                  <span className="legend-swatch" style={{ background: stageColors[index % stageColors.length] }} />
                  <span className="legend-name">{humanize(stage.status)}</span>
                  <span className="legend-value">{formatMoney(stage.value)}</span>
                  <span className="legend-pct">{share.toFixed(1)}%</span>
                </li>
              );
            })}
          </ul>
        </div>
      )}
    </div>
  );
}

function dayLabel(date: string, long = false) {
  const parsed = new Date(`${date}T00:00:00`);
  if (Number.isNaN(parsed.getTime())) return date;
  return parsed.toLocaleDateString("en-IN", long
    ? { weekday: "short", day: "numeric", month: "short" }
    : { weekday: "short" });
}

function Kpi({ label, value, hint }: { label: string; value: string; hint: string }) {
  return (
    <div className="kpi">
      <span className="kpi-label">{label}</span>
      <strong className="kpi-value">{value}</strong>
      <span className="kpi-hint">{hint}</span>
    </div>
  );
}

function humanize(value?: string) {
  if (!value) return "—";
  return value
    .replace(/_/g, " ")
    .replace(/\b\w/g, (letter) => letter.toUpperCase());
}

function signedPercent(value: number) {
  if (!Number.isFinite(value) || value === 0) return "0.0%";
  return `${value > 0 ? "+" : ""}${value.toFixed(1)}%`;
}

function hasMoney(value?: string) {
  return Number(value ?? 0) > 0;
}

function formatQuantity(value?: string) {
  const n = Number(value ?? 0);
  if (!Number.isFinite(n)) return "0";
  return n.toLocaleString("en-IN", { maximumFractionDigits: 2 });
}

function countLabel(count: number, singular: string, plural = `${singular}s`) {
  if (count === 1) return `1 ${singular}`;
  return `${count.toLocaleString("en-IN")} ${plural}`;
}
