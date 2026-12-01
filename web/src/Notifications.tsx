import { useEffect, useState } from "react";
import { ApiError, Me, Notification, NotificationPreference, notificationsApi } from "./api";
import { formatDate, humanize, statusTone } from "./format";

type Props = { me: Me };

const groups = ["order", "invoice", "payment", "inventory", "production", "quality", "machine", "dispatch", "expense", "customer", "tenant"];

export function Notifications({ me }: Props) {
  const [notifications, setNotifications] = useState<Notification[]>([]);
  const [unreadCount, setUnreadCount] = useState(0);
  const [preferences, setPreferences] = useState<NotificationPreference[]>([]);
  const [unreadOnly, setUnreadOnly] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const canEdit = me.permissions.includes("notifications.edit");

  useEffect(() => { void load(); }, [unreadOnly]);

  async function load() {
    setLoading(true); setError(null);
    try {
      const [listRes, prefRes] = await Promise.all([
        notificationsApi.list(unreadOnly ? "?unread=true" : ""),
        notificationsApi.preferences().catch(() => null),
      ]);
      setNotifications(listRes.data);
      setUnreadCount(Number((listRes.meta as Record<string, unknown> | undefined)?.unread_count ?? 0));
      setPreferences(prefRes?.data ?? []);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load notifications."); }
    finally { setLoading(false); }
  }

  async function markRead(n: Notification) {
    try { await notificationsApi.read(n.id); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not mark notification read."); }
  }

  async function markAll() {
    try { await notificationsApi.readAll(); setNotice("All notifications marked read."); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not mark notifications read."); }
  }

  async function togglePreference(group: string, field: "in_app" | "email" | "digest", value: boolean) {
    const existing = preferences.find((p) => p.event_group === group) ?? { event_group: group, in_app: true, email: false, digest: false };
    const next = { ...existing, [field]: value };
    setPreferences((prev) => {
      const found = prev.find((p) => p.event_group === group);
      return found ? prev.map((p) => (p.event_group === group ? next : p)) : [...prev, next];
    });
    try { await notificationsApi.setPreference(next); setNotice(`${humanize(group)} preferences saved.`); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not save preference."); }
  }

  function pref(group: string): NotificationPreference {
    return preferences.find((p) => p.event_group === group) ?? { event_group: group, in_app: true, email: false, digest: false };
  }

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="toolbar-filters">
          <label className="checkbox inline-check"><input type="checkbox" checked={unreadOnly} onChange={(e) => setUnreadOnly(e.target.checked)} /> Unread only</label>
          <span className="badge badge-info">{unreadCount} unread</span>
        </div>
        {canEdit && <button className="btn btn-primary" onClick={markAll} disabled={unreadCount === 0}>Mark all read</button>}
      </section>

      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      <section className="card">
        <div className="card-head"><div><h3>Inbox</h3><p className="muted">{notifications.length} notification{notifications.length === 1 ? "" : "s"}</p></div></div>
        {loading ? <p className="muted">Loading notifications…</p> : notifications.length === 0 ? <div className="empty-state"><strong>You are all caught up</strong><p>Order, stock, production, QC and payment alerts will appear here.</p></div> : (
          <ul className="notification-list">
            {notifications.map((n) => (
              <li key={n.id} className={n.read_at ? "read" : "unread"}>
                <div className="notification-main">
                  <div className="notification-title">
                    <strong>{n.title}</strong>
                    <span className={`badge ${statusTone(n.priority === "urgent" ? "overdue" : n.priority === "high" ? "pending" : "active")}`}>{n.priority}</span>
                  </div>
                  <p>{n.body}</p>
                  <span className="muted small">{n.event_key} · {formatDate(n.created_at.slice(0, 10))}</span>
                </div>
                {!n.read_at && <button className="btn btn-ghost btn-sm" onClick={() => void markRead(n)}>Mark read</button>}
              </li>
            ))}
          </ul>
        )}
      </section>

      {canEdit && (
        <section className="card">
          <div className="card-head"><div><h3>Notification preferences</h3><p className="muted">In-app alerts are enabled by default. Email and digest delivery require provider configuration.</p></div></div>
          <div className="table-wrap"><table><thead><tr><th>Event group</th><th>In-app</th><th>Email</th><th>Digest</th></tr></thead>
            <tbody>{groups.map((group) => {
              const p = pref(group);
              return <tr key={group}><td><strong>{humanize(group)}</strong></td>
                <td><input type="checkbox" checked={p.in_app} onChange={(e) => void togglePreference(group, "in_app", e.target.checked)} /></td>
                <td><input type="checkbox" checked={p.email} onChange={(e) => void togglePreference(group, "email", e.target.checked)} /></td>
                <td><input type="checkbox" checked={p.digest} onChange={(e) => void togglePreference(group, "digest", e.target.checked)} /></td>
              </tr>;
            })}</tbody>
          </table></div>
        </section>
      )}
    </div>
  );
}
