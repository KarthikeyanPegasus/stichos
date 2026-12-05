import { useEffect, useState } from "react";
import { ApiError, configApi, Me, TaxProfile, taxApi } from "./api";

const regimes = [
  { value: "india_gst", label: "India GST (CGST/SGST/IGST)" },
  { value: "uae_vat", label: "UAE VAT" },
  { value: "uk_vat", label: "UK VAT" },
  { value: "eu_vat", label: "EU VAT" },
  { value: "us_sales_tax", label: "US sales tax" },
  { value: "no_tax", label: "No tax" },
];

export function TaxRegimeSettings({ me }: { me: Me }) {
  const [profile, setProfile] = useState<TaxProfile | null>(null);
  const [regime, setRegime] = useState("india_gst");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canManage = me.permissions.includes("settings.manage");

  useEffect(() => {
    taxApi.profile().then((result) => { setProfile(result.data); setRegime(result.data.regime); }).catch(() => undefined);
  }, []);

  async function save() {
    setError(null); setNotice(null);
    try {
      await configApi.savePreferences({ "tax.regime": regime });
      setProfile((await taxApi.profile()).data);
      setNotice("Tax regime saved. New invoices will use this regime.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the tax regime.");
    }
  }

  return (
    <section className="card">
      <div className="card-head"><div><h3>Tax regime</h3><p className="muted">Choose the tax model used for new invoices. India GST splits into CGST/SGST or IGST; other regimes apply a single VAT or sales tax amount.</p></div></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      <div className="inline-form">
        <label>Regime<select value={regime} disabled={!canManage} onChange={(event) => setRegime(event.target.value)}>
          {regimes.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
        </select></label>
        {canManage && <button className="btn btn-primary btn-sm" type="button" onClick={() => void save()}>Save regime</button>}
      </div>
      {profile && (
        <dl className="detail-grid">
          <dt>Tax label</dt><dd>{profile.label}</dd>
          <dt>Components</dt><dd>{profile.components.length > 0 ? profile.components.join(", ") : "None"}</dd>
          <dt>Currency</dt><dd>{profile.currency}</dd>
          <dt>Behaviour</dt><dd>{profile.note}</dd>
        </dl>
      )}
    </section>
  );
}
