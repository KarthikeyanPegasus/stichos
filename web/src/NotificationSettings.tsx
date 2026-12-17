import { FormEvent, useEffect, useMemo, useState } from "react";
import {
  ApiError, Me, NotificationAdminRecord, NotificationPreference, notificationsApi, organizationNotificationApi,
} from "./api";
import { humanize } from "./format";

type Notify = { setError: (value: string | null) => void; setNotice: (value: string | null) => void };
type Tab = "events" | "recipients" | "customers" | "preferences" | "preview" | "history";

const TABS: { key: Tab; label: string }[] = [
  { key: "events", label: "Event Configuration" },
  { key: "recipients", label: "Recipient Management" },
  { key: "customers", label: "Customer Notifications" },
  { key: "preferences", label: "Notification Preferences" },
  { key: "preview", label: "Email Template Preview" },
  { key: "history", label: "Notification History" },
];
const CHANNELS = ["in_app", "email", "sms", "whatsapp"];
const PREF_GROUPS = ["order", "invoice", "payment", "inventory", "production", "quality", "machine", "dispatch", "expense", "customer", "tenant"];

function errText(err: unknown, fallback: string) {
  return err instanceof ApiError ? err.details?.[0]?.message ?? err.message : fallback;
}

function dt(value?: string | null) {
  if (!value) return "-";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString("en-IN", { day: "2-digit", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });
}

function listText(value: unknown): string {
  return Array.isArray(value) ? value.join(", ") : "";
}

function statusTone(status?: string | null) {
  switch (status) {
    case "sent": case "delivered": return "badge-success";
    case "failed": case "dead_letter": case "cancelled": return "badge-danger";
    case "queued": case "processing": return "badge-warning";
    default: return "badge-info";
  }
}

export function NotificationSettings({ me }: { me: Me }) {
  const [tab, setTab] = useState<Tab>("events");
  const [data, setData] = useState<NotificationAdminRecord | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const notify = { setError, setNotice };
  const canEdit = me.permissions.includes("settings.notifications");

  async function load() {
    setLoading(true); setError(null);
    try { setData((await organizationNotificationApi.get()).data); }
    catch (err) { setError(errText(err, "Could not load organization notification settings.")); }
    finally { setLoading(false); }
  }
  useEffect(() => { void load(); }, []);

  return (
    <div className="stack">
      <section className="card">
        <div className="card-head">
          <div>
            <h3>Notifications</h3>
            <p className="muted">Configure which events notify your team and customers. Super Admin global policies always take precedence over organization settings.</p>
          </div>
          <button className="btn btn-ghost btn-sm" onClick={() => void load()}>Refresh</button>
        </div>
        <nav className="crm-nav" aria-label="Organization notification sections">
          {TABS.map((item) => <button key={item.key} type="button" className={tab === item.key ? "active" : ""} onClick={() => { setError(null); setNotice(null); setTab(item.key); }}>{item.label}</button>)}
        </nav>
        {!canEdit && <p className="muted small">You have read-only access. Changes require the Manage notifications permission.</p>}
      </section>
      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {loading && !data ? <p className="muted">Loading notification settings...</p> : data && (
        <>
          {tab === "events" && <EventConfiguration data={data} canEdit={canEdit} notify={notify} reload={load} />}
          {tab === "recipients" && <RecipientManagement data={data} onConfigure={(key) => { notify.setError(null); notify.setNotice(null); setTab("events"); window.setTimeout(() => { document.getElementById(`org-event-${key}`)?.scrollIntoView({ behavior: "smooth", block: "center" }); }, 30); }} />}
          {tab === "customers" && <CustomerNotifications data={data} canEdit={canEdit} notify={notify} reload={load} />}
          {tab === "preferences" && <PersonalPreferences notify={notify} />}
          {tab === "preview" && <TemplatePreview data={data} canEdit={canEdit} notify={notify} reload={load} />}
          {tab === "history" && <NotificationHistory notify={notify} />}
        </>
      )}
    </div>
  );
}

function EventConfiguration({ data, canEdit, notify, reload }: { data: NotificationAdminRecord; canEdit: boolean; notify: Notify; reload: () => Promise<void> }) {
  const events = (data.events ?? []) as NotificationAdminRecord[];
  const roles = (data.roles ?? []) as NotificationAdminRecord[];
  const members = (data.members ?? []) as NotificationAdminRecord[];
  const templates = (data.templates ?? []) as NotificationAdminRecord[];
  const [filter, setFilter] = useState("");
  const [selectedKey, setSelectedKey] = useState<string>("");
  const selected = events.find((event) => event.key === selectedKey) ?? null;

  const [enabled, setEnabled] = useState(true);
  const [channels, setChannels] = useState<string[]>(["in_app"]);
  const [templateKey, setTemplateKey] = useState("");
  const [roleCodes, setRoleCodes] = useState<string[]>([]);
  const [userIds, setUserIds] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);

  function choose(event: NotificationAdminRecord) {
    setSelectedKey(String(event.key)); notify.setError(null); notify.setNotice(null);
    setEnabled(Boolean(event.effective_enabled));
    setChannels(Array.isArray(event.effective_channels) ? event.effective_channels.map(String) : ["in_app"]);
    setTemplateKey(String(event.effective_template_key ?? ""));
    setRoleCodes(Array.isArray(event.effective_roles) ? event.effective_roles.map(String) : []);
    setUserIds(Array.isArray(event.effective_users) ? event.effective_users.map(String) : []);
  }
  useEffect(() => {
    if (!selectedKey && events.length > 0) choose(events[0]);
  }, [events.length]);

  const visible = events.filter((event) => !filter.trim() || `${String(event.name)} ${String(event.key)} ${String(event.module)}`.toLowerCase().includes(filter.trim().toLowerCase()));

  async function save(event: FormEvent) {
    event.preventDefault(); if (!selected) return;
    setBusy(true); notify.setError(null); notify.setNotice(null);
    try {
      await organizationNotificationApi.updateEvent(String(selected.key), {
        enabled, channels, template_key: templateKey, role_codes: roleCodes, user_ids: userIds,
      });
      notify.setNotice(`${String(selected.name)} settings saved.`);
      await reload();
    } catch (err) { notify.setError(errText(err, "Could not save notification event settings.")); }
    finally { setBusy(false); }
  }

  const locked = !selected || !canEdit || selected.org_customizable === false || selected.enabled === false;
  const allowed = selected && Array.isArray(selected.allowed_channels) ? selected.allowed_channels.map(String) : [];
  const toggleChannel = (channel: string) => setChannels((current) => current.includes(channel) ? current.filter((item) => item !== channel) : [...current, channel]);
  const toggleRole = (code: string) => setRoleCodes((current) => current.includes(code) ? current.filter((item) => item !== code) : [...current, code]);
  const toggleUser = (id: string) => setUserIds((current) => current.includes(id) ? current.filter((item) => item !== id) : [...current, id]);

  return (
    <div className="notif-org-layout">
      <section className="card notif-org-events">
        <div className="card-head"><div><h3>Notification events</h3><p className="muted">Select an event to configure its channels, template and recipients.</p></div></div>
        <label className="notif-search">Filter events<input value={filter} onChange={(e) => setFilter(e.target.value)} placeholder="Search by name, key or module" /></label>
        <div className="notif-event-list">
          {visible.map((event) => {
            const lockedEvent = event.org_customizable === false || event.enabled === false;
            return <button id={`org-event-${String(event.key)}`} key={String(event.key)} type="button" className={`notif-event-item${selectedKey === event.key ? " active" : ""}`} onClick={() => choose(event)}>
              <div><strong>{String(event.name)}</strong><code>{String(event.key)}</code></div>
              <div className="notif-chip-row">
                <span className={`badge ${event.effective_enabled ? "badge-success" : "badge-neutral"}`}>{event.effective_enabled ? "enabled" : "disabled"}</span>
                {event.mandatory && <span className="badge badge-warning">mandatory</span>}
                {lockedEvent && <span className="badge badge-neutral">global policy</span>}
                {Array.isArray(event.effective_channels) && event.effective_channels.map((channel) => <span key={String(channel)} className="badge badge-info">{humanize(String(channel))}</span>)}
              </div>
            </button>;
          })}
          {visible.length === 0 && <p className="muted small">No events match.</p>}
        </div>
      </section>
      <section className="card notif-org-editor">
        {!selected ? <p className="muted">Select an event to configure it.</p> : (
          <form className="stack" onSubmit={save}>
            <div className="card-head"><div><h3>{String(selected.name)}</h3><p className="muted">{String(selected.description ?? "")}</p></div></div>
            <div className="notif-chip-row">
              <span className="badge badge-neutral">{String(selected.module)}</span>
              {selected.mandatory && <span className="badge badge-warning">Mandatory global policy - cannot be disabled</span>}
              {selected.org_customizable === false && <span className="badge badge-neutral">Locked by Super Admin</span>}
              {selected.enabled === false && <span className="badge badge-danger">Disabled globally by Super Admin</span>}
            </div>
            {selected.enabled === false && <div className="alert alert-info">This event is disabled by the global policy and cannot be enabled for your organization.</div>}
            <div className="notif-flag-row">
              <label className="checkbox"><input type="checkbox" checked={enabled} disabled={locked || Boolean(selected.mandatory)} onChange={(e) => setEnabled(e.target.checked)} /> Enable notifications for this event</label>
            </div>
            <fieldset className="notif-fieldset" disabled={locked}>
              <legend>Channels</legend>
              <div className="notif-chip-row">{CHANNELS.map((channel) => <label key={channel} className="checkbox"><input type="checkbox" checked={channels.includes(channel)} disabled={!allowed.includes(channel)} onChange={() => toggleChannel(channel)} /> {humanize(channel)}{!allowed.includes(channel) ? " (unavailable)" : ""}</label>)}</div>
            </fieldset>
            <label>Email template<select value={templateKey} disabled={locked} onChange={(e) => setTemplateKey(e.target.value)}><option value="">Use global default template</option>{templates.map((tpl) => <option key={String(tpl.id)} value={String(tpl.key)}>{String(tpl.name)} ({String(tpl.key)})</option>)}</select></label>
            <fieldset className="notif-fieldset" disabled={locked}>
              <legend>Role-based recipients</legend>
              <p className="muted small">All active members holding any selected role receive this event. Leave all roles and individuals unchecked to send to nobody, or disable the event.</p>
              <div className="notif-check-grid">{roles.map((role) => <label key={String(role.code)} className="checkbox"><input type="checkbox" checked={roleCodes.includes(String(role.code))} onChange={() => toggleRole(String(role.code))} /> {String(role.name)}</label>)}</div>
              {roles.length === 0 && <p className="muted small">No roles are configured for this organization.</p>}
            </fieldset>
            <fieldset className="notif-fieldset" disabled={locked}>
              <legend>Individual recipients</legend>
              <p className="muted small">Select specific active organization members. Recipients are deduplicated across roles and individual selection.</p>
              <div className="notif-member-picker">{members.map((member) => <label key={String(member.id)} className="notif-member-row"><input type="checkbox" checked={userIds.includes(String(member.id))} onChange={() => toggleUser(String(member.id))} /><span><strong>{String(member.display_name)}</strong><small>{String(member.email)} {listText(member.role_codes) ? `- ${listText(member.role_codes)}` : ""}</small></span></label>)}</div>
              {members.length === 0 && <p className="muted small">No active members.</p>}
            </fieldset>
            <div className="form-actions">
              <button className="btn btn-primary" disabled={busy || locked}>{busy ? "Saving..." : "Save configuration"}</button>
              {selected.org_customizable !== false && selected.enabled !== false && <span className="muted small">Changes apply to future events and are recorded in the audit log.</span>}
            </div>
          </form>
        )}
      </section>
    </div>
  );
}

function RecipientManagement({ data, onConfigure }: { data: NotificationAdminRecord; onConfigure: (key: string) => void }) {
  const events = (data.events ?? []) as NotificationAdminRecord[];
  const members = (data.members ?? []) as NotificationAdminRecord[];
  const names = useMemo(() => {
    const map: Record<string, string> = {};
    members.forEach((member) => { map[String(member.id)] = String(member.display_name); });
    return map;
  }, [members]);
  return (
    <section className="card">
      <div className="card-head"><div><h3>Recipient management</h3><p className="muted">Effective role-based and individually selected recipients for every event. Use Configure to change them.</p></div></div>
      <div className="table-wrap"><table><thead><tr><th>Event</th><th>Status</th><th>Effective channels</th><th>Recipient roles</th><th>Individual recipients</th><th>Action</th></tr></thead><tbody>
        {events.map((event) => {
          const roles = Array.isArray(event.effective_roles) ? event.effective_roles.map(String) : [];
          const users = Array.isArray(event.effective_users) ? event.effective_users.map(String) : [];
          const locked = event.org_customizable === false || event.enabled === false;
          return <tr key={String(event.key)}>
            <td><strong>{String(event.name)}</strong><br /><code>{String(event.key)}</code></td>
            <td><span className={`badge ${event.effective_enabled ? "badge-success" : "badge-neutral"}`}>{event.effective_enabled ? "enabled" : "disabled"}</span></td>
            <td>{listText(event.effective_channels) || "-"}</td>
            <td>{roles.length > 0 ? roles.map((role) => <span key={role} className="badge badge-info notif-inline-badge">{role}</span>) : <span className="muted small">None</span>}</td>
            <td>{users.length > 0 ? users.map((id) => <span key={id} className="badge badge-neutral notif-inline-badge">{names[id] ?? id}</span>) : <span className="muted small">None</span>}</td>
            <td>{locked ? <span className="muted small">Global policy</span> : <button className="btn btn-ghost btn-sm" onClick={() => onConfigure(String(event.key))}>Configure</button>}</td>
          </tr>;
        })}
      </tbody></table></div>
    </section>
  );
}

function CustomerNotifications({ data, canEdit, notify, reload }: { data: NotificationAdminRecord; canEdit: boolean; notify: Notify; reload: () => Promise<void> }) {
  const events = ((data.events ?? []) as NotificationAdminRecord[]).filter((event) => event.customer_supported);
  const [busyKey, setBusyKey] = useState<string | null>(null);

  async function toggle(event: NotificationAdminRecord, next: boolean) {
    const key = String(event.key);
    setBusyKey(key); notify.setError(null); notify.setNotice(null);
    try {
      await organizationNotificationApi.updateCustomer(key, { enabled: next });
      notify.setNotice(`Customer notifications ${next ? "enabled" : "disabled"} for ${String(event.name)}.`);
      await reload();
    } catch (err) { notify.setError(errText(err, "Could not update customer notification.")); }
    finally { setBusyKey(null); }
  }

  return (
    <section className="card">
      <div className="card-head"><div><h3>Customer notifications</h3><p className="muted">Customer-facing emails are configured separately from internal employee recipients. Internal notes and operational details are never included in customer emails.</p></div></div>
      {events.length === 0 ? <p className="muted">No events support customer notifications.</p> : (
        <div className="table-wrap"><table><thead><tr><th>Customer event</th><th>Global default</th><th>Customer notifications</th><th>Notes</th></tr></thead><tbody>
          {events.map((event) => {
            const key = String(event.key); const locked = !canEdit || event.org_customizable === false || event.enabled === false;
            return <tr key={key}>
              <td><strong>{String(event.name)}</strong><br /><code>{key}</code><br /><span className="muted small">{String(event.description ?? "")}</span></td>
              <td><span className={`badge ${event.default_customer_enabled ? "badge-success" : "badge-neutral"}`}>{event.default_customer_enabled ? "on by default" : "off by default"}</span></td>
              <td><label className="checkbox"><input type="checkbox" checked={Boolean(event.effective_customer_enabled)} disabled={locked || busyKey === key} onChange={(e) => void toggle(event, e.target.checked)} /> {event.effective_customer_enabled ? "Customers receive this email" : "Customers do not receive this email"}</label></td>
              <td>{event.enabled === false ? "Disabled globally" : event.org_customizable === false ? "Locked by global policy" : "Uses the configured notification template and your organization branding."}</td>
            </tr>;
          })}
        </tbody></table></div>
      )}
    </section>
  );
}

function PersonalPreferences({ notify }: { notify: Notify }) {
  const [preferences, setPreferences] = useState<NotificationPreference[]>([]);
  const [loading, setLoading] = useState(true);

  async function load() {
    setLoading(true); notify.setError(null);
    try { setPreferences((await notificationsApi.preferences()).data); }
    catch (err) { notify.setError(errText(err, "Could not load personal preferences.")); }
    finally { setLoading(false); }
  }
  useEffect(() => { void load(); }, []);

  function pref(group: string): NotificationPreference {
    return preferences.find((item) => item.event_group === group) ?? { event_group: group, in_app: true, email: false, digest: false };
  }

  async function toggle(group: string, field: "in_app" | "email" | "digest", value: boolean) {
    const next = { ...pref(group), [field]: value };
    setPreferences((current) => {
      const exists = current.some((item) => item.event_group === group);
      return exists ? current.map((item) => item.event_group === group ? next : item) : [...current, next];
    });
    notify.setError(null); notify.setNotice(null);
    try { await notificationsApi.setPreference(next); notify.setNotice(`${humanize(group)} preference saved.`); }
    catch (err) { notify.setError(errText(err, "Could not save preference.")); await load(); }
  }

  return (
    <section className="card">
      <div className="card-head"><div><h3>My notification preferences</h3><p className="muted">Personal delivery choices for non-mandatory notifications. Mandatory organization and security policies always override personal preferences.</p></div></div>
      {loading ? <p className="muted">Loading preferences...</p> : (
        <div className="table-wrap"><table><thead><tr><th>Category</th><th>In-app</th><th>Email</th><th>Digest</th></tr></thead><tbody>
          {PREF_GROUPS.map((group) => {
            const item = pref(group);
            return <tr key={group}><td><strong>{humanize(group)}</strong></td>
              <td><input aria-label={`${group} in-app`} type="checkbox" checked={item.in_app} onChange={(e) => void toggle(group, "in_app", e.target.checked)} /></td>
              <td><input aria-label={`${group} email`} type="checkbox" checked={item.email} onChange={(e) => void toggle(group, "email", e.target.checked)} /></td>
              <td><input aria-label={`${group} digest`} type="checkbox" checked={item.digest} onChange={(e) => void toggle(group, "digest", e.target.checked)} /></td>
            </tr>;
          })}
        </tbody></table></div>
      )}
    </section>
  );
}

function TemplatePreview({ data, canEdit, notify, reload }: { data: NotificationAdminRecord; canEdit: boolean; notify: Notify; reload: () => Promise<void> }) {
  const events = (data.events ?? []) as NotificationAdminRecord[];
  const [eventKey, setEventKey] = useState(events[0] ? String(events[0].key) : "");
  const [preview, setPreview] = useState<NotificationAdminRecord | null>(null);
  const [subject, setSubject] = useState("");
  const [htmlBody, setHtmlBody] = useState("");
  const [textBody, setTextBody] = useState("");
  const [busy, setBusy] = useState(false);
  const [loadingPreview, setLoadingPreview] = useState(false);

  const selectedEvent = events.find((event) => event.key === eventKey) ?? null;
  const editingAllowedByPlan = data.template_editing_allowed !== false;
  const templateChanges = (data.template_changes ?? []) as NotificationAdminRecord[];
  const pendingChange = templateChanges.find((change) => String(change.event_key) === eventKey && String(change.status) === "pending") ?? null;

  async function loadPreview(key: string, overrides: NotificationAdminRecord = {}) {
    if (!key) return;
    setLoadingPreview(true); notify.setError(null);
    try {
      const result = (await organizationNotificationApi.preview(key, overrides)).data;
      setPreview(result);
      setSubject(String(result.template_subject ?? ""));
      setHtmlBody(String(result.template_html_body ?? ""));
      setTextBody(String(result.template_text_body ?? ""));
    } catch (err) { notify.setError(errText(err, "Could not preview notification email.")); }
    finally { setLoadingPreview(false); }
  }

  useEffect(() => {
    if (!eventKey) return;
    const pending = templateChanges.find((change) => String(change.event_key) === eventKey && String(change.status) === "pending");
    if (pending && String(pending.action) === "update") {
      const draft = { subject: String(pending.subject ?? ""), html_body: String(pending.html_body ?? ""), text_body: String(pending.text_body ?? "") };
      setSubject(draft.subject); setHtmlBody(draft.html_body); setTextBody(draft.text_body);
      void loadPreview(eventKey, draft);
    } else {
      void loadPreview(eventKey);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [eventKey, pendingChange?.id, pendingChange?.requested_at]);

  const customizable = Boolean(editingAllowedByPlan && canEdit && selectedEvent && selectedEvent.org_customizable !== false && preview && !preview.template_protected && preview.template_customizable);

  async function applyPreview(event: FormEvent) {
    event.preventDefault();
    await loadPreview(eventKey, { subject, html_body: htmlBody, text_body: textBody });
  }
  async function saveOverride() {
    setBusy(true); notify.setError(null); notify.setNotice(null);
    try {
      await organizationNotificationApi.updateTemplate(eventKey, { subject, html_body: htmlBody, text_body: textBody });
      notify.setNotice("Template change submitted for Super Admin approval. It will reflect after approval.");
      await reload(); await loadPreview(eventKey);
    } catch (err) { notify.setError(errText(err, "Could not save template customization.")); }
    finally { setBusy(false); }
  }
  async function resetOverride() {
    setBusy(true); notify.setError(null); notify.setNotice(null);
    try {
      await organizationNotificationApi.resetTemplate(eventKey);
      notify.setNotice("Template reset submitted for Super Admin approval. It will reflect after approval.");
      await reload(); await loadPreview(eventKey);
    } catch (err) { notify.setError(errText(err, "Could not reset template customization.")); }
    finally { setBusy(false); }
  }

  return (
    <div className="notif-preview-layout">
      <section className="card stack">
        <div className="card-head"><div><h3>Email template preview</h3><p className="muted">Preview uses your organization name and logo with representative business data.</p></div></div>
        <label>Notification event<select value={eventKey} onChange={(e) => setEventKey(e.target.value)}>{events.map((event) => <option key={String(event.key)} value={String(event.key)}>{String(event.name)} ({String(event.key)})</option>)}</select></label>
        {loadingPreview ? <p className="muted">Rendering preview...</p> : preview && <>
          <div className="notif-chip-row"><span className="badge badge-neutral">Template: {String(preview.template_key ?? "")}</span>{preview.template_protected && <span className="badge badge-warning">Protected template</span>}{!preview.template_customizable && <span className="badge badge-neutral">Not customizable</span>}{pendingChange && <span className="badge badge-warning">Pending Super Admin approval ({String(pendingChange.action === "reset" ? "reset to global" : "update")})</span>}{!editingAllowedByPlan && <span className="badge badge-neutral">Plan does not include template editing</span>}</div>
          {!editingAllowedByPlan && <p className="muted small">Notification template editing is not enabled on your current plan. Contact Super Admin to enable it for this plan.</p>}
          {customizable ? (
            <form className="stack" onSubmit={applyPreview}>
              <label>Subject<input value={subject} onChange={(e) => setSubject(e.target.value)} required /></label>
              <label>HTML fragment<textarea className="notif-code" rows={8} value={htmlBody} onChange={(e) => setHtmlBody(e.target.value)} required /></label>
              <label>Plain-text version<textarea className="notif-code" rows={4} value={textBody} onChange={(e) => setTextBody(e.target.value)} /></label>
              <div className="form-actions">
                <button className="btn btn-ghost" disabled={loadingPreview}>Refresh preview</button>
                <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void saveOverride()}>Save customization</button>
                <button type="button" className="btn btn-ghost" disabled={busy} onClick={() => void resetOverride()}>Reset to global template</button>
              </div>
            </form>
          ) : <p className="muted small">This template cannot be customized by your organization. You can still preview it with your branding.</p>}
        </>}
      </section>
      <section className="card">
        <div className="card-head"><div><h3>Rendered email</h3><p className="muted small">{String(preview?.subject ?? "")}</p></div></div>
        {preview ? <iframe title="Organization notification email preview" sandbox="" srcDoc={String(preview.html ?? "")} className="notif-preview-frame" /> : <p className="muted">Select an event to preview.</p>}
      </section>
    </div>
  );
}

function NotificationHistory({ notify }: { notify: Notify }) {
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
      setRows((await organizationNotificationApi.history(params.toString())).data);
    } catch (err) { notify.setError(errText(err, "Could not load notification history.")); }
    finally { setLoading(false); }
  }
  useEffect(() => { void load(); }, []);

  async function retry(id: string) {
    notify.setError(null); notify.setNotice(null);
    try { await organizationNotificationApi.retryHistory(id); notify.setNotice("Delivery queued for retry."); await load(); }
    catch (err) { notify.setError(errText(err, "Could not retry delivery.")); }
  }

  return (
    <section className="card">
      <div className="card-head"><div><h3>Notification history</h3><p className="muted">Delivery status for notifications generated for your organization. Other organizations' records are never visible.</p></div></div>
      <form className="inline-form" onSubmit={(e) => { e.preventDefault(); void load(); }}>
        <label>Status<select value={status} onChange={(e) => setStatus(e.target.value)}><option value="">All statuses</option><option value="queued">Queued</option><option value="sent">Sent</option><option value="failed">Failed</option><option value="dead_letter">Dead letter</option><option value="cancelled">Cancelled</option></select></label>
        <label>Channel<select value={channel} onChange={(e) => setChannel(e.target.value)}><option value="">All channels</option>{CHANNELS.map((item) => <option key={item} value={item}>{humanize(item)}</option>)}</select></label>
        <button className="btn btn-primary btn-sm">Apply filters</button>
      </form>
      {loading ? <p className="muted">Loading history...</p> : rows.length === 0 ? <p className="muted small">No notification deliveries recorded yet.</p> : (
        <div className="table-wrap"><table><thead><tr><th>Created</th><th>Event</th><th>Recipient</th><th>Channel</th><th>Status</th><th>Attempts</th><th>Error</th><th>Action</th></tr></thead><tbody>
          {rows.map((row) => {
            const rowStatus = String(row.status ?? "");
            return <tr key={String(row.id)}>
              <td>{dt(row.created_at as string)}</td>
              <td><code>{String(row.event_key ?? "-")}</code><br /><span className="muted small">{row.recipient_type === "customer" ? "Customer" : "Team member"}</span></td>
              <td>{String(row.recipient_name ?? "-")}<br /><span className="muted small">{String(row.destination ?? "")}</span></td>
              <td>{humanize(String(row.channel ?? ""))}</td>
              <td><span className={`badge ${statusTone(rowStatus)}`}>{humanize(rowStatus)}</span></td>
              <td>{String(row.attempts ?? 0)}</td>
              <td className="notif-error-cell">{String(row.error_detail ?? row.error_code ?? "-")}</td>
              <td>{rowStatus === "failed" || rowStatus === "dead_letter" || rowStatus === "cancelled" ? <button className="btn btn-ghost btn-sm" onClick={() => void retry(String(row.id))}>Retry</button> : "-"}</td>
            </tr>;
          })}
        </tbody></table></div>
      )}
    </section>
  );
}
