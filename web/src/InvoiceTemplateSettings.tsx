import { FormEvent, useEffect, useState } from "react";
import { ApiError, InvoiceTemplate, invoiceTemplateApi, Me } from "./api";

type Props = { me: Me };

export function InvoiceTemplateSettings({ me }: Props) {
  const [templates, setTemplates] = useState<InvoiceTemplate[]>([]);
  const [form, setForm] = useState({ name: "", title: "TAX INVOICE", footer: "", terms: "", accent_color: "#18364F", show_gstin: true, show_bank: true, show_logo: true });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canManage = me.permissions.includes("settings.manage");

  useEffect(() => { invoiceTemplateApi.list().then((result) => setTemplates(result.data)).catch(() => undefined); }, []);

  async function create(event: FormEvent) {
    event.preventDefault();
    setError(null); setNotice(null);
    try {
      await invoiceTemplateApi.create(form);
      setTemplates((await invoiceTemplateApi.list()).data);
      setForm({ name: "", title: "TAX INVOICE", footer: "", terms: "", accent_color: "#18364F", show_gstin: true, show_bank: true, show_logo: true });
      setNotice("Invoice template created.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the template.");
    }
  }

  return (
    <div className="subsection">
      <div className="card-head"><div><h4>Invoice templates</h4><p className="muted">Choose the title, footer, terms and which blocks appear on the invoice PDF. The default is used for new invoices.</p></div><span className="badge badge-info">{templates.length}</span></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {templates.length > 0 && (
        <ul className="compact-list">{templates.map((template) => (
          <li key={template.id}>
            <div><strong>{template.name}</strong><span className="muted small"> · {template.title}{template.is_default ? " · default" : ""}</span>{template.footer && <div className="muted small">{template.footer}</div>}</div>
            <div className="row-actions">
              {!template.is_default && canManage && <button className="link small" onClick={async () => { await invoiceTemplateApi.setDefault(template.id); setTemplates((await invoiceTemplateApi.list()).data); }}>Set default</button>}
              {!template.is_default && canManage && <button className="link small" onClick={async () => { await invoiceTemplateApi.remove(template.id); setTemplates((await invoiceTemplateApi.list()).data); }}>Delete</button>}
            </div>
          </li>
        ))}</ul>
      )}
      {canManage && (
        <form className="stack" onSubmit={create}>
          <div className="form-grid">
            <label>Name<input value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} required /></label>
            <label>Document title<input value={form.title} onChange={(event) => setForm({ ...form, title: event.target.value })} required /></label>
            <label>Footer<input value={form.footer} onChange={(event) => setForm({ ...form, footer: event.target.value })} placeholder="Thank you for your business." /></label>
            <label>Accent colour<input value={form.accent_color} onChange={(event) => setForm({ ...form, accent_color: event.target.value })} placeholder="#18364F" /></label>
            <label className="span-2">Terms<textarea rows={2} value={form.terms} onChange={(event) => setForm({ ...form, terms: event.target.value })} /></label>
            <label className="checkbox"><input type="checkbox" checked={form.show_bank} onChange={(event) => setForm({ ...form, show_bank: event.target.checked })} /> Show bank details</label>
            <label className="checkbox"><input type="checkbox" checked={form.show_gstin} onChange={(event) => setForm({ ...form, show_gstin: event.target.checked })} /> Show customer GSTIN</label>
          </div>
          <div className="form-actions"><button className="btn btn-ghost btn-sm" type="submit">Add template</button></div>
        </form>
      )}
    </div>
  );
}
