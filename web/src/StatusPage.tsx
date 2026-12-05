import { useEffect, useState } from "react";
import { api, ApiError, StatusPage as StatusPageData } from "./api";
import { sewioMark } from "./assets";
import { formatDate, humanize } from "./format";

const statusLabel: Record<string, string> = {
  operational: "All systems operational",
  degraded_performance: "Degraded performance",
  maintenance: "Scheduled maintenance",
  major_outage: "Major outage",
};

export function StatusPage() {
  const [data, setData] = useState<StatusPageData | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    api.statusPage()
      .then((result) => setData(result.data))
      .catch((err) => setError(err instanceof ApiError ? err.message : "Could not load service status."))
      .finally(() => setLoading(false));
  }, []);

  const overall = data?.status ?? "operational";

  return (
    <div className="status-page">
      <header className="status-header">
        <img src={sewioMark} alt="" />
        <div><span className="eyebrow">Sewio</span><h1>Service status</h1></div>
      </header>

      {loading ? <p className="muted">Checking status…</p> : error ? (
        <div className="alert alert-error">{error}</div>
      ) : data && (
        <>
          <section className={`status-hero ${overall}`}>
            <span className="status-dot" aria-hidden="true" />
            <div>
              <h2>{statusLabel[overall] ?? humanize(overall)}</h2>
              <p>Updated {new Date(data.updated_at).toLocaleString()}</p>
            </div>
          </section>

          <section className="status-card">
            <h3>Components</h3>
            <ul className="status-components">
              {data.components.map((component) => (
                <li key={component.key}>
                  <span>{component.name}</span>
                  <span className={`badge ${component.status === "operational" ? "badge-success" : "badge-warning"}`}>
                    {humanize(component.status)}
                  </span>
                </li>
              ))}
            </ul>
          </section>

          <section className="status-card">
            <h3>Active incidents</h3>
            {data.active_incidents.length === 0 ? (
              <p className="muted">No active incidents.</p>
            ) : data.active_incidents.map((incident) => (
              <article key={incident.id} className="status-incident">
                <header>
                  <strong>{incident.title}</strong>
                  <span className={`badge ${incident.severity === "critical" || incident.severity === "major" ? "badge-danger" : "badge-warning"}`}>
                    {humanize(incident.severity)}
                  </span>
                </header>
                <p className="muted">{incident.impact_summary}</p>
                <ul className="status-timeline">
                  {(incident.updates ?? []).map((update) => (
                    <li key={update.id}>
                      <span className="muted small">{new Date(update.created_at).toLocaleString()} · {humanize(update.status)}</span>
                      <p>{update.body}</p>
                    </li>
                  ))}
                </ul>
              </article>
            ))}
          </section>

          <section className="status-card">
            <h3>Past incidents</h3>
            {data.recent_incidents.length === 0 ? (
              <p className="muted">No incidents in the last 30 days.</p>
            ) : data.recent_incidents.map((incident) => (
              <article key={incident.id} className="status-incident resolved">
                <header>
                  <strong>{incident.title}</strong>
                  <span className="badge badge-success">Resolved</span>
                </header>
                <p className="muted small">{formatDate(incident.started_at.slice(0, 10))} → {incident.resolved_at ? formatDate(incident.resolved_at.slice(0, 10)) : "—"}</p>
                {incident.updates && incident.updates.length > 0 && (
                  <p className="muted small">{incident.updates[incident.updates.length - 1].body}</p>
                )}
              </article>
            ))}
          </section>

          <footer className="status-footer muted small">
            Subscribe to incidents through your Sewio support contact. For urgent issues, email support.
          </footer>
        </>
      )}
    </div>
  );
}
