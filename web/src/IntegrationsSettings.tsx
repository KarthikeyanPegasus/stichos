import { FormEvent, useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { ApiError, configApi, Me, TenantIntegration } from "./api";
import { humanize } from "./format";

type Props = { me: Me };

type Field = { key: string; label: string; placeholder?: string; secret?: boolean; options?: string[] };
type Provider = { category: "payment" | "calendar" | "notification"; provider: string; name: string; description: string; fields: Field[] };

const providers: Provider[] = [
  { category: "payment", provider: "razorpay", name: "Razorpay", description: "Cards, UPI, netbanking and wallets in India.", fields: [
    { key: "key_id", label: "Key ID", placeholder: "rzp_live_…" }, { key: "key_secret", label: "Key secret", secret: true }, { key: "webhook_secret", label: "Webhook secret", secret: true },
  ] },
  { category: "payment", provider: "stripe", name: "Stripe", description: "Global card payments and subscriptions.", fields: [
    { key: "publishable_key", label: "Publishable key", placeholder: "pk_live_…" }, { key: "secret_key", label: "Secret key", secret: true }, { key: "webhook_secret", label: "Webhook secret", secret: true },
  ] },
  { category: "payment", provider: "paypal", name: "PayPal", description: "PayPal checkout and international payments.", fields: [
    { key: "client_id", label: "Client ID" }, { key: "client_secret", label: "Client secret", secret: true }, { key: "webhook_id", label: "Webhook ID", placeholder: "PayPal dashboard webhook ID" }, { key: "mode", label: "Mode", options: ["sandbox", "live"] },
  ] },
  { category: "calendar", provider: "google_calendar", name: "Google Calendar", description: "Push delivery and production dates to a Google Calendar.", fields: [
    { key: "client_id", label: "OAuth client ID" }, { key: "client_secret", label: "OAuth client secret", secret: true }, { key: "refresh_token", label: "Refresh token", secret: true }, { key: "calendar_id", label: "Calendar ID", placeholder: "primary" },
  ] },
  { category: "calendar", provider: "ical", name: "iCal feed", description: "Publish a subscribeable ICS feed of delivery dates.", fields: [
    { key: "feed_url", label: "External feed URL", placeholder: "https://…/calendar.ics (optional)" }, { key: "sync_direction", label: "Direction", options: ["publish", "subscribe"] },
  ] },
  { category: "notification", provider: "webhook", name: "Webhook", description: "POST events to an HTTP endpoint.", fields: [
    { key: "url", label: "Webhook URL", placeholder: "https://…" }, { key: "secret", label: "Signing secret", secret: true },
  ] },
  { category: "notification", provider: "whatsapp", name: "WhatsApp", description: "WhatsApp Business Cloud notifications.", fields: [
    { key: "phone_number_id", label: "Phone number ID" }, { key: "business_account_id", label: "Business account ID" }, { key: "access_token", label: "Access token", secret: true }, { key: "api_version", label: "API version", placeholder: "v19.0" },
  ] },
];

const categories: { key: "payment" | "calendar" | "notification"; title: string; hint: string }[] = [
  { key: "payment", title: "Payment gateways", hint: "Collect online payments and deposits." },
  { key: "calendar", title: "Calendar sync", hint: "Keep delivery dates in sync with external calendars." },
  { key: "notification", title: "Notifications", hint: "Webhook and WhatsApp delivery channels." },
];

export function IntegrationsSettings({ me }: Props) {
  const canManage = me.permissions.includes("settings.manage");
  const [integrations, setIntegrations] = useState<TenantIntegration[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const [configuring, setConfiguring] = useState<Provider | null>(null);
  const [configForm, setConfigForm] = useState<{ enabled: boolean; values: Record<string, string> }>({ enabled: false, values: {} });
  const [testing, setTesting] = useState(false);
  const [syncing, setSyncing] = useState(false);

  useEffect(() => { void load(); }, []);

  useEffect(() => {
    if (!configuring) return;
    const onKey = (event: KeyboardEvent) => { if (event.key === "Escape") setConfiguring(null); };
    document.addEventListener("keydown", onKey);
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = "";
    };
  }, [configuring]);

  async function load() {
    setLoading(true); setError(null);
    try {
      const integrationRes = await configApi.integrations().catch(() => null);
      setIntegrations(integrationRes?.data ?? []);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load integrations.");
    } finally { setLoading(false); }
  }

  function integrationFor(provider: Provider) {
    return integrations.find((item) => item.category === provider.category && item.provider === provider.provider);
  }

  function openConfigure(provider: Provider) {
    const existing = integrationFor(provider);
    const values: Record<string, string> = {};
    for (const field of provider.fields) {
      const value = existing?.config?.[field.key];
      values[field.key] = value == null ? "" : String(value);
    }
    setConfigForm({ enabled: existing?.enabled ?? false, values });
    setConfiguring(provider);
  }

  async function saveIntegration(event: FormEvent) {
    event.preventDefault();
    if (!configuring) return;
    setError(null);
    try {
      await configApi.saveIntegration(configuring.category, configuring.provider, { enabled: configForm.enabled, config: configForm.values });
      setIntegrations((await configApi.integrations()).data);
      setConfiguring(null);
      setNotice(`${configuring.name} updated.`);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the integration.");
    }
  }

  async function testIntegration() {
    if (!configuring) return;
    setTesting(true); setError(null); setNotice(null);
    try {
      await configApi.saveIntegration(configuring.category, configuring.provider, { enabled: configForm.enabled, config: configForm.values });
      await configApi.testIntegration(configuring.category, configuring.provider);
      setIntegrations((await configApi.integrations()).data);
      setNotice(`${configuring.name} connection verified.`);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Connection test failed.");
    } finally { setTesting(false); }
  }

  async function removeIntegration(provider: Provider) {
    if (!window.confirm(`Remove ${provider.name} configuration?`)) return;
    try {
      await configApi.deleteIntegration(provider.category, provider.provider);
      setIntegrations((await configApi.integrations()).data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not remove the integration."); }
  }

  async function syncCalendar() {
    setSyncing(true); setError(null); setNotice(null);
    try {
      const result = await configApi.syncGoogleCalendar();
      setNotice(`Synced ${result.data.synced} event${result.data.synced === 1 ? "" : "s"} to Google Calendar.`);
      setIntegrations((await configApi.integrations()).data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not sync the calendar.");
    } finally { setSyncing(false); }
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      setNotice("Copied to clipboard.");
    } catch {
      setError("Clipboard is not available in this browser.");
    }
  }

  if (loading) return <p className="muted">Loading integrations…</p>;

  const configuredICal = integrations.find((item) => item.category === "calendar" && item.provider === "ical");
  const feedToken = configuredICal?.config?.feed_token ? String(configuredICal.config.feed_token) : "";
  const icalFeedURL = feedToken ? `${window.location.origin}/api/v1/calendar/feed/${feedToken}.ics` : "";

  return (
    <div className="settings-stack">
      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      {categories.map((category) => (
        <section className="card" key={category.key}>
          <div className="card-head"><div><h3>{category.title}</h3><p className="muted">{category.hint}</p></div></div>
          <div className="integration-grid">
            {providers.filter((provider) => provider.category === category.key).map((provider) => {
              const configured = integrationFor(provider);
              return (
                <article className="integration-card" key={provider.provider}>
                  <div className="integration-card-head">
                    <div><strong>{provider.name}</strong><p className="muted small">{provider.description}</p></div>
                    <span className={`badge ${configured?.enabled ? "badge-success" : configured ? "badge-warning" : "badge-neutral"}`}>
                      {configured?.enabled ? "Connected" : configured ? "Disabled" : "Not set up"}
                    </span>
                  </div>
                  {configured?.status_message && <p className="muted small integration-status">{configured.status_message}</p>}
                  <div className="row-actions">
                    {canManage && <button className="btn btn-ghost btn-sm" onClick={() => openConfigure(provider)}>{configured ? "Configure" : "Connect"}</button>}
                    {canManage && provider.provider === "google_calendar" && configured?.enabled && (
                      <button className="link" onClick={() => void syncCalendar()} disabled={syncing}>{syncing ? "Syncing…" : "Sync now"}</button>
                    )}
                    {canManage && configured && <button className="link" onClick={() => void removeIntegration(provider)}>Remove</button>}
                  </div>
                </article>
              );
            })}
          </div>
          {category.key === "calendar" && icalFeedURL && (
            <div className="feed-row">
              <span className="muted small">iCal subscribe URL</span>
              <code className="mono small feed-url">{icalFeedURL}</code>
              <button className="link" type="button" onClick={() => void copy(icalFeedURL)}>Copy</button>
            </div>
          )}
        </section>
      ))}

      {configuring && createPortal((
        <>
          <div className="drawer-overlay" onClick={() => setConfiguring(null)} />
          <aside className="side-sheet" role="dialog" aria-modal="true" aria-label={`Configure ${configuring.name}`}>
            <div className="sheet-head">
              <div><span className="eyebrow">{humanize(configuring.category)}</span><h3>{configuring.name}</h3><p className="muted small">{configuring.description}</p></div>
              <button className="icon-btn" onClick={() => setConfiguring(null)} aria-label="Close">×</button>
            </div>
            <form className="sheet-body" onSubmit={saveIntegration}>
              <label className="checkbox"><input type="checkbox" checked={configForm.enabled} onChange={(e) => setConfigForm({ ...configForm, enabled: e.target.checked })} /> Enable this integration</label>
              {configuring.fields.map((field) => (
                <label key={field.key}>
                  {field.label}
                  {field.options ? (
                    <select value={configForm.values[field.key] ?? field.options[0]} onChange={(e) => setConfigForm({ ...configForm, values: { ...configForm.values, [field.key]: e.target.value } })}>
                      {field.options.map((option) => <option key={option} value={option}>{humanize(option)}</option>)}
                    </select>
                  ) : (
                    <input type={field.secret ? "password" : "text"} value={configForm.values[field.key] ?? ""} placeholder={field.placeholder} onChange={(e) => setConfigForm({ ...configForm, values: { ...configForm.values, [field.key]: e.target.value } })} />
                  )}
                </label>
              ))}
              {configuring.provider === "ical" && feedToken && (
                <div className="feed-row">
                  <span className="muted small">Publish URL</span>
                  <code className="mono small feed-url">{icalFeedURL}</code>
                  <button className="link" type="button" onClick={() => void copy(icalFeedURL)}>Copy</button>
                </div>
              )}
              <div className="form-actions">
                <button className="btn btn-primary" type="submit">Save integration</button>
                {configuring.category !== "calendar" || configuring.provider !== "ical" ? (
                  <button className="btn btn-ghost" type="button" onClick={() => void testIntegration()} disabled={testing}>{testing ? "Testing…" : "Test connection"}</button>
                ) : null}
                <button className="btn btn-ghost" type="button" onClick={() => setConfiguring(null)}>Cancel</button>
              </div>
            </form>
          </aside>
        </>
      ), document.body)}
    </div>
  );
}
