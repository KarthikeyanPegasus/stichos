import { FormEvent, useEffect, useState } from "react";
import { ApiError, Me, WebhookDelivery, WebhookSubscription, webhookApi } from "./api";
import { formatDate } from "./format";

type Props = { me: Me };

export function WebhookSettings({ me }: Props) {
  const [subscriptions, setSubscriptions] = useState<WebhookSubscription[]>([]);
  const [deliveries, setDeliveries] = useState<Record<string, WebhookDelivery[]>>({});
  const [form, setForm] = useState({ url: "", secret: "", description: "", events: "", enabled: true });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canManage = me.permissions.includes("settings.manage");

  useEffect(() => { webhookApi.list().then((result) => setSubscriptions(result.data)).catch(() => undefined); }, []);

  async function create(event: FormEvent) {
    event.preventDefault();
    setError(null); setNotice(null);
    try {
      await webhookApi.create({
        url: form.url, secret: form.secret, description: form.description, enabled: form.enabled,
        event_keys: form.events.split(",").map((value) => value.trim()).filter(Boolean),
      });
      setSubscriptions((await webhookApi.list()).data);
      setForm({ url: "", secret: "", description: "", events: "", enabled: true });
      setNotice("Webhook subscription created.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the subscription.");
    }
  }

  async function loadDeliveries(id: string) {
    setDeliveries({ ...deliveries, [id]: (await webhookApi.deliveries(id)).data });
  }

  return (
    <section className="card">
      <div className="card-head"><div><h3>Webhooks / Zapier</h3><p className="muted">Send outbox events to Zapier, Make or your own endpoint with HMAC-SHA256 signatures.</p></div></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {canManage && (
        <form className="stack" onSubmit={create}>
          <div className="form-grid">
            <label>Endpoint URL<input value={form.url} onChange={(event) => setForm({ ...form, url: event.target.value })} placeholder="https://hooks.zapier.com/…" required /></label>
            <label>Signing secret<input type="password" value={form.secret} onChange={(event) => setForm({ ...form, secret: event.target.value })} minLength={16} required /></label>
            <label>Description<input value={form.description} onChange={(event) => setForm({ ...form, description: event.target.value })} /></label>
            <label>Event keys<input value={form.events} onChange={(event) => setForm({ ...form, events: event.target.value })} placeholder="order.reordered, receipt.posted (blank = all)" /></label>
            <label className="checkbox"><input type="checkbox" checked={form.enabled} onChange={(event) => setForm({ ...form, enabled: event.target.checked })} /> Enabled</label>
          </div>
          <div className="form-actions"><button className="btn btn-primary" type="submit">Add webhook</button></div>
        </form>
      )}
      {subscriptions.length === 0 ? <p className="muted">No webhooks configured.</p> : (
        <div className="table-wrap"><table>
          <thead><tr><th>Endpoint</th><th>Events</th><th>Status</th><th /></tr></thead>
          <tbody>{subscriptions.map((subscription) => (
            <>
              <tr key={subscription.id}>
                <td><span className="mono small">{subscription.url}</span>{subscription.description && <div className="muted small">{subscription.description}</div>}</td>
                <td>{subscription.event_keys.length === 0 ? "All events" : subscription.event_keys.join(", ")}</td>
                <td><span className={`badge ${subscription.last_status === "delivered" ? "badge-success" : subscription.last_status === "failed" ? "badge-danger" : "badge-neutral"}`}>{subscription.last_status ?? "never run"}</span>{subscription.failure_count > 0 && <span className="muted small"> · {subscription.failure_count} failures</span>}</td>
                <td className="row-actions">
                  <button className="link small" onClick={() => void loadDeliveries(subscription.id)}>Deliveries</button>
                  <button className="link small" onClick={async () => { await webhookApi.test(subscription.id); setNotice("Test delivery queued."); }}>Test</button>
                  {canManage && <button className="link small" onClick={async () => { await webhookApi.remove(subscription.id); setSubscriptions((await webhookApi.list()).data); }}>Delete</button>}
                </td>
              </tr>
              {deliveries[subscription.id] && (
                <tr key={`${subscription.id}-deliveries`}><td colSpan={4}>
                  {deliveries[subscription.id].length === 0 ? <p className="muted small">No deliveries yet.</p> : (
                    <ul className="compact-list">{deliveries[subscription.id].map((delivery) => (
                      <li key={delivery.id}><div><strong>{delivery.event_key}</strong><span className="muted small"> · {delivery.status} · {delivery.attempts} attempt(s){delivery.last_error ? ` · ${delivery.last_error}` : ""}</span></div><span className="muted small">{formatDate(delivery.created_at.slice(0, 10))}</span></li>
                    ))}</ul>
                  )}
                </td></tr>
              )}
            </>
          ))}</tbody>
        </table></div>
      )}
    </section>
  );
}
