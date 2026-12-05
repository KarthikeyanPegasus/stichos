import { FormEvent, useEffect, useMemo, useState } from "react";
import { PageLoading, PageError } from "./PageState";
import { createPortal } from "react-dom";
import { ApiError, CalendarEvent, Me, salesApi } from "./api";
import { formatDate, formatMoney, humanize, iso, monthBounds, statusTone } from "./format";

type Props = {
  me: Me;
  onNavigate: (page: "overview" | "orders" | "calendar" | "customers" | "billing" | "settings") => void;
};

const weekdays = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];

export function Calendar({ me, onNavigate }: Props) {
  const today = new Date();
  const [cursor, setCursor] = useState(new Date(today.getFullYear(), today.getMonth(), 1));
  const [events, setEvents] = useState<CalendarEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [view, setView] = useState<"month" | "list">("month");
  const [selectedDay, setSelectedDay] = useState(iso(today));
  const [selectedEvent, setSelectedEvent] = useState<CalendarEvent | null>(null);
  const [rescheduleDate, setRescheduleDate] = useState("");
  const [reason, setReason] = useState("");
  const [saving, setSaving] = useState(false);

  const bounds = useMemo(() => monthBounds(cursor.getFullYear(), cursor.getMonth()), [cursor]);
  const canEditOrders = me.permissions.includes("orders.edit");
  const canCreateOrders = me.permissions.includes("orders.create");

  useEffect(() => {
    void load();
  }, [cursor.getFullYear(), cursor.getMonth()]);

  async function load() {
    setLoading(true);
    setError(null);
    try {
      const result = await salesApi.calendar(bounds.from, bounds.to);
      setEvents(result.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load the calendar.");
    } finally {
      setLoading(false);
    }
  }

  const byDate = useMemo(() => {
    const map = new Map<string, CalendarEvent[]>();
    for (const event of events) {
      const list = map.get(event.date) ?? [];
      list.push(event);
      map.set(event.date, list);
    }
    return map;
  }, [events]);

  const days = useMemo(() => {
    const start = new Date(bounds.first);
    start.setDate(start.getDate() - start.getDay());
    return Array.from({ length: 42 }, (_, index) => {
      const date = new Date(start);
      date.setDate(start.getDate() + index);
      return date;
    });
  }, [bounds]);

  function selectEvent(event: CalendarEvent) {
    setSelectedEvent(event);
    setSelectedDay(event.date);
    setRescheduleDate(event.type === "delivery_due" ? event.date : "");
    setReason("");
    setNotice(null);
  }

  async function reschedule(event: FormEvent) {
    event.preventDefault();
    if (!selectedEvent) return;
    setSaving(true);
    setError(null);
    try {
      await salesApi.rescheduleOrder(selectedEvent.order_id, rescheduleDate, reason);
      setNotice(`Delivery date for ${selectedEvent.order_number} moved to ${formatDate(rescheduleDate)}.`);
      setSelectedEvent(null);
      setReason("");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not reschedule the delivery.");
    } finally {
      setSaving(false);
    }
  }

  const monthLabel = cursor.toLocaleDateString("en-IN", { month: "long", year: "numeric" });
  const selectedEvents = byDate.get(selectedDay) ?? [];

  return (
    <div className="page-stack">
      <section className="page-toolbar calendar-toolbar">
        <div className="calendar-nav">
          <button className="btn btn-ghost btn-sm" onClick={() => {
            const next = new Date(cursor.getFullYear(), cursor.getMonth() - 1, 1);
            setCursor(next); setSelectedDay(iso(next)); setSelectedEvent(null);
          }} aria-label="Previous month">‹</button>
          <button className="btn btn-ghost btn-sm" onClick={() => {
            setCursor(new Date(today.getFullYear(), today.getMonth(), 1)); setSelectedDay(iso(today)); setSelectedEvent(null);
          }}>Today</button>
          <button className="btn btn-ghost btn-sm" onClick={() => {
            const next = new Date(cursor.getFullYear(), cursor.getMonth() + 1, 1);
            setCursor(next); setSelectedDay(iso(next)); setSelectedEvent(null);
          }} aria-label="Next month">›</button>
          <strong className="calendar-month">{monthLabel}</strong>
        </div>
        <div className="toolbar-filters">
          <div className="segmented">
            <button className={view === "month" ? "active" : ""} onClick={() => setView("month")}>Month</button>
            <button className={view === "list" ? "active" : ""} onClick={() => setView("list")}>Agenda</button>
          </div>
          {canCreateOrders && <button className="btn btn-primary" onClick={() => onNavigate("orders")}>New order</button>}
        </div>
      </section>

      {error && <PageError message={error} />}
      {notice && <div className="alert alert-success">{notice}</div>}

      <section className="calendar-legend">
        <span><i className="legend-dot received" /> Order received</span>
        <span><i className="legend-dot due" /> Delivery due</span>
        <span><i className="legend-dot delivery" /> Planned delivery</span>
        <span><i className="legend-dot overdue" /> Overdue</span>
      </section>

      {loading ? (
        <PageLoading label="Loading calendar…" />
      ) : view === "month" ? (
        <section className="card calendar-card">
          <div className="calendar-weekdays">
            {weekdays.map((day) => <span key={day}>{day}</span>)}
          </div>
          <div className="calendar-grid">
            {days.map((date) => {
              const key = iso(date);
              const dayEvents = byDate.get(key) ?? [];
              const isCurrentMonth = date.getMonth() === cursor.getMonth();
              const isToday = key === iso(today);
              return (
                <button
                  key={key}
                  className={`calendar-day${isCurrentMonth ? "" : " outside"}${isToday ? " today" : ""}${selectedDay === key ? " selected" : ""}`}
                  onClick={() => {
                    setSelectedDay(key);
                    setSelectedEvent(null);
                  }}
                >
                  <span className="day-number">{date.getDate()}</span>
                  <span className="day-events">
                    {dayEvents.slice(0, 3).map((event) => (
                      <span
                        key={event.id}
                        className={`event-chip ${event.type}${event.overdue ? " overdue" : ""}`}
                        onClick={(clickEvent) => {
                          clickEvent.stopPropagation();
                          selectEvent(event);
                        }}
                      >
                        {event.type === "order_received" ? "In" : event.type === "delivery_due" ? "Due" : event.type === "calendar" ? "Cal" : "Del"} · {event.type === "calendar" ? event.title : event.order_number}
                      </span>
                    ))}
                    {dayEvents.length > 3 && <span className="muted small">+{dayEvents.length - 3} more</span>}
                  </span>
                </button>
              );
            })}
          </div>
        </section>
      ) : (
        <section className="card">
          <div className="card-head">
            <div>
              <h3>Agenda · {monthLabel}</h3>
              <p className="muted">Order receipts, promised deliveries and planned dispatches.</p>
            </div>
          </div>
          {events.length === 0 ? (
            <div className="empty-state"><strong>No events this month</strong><p>Create an order to place its received and promised dates on the calendar.</p></div>
          ) : (
            <ul className="agenda-list">
              {[...events].sort((a, b) => a.date.localeCompare(b.date)).map((event) => (
                <li key={event.id}>
                  <button className="agenda-item" onClick={() => selectEvent(event)}>
                    <span className={`agenda-date ${event.type}`}>{formatDate(event.date)}</span>
                    <span className="agenda-main">
                      <strong>{event.title}</strong>
                      <span className="muted small">{event.customer_name} · {event.order_number}</span>
                    </span>
                    <span className={`badge ${event.overdue ? "badge-danger" : statusTone(event.status)}`}>
                      {event.overdue ? "Overdue" : humanize(event.status)}
                    </span>
                    <span className="num">{formatMoney(event.amount)}</span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </section>
      )}

      <section className="card calendar-day-card">
        <div className="card-head">
          <div>
            <h3>{formatDate(selectedDay)}</h3>
            <p className="muted">{selectedEvents.length} event{selectedEvents.length === 1 ? "" : "s"} on this day</p>
          </div>
        </div>
        {selectedEvents.length === 0 ? (
          <p className="muted">No order or delivery events on this day.</p>
        ) : (
          <div className="day-event-strip">
            {selectedEvents.map((event) => (
              <button key={event.id} className="day-event-pill" onClick={() => selectEvent(event)}>
                <span className={`legend-dot ${event.type === "order_received" ? "received" : event.type === "delivery_due" ? (event.overdue ? "overdue" : "due") : "delivery"}`} />
                <span><strong>{event.order_number}</strong><small>{event.customer_name}</small></span>
                <span className={`badge ${event.overdue ? "badge-danger" : statusTone(event.status)}`}>{event.overdue ? "Overdue" : humanize(event.status)}</span>
              </button>
            ))}
          </div>
        )}
      </section>

      {selectedEvent && createPortal((
        <>
          <div className="drawer-overlay" onClick={() => setSelectedEvent(null)} />
          <aside className="side-sheet" role="dialog" aria-modal="true" aria-label="Calendar event">
            <div className="sheet-head">
              <div>
                <span className="eyebrow">Calendar event</span>
                <h3>{selectedEvent.title}</h3>
                <p className="muted small">{selectedEvent.customer_name} · {selectedEvent.order_number}</p>
              </div>
              <button className="icon-btn" onClick={() => setSelectedEvent(null)} aria-label="Close">×</button>
            </div>
            <div className="sheet-body">
              <div className="drawer-detail">
                <dt>Date</dt><dd>{formatDate(selectedEvent.date)}</dd>
                <dt>Type</dt><dd>{selectedEvent.type === "order_received" ? "Order received" : selectedEvent.type === "delivery_due" ? "Promised delivery" : selectedEvent.type === "calendar" ? `Calendar event · ${selectedEvent.source?.replace("_calendar", "") ?? "local"}` : "Planned delivery"}</dd>
                <dt>Amount</dt><dd>{formatMoney(selectedEvent.amount)}</dd>
                <dt>Status</dt><dd><span className={`badge ${selectedEvent.overdue ? "badge-danger" : statusTone(selectedEvent.status)}`}>{selectedEvent.overdue ? "Overdue" : humanize(selectedEvent.status)}</span></dd>
              </div>
              {selectedEvent.type === "delivery_due" && canEditOrders && (
                <form className="stack" onSubmit={reschedule}>
                  <h4>Reschedule delivery</h4>
                  <div className="form-grid">
                    <label>
                      New promised date
                      <input type="date" value={rescheduleDate} onChange={(e) => setRescheduleDate(e.target.value)} required />
                    </label>
                    <label>
                      Reason
                      <input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Customer request" />
                    </label>
                  </div>
                  <div className="form-actions">
                    <button className="btn btn-primary" type="submit" disabled={saving}>
                      {saving ? "Rescheduling…" : "Reschedule delivery"}
                    </button>
                    <button className="btn btn-ghost" type="button" onClick={() => onNavigate("orders")}>Open orders</button>
                  </div>
                </form>
              )}
              {selectedEvent.type !== "delivery_due" && selectedEvent.type !== "calendar" && (
                <div className="form-actions">
                  <button className="btn btn-ghost" onClick={() => onNavigate("orders")}>Open orders</button>
                </div>
              )}
            </div>
          </aside>
        </>
      ), document.body)}
    </div>
  );
}
