import { ChangeEvent, FormEvent, useEffect, useState } from "react";
import { api, ApiError, BusinessProfile, filesApi } from "./api";

type Props = {
  initial?: BusinessProfile | null;
  onSaved?: (profile: BusinessProfile) => void;
};

const empty: BusinessProfile = {
  business_name: "",
  legal_name: "",
  business_type: "manufacturing",
  phone: "",
  email: "",
  website: "",
  gstin: "",
  pan: "",
  invoice_footer: "",
  address: { line1: "", city: "", state: "", postal_code: "", country: "IN" },
};

export function BusinessProfileForm({ initial, onSaved }: Props) {
  const [form, setForm] = useState<BusinessProfile>(empty);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  const [uploadingLogo, setUploadingLogo] = useState(false);

  useEffect(() => {
    if (initial) {
      setForm({
        ...empty,
        ...initial,
        address: { ...empty.address, ...(initial.address ?? {}) },
      });
    }
  }, [initial]);

  function set<K extends keyof BusinessProfile>(key: K, value: BusinessProfile[K]) {
    setForm((prev) => ({ ...prev, [key]: value }));
    setSaved(false);
  }

  function setAddress(key: keyof NonNullable<BusinessProfile["address"]>, value: string) {
    setForm((prev) => ({ ...prev, address: { ...prev.address, [key]: value } }));
    setSaved(false);
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const result = await api.saveBusinessProfile({
        business_name: form.business_name,
        legal_name: form.legal_name,
        business_type: form.business_type,
        phone: form.phone,
        email: form.email,
        website: form.website,
        gstin: form.gstin,
        pan: form.pan,
        address: form.address,
        bank_details: form.bank_details,
        invoice_footer: form.invoice_footer,
        logo_attachment_id: form.logo_attachment_id ?? undefined,
      });
      setSaved(true);
      onSaved?.(result.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the profile.");
    } finally {
      setBusy(false);
    }
  }

  async function uploadLogo(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    if (!file) return;
    setUploadingLogo(true);
    setError(null);
    try {
      const result = await filesApi.upload("tenant_logo", "", file);
      set("logo_attachment_id", result.data.id);
      set("logo_url", `/api/v1/attachments/${result.data.id}/download`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not upload the logo.");
    } finally {
      setUploadingLogo(false);
    }
  }

  return (
    <form className="stack" onSubmit={submit}>
      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {saved && <div className="alert alert-success">Business profile saved.</div>}

      <div className="logo-field">
        <div className="logo-preview">
          {form.logo_url ? <img src={form.logo_url} alt="Business logo" /> : <span className="muted small">No logo</span>}
        </div>
        <label className="file-button btn btn-ghost btn-sm">
          {uploadingLogo ? "Uploading…" : form.logo_url ? "Replace logo" : "Upload logo"}
          <input type="file" accept="image/png,image/jpeg" onChange={(event) => void uploadLogo(event)} hidden disabled={uploadingLogo} />
        </label>
        <p className="muted small">PNG or JPEG. Used on invoices, challans and statements.</p>
      </div>

      <div className="form-grid">
        <label className="span-2">
          Business name *
          <input value={form.business_name} onChange={(e) => set("business_name", e.target.value)} required />
        </label>
        <label>
          Legal name
          <input value={form.legal_name ?? ""} onChange={(e) => set("legal_name", e.target.value)} />
        </label>
        <label>
          Business type
          <select value={form.business_type} onChange={(e) => set("business_type", e.target.value)}>
            <option value="manufacturing">Manufacturing</option>
            <option value="job_work">Job work / service</option>
            <option value="trading">Trading</option>
            <option value="mixed">Mixed</option>
          </select>
        </label>
        <label>
          Phone
          <input value={form.phone ?? ""} onChange={(e) => set("phone", e.target.value)} placeholder="+91…" />
        </label>
        <label>
          Email
          <input type="email" value={form.email ?? ""} onChange={(e) => set("email", e.target.value)} />
        </label>
        <label>
          GSTIN
          <input
            value={form.gstin ?? ""}
            onChange={(e) => set("gstin", e.target.value.toUpperCase())}
            placeholder="33ABCDE1234F1Z5"
            maxLength={15}
          />
        </label>
        <label>
          PAN
          <input
            value={form.pan ?? ""}
            onChange={(e) => set("pan", e.target.value.toUpperCase())}
            placeholder="ABCDE1234F"
            maxLength={10}
          />
        </label>
        <label className="span-2">
          Address line 1
          <input value={form.address?.line1 ?? ""} onChange={(e) => setAddress("line1", e.target.value)} />
        </label>
        <label>
          City
          <input value={form.address?.city ?? ""} onChange={(e) => setAddress("city", e.target.value)} />
        </label>
        <label>
          State
          <input value={form.address?.state ?? ""} onChange={(e) => setAddress("state", e.target.value)} />
        </label>
        <label>
          Postal code
          <input value={form.address?.postal_code ?? ""} onChange={(e) => setAddress("postal_code", e.target.value)} />
        </label>
        <label>
          Country
          <input value={form.address?.country ?? "IN"} onChange={(e) => setAddress("country", e.target.value)} maxLength={2} />
        </label>
        <label className="span-2">
          Invoice footer
          <textarea
            rows={2}
            value={form.invoice_footer ?? ""}
            onChange={(e) => set("invoice_footer", e.target.value)}
            placeholder="Terms or thank-you note printed on invoices"
          />
        </label>
      </div>

      <div className="form-actions">
        <button className="btn btn-primary" type="submit" disabled={busy}>
          {busy ? "Saving…" : "Save business profile"}
        </button>
      </div>
    </form>
  );
}
