import { FormEvent, useEffect, useState } from "react";
import { ApiError, Me, SenderIdentity, TenantDomain, domainApi } from "./api";
import { formatDate, humanize, statusTone } from "./format";

export function TenantDomainSettings({ me }: { me: Me }) {
  const [domains, setDomains] = useState<TenantDomain[]>([]);
  const [sender, setSender] = useState<SenderIdentity | null>(null);
  const [domainForm, setDomainForm] = useState({ domain: "", purpose: "storefront" });
  const [senderForm, setSenderForm] = useState({ from_name: "", from_email: "", reply_to: "" });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const canManage = me.permissions.includes("settings.manage");

  async function load() {
    setError(null);
    try {
      const [domainRes, senderRes] = await Promise.all([domainApi.list(), domainApi.senderIdentity()]);
      setDomains(domainRes.data);
      setSender(senderRes.data);
      if (senderRes.data.configured) {
        setSenderForm({
          from_name: senderRes.data.from_name ?? "",
          from_email: senderRes.data.from_email ?? "",
          reply_to: senderRes.data.reply_to ?? "",
        });
      }
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load domain settings."); }
  }
  useEffect(() => { void load(); }, []);

  async function addDomain(event: FormEvent) {
    event.preventDefault(); setBusy(true); setError(null); setNotice(null);
    try {
      const result = await domainApi.create(domainForm);
      setNotice(`Add TXT ${result.data.record_name} = ${result.data.expected_value}, then verify.`);
      setDomainForm({ domain: "", purpose: "storefront" });
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the domain."); }
    finally { setBusy(false); }
  }

  async function verifyDomain(domain: TenantDomain) {
    setBusy(true); setError(null);
    try {
      const result = await domainApi.verify(domain.id);
      setNotice(result.data.status === "verified" ? `${domain.domain} verified.` : `DNS record not found yet for ${domain.domain}.`);
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not verify the domain."); }
    finally { setBusy(false); }
  }

  async function removeDomain(domain: TenantDomain) {
    if (!window.confirm(`Remove ${domain.domain}?`)) return;
    setBusy(true); setError(null);
    try { await domainApi.remove(domain.id); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not remove the domain."); }
    finally { setBusy(false); }
  }

  async function saveSender(event: FormEvent) {
    event.preventDefault(); setBusy(true); setError(null); setNotice(null);
    try {
      const result = await domainApi.saveSenderIdentity(senderForm);
      setNotice(`Add TXT ${result.data.record_name} = ${result.data.expected_value}, then verify.`);
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the sender identity."); }
    finally { setBusy(false); }
  }

  async function verifySender() {
    setBusy(true); setError(null);
    try { const result = await domainApi.verifySenderIdentity(); setNotice(`Sender identity ${result.data.status}.`); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not verify the sender identity."); }
    finally { setBusy(false); }
  }

  return (
    <>
      <section className="card">
        <div className="card-head"><div><h3>Custom domains</h3><p className="muted">Point admin, storefront or portal hostnames at this workspace. Domains become routable after DNS verification.</p></div></div>
        {error && <div className="alert alert-error">{error}</div>}
        {notice && <div className="alert alert-success">{notice}</div>}
        {canManage && (
          <form className="inline-form" onSubmit={addDomain}>
            <label className="grow">Domain<input value={domainForm.domain} onChange={(event) => setDomainForm({ ...domainForm, domain: event.target.value })} placeholder="shop.example.com" required /></label>
            <label>Purpose<select value={domainForm.purpose} onChange={(event) => setDomainForm({ ...domainForm, purpose: event.target.value })}><option value="storefront">Storefront</option><option value="admin">Admin</option><option value="portal">Buyer portal</option></select></label>
            <button className="btn btn-primary" type="submit" disabled={busy}>Add domain</button>
          </form>
        )}
        {domains.length === 0 ? <p className="muted small">No custom domains configured.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Domain</th><th>Purpose</th><th>Status</th><th>TLS</th><th>DNS record</th><th /></tr></thead>
            <tbody>{domains.map((domain) => (
              <tr key={domain.id}><td>{domain.domain}</td><td>{humanize(domain.purpose)}</td>
                <td><span className={`badge ${statusTone(domain.status)}`}>{humanize(domain.status)}</span></td>
                <td><span className={`badge ${statusTone(domain.ssl_status)}`}>{humanize(domain.ssl_status)}</span></td>
                <td><code className="small">{domain.record_name}</code><div className="muted small">{domain.expected_value}</div>{domain.verified_at && <div className="muted small">Verified {formatDate(domain.verified_at)}</div>}</td>
                <td className="row-actions">{canManage && domain.status !== "verified" && <button className="link small" onClick={() => void verifyDomain(domain)} disabled={busy}>Verify</button>}{canManage && <button className="link small" onClick={() => void removeDomain(domain)} disabled={busy}>Remove</button>}</td></tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Sender identity</h3><p className="muted">Use a branded From address for buyer email. Domain TXT verification is required before it is applied.</p></div>{sender?.configured && <span className={`badge ${statusTone(sender.status)}`}>{humanize(sender.status)}</span>}</div>
        {sender?.configured && (
          <div className="alert alert-info">
            <div><strong>TXT record</strong>: <code>{sender.record_name}</code> = <code>{sender.expected_value}</code></div>
            {sender.spf_record && <div className="muted small">SPF: {sender.spf_record}</div>}
          </div>
        )}
        {canManage && (
          <form className="inline-form" onSubmit={saveSender}>
            <label>From name<input value={senderForm.from_name} onChange={(event) => setSenderForm({ ...senderForm, from_name: event.target.value })} placeholder="AVM Knits Billing" required /></label>
            <label>From email<input type="email" value={senderForm.from_email} onChange={(event) => setSenderForm({ ...senderForm, from_email: event.target.value })} placeholder="billing@yourdomain.com" required /></label>
            <label>Reply-to<input type="email" value={senderForm.reply_to} onChange={(event) => setSenderForm({ ...senderForm, reply_to: event.target.value })} /></label>
            <button className="btn btn-primary" type="submit" disabled={busy}>Save sender</button>
            {sender?.configured && sender.status !== "verified" && <button className="btn btn-ghost" type="button" onClick={() => void verifySender()} disabled={busy}>Verify sender</button>}
          </form>
        )}
      </section>
    </>
  );
}
