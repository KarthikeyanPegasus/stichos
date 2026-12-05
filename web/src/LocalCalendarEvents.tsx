import { FormEvent, useEffect, useState } from "react";
import { ApiError, calendarLocalApi, LocalCalendarEvent, Me } from "./api";
import { formatDate, iso } from "./format";

type Props = { me: Me };

function range() {
  const today = new Date();
  const from = new Date(today); from.setDate(from.getDate() - 30);
  const to = new Date(today); to.setDate(to.getDate() + 180);
  return { from: iso(from), to: iso(to) };
}

export function LocalCalendarEvents({ me }: Props) {
  const [events, setEvents] = useState<LocalCalendarEvent[]>([]);
  const [form, setForm] = useState({ title: "", description: "", date: iso(new Date()) });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canEdit = me.permissions.includes("calendar.edit");

  const load = async () => {
    const { from, to } = range();
    try { setEvents((await calendarLocalApi.list(from, to)).data); }
    catch { /* calendar may be unavailable */ }
  };
  useEffect(() => { void load(); }, []);

  async function create(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      await calendarLocalApi.create(form);
      setForm({ ...form, title: "", description: "" });
      await load();
      setNotice("Calendar event added. It will sync on the next write-back.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the event.");
    }
  }

  async function remove(id: string) {
    setError(null);
    try { await calendarLocalApi.remove(id); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete the event."); }
  }

  return (
    <div className="subsection">
      <div className="card-head"><div><h4>Local calendar events</h4><p className="muted">Events created here are pushed to connected Google or Outlook calendars. Events pulled from a provider appear in the main calendar.</p></div><span className="badge badge-info">{events.length}</span></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {events.length === 0 ? <p className="muted">No events in the next six months.</p> : (
        <ul className="compact-list">
          {events.map((event) => (
            <li key={event.id}>
              <div>
                <strong>{event.title}</strong>
                <span className="muted small"> · {formatDate(event.date)} · {event.source === "local" ? "local" : event.source.replace("_calendar", "")}</span>
                {event.description && <div className="muted small">{event.description}</div>}
                <div className="muted small">{event.external_id ? `Synced · ${event.external_id}` : "Not synced yet"}</div>
              </div>
              {canEdit && <button className="link small" onClick={() => void remove(event.id)}>Delete</button>}
            </li>
          ))}
        </ul>
      )}
      {canEdit && (
        <form className="inline-form" onSubmit={create}>
          <label>Title<input value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} required /></label>
          <label>Date<input type="date" value={form.date} onChange={(e) => setForm({ ...form, date: e.target.value })} required /></label>
          <label className="grow">Notes<input value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} /></label>
          <button className="btn btn-ghost btn-sm" type="submit">Add event</button>
        </form>
      )}
    </div>
  );
}
