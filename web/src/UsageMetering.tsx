import { useEffect, useState } from "react";
import { ApiError, Me, UsageResponse, adminApi } from "./api";

export function UsageMetering({ me }: { me: Me }) {
  const [usage, setUsage] = useState<UsageResponse | null>(null);
  const [error, setError] = useState<string | null>(null);
  const canView = me.permissions.includes("settings.view");

  useEffect(() => {
    if (!canView) return;
    adminApi.usage().then((result) => setUsage(result.data))
      .catch((err) => setError(err instanceof ApiError ? err.message : "Could not load usage."));
  }, [canView]);

  function value(metricKey: string, used: number, unit: string) {
    if (metricKey === "storage_gb") {
      const gb = used / (1024 * 1024 * 1024);
      return `${gb.toFixed(2)} GB`;
    }
    return `${used.toLocaleString("en-IN")} ${unit}`;
  }
  function limit(metricKey: string, limit?: number, unit?: string) {
    if (limit == null) return "Unlimited";
    if (metricKey === "storage_gb") return `${limit} GB`;
    return `${limit.toLocaleString("en-IN")}${unit ? ` ${unit}` : ""}`;
  }

  if (!canView) return null;
  return (
    <div className="subsection">
      <div className="card-head"><div><h4>Metered usage</h4><p className="muted">Records, monthly orders and messages, and attachment storage are measured against the current plan.</p></div></div>
      {error && <div className="alert alert-error">{error}</div>}
      {!usage ? <p className="muted small">Loading usage…</p> : (
        <div className="table-wrap"><table>
          <thead><tr><th>Metric</th><th className="num">Used</th><th className="num">Plan limit</th><th>Utilisation</th><th>Enforcement</th></tr></thead>
          <tbody>{usage.metrics.map((metric) => (
            <tr key={metric.key}>
              <td>{metric.label}</td>
              <td className="num">{value(metric.key, metric.used, metric.unit)}</td>
              <td className="num">{limit(metric.key, metric.limit, metric.unit)}</td>
              <td><div className="usage-bar"><span style={{ width: `${Math.max(2, Math.min(100, metric.percent))}%` }} /></div><small className="muted">{metric.percent.toFixed(1)}%</small></td>
              <td><span className={`badge ${metric.limit != null && metric.percent >= 100 ? "badge-danger" : "badge-info"}`}>{metric.enforcement || "none"}</span></td>
            </tr>
          ))}</tbody>
        </table></div>
      )}
    </div>
  );
}
