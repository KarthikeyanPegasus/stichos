import { FormEvent, useEffect, useState } from "react";
import { ApiError, Partner, PartnerDetail, PartnerSettlement, partnerApi } from "./api";
import { addDaysISO, formatDate, formatMoney, humanize, statusTone, todayISO } from "./format";

export function Partners() {
  const [partners, setPartners] = useState<Partner[]>([]);
  const [detail, setDetail] = useState<PartnerDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [showForm, setShowForm] = useState(false);
  const [form, setForm] = useState({
    code: "", name: "", contact_name: "", email: "", partner_type: "affiliate",
    commission_type: "percent", commission_value: "10", notes: "",
  });
  const [settlementForm, setSettlementForm] = useState({
    period_start: addDaysISO(-30), period_end: todayISO(), notes: "",
  });

  async function load() {
    setError(null);
    try { setPartners((await partnerApi.list()).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load partners."); }
  }
  useEffect(() => { void load(); }, []);

  async function open(partner: Partner) {
    setError(null);
    try { setDetail((await partnerApi.get(partner.id)).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not open the partner."); }
  }

  async function create(event: FormEvent) {
    event.preventDefault(); setBusy(true); setError(null); setNotice(null);
    try {
      const created = (await partnerApi.create(form)).data;
      setNotice(`${created.code} created. Referral link: ${created.referral_link}`);
      setShowForm(false);
      setForm({ code: "", name: "", contact_name: "", email: "", partner_type: "affiliate", commission_type: "percent", commission_value: "10", notes: "" });
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the partner."); }
    finally { setBusy(false); }
  }

  async function refreshDetail(partnerID: string) {
    setDetail((await partnerApi.get(partnerID)).data);
    await load();
  }

  async function accrue() {
    if (!detail) return;
    setBusy(true); setError(null); setNotice(null);
    try {
      const result = await partnerApi.accrue();
      setNotice(`${result.data.created} commission row(s) accrued.`);
      await refreshDetail(detail.partner.id);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not accrue commissions."); }
    finally { setBusy(false); }
  }

  async function createSettlement(event: FormEvent) {
    event.preventDefault();
    if (!detail) return;
    setBusy(true); setError(null); setNotice(null);
    try {
      const result = (await partnerApi.createSettlement({ partner_id: detail.partner.id, ...settlementForm })).data;
      setNotice(`${result.settlement.settlement_number} created.`);
      await refreshDetail(detail.partner.id);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the settlement."); }
    finally { setBusy(false); }
  }

  async function act(settlement: PartnerSettlement, action: "approve" | "pay") {
    if (!detail) return;
    setBusy(true); setError(null);
    try { await partnerApi.act(settlement.id, action); setNotice(`${settlement.settlement_number} ${action === "pay" ? "paid" : "approved"}.`); await refreshDetail(detail.partner.id); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update the settlement."); }
    finally { setBusy(false); }
  }

  return (
    <>
      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      <section className="card">
        <div className="card-head"><div><h3>Resellers and affiliates</h3><p className="muted">Partner referral codes, attributed tenants, commissions and payouts.</p></div><button className="btn btn-primary" onClick={() => setShowForm((value) => !value)}>{showForm ? "Close" : "New partner"}</button></div>
        {showForm && (
          <form className="inline-form" onSubmit={create}>
            <label>Code<input value={form.code} onChange={(event) => setForm({ ...form, code: event.target.value.toUpperCase() })} placeholder="PARTNER10" required /></label>
            <label>Name<input value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} required /></label>
            <label>Contact<input value={form.contact_name} onChange={(event) => setForm({ ...form, contact_name: event.target.value })} /></label>
            <label>Email<input type="email" value={form.email} onChange={(event) => setForm({ ...form, email: event.target.value })} /></label>
            <label>Type<select value={form.partner_type} onChange={(event) => setForm({ ...form, partner_type: event.target.value })}><option value="affiliate">Affiliate</option><option value="reseller">Reseller</option></select></label>
            <label>Commission<select value={form.commission_type} onChange={(event) => setForm({ ...form, commission_type: event.target.value })}><option value="percent">Percent</option><option value="fixed">Fixed</option></select></label>
            <label>Value<input inputMode="decimal" value={form.commission_value} onChange={(event) => setForm({ ...form, commission_value: event.target.value })} required /></label>
            <button className="btn btn-primary" type="submit" disabled={busy}>Create partner</button>
          </form>
        )}
        {partners.length === 0 ? <p className="muted">No partners yet.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Code</th><th>Partner</th><th>Type</th><th>Commission</th><th className="num">Tenants</th><th className="num">Pending</th><th>Status</th><th /></tr></thead>
            <tbody>{partners.map((partner) => (
              <tr key={partner.id}><td className="mono">{partner.code}</td><td><strong>{partner.name}</strong><div className="muted small">{partner.email ?? partner.contact_name ?? "—"}</div></td>
                <td>{humanize(partner.partner_type)}</td><td>{partner.commission_value}{partner.commission_type === "percent" ? "%" : ""}</td>
                <td className="num">{partner.tenants}</td><td className="num">{formatMoney(partner.pending_commission)}</td>
                <td><span className={`badge ${statusTone(partner.status)}`}>{humanize(partner.status)}</span></td>
                <td><button className="link small" onClick={() => void open(partner)}>Open</button></td></tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      {detail && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>{detail.partner.name} · partner detail</h3><p className="muted">{detail.partner.code} · {humanize(detail.partner.partner_type)} · {detail.partner.commission_value}{detail.partner.commission_type === "percent" ? "%" : " fixed"}</p></div><button className="btn btn-ghost btn-sm" onClick={() => setDetail(null)}>Close</button></div>
            <div className="form-actions"><button className="btn btn-ghost btn-sm" onClick={() => void accrue()} disabled={busy}>Accrue paid invoices</button></div>
            <h4>Attributed tenants</h4>
            {detail.referrals.length === 0 ? <p className="muted small">No tenants attributed yet. Share the referral link with code {detail.partner.code}.</p> : (
              <div className="table-wrap"><table><thead><tr><th>Tenant</th><th>Slug</th><th>Code</th><th>Attributed</th></tr></thead>
                <tbody>{detail.referrals.map((referral) => <tr key={referral.tenant_id}><td>{referral.tenant_name}</td><td>{referral.slug}</td><td>{referral.referral_code}</td><td>{formatDate(referral.attributed_at)}</td></tr>)}</tbody></table></div>
            )}
          </section>

          <section className="card">
            <div className="card-head"><div><h3>Commissions</h3><p className="muted">Commissions accrue from paid subscription invoices for attributed tenants.</p></div></div>
            {detail.commissions.length === 0 ? <p className="muted">No commissions accrued.</p> : (
              <div className="table-wrap"><table><thead><tr><th>Invoice</th><th>Tenant</th><th className="num">Base</th><th className="num">Commission</th><th>Earned</th><th>Status</th></tr></thead>
                <tbody>{detail.commissions.map((commission) => <tr key={commission.id}><td>{commission.invoice_number}</td><td>{commission.tenant_name}</td><td className="num">{formatMoney(commission.base_amount, commission.currency)}</td><td className="num">{formatMoney(commission.commission_amount, commission.currency)}</td><td>{formatDate(commission.earned_at)}</td><td><span className={`badge ${statusTone(commission.status)}`}>{humanize(commission.status)}</span></td></tr>)}</tbody></table></div>
            )}
          </section>

          <section className="card">
            <div className="card-head"><div><h3>Settlements</h3><p className="muted">Group unsettled commissions into a payout.</p></div></div>
            <form className="inline-form" onSubmit={createSettlement}>
              <label>From<input type="date" value={settlementForm.period_start} onChange={(event) => setSettlementForm({ ...settlementForm, period_start: event.target.value })} required /></label>
              <label>To<input type="date" value={settlementForm.period_end} onChange={(event) => setSettlementForm({ ...settlementForm, period_end: event.target.value })} required /></label>
              <label className="grow">Notes<input value={settlementForm.notes} onChange={(event) => setSettlementForm({ ...settlementForm, notes: event.target.value })} /></label>
              <button className="btn btn-primary" type="submit" disabled={busy}>Create settlement</button>
            </form>
            {detail.settlements.length === 0 ? <p className="muted small">No settlements yet.</p> : (
              <div className="table-wrap"><table><thead><tr><th>Number</th><th>Period</th><th className="num">Total</th><th>Status</th><th /></tr></thead>
                <tbody>{detail.settlements.map((settlement) => <tr key={settlement.id}><td>{settlement.settlement_number}</td><td>{formatDate(settlement.period_start)} – {formatDate(settlement.period_end)}</td><td className="num">{formatMoney(settlement.commission_total, settlement.currency)}</td><td><span className={`badge ${statusTone(settlement.status)}`}>{humanize(settlement.status)}</span></td><td className="row-actions">{settlement.status === "draft" && <button className="link small" onClick={() => void act(settlement, "approve")} disabled={busy}>Approve</button>}{["draft", "approved"].includes(settlement.status) && <button className="link small" onClick={() => void act(settlement, "pay")} disabled={busy}>Mark paid</button>}</td></tr>)}</tbody></table></div>
            )}
          </section>
        </>
      )}
    </>
  );
}
