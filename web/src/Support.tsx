import { FormEvent, useEffect, useState } from "react";
import { ApiError, Me, SupportSLA, SupportTicket, supportApi } from "./api";
import { formatDate, humanize, statusTone } from "./format";

type Props = { me: Me };

export function Support({ me }: Props) {
  const [tickets, setTickets] = useState<SupportTicket[]>([]);
  const [sla, setSla] = useState<SupportSLA | null>(null);
  const [status, setStatus] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [selected, setSelected] = useState<SupportTicket | null>(null);
  const [reply, setReply] = useState("");
  const [busy, setBusy] = useState(false);
  const [form, setForm] = useState({ subject: "", description: "", category: "general", priority: "normal" });

  const canCreate = me.permissions.includes("support.create");
  const canReply = me.permissions.includes("support.reply");
  const canManage = me.permissions.includes("support.manage");

  useEffect(() => { void load(); }, [status]);

  async function load() {
    setLoading(true); setError(null);
    try {
      const [ticketRes, slaRes] = await Promise.all([supportApi.tickets(status), supportApi.sla()]);
      setTickets(ticketRes.data); setSla(slaRes.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load support tickets.");
    } finally { setLoading(false); }
  }

  async function createTicket(event: FormEvent) {
    event.preventDefault();
    setBusy(true); setError(null); setNotice(null);
    try {
      const result = await supportApi.create(form);
      setNotice(`${result.data.ticket_number} opened. Our team will reply here.`);
      setForm({ subject: "", description: "", category: "general", priority: "normal" });
      setCreating(false);
      await load();
      setSelected(result.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not open the ticket.");
    } finally { setBusy(false); }
  }

  async function open(ticket: SupportTicket) {
    setError(null); setNotice(null); setReply("");
    try {
      setSelected((await supportApi.ticket(ticket.id)).data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not open the ticket.");
    }
  }

  async function sendReply(event: FormEvent) {
    event.preventDefault();
    if (!selected || !reply.trim()) return;
    setBusy(true); setError(null);
    try {
      const result = await supportApi.reply(selected.id, reply.trim());
      setSelected(result.data);
      setReply("");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not send the reply.");
    } finally { setBusy(false); }
  }

  async function setTicketStatus(next: string) {
    if (!selected) return;
    setBusy(true); setError(null);
    try {
      const result = await supportApi.update(selected.id, { status: next });
      setSelected(result.data);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not update the ticket.");
    } finally { setBusy(false); }
  }

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div>
          <h1>Support</h1>
          <p className="muted">Talk to the Sewio team. Replies appear here and in your notifications. <a className="link small" href="/status">Service status</a></p>
        </div>
        <div className="toolbar-filters">
          <select value={status} onChange={(event) => setStatus(event.target.value)}>
            <option value="">All tickets</option>
            <option value="open">Open</option>
            <option value="pending">Waiting on you</option>
            <option value="resolved">Resolved</option>
            <option value="closed">Closed</option>
          </select>
          {canCreate && <button className="btn btn-primary" onClick={() => setCreating(true)}>New ticket</button>}
        </div>
      </section>

      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      {creating && canCreate && (
        <section className="card">
          <div className="card-head"><div><h3>Open a ticket</h3><p className="muted">Describe what happened and what you expected.</p></div></div>
          <form className="stack" onSubmit={createTicket}>
            <div className="form-grid">
              <label className="span-2">Subject<input value={form.subject} onChange={(event) => setForm({ ...form, subject: event.target.value })} required minLength={3} maxLength={200} /></label>
              <label>Category<select value={form.category} onChange={(event) => setForm({ ...form, category: event.target.value })}>
                <option value="general">General</option><option value="billing">Billing</option><option value="bug">Bug</option>
                <option value="feature">Feature request</option><option value="data">Data / import</option><option value="onboarding">Onboarding</option>
              </select></label>
              <label>Priority<select value={form.priority} onChange={(event) => setForm({ ...form, priority: event.target.value })}>
                <option value="low">Low</option><option value="normal">Normal</option><option value="high">High</option><option value="urgent">Urgent</option>
              </select></label>
              <label className="span-2">Details<textarea rows={5} value={form.description} onChange={(event) => setForm({ ...form, description: event.target.value })} required minLength={10} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={busy}>{busy ? "Sending…" : "Open ticket"}</button><button className="btn btn-ghost" type="button" onClick={() => setCreating(false)}>Cancel</button></div>
          </form>
        </section>
      )}

      {sla && (
        <section className="kpi-grid" aria-label="Support SLA">
          <article className="kpi"><span>Open tickets</span><strong>{sla.open}</strong><small>{sla.total} total</small></article>
          <article className="kpi"><span>On track</span><strong>{sla.on_track}</strong><small>{sla.at_risk} at risk</small></article>
          <article className="kpi"><span>Breached</span><strong>{sla.breached}</strong><small>{sla.met} met</small></article>
          <article className="kpi"><span>First response</span><strong>{sla.avg_first_response_hours.toFixed(1)}h</strong><small>{sla.first_response_rate.toFixed(0)}% answered</small></article>
        </section>
      )}

      <section className="card">
        <div className="card-head"><div><h3>Your tickets</h3><p className="muted">{tickets.filter((ticket) => ticket.status !== "closed").length} active · {tickets.length} total</p></div></div>
        {loading ? <p className="muted">Loading tickets…</p> : tickets.length === 0 ? (
          <div className="empty-state"><strong>No support tickets</strong><p>Open one when something blocks your work.</p></div>
        ) : (
          <div className="table-wrap"><table>
            <thead><tr><th>Ticket</th><th>Subject</th><th>Priority</th><th>Status</th><th>SLA</th><th>Updated</th></tr></thead>
            <tbody>{tickets.map((ticket) => (
              <tr key={ticket.id} className="clickable" onClick={() => void open(ticket)}>
                <td className="mono">{ticket.ticket_number}</td>
                <td><strong>{ticket.subject}</strong><span className="muted small"> · {humanize(ticket.category)}</span></td>
                <td><span className={`badge ${statusTone(ticket.priority)}`}>{ticket.priority}</span></td>
                <td><span className={`badge ${statusTone(ticket.status)}`}>{humanize(ticket.status)}</span></td>
                <td><span className={`badge ${statusTone(ticket.sla_state)}`}>{humanize(ticket.sla_state)}</span>{ticket.resolution_due_at && ticket.status !== "resolved" && ticket.status !== "closed" && <div className="muted small">Due {formatDate(ticket.resolution_due_at.slice(0, 10))}</div>}</td>
                <td>{formatDate(ticket.updated_at.slice(0, 10))}</td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      {selected && (
        <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) setSelected(null); }}>
          <div className="modal-card" role="dialog" aria-modal="true" aria-label={selected.subject}>
            <div className="card-head">
              <div>
                <span className="eyebrow mono">{selected.ticket_number}</span>
                <h2>{selected.subject}</h2>
                <p className="muted">{humanize(selected.category)} · {selected.priority} priority · opened {formatDate(selected.created_at.slice(0, 10))}</p>
                <p className="muted small">SLA: {humanize(selected.sla_state)}{selected.first_response_due_at ? ` · first response by ${formatDate(selected.first_response_due_at.slice(0, 10))}` : ""}{selected.resolution_due_at ? ` · resolve by ${formatDate(selected.resolution_due_at.slice(0, 10))}` : ""}</p>
              </div>
              <button className="icon-btn" type="button" onClick={() => setSelected(null)} aria-label="Close">×</button>
            </div>
            <div className="support-thread">
              <article className="support-message requester">
                <header><strong>{selected.created_by_name ?? "You"}</strong><span className="muted small">{formatDate(selected.created_at.slice(0, 10))}</span></header>
                <p>{selected.description}</p>
              </article>
              {(selected.messages ?? []).map((message) => (
                <article key={message.id} className={`support-message ${message.author_role}`}>
                  <header><strong>{message.author_name || (message.author_role === "support" ? "Sewio support" : "You")}</strong><span className="muted small">{formatDate(message.created_at.slice(0, 10))}</span></header>
                  <p>{message.body}</p>
                </article>
              ))}
            </div>
            {selected.status === "closed" ? (
              <p className="muted">This ticket is closed{canManage ? ". Reopen it to continue the conversation." : "."}</p>
            ) : canReply ? (
              <form className="stack" onSubmit={sendReply}>
                <label>Reply<textarea rows={3} value={reply} onChange={(event) => setReply(event.target.value)} placeholder="Add more detail or answer our question…" /></label>
                <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={busy || !reply.trim()}>{busy ? "Sending…" : "Send reply"}</button></div>
              </form>
            ) : null}
            {canManage && (
              <div className="form-actions">
                {selected.status !== "resolved" && selected.status !== "closed" && <button className="btn btn-ghost btn-sm" type="button" disabled={busy} onClick={() => void setTicketStatus("resolved")}>Mark resolved</button>}
                {selected.status !== "closed" && <button className="btn btn-ghost btn-sm" type="button" disabled={busy} onClick={() => void setTicketStatus("closed")}>Close ticket</button>}
                {selected.status === "closed" && <button className="btn btn-ghost btn-sm" type="button" disabled={busy} onClick={() => void setTicketStatus("open")}>Reopen</button>}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
