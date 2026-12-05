import { CSSProperties, useEffect, useState } from "react";
import { ApiError, filesApi, Me, Product, StorefrontAdmin, StorefrontSettings as Settings, storefrontApi, opsApi } from "./api";
import { formatMoney } from "./format";
import { storefrontURL } from "./host";

type Props = { me: Me };

const fontOptions = [
  { value: "system", label: "System (SF / Inter)" },
  { value: "rounded", label: "Rounded" },
  { value: "serif", label: "Serif" },
  { value: "mono", label: "Monospace" },
] as const;

const fontStacks: Record<string, string> = {
  system: '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Segoe UI", sans-serif',
  serif: 'ui-serif, Georgia, "Times New Roman", serif',
  rounded: 'ui-rounded, "SF Pro Rounded", "Avenir Next", sans-serif',
  mono: 'ui-monospace, "SF Mono", Menlo, monospace',
};

const emptySettings: Settings = {
  enabled: false,
  ordering_enabled: true,
  headline: "Order from our mill",
  subheadline: "Browse the catalogue and send your order directly to our team.",
  about: "",
  contact_email: "",
  contact_phone: "",
  footer_note: "",
  accent_color: "#0071e3",
  background_color: "#f5f5f7",
  surface_color: "#ffffff",
  text_color: "#1d1d1f",
  font_family: "system",
  corner_radius: 14,
  min_order_value: "0",
  lead_time_days: 7,
  deposit_percent: 0,
  sections: [],
  logo_attachment_id: "",
  hero_attachment_id: "",
  gallery: [],
  default_language: "en",
  languages: ["en", "hi", "ta", "gu"],
  currencies: [{ code: "INR", rate: "1", symbol: "₹" }],
};

export function StorefrontSettings({ me }: Props) {
  const [admin, setAdmin] = useState<StorefrontAdmin | null>(null);
  const [settings, setSettings] = useState<Settings>(emptySettings);
  const [saved, setSaved] = useState<Settings | null>(null);
  const [products, setProducts] = useState<Product[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const dirty = !saved || JSON.stringify(settings) !== JSON.stringify(saved);
  const published = Boolean(saved?.enabled);

  const canManage = me.permissions.includes("settings.manage") || me.permissions.includes("settings.edit");

  useEffect(() => {
    void load();
  }, []);

  async function load() {
    try {
      const [result, catalogue] = await Promise.all([
        storefrontApi.settings(),
        opsApi.products("?status=active").catch(() => null),
      ]);
      const loaded = { ...emptySettings, ...result.data.settings, sections: result.data.settings.sections ?? [] };
      setAdmin(result.data);
      setSettings(loaded);
      setSaved(loaded);
      setProducts(catalogue?.data ?? []);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load the storefront settings.");
    } finally {
      setLoading(false);
    }
  }

  function patch(changes: Partial<Settings>) {
    setSettings((current) => ({ ...current, ...changes }));
  }

  function addSection() {
    const id = typeof crypto !== "undefined" && "randomUUID" in crypto ? crypto.randomUUID() : `section-${Date.now()}`;
    patch({ sections: [...settings.sections, { id, title: "Delivery", body: "Dispatch and delivery details for buyers." }] });
  }

  function updateSection(id: string, changes: { title?: string; body?: string }) {
    patch({ sections: settings.sections.map((section) => (section.id === id ? { ...section, ...changes } : section)) });
  }

  function removeSection(id: string) {
    patch({ sections: settings.sections.filter((section) => section.id !== id) });
  }

  async function persist(next: Settings, successMessage: string) {
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const result = await storefrontApi.update(next);
      const persisted = { ...emptySettings, ...result.data.settings, sections: result.data.settings.sections ?? [] };
      setAdmin(result.data);
      setSettings(persisted);
      setSaved(persisted);
      setNotice(successMessage);
      return true;
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the storefront.");
      return false;
    } finally {
      setSaving(false);
    }
  }

  function save() {
    void persist(settings, published
      ? "Storefront saved."
      : settings.enabled
        ? "Storefront published."
        : "Storefront saved. It stays hidden until you publish it.");
  }

  // Publishing is a switch, not a form field: save it immediately so the
  // "Open storefront" link can never point at an unpublished page.
  function setEnabled(enabled: boolean) {
    const next = { ...settings, enabled };
    setSettings(next);
    void persist(next, enabled ? "Storefront published." : "Storefront hidden.");
  }

  function setOrdering(enabled: boolean) {
    const next = { ...settings, ordering_enabled: enabled };
    setSettings(next);
    void persist(next, enabled ? "Online ordering enabled." : "Online ordering paused.");
  }

  async function uploadMedia(slot: "logo" | "hero" | "gallery", files: FileList | null) {
    if (!files || files.length === 0) return;
    const tenantID = me.active_tenant?.id;
    if (!tenantID) {
      setError("Open a company workspace before uploading storefront images.");
      return;
    }
    setUploading(true);
    setError(null);
    setNotice(null);
    try {
      if (slot === "gallery") {
        const room = 8 - settings.gallery.length;
        if (room <= 0) {
          setError("The gallery holds up to 8 images.");
          return;
        }
        const selected = Array.from(files).filter((file) => file.type.startsWith("image/")).slice(0, room);
        if (selected.length === 0) {
          setError("Choose image files for the gallery.");
          return;
        }
        const ids: string[] = [];
        for (const file of selected) {
          const uploaded = await filesApi.upload("storefront", tenantID, file);
          ids.push(uploaded.data.id);
        }
        const next = { ...settings, gallery: [...settings.gallery, ...ids] };
        setSettings(next);
        await persist(next, ids.length === 1 ? "Gallery image added." : `${ids.length} gallery images added.`);
      } else {
        const file = Array.from(files).find((item) => item.type.startsWith("image/"));
        if (!file) {
          setError("Choose an image file.");
          return;
        }
        const uploaded = await filesApi.upload("storefront", tenantID, file);
        const next = slot === "logo"
          ? { ...settings, logo_attachment_id: uploaded.data.id }
          : { ...settings, hero_attachment_id: uploaded.data.id };
        setSettings(next);
        await persist(next, slot === "logo" ? "Storefront logo updated." : "Cover image updated.");
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not upload that image.");
    } finally {
      setUploading(false);
    }
  }

  function removeMedia(slot: "logo" | "hero" | "gallery", id?: string) {
    const next = slot === "logo"
      ? { ...settings, logo_attachment_id: "" }
      : slot === "hero"
        ? { ...settings, hero_attachment_id: "" }
        : { ...settings, gallery: settings.gallery.filter((image) => image !== id) };
    setSettings(next);
    void persist(next, "Image removed.");
  }

  if (loading) {
    return <div className="card"><p className="muted">Loading storefront…</p></div>;
  }

  const url = admin ? storefrontURL(admin.slug) : "";
  const previewProducts = products.filter((product) => product.default_sale_rate && Number(product.default_sale_rate) > 0).slice(0, 3);
  const previewStyle: CSSProperties = {
    "--sf-accent": settings.accent_color,
    "--sf-bg": settings.background_color,
    "--sf-surface": settings.surface_color,
    "--sf-text": settings.text_color,
    "--sf-radius": `${settings.corner_radius}px`,
    "--sf-font": fontStacks[settings.font_family] ?? fontStacks.system,
  } as CSSProperties;

  return (
    <div className="storefront-settings">
      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success" role="status">{notice}</div>}

      <div className="card storefront-publish">
        <div className="storefront-publish-copy">
          <div>
            <h3>Public order page</h3>
            <p className="muted">
              A branded ordering site for your buyers. Products come from your active catalogue;
              submitted orders arrive as drafts for your team to confirm.
            </p>
          </div>
          <div className="storefront-publish-status">
            <span className={`badge ${published ? "badge-success" : dirty ? "badge-warning" : "badge-neutral"}`}>
              {published ? "Published" : dirty ? "Unsaved" : "Hidden"}
            </span>
            {settings.enabled && !published && <span className="muted small">Save to publish</span>}
            {published && dirty && <span className="muted small">Unsaved changes</span>}
            {published && (
              <a className="btn btn-ghost btn-sm" href={url} target="_blank" rel="noreferrer">Open storefront</a>
            )}
          </div>
        </div>
        <div className="storefront-url">
          <span className="muted small">Address</span>
          <code>{url}</code>
          <button type="button" className="link" onClick={() => void navigator.clipboard?.writeText(url)}>Copy</button>
        </div>
        <div className="storefront-toggles">
          <label className="switch-row">
            <input
              type="checkbox"
              checked={settings.enabled}
              disabled={!canManage || saving}
              onChange={(event) => setEnabled(event.target.checked)}
            />
            <span><strong>Publish storefront</strong><small>Anyone with the link can view it.</small></span>
          </label>
          <label className="switch-row">
            <input
              type="checkbox"
              checked={settings.ordering_enabled}
              disabled={!canManage || saving}
              onChange={(event) => setOrdering(event.target.checked)}
            />
            <span><strong>Accept online orders</strong><small>Let buyers submit an order from this page.</small></span>
          </label>
        </div>
      </div>

      <div className="storefront-editor">
        <div className="storefront-form">
          <section className="card">
            <div className="card-head"><div><h3>Brand</h3><p className="muted">Colours and shape used across the order page.</p></div></div>
            <div className="color-grid">
              <ColorField label="Accent" value={settings.accent_color} disabled={!canManage} onChange={(value) => patch({ accent_color: value })} />
              <ColorField label="Background" value={settings.background_color} disabled={!canManage} onChange={(value) => patch({ background_color: value })} />
              <ColorField label="Surface" value={settings.surface_color} disabled={!canManage} onChange={(value) => patch({ surface_color: value })} />
              <ColorField label="Text" value={settings.text_color} disabled={!canManage} onChange={(value) => patch({ text_color: value })} />
            </div>
            <div className="form-grid">
              <label>Typeface
                <select value={settings.font_family} disabled={!canManage} onChange={(event) => patch({ font_family: event.target.value as Settings["font_family"] })}>
                  {fontOptions.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
                </select>
              </label>
              <label>Corner radius · {settings.corner_radius}px
                <input
                  type="range" min={0} max={32}
                  value={settings.corner_radius}
                  disabled={!canManage}
                  onChange={(event) => patch({ corner_radius: Number(event.target.value) })}
                />
              </label>
            </div>
          </section>

          <section className="card">
            <div className="card-head">
              <div>
                <h3>Media</h3>
                <p className="muted">Storefront logo, a cover image and a gallery. Images are served from your uploads.</p>
              </div>
              {uploading && <span className="badge badge-info">Uploading…</span>}
            </div>
            <div className="storefront-media-grid">
              <div className="storefront-media-slot">
                <div className="storefront-media-label">
                  <strong>Logo</strong>
                  <small>{settings.logo_attachment_id ? "Shown in the storefront header" : "Falls back to the business profile logo"}</small>
                </div>
                <div className="storefront-media-preview is-logo">
                  {settings.logo_attachment_id
                    ? <img src={attachmentURL(settings.logo_attachment_id)} alt="Storefront logo" />
                    : <span>Business logo</span>}
                </div>
                <div className="storefront-media-actions">
                  <label className={`btn btn-ghost btn-sm${!canManage || uploading ? " is-disabled" : ""}`}>
                    {settings.logo_attachment_id ? "Replace" : "Upload logo"}
                    <input type="file" accept="image/*" hidden disabled={!canManage || uploading} onChange={(event) => { void uploadMedia("logo", event.target.files); event.target.value = ""; }} />
                  </label>
                  {settings.logo_attachment_id && (
                    <button type="button" className="btn btn-ghost btn-sm" disabled={!canManage || uploading} onClick={() => removeMedia("logo")}>Remove</button>
                  )}
                </div>
              </div>

              <div className="storefront-media-slot">
                <div className="storefront-media-label">
                  <strong>Cover image</strong>
                  <small>Sits beside the hero copy</small>
                </div>
                <div className="storefront-media-preview is-cover">
                  {settings.hero_attachment_id
                    ? <img src={attachmentURL(settings.hero_attachment_id)} alt="Storefront cover" />
                    : <span>No cover image</span>}
                </div>
                <div className="storefront-media-actions">
                  <label className={`btn btn-ghost btn-sm${!canManage || uploading ? " is-disabled" : ""}`}>
                    {settings.hero_attachment_id ? "Replace" : "Upload cover"}
                    <input type="file" accept="image/*" hidden disabled={!canManage || uploading} onChange={(event) => { void uploadMedia("hero", event.target.files); event.target.value = ""; }} />
                  </label>
                  {settings.hero_attachment_id && (
                    <button type="button" className="btn btn-ghost btn-sm" disabled={!canManage || uploading} onClick={() => removeMedia("hero")}>Remove</button>
                  )}
                </div>
              </div>
            </div>

            <div className="storefront-gallery-editor">
              <div className="storefront-media-label">
                <strong>Gallery · {settings.gallery.length}/8</strong>
                <small>Fabric, floor, finishing or packing photos shown near the end of the page</small>
              </div>
              {settings.gallery.length > 0 && (
                <div className="storefront-gallery-thumbs">
                  {settings.gallery.map((id) => (
                    <div className="storefront-gallery-thumb" key={id}>
                      <img src={attachmentURL(id)} alt="" />
                      <button type="button" onClick={() => removeMedia("gallery", id)} disabled={!canManage || uploading} aria-label="Remove gallery image">×</button>
                    </div>
                  ))}
                </div>
              )}
              <label className={`btn btn-ghost btn-sm storefront-gallery-add${!canManage || uploading || settings.gallery.length >= 8 ? " is-disabled" : ""}`}>
                Add gallery images
                <input type="file" accept="image/*" multiple hidden disabled={!canManage || uploading || settings.gallery.length >= 8} onChange={(event) => { void uploadMedia("gallery", event.target.files); event.target.value = ""; }} />
              </label>
            </div>
          </section>

          <section className="card">
            <div className="card-head"><div><h3>Words</h3><p className="muted">What buyers read when they open your page.</p></div></div>
            <div className="form-grid">
              <label className="span-2">Headline
                <input value={settings.headline} maxLength={160} disabled={!canManage} onChange={(event) => patch({ headline: event.target.value })} />
              </label>
              <label className="span-2">Subheadline
                <input value={settings.subheadline} maxLength={300} disabled={!canManage} onChange={(event) => patch({ subheadline: event.target.value })} />
              </label>
              <label className="span-2">About
                <textarea rows={4} value={settings.about} maxLength={2000} disabled={!canManage} placeholder="A short introduction to the unit, capabilities and quality." onChange={(event) => patch({ about: event.target.value })} />
              </label>
              <label>Contact email
                <input type="email" value={settings.contact_email} disabled={!canManage} onChange={(event) => patch({ contact_email: event.target.value })} />
              </label>
              <label>Contact phone
                <input value={settings.contact_phone} disabled={!canManage} onChange={(event) => patch({ contact_phone: event.target.value })} />
              </label>
              <label className="span-2">Footer note
                <input value={settings.footer_note} maxLength={300} disabled={!canManage} placeholder="Prices exclude delivery. GST extra as applicable." onChange={(event) => patch({ footer_note: event.target.value })} />
              </label>
            </div>
          </section>

          <section className="card">
            <div className="card-head"><div><h3>Ordering</h3><p className="muted">Rules applied when a buyer sends an order.</p></div></div>
            <div className="form-grid">
              <label>Minimum order value
                <input type="number" min={0} step="0.01" value={settings.min_order_value} disabled={!canManage} onChange={(event) => patch({ min_order_value: event.target.value })} />
              </label>
              <label>Lead time (days)
                <input type="number" min={0} max={365} value={settings.lead_time_days} disabled={!canManage} onChange={(event) => patch({ lead_time_days: Number(event.target.value) })} />
              </label>
              <label>Deposit at checkout (%)
                <input type="number" min={0} max={100} value={settings.deposit_percent} disabled={!canManage} onChange={(event) => patch({ deposit_percent: Number(event.target.value) })} />
              </label>
            </div>
            <p className="muted small">
              Buyers can request a later date. Orders are created as drafts so your team can confirm price and availability first.
            </p>
          </section>

          <section className="card">
            <div className="card-head">
              <div><h3>Content sections</h3><p className="muted">Extra blocks shown beside the order form.</p></div>
              <button type="button" className="btn btn-ghost btn-sm" onClick={addSection} disabled={!canManage || settings.sections.length >= 8}>Add section</button>
            </div>
            {settings.sections.length === 0 ? (
              <p className="muted small">No sections yet. Add delivery terms, payment details or certificates.</p>
            ) : (
              <div className="storefront-sections">
                {settings.sections.map((section) => (
                  <div className="storefront-section-row" key={section.id}>
                    <input
                      value={section.title}
                      maxLength={120}
                      placeholder="Section title"
                      disabled={!canManage}
                      onChange={(event) => updateSection(section.id, { title: event.target.value })}
                    />
                    <textarea
                      rows={2}
                      value={section.body}
                      maxLength={2000}
                      placeholder="Section text"
                      disabled={!canManage}
                      onChange={(event) => updateSection(section.id, { body: event.target.value })}
                    />
                    <button type="button" className="btn btn-ghost btn-sm" onClick={() => removeSection(section.id)} disabled={!canManage}>Remove</button>
                  </div>
                ))}
              </div>
            )}
          </section>

          <div className="form-actions">
            <button type="button" className="btn btn-primary" onClick={save} disabled={!canManage || saving || !dirty}>
              {saving ? "Saving…" : dirty ? "Save changes" : "Saved"}
            </button>
            {published && <a className="btn btn-ghost" href={url} target="_blank" rel="noreferrer">Open storefront</a>}
            {dirty && saved && <span className="muted small">Changes are not live yet.</span>}
            {!canManage && <span className="muted small">You need settings manage permission to edit.</span>}
          </div>
        </div>

        <aside className="storefront-preview-column">
          <div className="storefront-preview-label">
            <span>Live preview</span>
            <small>{published ? "Published" : saved ? "Draft" : "Unsaved"}{dirty && saved ? " · unsaved changes" : ""}</small>
          </div>
          <div className="storefront-preview" style={previewStyle}>
            <div className="sf-preview-head">
              {settings.logo_attachment_id
                ? <img className="sf-preview-logo" src={attachmentURL(settings.logo_attachment_id)} alt="" />
                : <span className="sf-mark">{(admin?.business_name ?? "S").slice(0, 1)}</span>}
              <div><strong>{admin?.business_name ?? "Your business"}</strong><small>Order online</small></div>
            </div>
            <div className={`sf-preview-hero${settings.hero_attachment_id ? " has-image" : ""}`}>
              <div>
                <h3>{settings.headline || "Your headline"}</h3>
                {settings.subheadline && <p>{settings.subheadline}</p>}
              </div>
              {settings.hero_attachment_id && <img src={attachmentURL(settings.hero_attachment_id)} alt="" />}
            </div>
            <div className="sf-preview-products">
              {previewProducts.length === 0 ? (
                <div className="sf-preview-product"><strong>Add products to your catalogue</strong><small>Active products with a sale rate appear here.</small></div>
              ) : previewProducts.map((product) => (
                <div className="sf-preview-product" key={product.id}>
                  <div><strong>{product.name}</strong><small>per unit</small></div>
                  <span>{formatMoney(product.default_sale_rate)}</span>
                </div>
              ))}
            </div>
            <div className="sf-preview-cart">
              <span>Your order</span>
              <strong>{formatMoney(previewProducts.reduce((sum, product) => sum + Number(product.default_sale_rate ?? 0), 0))}</strong>
            </div>
            {settings.sections[0] && (
              <div className="sf-preview-section">
                <strong>{settings.sections[0].title}</strong>
                <p>{settings.sections[0].body.slice(0, 120)}</p>
              </div>
            )}
            <small className="sf-preview-foot">{settings.footer_note || "Powered by Sewio"}</small>
          </div>
        </aside>
      </div>
    </div>
  );
}

function attachmentURL(id: string) {
  return `/api/v1/attachments/${encodeURIComponent(id)}/download`;
}

function ColorField({ label, value, disabled, onChange }: { label: string; value: string; disabled: boolean; onChange: (value: string) => void }) {
  return (
    <label className="color-field">
      <span>{label}</span>
      <span className="color-field-input">
        <input type="color" value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)} />
        <input value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)} maxLength={7} spellCheck={false} />
      </span>
    </label>
  );
}
