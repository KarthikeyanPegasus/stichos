import { useEffect, useState } from "react";
import { ApiError, Me, Notification, NotificationPreference, notificationsApi } from "./api";
import { formatDate, humanize, statusTone } from "./format";

type Props = { me: Me };

const groups = ["order", "invoice", "payment", "inventory", "production", "quality", "machine", "dispatch", "expense", "customer", "tenant"];

export function Notifications({ me }: Props) {
  const [notifications, setNotifications] = useState<Notification[]>([]);
  const [unreadCount, setUnreadCount] = useState(0);
  const [total, setTotal] = useState(0);
  const [preferences, setPreferences] = useState<NotificationPreference[]>([]);
  const [unreadOnly, setUnreadOnly] = useState(false);
  const [category, setCategory] = useState("");
  const [page, setPage] = useState(1);
  const [hasMore, setHasMore] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const limit = 20;

  const canEdit = me.permissions.includes("notifications.edit");

  useEffect(() => { void load(); }, [unreadOnly, category, page]);

  async function load() {
    setLoading(true); setError(null);
    try {
      const params = new URLSearchParams({ page: String(page), limit: String(limit) });
      if (unreadOnly) params.set("unread", "true");
      if (category) params.set("category", category);
      const [listRes, prefRes] = await Promise.all([
        notificationsApi.list(`?${params.toString()}`),
        notificationsApi.preferences().catch(() => null),
      ]);
      setNotifications(listRes.data);
      const meta = listRes.meta as Record<string, unknown> | undefined;
      setUnreadCount(Number(meta?.unread_count ?? 0));
      setTotal(Number(meta?.total ?? listRes.data.length));
      setHasMore(Boolean(meta?.has_more));
      setPreferences(prefRes?.data ?? []);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load notifications."); }
    finally { setLoading(false); }
  }

  async function markRead(n: Notification) {
    try {
      await notificationsApi.read(n.id);
      setNotifications((current) => current.map((item) => item.id === n.id ? { ...item, read_at: new Date().toISOString() } : item));
      setUnreadCount((current) => Math.max(0, current - 1));
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not mark notification read."); }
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

  function changeCategory(next: string) {
    setCategory(next); setPage(1);
  }

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="toolbar-filters">
          <label className="checkbox inline-check"><input type="checkbox" checked={unreadOnly} onChange={(e) => { setUnreadOnly(e.target.checked); setPage(1); }} /> Unread only</label>
          <span className="badge badge-info">{unreadCount} unread</span>
          <span className="muted small">{total} total</span>
        </div>
        {canEdit && <button className="btn btn-primary" onClick={markAll} disabled={unreadCount === 0}>Mark all read</button>}
      </section>

      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      <div className="notif-chip-row notif-category-filter" role="navigation" aria-label="Notification categories">
        <button className={`notif-filter-chip${category === "" ? " active" : ""}`} onClick={() => changeCategory("")}>All</button>
        {groups.map((group) => <button key={group} className={`notif-filter-chip${category === group ? " active" : ""}`} onClick={() => changeCategory(group)}>{humanize(group)}</button>)}
      </div>

      <section className="card">
        <div className="card-head"><div><h3>Inbox</h3><p className="muted">{notifications.length} notification{notifications.length === 1 ? "" : "s"} on this page</p></div></div>
        {loading ? <p className="muted">Loading notifications...</p> : notifications.length === 0 ? <div className="empty-state"><strong>You are all caught up</strong><p>Order, stock, production, quality, dispatch and payment notifications will appear here.</p></div> : (
          <ul className="notification-list">
            {notifications.map((n) => (
              <li key={n.id} className={n.read_at ? "read" : "unread"}>
                <div className="notification-main">
                  <div className="notification-title">
                    <strong>{n.title}</strong>
                    <span className={`badge ${statusTone(n.priority === "urgent" ? "overdue" : n.priority === "high" ? "pending" : "active")}`}>{n.priority}</span>
                    {n.category && <span className="badge badge-neutral">{humanize(n.category)}</span>}
                  </div>
                  <p>{n.body}</p>
                  <span className="muted small">{n.event_key} - {formatDate(n.created_at.slice(0, 10))}</span>
                </div>
                <div className="notif-item-actions">
                  {n.link && <a className="btn btn-ghost btn-sm" href={n.link}>Open</a>}
                  {!n.read_at && <button className="btn btn-ghost btn-sm" onClick={() => void markRead(n)}>Mark read</button>}
                </div>
              </li>
            ))}
          </ul>
        )}
        <div className="notif-pagination">
          <button className="btn btn-ghost btn-sm" disabled={page <= 1 || loading} onClick={() => setPage((current) => Math.max(1, current - 1))}>Previous</button>
          <span className="muted small">Page {page}</span>
          <button className="btn btn-ghost btn-sm" disabled={!hasMore || loading} onClick={() => setPage((current) => current + 1)}>Next</button>
        </div>
      </section>

      {canEdit && (
        <section className="card">
          <div className="card-head"><div><h3>Notification preferences</h3><p className="muted">In-app alerts are enabled by default. Mandatory global policies still apply even if a personal preference is disabled.</p></div></div>
          <div className="table-wrap"><table><thead><tr><th>Event group</th><th>In-app</th><th>Email</th><th>Digest</th></tr></thead>
            <tbody>{groups.map((group) => {
              const p = pref(group);
              return <tr key={group}><td><strong>{humanize(group)}</strong></td>
                <td><input aria-label={`${group} in-app`} type="checkbox" checked={p.in_app} onChange={(e) => void togglePreference(group, "in_app", e.target.checked)} /></td>
                <td><input aria-label={`${group} email`} type="checkbox" checked={p.email} onChange={(e) => void togglePreference(group, "email", e.target.checked)} /></td>
                <td><input aria-label={`${group} digest`} type="checkbox" checked={p.digest} onChange={(e) => void togglePreference(group, "digest", e.target.checked)} /></td>
              </tr>;
            })}</tbody>
          </table></div>
        </section>
      )}
    </div>
  );
}
