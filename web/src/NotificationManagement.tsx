import { FormEvent, useEffect, useState } from "react";
import { ApiError, NotificationAdminRecord, notificationManagementApi } from "./api";
import { humanize } from "./format";

type Notify = { setError: (value: string | null) => void; setNotice: (value: string | null) => void };
type NotifyProps = { notify: Notify };

type Section =
  | "overview" | "events" | "templates" | "template_changes" | "policies" | "provider"
  | "deliveries" | "organizations" | "analytics" | "audit";

const NAV: { key: Section; label: string }[] = [
  { key: "overview", label: "Overview" },
  { key: "events", label: "Notification Events" },
  { key: "templates", label: "Email Templates" },
  { key: "template_changes", label: "Template Approvals" },
  { key: "policies", label: "Global Policies" },
  { key: "provider", label: "Email Provider" },
  { key: "deliveries", label: "Delivery Logs" },
  { key: "organizations", label: "Organizations" },
  { key: "analytics", label: "Analytics" },
  { key: "audit", label: "Audit & Suppressions" },
];

const CHANNELS = ["in_app", "email", "sms", "whatsapp"];

function errText(err: unknown, fallback: string) {
  return err instanceof ApiError ? err.details?.[0]?.message ?? err.message : fallback;
}

function dt(value?: string | null) {
  if (!value) return "-";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString("en-IN", { day: "2-digit", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });
}

function tone(status?: string | null) {
  switch (status) {
    case "sent": case "delivered": case "active": case "success": return "badge-success";
    case "failed": case "dead_letter": case "cancelled": return "badge-danger";
    case "queued": case "processing": case "retry": case "pending": return "badge-warning";
    default: return "badge-info";
  }
}

function listText(value: unknown): string {
  return Array.isArray(value) ? value.join(", ") : "";
}

export function NotificationManagement() {
  const [section, setSection] = useState<Section>("overview");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const notify = { setError, setNotice };

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div>
          <span className="eyebrow">Super admin</span>
          <h2>Notification Management</h2>
          <p className="muted">Global notification infrastructure, policies, rich email templates, provider settings and delivery monitoring.</p>
        </div>
      </section>
      <nav className="crm-nav" aria-label="Notification management sections">
        {NAV.map((item) => (
          <button key={item.key} className={section === item.key ? "active" : ""} onClick={() => { setError(null); setNotice(null); setSection(item.key); }}>
            {item.label}
          </button>
        ))}
      </nav>
      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {section === "overview" && <OverviewSection notify={notify} />}
      {section === "events" && <EventsSection notify={notify} />}
      {section === "templates" && <TemplatesSection notify={notify} />}
      {section === "template_changes" && <TemplateApprovalsSection notify={notify} />}
      {section === "policies" && <PoliciesSection notify={notify} />}
      {section === "provider" && <ProviderSection notify={notify} />}
      {section === "deliveries" && <DeliveriesSection notify={notify} />}
      {section === "organizations" && <OrganizationsSection notify={notify} />}
      {section === "analytics" && <AnalyticsSection notify={notify} />}
      {section === "audit" && <AuditSection notify={notify} />}
    </div>
  );
}

function Kpi({ label, value, hint }: { label: string; value: string | number; hint: string }) {
  return (
    <div className="notif-kpi">
      <span className="muted small">{label}</span>
      <strong>{value}</strong>
      <span className="muted small">{hint}</span>
    </div>
  );
}

function OverviewSection({ notify }: NotifyProps) {
  const [data, setData] = useState<NotificationAdminRecord | null>(null);
  const [loading, setLoading] = useState(true);

  async function load() {
    setLoading(true); notify.setError(null);
    try { setData((await notificationManagementApi.overview()).data); }
    catch (err) { notify.setError(errText(err, "Could not load notification overview.")); }
    finally { setLoading(false); }
  }
  useEffect(() => { void load(); }, []);

  if (loading && !data) return <p className="muted">Loading notification overview...</p>;
  if (!data) return null;
  const queue = (data.queue ?? {}) as Record<string, number>;
  const staff = (data.staff_deliveries ?? {}) as Record<string, number>;
  const providers = (data.providers ?? []) as NotificationAdminRecord[];
  const recent = (data.recent_deliveries ?? []) as NotificationAdminRecord[];
  const failures = (data.recent_failures ?? []) as NotificationAdminRecord[];
  return (
    <>
      <div className="notif-kpi-grid">
        <Kpi label="Registered events" value={data.events ?? 0} hint={`${data.mandatory_events ?? 0} mandatory`} />
        <Kpi label="Email templates" value={data.active_templates ?? 0} hint={`${data.templates ?? 0} total versions tracked`} />
        <Kpi label="Configured organizations" value={data.configured_organizations ?? 0} hint={`${data.customer_configured_organizations ?? 0} customer overrides`} />
        <Kpi label="Queue backlog" value={(queue.queued ?? 0) + (queue.processing ?? 0)} hint={`${queue.dead_letter ?? 0} dead letters`} />
        <Kpi label="Staff emails" value={staff.sent ?? 0} hint={`${staff.failed ?? 0} failed`} />
        <Kpi label="Customer emails sent" value={queue.sent ?? 0} hint={`${queue.failed ?? 0} failed`} />
      </div>
      <section className="card">
        <div className="card-head"><div><h3>Email delivery configuration</h3><p className="muted">Environment fallback: {String(data.env_email_provider ?? "smtp")} ({data.env_email_configured ? "configured" : "not configured"}).</p></div><button className="btn btn-ghost btn-sm" onClick={() => void load()}>Refresh</button></div>
        {providers.length === 0 ? <p className="muted">No database provider configuration overrides the environment provider. Configure one under Email Provider.</p> : (
          <div className="table-wrap"><table><thead><tr><th>Provider</th><th>Status</th><th>Sender</th><th>Credentials</th><th>Updated</th></tr></thead><tbody>
            {providers.map((p) => <tr key={String(p.provider)}><td><strong>{String(p.provider)}</strong></td><td><span className={`badge ${p.enabled ? "badge-success" : "badge-neutral"}`}>{p.enabled ? "enabled" : "disabled"}</span></td><td>{String(p.from_email || "-")}<br /><span className="muted small">{String(p.from_name || "")}</span></td><td>{p.has_credentials ? "Stored (sealed)" : "None"}</td><td>{dt(p.updated_at as string)}</td></tr>)}
          </tbody></table></div>
        )}
      </section>
      <section className="card">
        <div className="card-head"><div><h3>Recent failures</h3><p className="muted">Failed staff deliveries and dead-lettered customer emails.</p></div></div>
        <DeliveryTable rows={failures} onRetry={async (id, source) => {
          notify.setError(null);
          try { await notificationManagementApi.retryDelivery(id); notify.setNotice(`${humanize(source)} delivery queued for retry.`); void load(); }
          catch (err) { notify.setError(errText(err, "Could not retry delivery.")); }
        }} compact />
      </section>
      <section className="card">
        <div className="card-head"><div><h3>Recent delivery activity</h3></div></div>
        <DeliveryTable rows={recent} compact />
      </section>
    </>
  );
}

function DeliveryTable({ rows, onRetry, compact = false }: { rows: NotificationAdminRecord[]; onRetry?: (id: string, source: string) => void | Promise<void>; compact?: boolean }) {
  if (rows.length === 0) return <p className="muted small">No delivery records match.</p>;
  return (
    <div className="table-wrap"><table><thead><tr><th>Created</th>{!compact && <th>Organization</th>}<th>Event</th><th>Recipient</th><th>Channel</th><th>Status</th><th>Attempts</th><th>Error</th>{onRetry && <th>Action</th>}</tr></thead><tbody>
      {rows.map((row) => {
        const status = String(row.status ?? "");
        const retryable = status === "failed" || status === "dead_letter" || status === "queued" || status === "cancelled";
        return <tr key={String(row.id)}>
          <td>{dt(row.created_at as string)}</td>
          {!compact && <td>{String(row.tenant_name ?? "-")}</td>}
          <td><code>{String(row.event_key ?? "-")}</code></td>
          <td>{String(row.recipient_name ?? "-")}<br /><span className="muted small">{String(row.destination ?? "")}</span></td>
          <td>{String(row.channel ?? "")}</td>
          <td><span className={`badge ${tone(status)}`}>{humanize(status)}</span></td>
          <td>{String(row.attempts ?? 0)}</td>
          <td className="notif-error-cell">{String(row.error_detail ?? row.error_code ?? "-")}</td>
          {onRetry && <td>{retryable ? <button className="btn btn-ghost btn-sm" onClick={() => void onRetry(String(row.id), String(row.source ?? "delivery"))}>Retry</button> : "-"}</td>}
        </tr>;
      })}
    </tbody></table></div>
  );
}

type EventDraft = {
  key: string; name: string; description: string; module: string; category: string;
  allowed_channels: string[]; default_channels: string[]; default_recipient_roles: string;
  default_template_key: string; enabled: boolean; mandatory: boolean; org_customizable: boolean;
  customer_supported: boolean; default_customer_enabled: boolean; priority: string;
};

const EMPTY_EVENT: EventDraft = {
  key: "", name: "", description: "", module: "general", category: "general",
  allowed_channels: [...CHANNELS], default_channels: ["in_app"], default_recipient_roles: "owner, manager",
  default_template_key: "", enabled: true, mandatory: false, org_customizable: true,
  customer_supported: false, default_customer_enabled: false, priority: "normal",
};

function eventToDraft(event: NotificationAdminRecord): EventDraft {
  return {
    key: String(event.key ?? ""), name: String(event.name ?? ""), description: String(event.description ?? ""),
    module: String(event.module ?? "general"), category: String(event.category ?? "general"),
    allowed_channels: Array.isArray(event.allowed_channels) ? event.allowed_channels.map(String) : [...CHANNELS],
    default_channels: Array.isArray(event.default_channels) ? event.default_channels.map(String) : ["in_app"],
    default_recipient_roles: listText(event.default_recipient_roles) || "owner, manager",
    default_template_key: String(event.default_template_key ?? ""), enabled: event.enabled !== false,
    mandatory: Boolean(event.mandatory), org_customizable: event.org_customizable !== false,
    customer_supported: Boolean(event.customer_supported), default_customer_enabled: Boolean(event.default_customer_enabled),
    priority: String(event.priority ?? "normal"),
  };
}

function EventForm({ draft, setDraft, templates, creating, busy, onSubmit, onCancel }: {
  draft: EventDraft; setDraft: (value: EventDraft) => void; templates: NotificationAdminRecord[];
  creating: boolean; busy: boolean; onSubmit: (event: FormEvent) => void; onCancel: () => void;
}) {
  const toggle = (field: "allowed_channels" | "default_channels", channel: string) => {
    const current = draft[field];
    setDraft({ ...draft, [field]: current.includes(channel) ? current.filter((c) => c !== channel) : [...current, channel] });
  };
  return (
    <form className="stack notif-editor" onSubmit={onSubmit}>
      <div className="form-grid">
        {creating && <label>Event key<input value={draft.key} onChange={(e) => setDraft({ ...draft, key: e.target.value })} placeholder="order.created" required /></label>}
        <label>Name<input value={draft.name} onChange={(e) => setDraft({ ...draft, name: e.target.value })} required /></label>
        <label>Module<input value={draft.module} onChange={(e) => setDraft({ ...draft, module: e.target.value })} /></label>
        <label>Preference category<input value={draft.category} onChange={(e) => setDraft({ ...draft, category: e.target.value })} /></label>
        <label>Priority<select value={draft.priority} onChange={(e) => setDraft({ ...draft, priority: e.target.value })}><option value="urgent">urgent</option><option value="high">high</option><option value="normal">normal</option><option value="low">low</option></select></label>
        <label>Default template<select value={draft.default_template_key} onChange={(e) => setDraft({ ...draft, default_template_key: e.target.value })}><option value="">Generic fallback</option>{templates.map((t) => <option key={String(t.key)} value={String(t.key)}>{String(t.name)} ({String(t.key)})</option>)}</select></label>
        <label className="span-2">Description<textarea rows={2} value={draft.description} onChange={(e) => setDraft({ ...draft, description: e.target.value })} /></label>
        <label className="span-2">Default recipient roles (comma-separated)<input value={draft.default_recipient_roles} onChange={(e) => setDraft({ ...draft, default_recipient_roles: e.target.value })} /></label>
      </div>
      <div className="form-grid">
        <fieldset className="notif-fieldset"><legend>Allowed channels</legend>{CHANNELS.map((channel) => <label key={channel} className="checkbox"><input type="checkbox" checked={draft.allowed_channels.includes(channel)} onChange={() => toggle("allowed_channels", channel)} /> {humanize(channel)}</label>)}</fieldset>
        <fieldset className="notif-fieldset"><legend>Default channels</legend>{CHANNELS.filter((c) => draft.allowed_channels.includes(c)).map((channel) => <label key={channel} className="checkbox"><input type="checkbox" checked={draft.default_channels.includes(channel)} onChange={() => toggle("default_channels", channel)} /> {humanize(channel)}</label>)}</fieldset>
      </div>
      <div className="notif-flag-row">
        <label className="checkbox"><input type="checkbox" checked={draft.enabled} onChange={(e) => setDraft({ ...draft, enabled: e.target.checked })} /> Enabled globally</label>
        <label className="checkbox"><input type="checkbox" checked={draft.mandatory} onChange={(e) => setDraft({ ...draft, mandatory: e.target.checked, enabled: e.target.checked ? true : draft.enabled })} /> Mandatory global policy</label>
        <label className="checkbox"><input type="checkbox" checked={draft.org_customizable} onChange={(e) => setDraft({ ...draft, org_customizable: e.target.checked })} /> Organizations may customize</label>
        <label className="checkbox"><input type="checkbox" checked={draft.customer_supported} onChange={(e) => setDraft({ ...draft, customer_supported: e.target.checked, default_customer_enabled: e.target.checked ? draft.default_customer_enabled : false })} /> Customer notifications supported</label>
        <label className="checkbox"><input type="checkbox" disabled={!draft.customer_supported} checked={draft.default_customer_enabled} onChange={(e) => setDraft({ ...draft, default_customer_enabled: e.target.checked })} /> Customer notifications on by default</label>
      </div>
      <div className="form-actions"><button className="btn btn-primary" disabled={busy}>{busy ? "Saving..." : creating ? "Create event" : "Save event"}</button><button type="button" className="btn btn-ghost" onClick={onCancel}>Cancel</button></div>
    </form>
  );
}

function EventsSection({ notify }: NotifyProps) {
  const [events, setEvents] = useState<NotificationAdminRecord[]>([]);
  const [templates, setTemplates] = useState<NotificationAdminRecord[]>([]);
  const [draft, setDraft] = useState<EventDraft>(EMPTY_EVENT);
  const [creating, setCreating] = useState(false);
  const [editingKey, setEditingKey] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(true);

  async function load() {
    setLoading(true); notify.setError(null);
    try {
      const [eventRes, templateRes] = await Promise.all([notificationManagementApi.events(), notificationManagementApi.templates()]);
      setEvents(eventRes.data); setTemplates(templateRes.data);
    } catch (err) { notify.setError(errText(err, "Could not load notification events.")); }
    finally { setLoading(false); }
  }
  useEffect(() => { void load(); }, []);

  function startCreate() { setCreating(true); setEditingKey(null); setDraft(EMPTY_EVENT); notify.setError(null); notify.setNotice(null); }
  function startEdit(event: NotificationAdminRecord) { setCreating(false); setEditingKey(String(event.key)); setDraft(eventToDraft(event)); notify.setError(null); notify.setNotice(null); }

  async function save(event: FormEvent) {
    event.preventDefault(); setBusy(true); notify.setError(null); notify.setNotice(null);
    const payload: NotificationAdminRecord = {
      ...draft,
      default_recipient_roles: draft.default_recipient_roles.split(",").map((role) => role.trim()).filter(Boolean),
    };
    try {
      if (creating) await notificationManagementApi.createEvent(payload);
      else if (editingKey) await notificationManagementApi.updateEvent(editingKey, payload);
      notify.setNotice(creating ? "Notification event created." : "Notification event policy saved.");
      setCreating(false); setEditingKey(null); await load();
    } catch (err) { notify.setError(errText(err, "Could not save notification event.")); }
    finally { setBusy(false); }
  }

  return (
    <>
      <section className="card">
        <div className="card-head"><div><h3>Event registry</h3><p className="muted">Every event is backed by a real application trigger. New modules can register additional keys.</p></div><button className="btn btn-primary btn-sm" onClick={startCreate}>New event</button></div>
        {(creating || editingKey) && <EventForm draft={draft} setDraft={setDraft} templates={templates} creating={creating} busy={busy} onSubmit={save} onCancel={() => { setCreating(false); setEditingKey(null); }} />}
        {loading ? <p className="muted">Loading events...</p> : (
          <div className="table-wrap"><table><thead><tr><th>Event</th><th>Module</th><th>Global</th><th>Policy</th><th>Default channels</th><th>Default roles</th><th>Template</th><th>Organizations</th><th>Action</th></tr></thead><tbody>
            {events.map((event) => <tr key={String(event.key)}>
              <td><strong>{String(event.name)}</strong><br /><code>{String(event.key)}</code><br /><span className="muted small">{String(event.description ?? "")}</span></td>
              <td>{String(event.module)}<br /><span className="muted small">{String(event.category)}</span></td>
              <td><span className={`badge ${event.enabled ? "badge-success" : "badge-neutral"}`}>{event.enabled ? "enabled" : "disabled"}</span></td>
              <td><div className="notif-chip-row">{event.mandatory && <span className="badge badge-warning">mandatory</span>}{event.org_customizable ? <span className="badge badge-info">org configurable</span> : <span className="badge badge-neutral">global locked</span>}{event.customer_supported && <span className="badge badge-info">customer {event.default_customer_enabled ? "on" : "off"}</span>}</div></td>
              <td>{listText(event.default_channels)}</td>
              <td>{listText(event.default_recipient_roles)}</td>
              <td><code>{String(event.default_template_key ?? "-")}</code></td>
              <td>{String(event.org_overrides ?? 0)}</td>
              <td><button className="btn btn-ghost btn-sm" onClick={() => startEdit(event)}>Edit</button></td>
            </tr>)}
          </tbody></table></div>
        )}
      </section>
    </>
  );
}

type TemplateDraft = {
  id: string; key: string; name: string; category: string; event_key: string; subject: string;
  html_body: string; text_body: string; is_active: boolean; is_protected: boolean; customizable: boolean;
};

const EMPTY_TEMPLATE: TemplateDraft = {
  id: "", key: "", name: "", category: "general", event_key: "", subject: "", html_body: "", text_body: "",
  is_active: true, is_protected: false, customizable: true,
};

function templateToDraft(tpl: NotificationAdminRecord): TemplateDraft {
  return {
    id: String(tpl.id ?? ""), key: String(tpl.key ?? ""), name: String(tpl.name ?? ""),
    category: String(tpl.category ?? "general"), event_key: String(tpl.event_key ?? ""),
    subject: String(tpl.subject ?? ""), html_body: String(tpl.html_body ?? ""),
    text_body: String(tpl.text_body ?? ""), is_active: tpl.is_active !== false,
    is_protected: Boolean(tpl.is_protected), customizable: tpl.customizable !== false,
  };
}

function TemplatesSection({ notify }: NotifyProps) {
  const [templates, setTemplates] = useState<NotificationAdminRecord[]>([]);
  const [draft, setDraft] = useState<TemplateDraft>(EMPTY_TEMPLATE);
  const [versions, setVersions] = useState<NotificationAdminRecord[]>([]);
  const [preview, setPreview] = useState<{ subject: string; html: string } | null>(null);
  const [testTo, setTestTo] = useState("");
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(true);
  const creating = !draft.id;

  async function load(selectID?: string) {
    setLoading(true); notify.setError(null);
    try {
      const rows = (await notificationManagementApi.templates()).data;
      setTemplates(rows);
      if (selectID) await selectTemplate(selectID, rows);
    } catch (err) { notify.setError(errText(err, "Could not load email templates.")); }
    finally { setLoading(false); }
  }
  async function selectTemplate(id: string, rows?: NotificationAdminRecord[]) {
    notify.setError(null); notify.setNotice(null); setPreview(null);
    try {
      const detail = (await notificationManagementApi.template(id)).data;
      setDraft(templateToDraft(detail));
      setVersions((await notificationManagementApi.templateVersions(id)).data);
      if (rows) setTemplates(rows);
    } catch (err) { notify.setError(errText(err, "Could not load template.")); }
  }
  useEffect(() => { void load(); }, []);

  function newTemplate() {
    setDraft(EMPTY_TEMPLATE); setVersions([]); setPreview(null); notify.setError(null); notify.setNotice(null);
  }

  async function save(event: FormEvent) {
    event.preventDefault(); setBusy(true); notify.setError(null); notify.setNotice(null);
    const payload: NotificationAdminRecord = {
      name: draft.name, category: draft.category, event_key: draft.event_key, subject: draft.subject,
      html_body: draft.html_body, text_body: draft.text_body, is_active: draft.is_active,
      is_protected: draft.is_protected, customizable: draft.customizable,
    };
    try {
      if (creating) {
        const created = (await notificationManagementApi.createTemplate({ ...payload, key: draft.key })).data;
        notify.setNotice("Template created.");
        await load(String(created.id));
      } else {
        await notificationManagementApi.updateTemplate(draft.id, payload);
        notify.setNotice("Template saved. A version was recorded when content changed.");
        await load(draft.id);
      }
    } catch (err) { notify.setError(errText(err, "Could not save template.")); }
    finally { setBusy(false); }
  }

  async function runPreview() {
    setBusy(true); notify.setError(null);
    try {
      const input = creating ? {} : { subject: draft.subject, html_body: draft.html_body, text_body: draft.text_body };
      if (creating) { notify.setError("Save the template before previewing it."); return; }
      const result = (await notificationManagementApi.previewTemplate(draft.id, input)).data;
      setPreview({ subject: String(result.subject ?? ""), html: String(result.html ?? "") });
    } catch (err) { notify.setError(errText(err, "Could not preview template.")); }
    finally { setBusy(false); }
  }

  async function duplicate() {
    if (creating) return;
    setBusy(true); notify.setError(null);
    try {
      const copy = (await notificationManagementApi.duplicateTemplate(draft.id)).data;
      notify.setNotice("Template duplicated as an inactive draft.");
      await load(String(copy.id));
    } catch (err) { notify.setError(errText(err, "Could not duplicate template.")); }
    finally { setBusy(false); }
  }

  async function activate() {
    if (creating) return;
    setBusy(true); notify.setError(null);
    try {
      await notificationManagementApi.activateTemplate(draft.id);
      notify.setNotice("Template activated.");
      await load(draft.id);
    } catch (err) { notify.setError(errText(err, "Could not activate template.")); }
    finally { setBusy(false); }
  }

  async function sendTest(event: FormEvent) {
    event.preventDefault();
    if (creating) { notify.setError("Save the template before sending a test email."); return; }
    setBusy(true); notify.setError(null); notify.setNotice(null);
    try {
      const result = (await notificationManagementApi.testTemplate(draft.id, { to: testTo.trim(), subject: draft.subject, html_body: draft.html_body, text_body: draft.text_body })).data;
      notify.setNotice(`Test email sent through ${String(result.provider ?? "provider")} (${String(result.provider_message_id ?? "accepted")}).`);
    } catch (err) { notify.setError(errText(err, "Could not send test email.")); }
    finally { setBusy(false); }
  }

  return (
    <div className="notif-template-layout">
      <section className="card notif-template-list">
        <div className="card-head"><div><h3>Email templates</h3><p className="muted">{templates.length} templates</p></div><button className="btn btn-primary btn-sm" onClick={newTemplate}>New template</button></div>
        {loading && templates.length === 0 ? <p className="muted">Loading templates...</p> : (
          <div className="notif-template-items">
            {templates.map((tpl) => <button key={String(tpl.id)} type="button" className={`notif-template-item${draft.id === String(tpl.id) ? " active" : ""}`} onClick={() => void selectTemplate(String(tpl.id))}>
              <strong>{String(tpl.name)}</strong>
              <code>{String(tpl.key)}</code>
              <span className="notif-chip-row"><span className={`badge ${tpl.is_active ? "badge-success" : "badge-neutral"}`}>{tpl.is_active ? "active" : "inactive"}</span>{tpl.is_protected && <span className="badge badge-warning">protected</span>}<span className="badge badge-info">v{String(tpl.current_version ?? 1)}</span></span>
            </button>)}
          </div>
        )}
      </section>
      <section className="card notif-template-editor">
        <div className="card-head"><div><h3>{creating ? "New template" : draft.name || "Template"}</h3><p className="muted">Rich responsive HTML with escaped variables. Protected system layout and legal footer are wrapped automatically.</p></div></div>
        <form className="stack" onSubmit={save}>
          <div className="form-grid">
            <label>Template key<input value={draft.key} disabled={!creating} onChange={(e) => setDraft({ ...draft, key: e.target.value })} placeholder="order_update" required /></label>
            <label>Name<input value={draft.name} onChange={(e) => setDraft({ ...draft, name: e.target.value })} required /></label>
            <label>Category<input value={draft.category} onChange={(e) => setDraft({ ...draft, category: e.target.value })} /></label>
            <label>Event key (optional)<input value={draft.event_key} onChange={(e) => setDraft({ ...draft, event_key: e.target.value })} placeholder="order.created" /></label>
            <label className="span-2">Subject<input value={draft.subject} onChange={(e) => setDraft({ ...draft, subject: e.target.value })} required /></label>
            <label className="span-2">Editable HTML fragment<textarea className="notif-code" rows={11} value={draft.html_body} onChange={(e) => setDraft({ ...draft, html_body: e.target.value })} required /></label>
            <label className="span-2">Plain-text version<textarea className="notif-code" rows={5} value={draft.text_body} onChange={(e) => setDraft({ ...draft, text_body: e.target.value })} /></label>
          </div>
          <p className="muted small">Variables: organization_name, organization_logo, customer_name, customer_email, order_number, order_date, order_status, order_items, order_total, delivery_date, invoice_number, payment_status, payment_amount, application_url, notification_title, notification_body, action_url, action_button, timestamp.</p>
          <div className="notif-flag-row">
            <label className="checkbox"><input type="checkbox" checked={draft.is_active} onChange={(e) => setDraft({ ...draft, is_active: e.target.checked })} /> Active</label>
            <label className="checkbox"><input type="checkbox" checked={draft.customizable} onChange={(e) => setDraft({ ...draft, customizable: e.target.checked })} /> Organizations may customize content</label>
            <label className="checkbox"><input type="checkbox" checked={draft.is_protected} onChange={(e) => setDraft({ ...draft, is_protected: e.target.checked })} /> Protected (organization override blocked)</label>
          </div>
          <div className="form-actions">
            <button className="btn btn-primary" disabled={busy}>{busy ? "Working..." : creating ? "Create template" : "Save template"}</button>
            {!creating && <button type="button" className="btn btn-ghost" onClick={() => void runPreview()} disabled={busy}>Preview</button>}
            {!creating && <button type="button" className="btn btn-ghost" onClick={() => void duplicate()} disabled={busy}>Duplicate</button>}
            {!creating && !draft.is_active && <button type="button" className="btn btn-ghost" onClick={() => void activate()} disabled={busy}>Activate</button>}
          </div>
        </form>
        {!creating && (
          <form className="inline-form notif-test-form" onSubmit={sendTest}>
            <label className="grow">Send test email<input type="email" value={testTo} onChange={(e) => setTestTo(e.target.value)} placeholder="you@example.com" required /></label>
            <button className="btn btn-primary btn-sm" disabled={busy}>Send test</button>
          </form>
        )}
        {preview && (
          <div className="notif-preview">
            <div className="card-head"><div><h4>Preview</h4><p className="muted small">{preview.subject}</p></div><button className="btn btn-ghost btn-sm" onClick={() => setPreview(null)}>Close preview</button></div>
            <iframe title="Email template preview" sandbox="" srcDoc={preview.html} className="notif-preview-frame" />
          </div>
        )}
        {versions.length > 0 && <div className="notif-versions"><h4>Version history</h4><div className="notif-chip-row">{versions.map((v) => <span key={String(v.id)} className="badge badge-neutral">v{String(v.version)} - {dt(v.created_at as string)}</span>)}</div></div>}
      </section>
    </div>
  );
}

function TemplateApprovalsSection({ notify }: NotifyProps) {
  const [rows, setRows] = useState<NotificationAdminRecord[]>([]);
  const [filter, setFilter] = useState("pending");
  const [notes, setNotes] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  async function load() {
    setLoading(true); notify.setError(null);
    try {
      const query = filter ? `status=${encodeURIComponent(filter)}` : "";
      setRows((await notificationManagementApi.templateChanges(query)).data);
    } catch (err) { notify.setError(errText(err, "Could not load template changes.")); }
    finally { setLoading(false); }
  }
  useEffect(() => { void load(); }, [filter]);

  async function review(id: string, approve: boolean) {
    setBusy(id); notify.setError(null); notify.setNotice(null);
    try {
      const input = { review_note: notes[id] ?? "" };
      if (approve) await notificationManagementApi.approveTemplateChange(id, input);
      else await notificationManagementApi.rejectTemplateChange(id, input);
      notify.setNotice(approve ? "Template change approved and applied to the organization." : "Template change rejected. The live template was not changed.");
      await load();
    } catch (err) { notify.setError(errText(err, approve ? "Could not approve template change." : "Could not reject template change.")); }
    finally { setBusy(null); }
  }

  return (
    <section className="card">
      <div className="card-head">
        <div><h3>Organization template approvals</h3><p className="muted">Organization administrators submit template changes for Super Admin approval. Only approved changes update the live organization override.</p></div>
        <label>Status<select value={filter} onChange={(e) => setFilter(e.target.value)}><option value="pending">Pending</option><option value="">All</option><option value="approved">Approved</option><option value="rejected">Rejected</option></select></label>
      </div>
      {loading && rows.length === 0 ? <p className="muted">Loading template changes...</p> : rows.length === 0 ? <p className="muted">No template changes found for this filter.</p> : (
        <div className="table-wrap"><table>
          <thead><tr><th>Organization</th><th>Event</th><th>Action</th><th>Content</th><th>Requested</th><th>Status</th><th>Review</th></tr></thead>
          <tbody>{rows.map((row) => {
            const id = String(row.id); const pending = String(row.status) === "pending";
            return <tr key={id}>
              <td><strong>{String(row.tenant_name ?? "")}</strong><div className="muted small mono">{String(row.tenant_id ?? "")}</div></td>
              <td><strong>{String(row.event_name ?? row.event_key ?? "")}</strong><div className="muted small mono">{String(row.event_key ?? "")}</div></td>
              <td>{humanize(String(row.action ?? ""))}</td>
              <td>{String(row.action) === "reset" ? <span className="muted small">Reset to global template</span> : <div><strong>{String(row.subject ?? "")}</strong><div className="muted small">{[String(row.text_body ?? ""), String(row.html_body ?? "")].find((v) => v.trim().length > 0)?.slice(0, 140)}</div></div>}</td>
              <td>{String(row.requested_by_name || "-")}<div className="muted small">{dt(row.requested_at as string)}</div></td>
              <td><span className={`badge ${tone(String(row.status ?? ""))}`}>{humanize(String(row.status ?? ""))}</span>{row.review_note ? <div className="muted small">{String(row.review_note)}</div> : null}</td>
              <td>{pending ? <div className="stack-xs"><input aria-label={`Review note for ${id}`} placeholder="Optional note" value={notes[id] ?? ""} onChange={(e) => setNotes({ ...notes, [id]: e.target.value })} /><div className="form-actions"><button className="btn btn-primary btn-sm" disabled={busy === id} onClick={() => void review(id, true)}>Approve</button><button className="btn btn-ghost btn-sm" disabled={busy === id} onClick={() => void review(id, false)}>Reject</button></div></div> : <span className="muted small">Reviewed {dt(row.reviewed_at as string)}{row.reviewed_by_name ? ` by ${String(row.reviewed_by_name)}` : ""}</span>}</td>
            </tr>;
          })}</tbody>
        </table></div>
      )}
    </section>
  );
}

function PoliciesSection({ notify }: NotifyProps) {
  const [events, setEvents] = useState<NotificationAdminRecord[]>([]);
  const [busyKey, setBusyKey] = useState<string | null>(null);

  async function load() {
    notify.setError(null);
    try { setEvents((await notificationManagementApi.events()).data); }
    catch (err) { notify.setError(errText(err, "Could not load global policies.")); }
  }
  useEffect(() => { void load(); }, []);

  async function patch(event: NotificationAdminRecord, input: NotificationAdminRecord, message: string) {
    setBusyKey(String(event.key)); notify.setError(null); notify.setNotice(null);
    try { await notificationManagementApi.updateEvent(String(event.key), input); notify.setNotice(message); await load(); }
    catch (err) { notify.setError(errText(err, "Could not update global policy.")); }
    finally { setBusyKey(null); }
  }

  return (
    <section className="card">
      <div className="card-head"><div><h3>Global policies</h3><p className="muted">Mandatory policies cannot be disabled or overridden by organizations. Globally disabled events cannot be enabled at organization level.</p></div></div>
      <div className="table-wrap"><table><thead><tr><th>Event</th><th>Globally enabled</th><th>Mandatory</th><th>Organization customization</th><th>Customer policy</th><th>Priority</th></tr></thead><tbody>
        {events.map((event) => {
          const key = String(event.key); const busy = busyKey === key;
          return <tr key={key}>
            <td><strong>{String(event.name)}</strong><br /><code>{key}</code></td>
            <td><button className={`btn btn-sm ${event.enabled ? "btn-ghost" : "btn-primary"}`} disabled={busy || Boolean(event.mandatory && event.enabled)} onClick={() => void patch(event, { enabled: !event.enabled }, `${String(event.name)} ${event.enabled ? "disabled" : "enabled"} globally.`)}>{event.enabled ? "Enabled" : "Disabled"}</button></td>
            <td><label className="checkbox"><input type="checkbox" checked={Boolean(event.mandatory)} disabled={busy} onChange={(e) => void patch(event, { mandatory: e.target.checked, ...(e.target.checked ? { enabled: true } : {}) }, e.target.checked ? "Mandatory policy enabled." : "Mandatory policy removed.")} /> Mandatory</label></td>
            <td><label className="checkbox"><input type="checkbox" checked={Boolean(event.org_customizable)} disabled={busy} onChange={(e) => void patch(event, { org_customizable: e.target.checked }, "Organization customization policy updated.")} /> Allowed</label></td>
            <td>{event.customer_supported ? <div className="stack-xs"><span className="badge badge-info">supported</span><label className="checkbox"><input type="checkbox" checked={Boolean(event.default_customer_enabled)} disabled={busy} onChange={(e) => void patch(event, { default_customer_enabled: e.target.checked }, "Customer default updated.")} /> On by default</label></div> : <span className="muted small">Not applicable</span>}</td>
            <td><select aria-label={`Priority for ${key}`} value={String(event.priority ?? "normal")} disabled={busy} onChange={(e) => void patch(event, { priority: e.target.value }, "Event priority updated.")}><option value="urgent">urgent</option><option value="high">high</option><option value="normal">normal</option><option value="low">low</option></select></td>
          </tr>;
        })}
      </tbody></table></div>
    </section>
  );
}

function ProviderSection({ notify }: NotifyProps) {
  const [settings, setSettings] = useState<NotificationAdminRecord | null>(null);
  const [branding, setBranding] = useState({ brand_name: "Sewio", accent_color: "#0f766e", logo_url: "", footer_text: "", support_email: "" });
  const [delivery, setDelivery] = useState({ rate_limit_per_minute: 60, max_attempts: 5, backoff_seconds: 60, max_backoff_seconds: 1800 });
  const [provider, setProvider] = useState("smtp");
  const [providerEnabled, setProviderEnabled] = useState(false);
  const [providerMeta, setProviderMeta] = useState({ from_name: "", from_email: "", reply_to: "" });
  const [config, setConfig] = useState<Record<string, string>>({});
  const [testTo, setTestTo] = useState("");
  const [busy, setBusy] = useState(false);

  async function load() {
    notify.setError(null);
    try {
      const data = (await notificationManagementApi.settings()).data;
      setSettings(data);
      const b = (data.branding ?? {}) as NotificationAdminRecord;
      setBranding({
        brand_name: String(b.brand_name ?? "Sewio"), accent_color: String(b.accent_color ?? "#0f766e"),
        logo_url: String(b.logo_url ?? ""), footer_text: String(b.footer_text ?? ""), support_email: String(b.support_email ?? ""),
      });
      const d = (data.delivery ?? {}) as NotificationAdminRecord;
      setDelivery({
        rate_limit_per_minute: Number(d.rate_limit_per_minute ?? 60), max_attempts: Number(d.max_attempts ?? 5),
        backoff_seconds: Number(d.backoff_seconds ?? 60), max_backoff_seconds: Number(d.max_backoff_seconds ?? 1800),
      });
      const rows = (data.providers ?? []) as NotificationAdminRecord[];
      const first = rows.find((row) => row.provider === provider) ?? rows[0];
      if (first) {
        setProvider(String(first.provider));
        setProviderEnabled(Boolean(first.enabled));
        setProviderMeta({ from_name: String(first.from_name ?? ""), from_email: String(first.from_email ?? ""), reply_to: String(first.reply_to ?? "") });
      }
    } catch (err) { notify.setError(errText(err, "Could not load notification settings.")); }
  }
  useEffect(() => { void load(); }, []);

  function chooseProvider(value: string, rows?: NotificationAdminRecord[]) {
    setProvider(value);
    const list = rows ?? ((settings?.providers ?? []) as NotificationAdminRecord[]);
    const row = list.find((item) => item.provider === value);
    setProviderEnabled(Boolean(row?.enabled));
    setProviderMeta({ from_name: String(row?.from_name ?? ""), from_email: String(row?.from_email ?? ""), reply_to: String(row?.reply_to ?? "") });
    setConfig({});
  }

  async function saveBrandingAndLimits(event: FormEvent) {
    event.preventDefault(); setBusy(true); notify.setError(null); notify.setNotice(null);
    try { await notificationManagementApi.saveSettings({ branding, delivery }); notify.setNotice("Branding and delivery limits saved."); await load(); }
    catch (err) { notify.setError(errText(err, "Could not save settings.")); }
    finally { setBusy(false); }
  }

  async function saveProvider(event: FormEvent) {
    event.preventDefault(); setBusy(true); notify.setError(null); notify.setNotice(null);
    const cleanConfig: Record<string, string> = {};
    Object.entries(config).forEach(([key, value]) => { if (value.trim() !== "") cleanConfig[key] = value.trim(); });
    try {
      await notificationManagementApi.saveSettings({ provider: { provider, enabled: providerEnabled, config: cleanConfig, ...providerMeta } });
      notify.setNotice(`${provider.toUpperCase()} provider configuration saved. Secrets are sealed and never returned.`);
      setConfig({}); await load();
    } catch (err) { notify.setError(errText(err, "Could not save provider configuration.")); }
    finally { setBusy(false); }
  }

  async function testProvider(event: FormEvent) {
    event.preventDefault(); setBusy(true); notify.setError(null); notify.setNotice(null);
    try {
      const result = (await notificationManagementApi.testProvider(testTo.trim())).data;
      notify.setNotice(`Test email sent through ${String(result.provider ?? "provider")} (${String(result.provider_message_id ?? "accepted")}).`);
    } catch (err) { notify.setError(errText(err, "Could not send test email.")); }
    finally { setBusy(false); }
  }

  const providers = (settings?.providers ?? []) as NotificationAdminRecord[];
  const configFields: Record<string, { key: string; label: string; type?: string; hint?: string }[]> = {
    smtp: [{ key: "host", label: "SMTP host" }, { key: "port", label: "Port", hint: "587" }, { key: "user", label: "Username" }, { key: "pass", label: "Password", type: "password", hint: "Leave blank to keep existing" }],
    mailjet: [{ key: "api_key", label: "API key" }, { key: "api_secret", label: "API secret", type: "password", hint: "Leave blank to keep existing" }, { key: "sandbox", label: "Sandbox (true/false)" }],
    webhook: [{ key: "url", label: "Webhook URL" }, { key: "token", label: "Bearer token", type: "password", hint: "Leave blank to keep existing" }],
    whatsapp: [{ key: "phone_number_id", label: "Phone number ID" }, { key: "access_token", label: "Access token", type: "password", hint: "Leave blank to keep existing" }, { key: "api_version", label: "API version", hint: "v19.0" }],
  };

  return (
    <>
      <section className="card">
        <div className="card-head"><div><h3>Provider status</h3><p className="muted">Environment fallback email: {String(settings?.env_email_provider ?? "smtp")} ({settings?.env_email_configured ? "configured" : "not configured"}). Database provider rows take precedence when present.</p></div></div>
        {providers.length === 0 ? <p className="muted">No provider rows configured yet. Environment credentials remain active until a provider is saved.</p> : <div className="notif-chip-row">{providers.map((row) => <span key={String(row.provider)} className={`badge ${row.enabled ? "badge-success" : "badge-neutral"}`}>{String(row.provider)}: {row.enabled ? "enabled" : "disabled"} - {row.has_credentials ? "credentials stored" : "no credentials"}</span>)}</div>}
      </section>
      <div className="notif-two-col">
        <form className="card stack" onSubmit={saveBrandingAndLimits}>
          <div className="card-head"><div><h3>Branding &amp; delivery limits</h3><p className="muted">Protected email chrome and background retry policy.</p></div></div>
          <div className="form-grid">
            <label>Brand name<input value={branding.brand_name} onChange={(e) => setBranding({ ...branding, brand_name: e.target.value })} required /></label>
            <label>Accent color<input type="color" value={branding.accent_color} onChange={(e) => setBranding({ ...branding, accent_color: e.target.value })} /></label>
            <label className="span-2">Logo URL<input value={branding.logo_url} onChange={(e) => setBranding({ ...branding, logo_url: e.target.value })} placeholder="https://..." /></label>
            <label className="span-2">Footer / legal text<textarea rows={2} value={branding.footer_text} onChange={(e) => setBranding({ ...branding, footer_text: e.target.value })} /></label>
            <label>Support email<input type="email" value={branding.support_email} onChange={(e) => setBranding({ ...branding, support_email: e.target.value })} /></label>
            <label>Emails per minute<input type="number" min={1} max={100000} value={delivery.rate_limit_per_minute} onChange={(e) => setDelivery({ ...delivery, rate_limit_per_minute: Number(e.target.value) })} /></label>
            <label>Max attempts<input type="number" min={1} max={20} value={delivery.max_attempts} onChange={(e) => setDelivery({ ...delivery, max_attempts: Number(e.target.value) })} /></label>
            <label>Base backoff (seconds)<input type="number" min={1} max={86400} value={delivery.backoff_seconds} onChange={(e) => setDelivery({ ...delivery, backoff_seconds: Number(e.target.value) })} /></label>
            <label>Max backoff (seconds)<input type="number" min={1} max={86400} value={delivery.max_backoff_seconds} onChange={(e) => setDelivery({ ...delivery, max_backoff_seconds: Number(e.target.value) })} /></label>
          </div>
          <div className="form-actions"><button className="btn btn-primary" disabled={busy}>{busy ? "Saving..." : "Save branding & limits"}</button></div>
        </form>
        <form className="card stack" onSubmit={saveProvider}>
          <div className="card-head"><div><h3>Provider credentials</h3><p className="muted">Credentials are encrypted at rest. Existing secrets are preserved when fields are left blank.</p></div></div>
          <div className="form-grid">
            <label>Provider<select value={provider} onChange={(e) => chooseProvider(e.target.value)}><option value="smtp">SMTP</option><option value="mailjet">Mailjet</option><option value="webhook">Webhook (SMS)</option><option value="whatsapp">WhatsApp Cloud</option></select></label>
            <label>Sender name<input value={providerMeta.from_name} onChange={(e) => setProviderMeta({ ...providerMeta, from_name: e.target.value })} /></label>
            {(provider === "smtp" || provider === "mailjet") && <>
              <label>Sender email<input type="email" value={providerMeta.from_email} onChange={(e) => setProviderMeta({ ...providerMeta, from_email: e.target.value })} /></label>
              <label>Reply-to<input type="email" value={providerMeta.reply_to} onChange={(e) => setProviderMeta({ ...providerMeta, reply_to: e.target.value })} /></label>
            </>}
            {(configFields[provider] ?? []).map((field) => <label key={field.key}>{field.label}<input type={field.type ?? "text"} value={config[field.key] ?? ""} placeholder={field.hint ?? ""} onChange={(e) => setConfig({ ...config, [field.key]: e.target.value })} autoComplete="off" /></label>)}
          </div>
          <label className="checkbox"><input type="checkbox" checked={providerEnabled} onChange={(e) => setProviderEnabled(e.target.checked)} /> Enable this provider</label>
          <div className="form-actions"><button className="btn btn-primary" disabled={busy}>{busy ? "Saving..." : "Save provider"}</button></div>
        </form>
      </div>
      <form className="card inline-form" onSubmit={testProvider}>
        <label className="grow">Send test email to<input type="email" value={testTo} onChange={(e) => setTestTo(e.target.value)} placeholder="recipient@example.com" required /></label>
        <button className="btn btn-primary" disabled={busy}>Send test email</button>
      </form>
    </>
  );
}

function DeliveriesSection({ notify }: NotifyProps) {
  const [rows, setRows] = useState<NotificationAdminRecord[]>([]);
  const [status, setStatus] = useState("");
  const [channel, setChannel] = useState("");
  const [loading, setLoading] = useState(true);

  async function load(nextStatus = status, nextChannel = channel) {
    setLoading(true); notify.setError(null);
    try {
      const params = new URLSearchParams();
      if (nextStatus) params.set("status", nextStatus);
      if (nextChannel) params.set("channel", nextChannel);
      setRows((await notificationManagementApi.deliveries(params.toString())).data);
    } catch (err) { notify.setError(errText(err, "Could not load delivery logs.")); }
    finally { setLoading(false); }
  }
  useEffect(() => { void load(); }, []);

  async function retry(id: string, source: string) {
    notify.setError(null); notify.setNotice(null);
    try { await notificationManagementApi.retryDelivery(id); notify.setNotice(`${humanize(source)} delivery queued for retry.`); await load(); }
    catch (err) { notify.setError(errText(err, "Could not retry delivery.")); }
  }

  return (
    <section className="card">
      <div className="card-head"><div><h3>Delivery logs</h3><p className="muted">Staff deliveries and customer queue records across all organizations, including provider errors and retries.</p></div></div>
      <form className="inline-form" onSubmit={(e) => { e.preventDefault(); void load(); }}>
        <label>Status<select value={status} onChange={(e) => setStatus(e.target.value)}><option value="">All statuses</option><option value="queued">Queued</option><option value="processing">Processing</option><option value="sent">Sent</option><option value="failed">Failed</option><option value="dead_letter">Dead letter</option><option value="cancelled">Cancelled</option></select></label>
        <label>Channel<select value={channel} onChange={(e) => setChannel(e.target.value)}><option value="">All channels</option>{CHANNELS.map((item) => <option key={item} value={item}>{humanize(item)}</option>)}</select></label>
        <button className="btn btn-primary btn-sm">Apply filters</button>
      </form>
      {loading ? <p className="muted">Loading deliveries...</p> : <DeliveryTable rows={rows} onRetry={retry} />}
    </section>
  );
}

function OrganizationsSection({ notify }: NotifyProps) {
  const [orgs, setOrgs] = useState<NotificationAdminRecord[]>([]);
  const [detail, setDetail] = useState<NotificationAdminRecord | null>(null);
  const [selected, setSelected] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  async function load() {
    setLoading(true); notify.setError(null);
    try { setOrgs((await notificationManagementApi.organizations()).data); }
    catch (err) { notify.setError(errText(err, "Could not load organizations.")); }
    finally { setLoading(false); }
  }
  useEffect(() => { void load(); }, []);

  async function inspect(id: string) {
    setSelected(id); notify.setError(null);
    try { setDetail((await notificationManagementApi.organizationDetail(id)).data); }
    catch (err) { notify.setError(errText(err, "Could not load organization notification configuration.")); }
  }

  const tenant = (detail?.tenant ?? {}) as NotificationAdminRecord;
  const settings = (detail?.settings ?? []) as NotificationAdminRecord[];
  const customer = (detail?.customer_settings ?? []) as NotificationAdminRecord[];
  const rules = (detail?.recipient_rules ?? []) as NotificationAdminRecord[];
  const users = (detail?.recipient_users ?? []) as NotificationAdminRecord[];
  const deliveries = (detail?.deliveries ?? []) as NotificationAdminRecord[];
  const audit = (detail?.audit ?? []) as NotificationAdminRecord[];
  return (
    <>
      <section className="card">
        <div className="card-head"><div><h3>Organization configurations</h3><p className="muted">Inspect, read-only, how each organization has customized events, recipients and customer notifications.</p></div></div>
        {loading ? <p className="muted">Loading organizations...</p> : (
          <div className="table-wrap"><table><thead><tr><th>Organization</th><th>Status</th><th>Configured events</th><th>Customer overrides</th><th>Individual recipients</th><th>Notifications</th><th>Pending / failed</th><th>Last notification</th><th>Action</th></tr></thead><tbody>
            {orgs.map((org) => <tr key={String(org.id)} className={selected === String(org.id) ? "row-selected" : ""}>
              <td><strong>{String(org.display_name)}</strong><br /><span className="muted small">{String(org.slug ?? "")}</span></td>
              <td><span className="badge badge-neutral">{humanize(String(org.status ?? ""))}</span></td>
              <td>{String(org.configured_events ?? 0)}</td><td>{String(org.customer_overrides ?? 0)}</td><td>{String(org.individual_recipients ?? 0)}</td><td>{String(org.notifications_total ?? 0)}</td><td>{String(org.pending_or_failed_deliveries ?? 0)}</td><td>{dt(org.last_notification_at as string)}</td>
              <td><button className="btn btn-ghost btn-sm" onClick={() => void inspect(String(org.id))}>Inspect</button></td>
            </tr>)}
          </tbody></table></div>
        )}
      </section>
      {detail && (
        <section className="card stack">
          <div className="card-head"><div><h3>{String(tenant.display_name ?? "Organization")} notification configuration</h3><p className="muted">{String(tenant.legal_name ?? "")} - {String(tenant.timezone ?? "")} - read-only Super Admin view</p></div></div>
          <h4>Event overrides</h4>
          {settings.length === 0 ? <p className="muted small">Uses global defaults for every event.</p> : <div className="table-wrap"><table><thead><tr><th>Event</th><th>Enabled</th><th>Channels</th><th>Template</th><th>Recipients customized</th><th>Updated</th></tr></thead><tbody>{settings.map((row) => <tr key={String(row.event_key)}><td><strong>{String(row.event_name)}</strong><br /><code>{String(row.event_key)}</code></td><td>{row.enabled == null ? "inherit" : row.enabled ? "enabled" : "disabled"}</td><td>{listText(row.channels) || "inherit"}</td><td>{String(row.template_key ?? "inherit")}</td><td>{row.recipients_customized ? "yes" : "no"}</td><td>{dt(row.updated_at as string)}</td></tr>)}</tbody></table></div>}
          <h4>Customer notification overrides</h4>
          {customer.length === 0 ? <p className="muted small">No customer notification overrides.</p> : <div className="table-wrap"><table><thead><tr><th>Event</th><th>Customer enabled</th><th>Updated</th></tr></thead><tbody>{customer.map((row) => <tr key={String(row.event_key)}><td>{String(row.event_name)} <code>{String(row.event_key)}</code></td><td>{row.enabled == null ? "inherit" : row.enabled ? "enabled" : "disabled"}</td><td>{dt(row.updated_at as string)}</td></tr>)}</tbody></table></div>}
          <h4>Recipient rules</h4>
          {rules.length === 0 && users.length === 0 ? <p className="muted small">No organization-specific recipients; global default roles apply.</p> : <div className="notif-chip-row">{rules.map((row, index) => <span key={`${String(row.event_key)}-${String(row.role_code)}-${index}`} className="badge badge-info">{String(row.event_key)}: role {String(row.role_code)}</span>)}{users.map((row, index) => <span key={`${String(row.event_key)}-${String(row.user_id)}-${index}`} className="badge badge-neutral">{String(row.event_key)}: {String(row.display_name)}</span>)}</div>}
          <h4>Recent deliveries</h4>
          <DeliveryTable rows={deliveries.slice(0, 20)} compact />
          <h4>Recent configuration audit</h4>
          <AuditTable rows={audit.slice(0, 15)} />
        </section>
      )}
    </>
  );
}

function BarsTable({ title, rows, labelKey }: { title: string; rows: NotificationAdminRecord[]; labelKey: string }) {
  const max = Math.max(1, ...rows.map((row) => Number(row.count ?? 0)));
  return (
    <div className="card">
      <div className="card-head"><div><h4>{title}</h4></div></div>
      {rows.length === 0 ? <p className="muted small">No data yet.</p> : <div className="notif-bars">{rows.map((row, index) => <div className="notif-bar-row" key={`${String(row[labelKey])}-${index}`}><span>{humanize(String(row[labelKey] ?? "Unknown"))}</span><div className="crm-bar-track"><div className="crm-bar-fill" style={{ width: `${(Number(row.count ?? 0) / max) * 100}%` }} /></div><strong>{String(row.count ?? 0)}</strong></div>)}</div>}
    </div>
  );
}

function AnalyticsSection({ notify }: NotifyProps) {
  const [data, setData] = useState<NotificationAdminRecord | null>(null);
  useEffect(() => {
    notify.setError(null);
    notificationManagementApi.analytics().then((res) => setData(res.data)).catch((err) => notify.setError(errText(err, "Could not load notification analytics.")));
  }, []);
  if (!data) return <p className="muted">Loading analytics...</p>;
  const topEvents = (data.top_events ?? []) as NotificationAdminRecord[];
  const daily = (data.daily_notifications ?? []) as NotificationAdminRecord[];
  const topOrgs = (data.top_organizations ?? []) as NotificationAdminRecord[];
  return (
    <>
      <div className="notif-two-col">
        <BarsTable title="Customer queue by status" rows={(data.queue_by_status ?? []) as NotificationAdminRecord[]} labelKey="status" />
        <BarsTable title="Staff deliveries by status" rows={(data.deliveries_by_status ?? []) as NotificationAdminRecord[]} labelKey="status" />
        <BarsTable title="Customer queue by channel" rows={(data.queue_by_channel ?? []) as NotificationAdminRecord[]} labelKey="channel" />
        <BarsTable title="Failure queue by channel" rows={(data.failures_by_channel ?? []) as NotificationAdminRecord[]} labelKey="channel" />
      </div>
      <div className="notif-two-col">
        <div className="card"><div className="card-head"><div><h4>Top events (30 days)</h4></div></div><div className="table-wrap"><table><thead><tr><th>Event</th><th>Count</th><th>Last seen</th></tr></thead><tbody>{topEvents.map((row) => <tr key={String(row.event_key)}><td><code>{String(row.event_key)}</code></td><td>{String(row.count)}</td><td>{dt(row.last_seen as string)}</td></tr>)}</tbody></table></div></div>
        <div className="card"><div className="card-head"><div><h4>Daily notification volume (14 days)</h4></div></div><div className="table-wrap"><table><thead><tr><th>Day</th><th>Notifications</th></tr></thead><tbody>{daily.map((row) => <tr key={String(row.day)}><td>{String(row.day)}</td><td>{String(row.count)}</td></tr>)}</tbody></table></div></div>
      </div>
      <div className="card"><div className="card-head"><div><h4>Most active organizations (30 days)</h4></div></div><div className="table-wrap"><table><thead><tr><th>Organization</th><th>Notifications</th><th>Unread</th></tr></thead><tbody>{topOrgs.map((row) => <tr key={String(row.tenant_id)}><td>{String(row.display_name)}</td><td>{String(row.notifications)}</td><td>{String(row.unread)}</td></tr>)}</tbody></table></div></div>
    </>
  );
}

function AuditTable({ rows }: { rows: NotificationAdminRecord[] }) {
  if (rows.length === 0) return <p className="muted small">No audit records yet.</p>;
  return <div className="table-wrap"><table><thead><tr><th>When</th><th>Organization</th><th>Actor</th><th>Action</th><th>Entity</th><th>Change</th></tr></thead><tbody>
    {rows.map((row) => <tr key={String(row.id)}>
      <td>{dt(row.created_at as string)}</td><td>{String(row.tenant_name ?? "Global")}</td>
      <td>{String(row.actor_name ?? "System")}<br /><span className="muted small">{String(row.actor_email ?? "")}</span></td>
      <td><code>{String(row.action)}</code></td><td>{String(row.entity_type)}<br /><span className="muted small">{String(row.entity_id)}</span></td>
      <td className="notif-audit-change"><span className="muted small">Before:</span> {row.before ? JSON.stringify(row.before) : "-"}<br /><span className="muted small">After:</span> {row.after ? JSON.stringify(row.after) : "-"}</td>
    </tr>)}
  </tbody></table></div>;
}

function AuditSection({ notify }: NotifyProps) {
  const [audit, setAudit] = useState<NotificationAdminRecord[]>([]);
  const [suppressions, setSuppressions] = useState<NotificationAdminRecord[]>([]);
  const [email, setEmail] = useState("");
  const [reason, setReason] = useState("manual");
  const [notes, setNotes] = useState("");
  const [busy, setBusy] = useState(false);

  async function load() {
    notify.setError(null);
    try {
      const [auditRes, suppressionRes] = await Promise.all([notificationManagementApi.audit(), notificationManagementApi.suppressions()]);
      setAudit(auditRes.data); setSuppressions(suppressionRes.data);
    } catch (err) { notify.setError(errText(err, "Could not load audit history.")); }
  }
  useEffect(() => { void load(); }, []);

  async function addSuppression(event: FormEvent) {
    event.preventDefault(); setBusy(true); notify.setError(null); notify.setNotice(null);
    try {
      await notificationManagementApi.createSuppression({ email: email.trim(), reason, notes: notes.trim() });
      setEmail(""); setNotes(""); notify.setNotice("Global suppression saved."); await load();
    } catch (err) { notify.setError(errText(err, "Could not add suppression.")); }
    finally { setBusy(false); }
  }
  async function removeSuppression(id: string) {
    notify.setError(null); notify.setNotice(null);
    try { await notificationManagementApi.deleteSuppression(id); notify.setNotice("Suppression removed."); await load(); }
    catch (err) { notify.setError(errText(err, "Could not remove suppression.")); }
  }

  return (
    <>
      <section className="card">
        <div className="card-head"><div><h3>Notification suppressions</h3><p className="muted">Global and tenant bounces, complaints, unsubscribes and manual blocks. Suppressed recipients are never sent queued email.</p></div></div>
        <form className="inline-form" onSubmit={addSuppression}>
          <label>Email<input type="email" value={email} onChange={(e) => setEmail(e.target.value)} required /></label>
          <label>Reason<select value={reason} onChange={(e) => setReason(e.target.value)}><option value="manual">Manual</option><option value="bounce">Bounce</option><option value="complaint">Complaint</option><option value="unsubscribe">Unsubscribe</option></select></label>
          <label className="grow">Notes<input value={notes} onChange={(e) => setNotes(e.target.value)} /></label>
          <button className="btn btn-primary btn-sm" disabled={busy}>Add global suppression</button>
        </form>
        {suppressions.length === 0 ? <p className="muted small">No suppressions recorded.</p> : <div className="table-wrap"><table><thead><tr><th>Email</th><th>Scope</th><th>Reason</th><th>Notes</th><th>Created</th><th>Action</th></tr></thead><tbody>{suppressions.map((row) => <tr key={String(row.id)}><td>{String(row.email)}</td><td>{String(row.tenant_name ?? "Global")}</td><td>{humanize(String(row.reason ?? ""))}</td><td>{String(row.notes ?? "-")}</td><td>{dt(row.created_at as string)}</td><td><button className="btn btn-ghost btn-sm" onClick={() => void removeSuppression(String(row.id))}>Remove</button></td></tr>)}</tbody></table></div>}
      </section>
      <section className="card">
        <div className="card-head"><div><h3>Configuration audit history</h3><p className="muted">Every global and organization notification configuration change, including before and after values. Secrets are never logged.</p></div></div>
        <AuditTable rows={audit} />
      </section>
    </>
  );
}
