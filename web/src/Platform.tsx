import { FormEvent, useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { AlertRule, ApiError, DPAAcceptance, FeatureFlag, ImpersonationEvent, Me, PlatformAlert, PlatformCoupon, PlatformMetrics, PlatformPaymentProvider, PlatformPlan, PlatformSignupDefaults, PlatformTenant, ServiceIncident, platformApi, setImpersonationToken } from "./api";
import { formatDate, formatMoney, humanize, statusTone } from "./format";
import { TenantHealth } from "./TenantHealth";
import { Partners } from "./Partners";

type Props = { me: Me };
type Tab = "overview" | "tenants" | "health" | "partners" | "plans" | "incidents" | "alerts" | "flags";
const incidentComponents = [
  { key: "api", label: "API and integrations" },
  { key: "admin", label: "Admin workspace" },
  { key: "storefront", label: "Buyer storefront" },
  { key: "portal", label: "Buyer portal" },
  { key: "payments", label: "Payments" },
  { key: "notifications", label: "Email and notifications" },
];

const statuses = ["pending_setup", "trial", "active", "past_due", "suspended", "closed"];
const enforcements = ["block", "warn", "overage"];
const NOTIFICATION_TEMPLATE_FEATURE = "notifications.template_customization";

export function Platform({ me }: Props) {
  const [tab, setTab] = useState<Tab>("overview");
  const [metrics, setMetrics] = useState<PlatformMetrics | null>(null);
  const [tenants, setTenants] = useState<PlatformTenant[]>([]);
  const [impersonationEvents, setImpersonationEvents] = useState<ImpersonationEvent[]>([]);
  const [dpaAcceptances, setDpaAcceptances] = useState<DPAAcceptance[]>([]);
  const [incidents, setIncidents] = useState<ServiceIncident[]>([]);
  const [alerts, setAlerts] = useState<PlatformAlert[]>([]);
  const [alertRules, setAlertRules] = useState<AlertRule[]>([]);
  const [featureFlags, setFeatureFlags] = useState<FeatureFlag[]>([]);
  const [flagForm, setFlagForm] = useState({ key: "", name: "", description: "", default_enabled: false, rollout_percent: "0", plan_codes: "" });
  const [incidentForm, setIncidentForm] = useState({
    title: "", severity: "minor", status: "investigating", impact_summary: "", components: [] as string[],
  });
  const [plans, setPlans] = useState<PlatformPlan[]>([]);
  const [signupDefaults, setSignupDefaults] = useState<PlatformSignupDefaults | null>(null);
  const [signupForm, setSignupForm] = useState({ default_plan_code: "starter", trial_days: "14" });
  const [razorpay, setRazorpay] = useState<PlatformPaymentProvider | null>(null);
  const [paymentForm, setPaymentForm] = useState({ enabled: false, key_id: "", key_secret: "", webhook_secret: "" });
  const [paymentSaving, setPaymentSaving] = useState(false);
  const [coupons, setCoupons] = useState<PlatformCoupon[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [planForm, setPlanForm] = useState({ code: "", name: "", price: "999", trial_days: "14", billing_interval: "monthly", tax_rate: "18", hsn_sac: "998314", users: "", locations: "", notification_templates: true });
  const [couponForm, setCouponForm] = useState({
    plan_code: "", code: "", description: "", discount_type: "percent", discount_value: "10",
    max_redemptions: "", starts_at: "", ends_at: "",
  });
  const [editing, setEditing] = useState<PlatformPlan | null>(null);
  const [editForm, setEditForm] = useState({ name: "", description: "", price: "", trial_days: "14", billing_interval: "monthly", status: "active", tax_rate: "18", hsn_sac: "998314", users: "", locations: "", enforcement: "block", notification_templates: true });

  useEffect(() => { void load(); }, []);

  useEffect(() => {
    if (!editing) return;
    const onKey = (event: KeyboardEvent) => { if (event.key === "Escape") setEditing(null); };
    document.addEventListener("keydown", onKey);
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = "";
    };
  }, [editing]);

  async function load() {
    setLoading(true); setError(null);
    try {
      const [tenantRes, planRes, metricRes, defaultsRes, paymentRes] = await Promise.all([
        platformApi.tenants(),
        platformApi.plans().catch(() => null),
        platformApi.metrics().catch(() => null),
        platformApi.signupDefaults().catch(() => null),
        platformApi.paymentProvider("razorpay").catch(() => null),
      ]);
      setTenants(tenantRes.data);
      setPlans(planRes?.data ?? []);
      setMetrics(metricRes?.data ?? null);
      if (defaultsRes?.data) {
        setSignupDefaults(defaultsRes.data);
        setSignupForm({
          default_plan_code: defaultsRes.data.default_plan_code,
          trial_days: String(defaultsRes.data.trial_days),
        });
      }
      if (paymentRes?.data) {
        setRazorpay(paymentRes.data);
        setPaymentForm({
          enabled: paymentRes.data.enabled,
          key_id: paymentRes.data.key_id,
          key_secret: "",
          webhook_secret: "",
        });
      }
      setCoupons((await platformApi.coupons().catch(() => null))?.data ?? []);
      setImpersonationEvents((await platformApi.impersonationEvents().catch(() => null))?.data ?? []);
      setDpaAcceptances((await platformApi.dpaAcceptances().catch(() => null))?.data ?? []);
      setIncidents((await platformApi.incidents().catch(() => null))?.data ?? []);
      setAlerts((await platformApi.alerts().catch(() => null))?.data ?? []);
      setAlertRules((await platformApi.alertRules().catch(() => null))?.data ?? []);
      setFeatureFlags((await platformApi.featureFlags().catch(() => null))?.data ?? []);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load the platform console."); }
    finally { setLoading(false); }
  }

  async function changeStatus(tenant: PlatformTenant, status: string) {
    if (status === tenant.status) return;
    const reason = window.prompt(`Reason for setting ${tenant.name} to ${humanize(status)}?`) ?? "";
    if (!reason.trim()) return;
    try {
      await platformApi.updateTenant(tenant.id, status, reason);
      setNotice(`${tenant.name} is now ${humanize(status)}.`);
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not update tenant."); }
  }

  async function createIncident(event: FormEvent) {
    event.preventDefault();
    setError(null); setNotice(null);
    try {
      await platformApi.createIncident(incidentForm);
      setIncidentForm({ title: "", severity: "minor", status: "investigating", impact_summary: "", components: [] });
      setNotice("Incident published to the public status page.");
      setIncidents((await platformApi.incidents()).data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the incident.");
    }
  }

  async function addIncidentUpdate(incident: ServiceIncident) {
    const status = window.prompt("New status: investigating, identified, monitoring, resolved or maintenance", incident.status);
    if (!status) return;
    const body = window.prompt("Public update message (at least 5 characters)") ?? "";
    if (body.trim().length < 5) return;
    setError(null);
    try {
      await platformApi.addIncidentUpdate(incident.id, status.trim(), body.trim());
      setNotice("Status page updated.");
      setIncidents((await platformApi.incidents()).data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update the incident.");
    }
  }

  function toggleIncidentComponent(key: string) {
    setIncidentForm((current) => ({
      ...current,
      components: current.components.includes(key)
        ? current.components.filter((item) => item !== key)
        : [...current.components, key],
    }));
  }

  async function impersonate(tenant: PlatformTenant) {
    const reason = window.prompt(`Reason for impersonating ${tenant.name}? This is audited.`) ?? "";
    if (reason.trim().length < 5) return;
    setError(null); setNotice(null);
    try {
      const result = await platformApi.impersonate(tenant.id, reason.trim(), 30);
      setImpersonationToken(result.data.session_token);
      window.location.assign("/admin");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not start impersonation.");
    }
  }

  async function savePaymentProvider(event: FormEvent) {
    event.preventDefault();
    setPaymentSaving(true); setError(null); setNotice(null);
    try {
      const result = await platformApi.savePaymentProvider("razorpay", paymentForm);
      setRazorpay(result.data);
      setPaymentForm({
        enabled: result.data.enabled,
        key_id: result.data.key_id,
        key_secret: "",
        webhook_secret: "",
      });
      setNotice("Razorpay settings saved.");
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save Razorpay settings."); }
    finally { setPaymentSaving(false); }
  }

  async function testPaymentProvider() {
    setError(null); setNotice(null);
    try {
      await platformApi.testPaymentProvider("razorpay");
      setNotice("Razorpay connection verified.");
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not verify Razorpay."); }
  }

  async function saveSignupDefaults(event: FormEvent) {
    event.preventDefault();
    setError(null); setNotice(null);
    try {
      const result = await platformApi.saveSignupDefaults({
        default_plan_code: signupForm.default_plan_code,
        trial_days: Number(signupForm.trial_days) || 0,
      });
      setSignupDefaults(result.data);
      setSignupForm({
        default_plan_code: result.data.default_plan_code,
        trial_days: String(result.data.trial_days),
      });
      setNotice("New signup defaults saved.");
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the signup defaults."); }
  }

  async function createPlan(event: FormEvent) {
    event.preventDefault(); setError(null);
    try {
      await platformApi.createPlan({ code: planForm.code, name: planForm.name, price: planForm.price, trial_days: Number(planForm.trial_days) || 0, billing_interval: planForm.billing_interval, tax_rate: planForm.tax_rate, hsn_sac: planForm.hsn_sac });
      await setPlanLimit(planForm.code, "users", planForm.users);
      await setPlanLimit(planForm.code, "locations", planForm.locations);
      await platformApi.setEntitlement(planForm.code, NOTIFICATION_TEMPLATE_FEATURE, { limit_value: null, enabled: planForm.notification_templates, enforcement: "block" });
      setPlanForm({ code: "", name: "", price: "999", trial_days: "14", billing_interval: "monthly", tax_rate: "18", hsn_sac: "998314", users: "", locations: "", notification_templates: true });
      setPlans((await platformApi.plans()).data); setNotice("Plan created."); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create plan."); }
  }

  async function setPlanLimit(code: string, feature: string, raw: string) {
    await platformApi.setEntitlement(code, feature, {
      limit_value: raw.trim() === "" ? null : Number(raw),
      enabled: true,
      enforcement: "block",
    });
  }

  function openPlanEditor(plan: PlatformPlan) {
    const users = plan.entitlements.find((ent) => ent.feature_key === "users");
    const locations = plan.entitlements.find((ent) => ent.feature_key === "locations");
    const notificationTemplates = plan.entitlements.find((ent) => ent.feature_key === NOTIFICATION_TEMPLATE_FEATURE);
    setEditing(plan);
    setEditForm({
      name: plan.name,
      description: plan.description || "",
      price: String(Number(plan.price)),
      trial_days: String(plan.trial_days),
      billing_interval: plan.billing_interval,
      status: plan.status,
      tax_rate: plan.tax_rate ?? "18",
      hsn_sac: plan.hsn_sac ?? "998314",
      users: users?.limit_value != null ? String(users.limit_value) : "",
      locations: locations?.limit_value != null ? String(locations.limit_value) : "",
      enforcement: users?.enforcement || locations?.enforcement || "block",
      notification_templates: notificationTemplates ? notificationTemplates.enabled : true,
    });
  }

  async function savePlan(event: FormEvent) {
    event.preventDefault();
    if (!editing) return;
    setError(null);
    try {
      await platformApi.updatePlan(editing.code, {
        name: editForm.name, description: editForm.description, price: editForm.price,
        trial_days: Number(editForm.trial_days) || 0, billing_interval: editForm.billing_interval,
        status: editForm.status, tax_rate: editForm.tax_rate, hsn_sac: editForm.hsn_sac,
      });
      for (const feature of ["users", "locations"]) {
        const raw = feature === "users" ? editForm.users : editForm.locations;
        await platformApi.setEntitlement(editing.code, feature, {
          limit_value: raw.trim() === "" ? null : Number(raw),
          enabled: true,
          enforcement: editForm.enforcement,
        });
      }
      await platformApi.setEntitlement(editing.code, NOTIFICATION_TEMPLATE_FEATURE, {
        limit_value: null, enabled: editForm.notification_templates, enforcement: "block",
      });
      setPlans((await platformApi.plans()).data);
      setEditing(null);
      setNotice(`${editForm.name} updated.`);
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update the plan."); }
  }

  async function togglePlan(plan: PlatformPlan) {
    setError(null);
    try {
      await platformApi.updatePlan(plan.code, { status: plan.status === "active" ? "inactive" : "active" });
      setPlans((await platformApi.plans()).data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not update plan."); }
  }

  async function createCoupon(event: FormEvent) {
    event.preventDefault(); setError(null);
    try {
      await platformApi.createCoupon({
        plan_code: couponForm.plan_code,
        code: couponForm.code,
        description: couponForm.description,
        discount_type: couponForm.discount_type,
        discount_value: couponForm.discount_value,
        max_redemptions: couponForm.max_redemptions.trim() === "" ? null : Number(couponForm.max_redemptions),
        starts_at: couponForm.starts_at,
        ends_at: couponForm.ends_at,
      });
      setCoupons((await platformApi.coupons()).data);
      setCouponForm({ plan_code: "", code: "", description: "", discount_type: "percent", discount_value: "10", max_redemptions: "", starts_at: "", ends_at: "" });
      setNotice("Coupon created.");
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the coupon."); }
  }

  async function toggleCoupon(coupon: PlatformCoupon) {
    setError(null);
    try {
      await platformApi.updateCoupon(coupon.id, { status: coupon.status === "active" ? "inactive" : "active" });
      setCoupons((await platformApi.coupons()).data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not update the coupon."); }
  }

  async function removeCoupon(coupon: PlatformCoupon) {
    if (!window.confirm(`Delete coupon ${coupon.code}?`)) return;
    setError(null);
    try {
      await platformApi.deleteCoupon(coupon.id);
      setCoupons((await platformApi.coupons()).data);
      setNotice("Coupon deleted.");
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete the coupon."); }
  }

  if (!me.platform_admin) {
    return <div className="alert alert-error">Platform administrator access is required.</div>;
  }

  const totals = metrics?.totals;

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div>
          <span className="eyebrow">Super admin</span>
          <h2>Platform console</h2>
          <p className="muted">Business metrics, growth, plans and tenant lifecycle.</p>
        </div>
        <div className="segmented">
          <button className={tab === "overview" ? "active" : ""} onClick={() => setTab("overview")}>Overview</button>
          <button className={tab === "tenants" ? "active" : ""} onClick={() => setTab("tenants")}>Tenants</button>
          <button className={tab === "health" ? "active" : ""} onClick={() => setTab("health")}>Health</button>
          <button className={tab === "partners" ? "active" : ""} onClick={() => setTab("partners")}>Partners</button>
          <button className={tab === "plans" ? "active" : ""} onClick={() => setTab("plans")}>Plans &amp; pricing</button>
          <button className={tab === "incidents" ? "active" : ""} onClick={() => setTab("incidents")}>Status &amp; incidents</button>
          <button className={tab === "alerts" ? "active" : ""} onClick={() => setTab("alerts")}>Security alerts</button>
          <button className={tab === "flags" ? "active" : ""} onClick={() => setTab("flags")}>Feature flags</button>
        </div>
      </section>

      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      {tab === "health" && <TenantHealth />}
      {tab === "partners" && <Partners />}

      {tab === "overview" && (
        <>
          <section className="kpi-grid" aria-label="Platform metrics">
            <Kpi label="Tenants" value={totals ? String(totals.tenants) : "—"} hint={totals ? `${totals.new_tenants_30d} new in 30 days` : "All organisations"} />
            <Kpi label="Active tenants" value={totals ? String(totals.active) : "—"} hint={totals ? `${totals.trial} on trial · ${totals.at_risk} at risk` : "Paying workspaces"} />
            <Kpi label="MRR" value={totals ? formatMoney(totals.mrr) : "—"} hint={totals ? `${formatMoney(totals.arr)} ARR` : "Monthly recurring revenue"} />
            <Kpi label="Growth · 30d" value={totals ? `${totals.growth_rate >= 0 ? "+" : ""}${totals.growth_rate.toFixed(1)}%` : "—"} hint="New tenants vs previous 30 days" />
            <Kpi label="Churn · 30d" value={totals ? `${totals.churn_rate.toFixed(1)}%` : "—"} hint={totals ? `${totals.churned_30d} tenants churned` : "Latest subscription state"} />
            <Kpi label="Orders · 30d" value={totals ? String(totals.orders_30d) : "—"} hint={totals ? `${formatMoney(totals.gmv_30d)} GMV` : "Orders received platform-wide"} />
            <Kpi label="Users" value={totals ? String(totals.users) : "—"} hint={totals ? `${totals.locations} locations · ${totals.customers} customers` : "Across all tenants"} />
            <Kpi label="GMV · all time" value={totals ? formatMoney(totals.gmv) : "—"} hint={totals ? `${totals.orders} orders` : "Order value platform-wide"} />
          </section>

          {metrics && (
            <>
              <section className="dashboard-charts">
                <GrowthChart series={metrics.series} />
                <OrdersChart series={metrics.series} />
              </section>

              <section className="platform-tables">
                <div className="card">
                  <div className="card-head"><div><h3>Top companies</h3><p className="muted">By order value across their lifetime.</p></div></div>
                  <div className="table-wrap"><table>
                    <thead><tr><th>Company</th><th>Plan</th><th className="num">Users</th><th className="num">Locations</th><th className="num">Orders</th><th className="num">GMV</th></tr></thead>
                    <tbody>{metrics.top_tenants.map((tenant) => (
                      <tr key={tenant.id}>
                        <td><strong>{tenant.name}</strong><div className="muted small mono">{tenant.slug}</div></td>
                        <td>{tenant.plan}</td>
                        <td className="num">{tenant.users}</td>
                        <td className="num">{tenant.locations}</td>
                        <td className="num">{tenant.orders}</td>
                        <td className="num">{formatMoney(tenant.gmv)}</td>
                      </tr>
                    ))}</tbody>
                  </table></div>
                </div>

                <div className="card">
                  <div className="card-head"><div><h3>Plan distribution</h3><p className="muted">Tenants, users and locations per plan.</p></div></div>
                  <div className="table-wrap"><table>
                    <thead><tr><th>Plan</th><th className="num">Price</th><th className="num">Tenants</th><th className="num">Users</th><th className="num">Locations</th></tr></thead>
                    <tbody>{metrics.plans.map((plan) => (
                      <tr key={plan.code}>
                        <td><strong>{plan.name}</strong><div className="muted small">{plan.billing_interval} · {humanize(plan.status)}</div></td>
                        <td className="num">{plan.currency} {Number(plan.price).toLocaleString("en-IN")}</td>
                        <td className="num">{plan.tenants}</td>
                        <td className="num">{plan.users}</td>
                        <td className="num">{plan.locations}</td>
                      </tr>
                    ))}</tbody>
                  </table></div>
                </div>
              </section>

              <section className="card">
                <div className="card-head"><div><h3>Recent signups</h3><p className="muted">Newest organisations on the platform.</p></div></div>
                <ul className="compact-list">
                  {metrics.recent_tenants.map((tenant) => (
                    <li key={tenant.id}>
                      <div><strong>{tenant.name}</strong><span className="muted small"> · {tenant.slug} · {tenant.plan}</span></div>
                      <span className="muted small">{formatDate(String(tenant.created_at).slice(0, 10))}</span>
                    </li>
                  ))}
                </ul>
              </section>
            </>
          )}
        </>
      )}

      {tab === "tenants" && (
        <section className="card">
          <div className="card-head"><div><h3>All tenants</h3><p className="muted">Platform lifecycle controls. Business data is not browsable from this console.</p></div><span className="badge badge-info">{tenants.length} tenants</span></div>
          {loading ? <p className="muted">Loading tenants…</p> : (
            <div className="table-wrap"><table><thead><tr><th>Tenant</th><th>Owner</th><th>Plan</th><th>Status</th><th className="num">Users</th><th className="num">Orders</th><th>Created</th><th>Set status</th><th>Access</th></tr></thead>
              <tbody>{tenants.map((tenant) => <tr key={tenant.id}>
                <td><strong>{tenant.name}</strong><span className="muted small mono"> · {tenant.slug}</span></td>
                <td>{tenant.owner_email || "—"}</td>
                <td>{tenant.plan} <span className="muted small">({humanize(tenant.subscription_status)})</span></td>
                <td><span className={`badge ${statusTone(tenant.status)}`}>{humanize(tenant.status)}</span></td>
                <td className="num">{tenant.users}</td>
                <td className="num">{tenant.orders}</td>
                <td>{formatDate(String(tenant.created_at).slice(0, 10))}</td>
                <td><select value={tenant.status} onChange={(e) => void changeStatus(tenant, e.target.value)}>{statuses.map((s) => <option key={s} value={s}>{humanize(s)}</option>)}</select></td>
                <td>{tenant.status === "closed" ? <span className="muted small">—</span> : <button className="link small" onClick={() => void impersonate(tenant)}>Impersonate</button>}</td>
              </tr>)}</tbody>
            </table></div>
          )}
          <div className="subsection">
            <div className="card-head"><div><h4>DPA acceptances</h4><p className="muted">Tenants that accepted the current data-processing agreement.</p></div><span className="badge badge-info">{dpaAcceptances.length}</span></div>
            {dpaAcceptances.length === 0 ? <p className="muted small">No acceptances recorded.</p> : (
              <div className="table-wrap"><table>
                <thead><tr><th>Workspace</th><th>Version</th><th>Signatory</th><th>Accepted</th></tr></thead>
                <tbody>{dpaAcceptances.map((row) => (
                  <tr key={row.id}>
                    <td>{row.tenant_name}</td><td className="mono">{row.version}</td>
                    <td>{row.signatory_name}<div className="muted small">{row.signatory_email}</div></td>
                    <td>{formatDate(row.accepted_at.slice(0, 10))}</td>
                  </tr>
                ))}</tbody>
              </table></div>
            )}
          </div>
          <div className="subsection">
            <div className="card-head"><div><h4>Impersonation audit</h4><p className="muted">Every start and end event, with the reason supplied by the administrator.</p></div><span className="badge badge-info">{impersonationEvents.length}</span></div>
            {impersonationEvents.length === 0 ? <p className="muted small">No impersonation sessions recorded.</p> : (
              <div className="table-wrap"><table>
                <thead><tr><th>When</th><th>Workspace</th><th>Administrator</th><th>Action</th><th>Reason</th></tr></thead>
                <tbody>{impersonationEvents.map((event) => (
                  <tr key={event.id}>
                    <td>{formatDate(event.created_at.slice(0, 10))}</td>
                    <td>{event.tenant_name ?? "—"}</td>
                    <td>{event.actor_email ?? "—"}</td>
                    <td><span className={`badge ${event.action.endsWith("started") ? "badge-warning" : "badge-info"}`}>{event.action.endsWith("started") ? "Started" : "Ended"}</span></td>
                    <td>{event.reason || "—"}</td>
                  </tr>
                ))}</tbody>
              </table></div>
            )}
          </div>
        </section>
      )}

      {tab === "flags" && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Create or update a flag</h3><p className="muted">Flags evaluate tenant override → plan targeting → percentage rollout → default.</p></div></div>
            <form className="stack" onSubmit={async (event) => {
              event.preventDefault(); setError(null);
              try {
                await platformApi.saveFeatureFlag({ ...flagForm, rollout_percent: Number(flagForm.rollout_percent) || 0, plan_codes: flagForm.plan_codes.split(",").map((value) => value.trim()).filter(Boolean) });
                setFeatureFlags((await platformApi.featureFlags()).data);
                setFlagForm({ ...flagForm, key: "", name: "", description: "" });
                setNotice("Feature flag saved.");
              } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the flag."); }
            }}>
              <div className="form-grid">
                <label>Key<input value={flagForm.key} onChange={(event) => setFlagForm({ ...flagForm, key: event.target.value })} required /></label>
                <label>Name<input value={flagForm.name} onChange={(event) => setFlagForm({ ...flagForm, name: event.target.value })} required /></label>
                <label>Description<input value={flagForm.description} onChange={(event) => setFlagForm({ ...flagForm, description: event.target.value })} /></label>
                <label>Rollout %<input inputMode="numeric" value={flagForm.rollout_percent} onChange={(event) => setFlagForm({ ...flagForm, rollout_percent: event.target.value })} /></label>
                <label>Plan codes<input value={flagForm.plan_codes} onChange={(event) => setFlagForm({ ...flagForm, plan_codes: event.target.value })} placeholder="growth, starter" /></label>
                <label className="checkbox"><input type="checkbox" checked={flagForm.default_enabled} onChange={(event) => setFlagForm({ ...flagForm, default_enabled: event.target.checked })} /> Enabled by default</label>
              </div>
              <div className="form-actions"><button className="btn btn-primary" type="submit">Save flag</button></div>
            </form>
          </section>
          <section className="card">
            <div className="card-head"><div><h3>Flags</h3><p className="muted">{featureFlags.length} configured</p></div></div>
            {featureFlags.length === 0 ? <p className="muted">No flags configured.</p> : (
              <div className="table-wrap"><table>
                <thead><tr><th>Flag</th><th className="num">Rollout</th><th>Plans</th><th>Default</th><th /></tr></thead>
                <tbody>{featureFlags.map((flag) => (
                  <tr key={flag.key}>
                    <td><strong>{flag.name}</strong><div className="muted small mono">{flag.key}</div>{flag.description && <div className="muted small">{flag.description}</div>}</td>
                    <td className="num">{flag.rollout_percent}%</td>
                    <td>{flag.plan_codes.length === 0 ? "All plans" : flag.plan_codes.join(", ")}</td>
                    <td>{flag.default_enabled ? "Yes" : "No"}</td>
                    <td className="row-actions"><button className="link small" onClick={async () => { await platformApi.saveFeatureFlag({ ...flag, default_enabled: !flag.default_enabled }); setFeatureFlags((await platformApi.featureFlags()).data); }}>{flag.default_enabled ? "Disable default" : "Enable default"}</button><button className="link small" onClick={async () => { await platformApi.deleteFeatureFlag(flag.key); setFeatureFlags((await platformApi.featureFlags()).data); }}>Delete</button></td>
                  </tr>
                ))}</tbody>
              </table></div>
            )}
          </section>
        </>
      )}

      {tab === "alerts" && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Alert events</h3><p className="muted">Generated by the alert worker from security-relevant audit events. External SIEM webhooks are configured with ALERT_WEBHOOK_URL.</p></div><span className="badge badge-info">{alerts.filter((alert) => alert.status === "open").length} open</span></div>
            {alerts.length === 0 ? <p className="muted">No alert events.</p> : (
              <div className="table-wrap"><table>
                <thead><tr><th>Alert</th><th>Rule</th><th>Severity</th><th>Status</th><th>Created</th><th /></tr></thead>
                <tbody>{alerts.map((alert) => (
                  <tr key={alert.id}>
                    <td><strong>{alert.title}</strong><div className="muted small">{alert.body}</div></td>
                    <td className="mono">{alert.rule_key}</td>
                    <td><span className={`badge ${alert.severity === "critical" || alert.severity === "high" ? "badge-danger" : "badge-warning"}`}>{alert.severity}</span></td>
                    <td><span className={`badge ${alert.status === "resolved" ? "badge-success" : alert.status === "acknowledged" ? "badge-info" : "badge-warning"}`}>{alert.status}</span></td>
                    <td>{formatDate(alert.created_at.slice(0, 10))}</td>
                    <td className="row-actions">
                      {alert.status === "open" && <button className="link small" onClick={async () => { await platformApi.updateAlert(alert.id, "acknowledged"); setAlerts((await platformApi.alerts()).data); }}>Acknowledge</button>}
                      {alert.status !== "resolved" && <button className="link small" onClick={async () => { await platformApi.updateAlert(alert.id, "resolved"); setAlerts((await platformApi.alerts()).data); }}>Resolve</button>}
                    </td>
                  </tr>
                ))}</tbody>
              </table></div>
            )}
          </section>
          <section className="card">
            <div className="card-head"><div><h3>Alert rules</h3><p className="muted">Thresholds evaluated against the audit log every two minutes.</p></div><span className="badge badge-info">{alertRules.length}</span></div>
            <div className="table-wrap"><table>
              <thead><tr><th>Rule</th><th>Audit action</th><th className="num">Threshold</th><th className="num">Window</th><th>Severity</th><th>Enabled</th></tr></thead>
              <tbody>{alertRules.map((rule) => (
                <tr key={rule.key}><td><strong>{rule.name}</strong><div className="muted small">{rule.description}</div></td><td className="mono">{rule.event_action}</td><td className="num">{rule.threshold}</td><td className="num">{rule.window_minutes}m</td><td>{rule.severity}</td><td>{rule.enabled ? "Yes" : "No"}</td></tr>
              ))}</tbody>
            </table></div>
          </section>
        </>
      )}

      {tab === "incidents" && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Publish an incident</h3><p className="muted">Incidents appear on the public <a href="/status" target="_blank" rel="noreferrer">status page</a>. Every update is audited.</p></div></div>
            <form className="stack" onSubmit={createIncident}>
              <div className="form-grid">
                <label className="span-2">Title<input value={incidentForm.title} onChange={(event) => setIncidentForm({ ...incidentForm, title: event.target.value })} required minLength={3} maxLength={200} /></label>
                <label>Severity<select value={incidentForm.severity} onChange={(event) => {
                  const severity = event.target.value;
                  setIncidentForm({ ...incidentForm, severity, status: severity === "maintenance" ? "maintenance" : incidentForm.status });
                }}><option value="minor">Minor</option><option value="major">Major</option><option value="critical">Critical</option><option value="maintenance">Maintenance</option></select></label>
                <label>Status<select value={incidentForm.status} onChange={(event) => setIncidentForm({ ...incidentForm, status: event.target.value })}><option value="investigating">Investigating</option><option value="identified">Identified</option><option value="monitoring">Monitoring</option><option value="maintenance">Maintenance</option><option value="resolved">Resolved</option></select></label>
                <label className="span-2">Impact summary<textarea rows={3} value={incidentForm.impact_summary} onChange={(event) => setIncidentForm({ ...incidentForm, impact_summary: event.target.value })} required minLength={10} /></label>
                <div className="span-2">
                  <span className="muted small">Affected components</span>
                  <div className="chip-row">{incidentComponents.map((component) => (
                    <button type="button" key={component.key} className={`chip${incidentForm.components.includes(component.key) ? " active" : ""}`} onClick={() => toggleIncidentComponent(component.key)}>{component.label}</button>
                  ))}</div>
                </div>
              </div>
              <div className="form-actions"><button className="btn btn-primary" type="submit">Publish incident</button></div>
            </form>
          </section>
          <section className="card">
            <div className="card-head"><div><h3>Incident history</h3><p className="muted">{incidents.filter((incident) => incident.status !== "resolved").length} active · {incidents.length} total</p></div></div>
            {incidents.length === 0 ? <p className="muted">No incidents recorded.</p> : (
              <div className="table-wrap"><table>
                <thead><tr><th>Incident</th><th>Severity</th><th>Status</th><th>Started</th><th /></tr></thead>
                <tbody>{incidents.map((incident) => (
                  <tr key={incident.id}>
                    <td><strong>{incident.title}</strong><div className="muted small">{incident.components.join(", ") || "No components"}</div></td>
                    <td>{humanize(incident.severity)}</td>
                    <td><span className={`badge ${incident.status === "resolved" ? "badge-success" : "badge-warning"}`}>{humanize(incident.status)}</span></td>
                    <td>{formatDate(incident.started_at.slice(0, 10))}</td>
                    <td>{incident.status !== "resolved" && <button className="link small" onClick={() => void addIncidentUpdate(incident)}>Post update</button>}</td>
                  </tr>
                ))}</tbody>
              </table></div>
            )}
          </section>
        </>
      )}

      {tab === "plans" && (
        <>
          <section className="card">
            <div className="card-head">
              <div>
                <h3>Plan payments · Razorpay</h3>
                <p className="muted">Platform-owned Razorpay account used for plan purchases, upgrades and renewal checkouts. Tenant invoice payment links continue to use each tenant's own integration.</p>
              </div>
              <span className={`badge ${razorpay?.enabled ? "badge-success" : "badge-warning"}`}>{razorpay?.enabled ? "Enabled" : "Not configured"}</span>
            </div>
            {razorpay?.status_message && <div className="alert alert-warning">{razorpay.status_message}</div>}
            <form className="stack" onSubmit={savePaymentProvider}>
              <div className="form-grid">
                <label>Razorpay Key ID<input value={paymentForm.key_id} onChange={(event) => setPaymentForm({ ...paymentForm, key_id: event.target.value })} placeholder="rzp_live_..." /></label>
                <label>Key Secret<input type="password" value={paymentForm.key_secret} onChange={(event) => setPaymentForm({ ...paymentForm, key_secret: event.target.value })} placeholder={razorpay?.key_secret_set ? "Saved · leave blank to keep" : "Required"} /></label>
                <label>Webhook secret<input type="password" value={paymentForm.webhook_secret} onChange={(event) => setPaymentForm({ ...paymentForm, webhook_secret: event.target.value })} placeholder={razorpay?.webhook_secret_set ? "Saved · leave blank to keep" : "Required"} /></label>
                <label className="checkbox"><input type="checkbox" checked={paymentForm.enabled} onChange={(event) => setPaymentForm({ ...paymentForm, enabled: event.target.checked })} /> Enable Razorpay for plan purchases</label>
                <div className="span-2">
                  <label>Webhook URL</label>
                  <div className="inline-form">
                    <input readOnly value={razorpay?.webhook_url ?? ""} />
                    <button type="button" className="btn btn-ghost btn-sm" onClick={async () => {
                      if (!razorpay?.webhook_url) return;
                      try {
                        await navigator.clipboard.writeText(razorpay.webhook_url);
                        setNotice("Webhook URL copied.");
                      } catch { /* clipboard unavailable */ }
                    }}>Copy</button>
                  </div>
                </div>
              </div>
              <div className="form-actions">
                <button className="btn btn-primary" type="submit" disabled={paymentSaving}>{paymentSaving ? "Saving…" : "Save Razorpay"}</button>
                <button className="btn btn-ghost" type="button" onClick={() => void testPaymentProvider()}>Test connection</button>
                <span className="muted small">Razorpay dashboard → Webhooks: subscribe to <code>payment_link.paid</code>.</span>
              </div>
            </form>
          </section>

          <section className="card">
            <div className="card-head">
              <div>
                <h3>New signup defaults</h3>
                <p className="muted">The plan and trial applied when a user creates a new workspace. Existing tenants keep their current subscription.</p>
              </div>
              {signupDefaults?.updated_at && <span className="muted small">Updated {new Date(signupDefaults.updated_at).toLocaleString()}</span>}
            </div>
            <form className="form-grid" onSubmit={saveSignupDefaults}>
              <label>
                Default plan
                <select value={signupForm.default_plan_code} onChange={(event) => setSignupForm({ ...signupForm, default_plan_code: event.target.value })} required>
                  {plans.map((plan) => (
                    <option key={plan.code} value={plan.code} disabled={plan.status !== "active"}>
                      {plan.name} · {plan.code}{plan.status === "active" ? "" : " (inactive)"}
                    </option>
                  ))}
                </select>
              </label>
              <label>
                Trial days
                <input type="number" min={1} max={365} value={signupForm.trial_days} onChange={(event) => setSignupForm({ ...signupForm, trial_days: event.target.value })} required />
              </label>
              <div className="form-actions span-2">
                <button className="btn btn-primary" type="submit">Save signup defaults</button>
                <span className="muted small">Password and Google signups both use these defaults. Trial days must be 1–365.</span>
              </div>
            </form>
          </section>

          <section className="card">
            <div className="card-head"><div><h3>Plans &amp; pricing</h3><p className="muted">Set price, billing interval and the user/location limits enforced at signup and usage. New workspaces use the signup defaults above.</p></div></div>
            <div className="plan-grid">
              {plans.map((plan) => {
                const users = plan.entitlements.find((ent) => ent.feature_key === "users");
                const locations = plan.entitlements.find((ent) => ent.feature_key === "locations");
                return (
                  <article className={`plan-card${editing?.code === plan.code ? " editing" : ""}`} key={plan.id}>
                    <div className="plan-card-head">
                      <div><h4>{plan.name}</h4><span className="muted small mono">{plan.code}</span></div>
                      <span className={`badge ${statusTone(plan.status)}`}>{humanize(plan.status)}</span>
                    </div>
                    <div className="plan-price">{plan.currency} {Number(plan.price).toLocaleString("en-IN")}<span className="muted small"> / {plan.billing_interval === "yearly" ? "year" : "month"}</span></div>
                    <ul className="plan-limits">
                      <li><span>Users</span><strong>{users?.limit_value ?? "Unlimited"}</strong></li>
                      <li><span>Locations</span><strong>{locations?.limit_value ?? "Unlimited"}</strong></li>
                      <li><span>Plan trial (reference)</span><strong>{plan.trial_days} days</strong></li>
                      <li><span>Active coupons</span><strong>{coupons.filter((coupon) => coupon.status === "active" && (!coupon.plan_id || coupon.plan_code === plan.code)).length}</strong></li>
                      <li><span>Notification template editing</span><strong>{plan.entitlements.find((ent) => ent.feature_key === NOTIFICATION_TEMPLATE_FEATURE)?.enabled === false ? "Disabled" : "Enabled"}</strong></li>
                      <li><span>Enforcement</span><strong>{humanize(users?.enforcement || "block")}</strong></li>
                    </ul>
                    <div className="row-actions">
                      <button className="btn btn-ghost btn-sm" onClick={() => openPlanEditor(plan)}>Edit plan</button>
                      <button className="link" onClick={() => void togglePlan(plan)}>{plan.status === "active" ? "Deactivate" : "Activate"}</button>
                    </div>
                  </article>
                );
              })}
            </div>
          </section>

          <section className="card">
            <div className="card-head"><div><h3>Discounts, offers &amp; coupons</h3><p className="muted">Percentage or fixed-amount codes with optional plan targeting, redemption limits and validity windows.</p></div><span className="badge badge-info">{coupons.length} code{coupons.length === 1 ? "" : "s"}</span></div>
            <form className="stack" onSubmit={createCoupon}>
              <div className="form-grid">
                <label>Plan<select value={couponForm.plan_code} onChange={(e) => setCouponForm({ ...couponForm, plan_code: e.target.value })}><option value="">All plans</option>{plans.map((plan) => <option key={plan.code} value={plan.code}>{plan.name}</option>)}</select></label>
                <label>Code *<input value={couponForm.code} onChange={(e) => setCouponForm({ ...couponForm, code: e.target.value.toUpperCase() })} placeholder="FESTIVE20" required /></label>
                <label>Discount type<select value={couponForm.discount_type} onChange={(e) => setCouponForm({ ...couponForm, discount_type: e.target.value })}><option value="percent">Percentage</option><option value="fixed">Fixed amount</option></select></label>
                <label>Value *<input inputMode="decimal" value={couponForm.discount_value} onChange={(e) => setCouponForm({ ...couponForm, discount_value: e.target.value })} required /></label>
                <label>Max redemptions<input inputMode="numeric" value={couponForm.max_redemptions} onChange={(e) => setCouponForm({ ...couponForm, max_redemptions: e.target.value })} placeholder="Unlimited" /></label>
                <label>Description<input value={couponForm.description} onChange={(e) => setCouponForm({ ...couponForm, description: e.target.value })} placeholder="Festive launch offer" /></label>
                <label>Starts<input type="date" value={couponForm.starts_at} onChange={(e) => setCouponForm({ ...couponForm, starts_at: e.target.value })} /></label>
                <label>Ends<input type="date" value={couponForm.ends_at} onChange={(e) => setCouponForm({ ...couponForm, ends_at: e.target.value })} /></label>
              </div>
              <div className="form-actions"><button className="btn btn-primary" type="submit">Create coupon</button></div>
            </form>
            {coupons.length === 0 ? <p className="muted">No coupons yet.</p> : (
              <div className="table-wrap"><table>
                <thead><tr><th>Code</th><th>Plan</th><th>Discount</th><th>Validity</th><th className="num">Redeemed</th><th>Status</th><th /></tr></thead>
                <tbody>{coupons.map((coupon) => (
                  <tr key={coupon.id}>
                    <td><strong className="mono">{coupon.code}</strong>{coupon.description && <div className="muted small">{coupon.description}</div>}</td>
                    <td>{coupon.plan_name ?? "All plans"}</td>
                    <td>{coupon.discount_type === "percent" ? `${Number(coupon.discount_value)}%` : formatMoney(coupon.discount_value)}</td>
                    <td className="small">{coupon.starts_at ? formatDate(String(coupon.starts_at).slice(0, 10)) : "Now"} → {coupon.ends_at ? formatDate(String(coupon.ends_at).slice(0, 10)) : "No end"}</td>
                    <td className="num">{coupon.redeemed_count}{coupon.max_redemptions != null ? ` / ${coupon.max_redemptions}` : ""}</td>
                    <td><span className={`badge ${statusTone(coupon.status)}`}>{humanize(coupon.status)}</span></td>
                    <td className="row-actions"><button className="link" onClick={() => void toggleCoupon(coupon)}>{coupon.status === "active" ? "Deactivate" : "Activate"}</button><button className="link" onClick={() => void removeCoupon(coupon)}>Delete</button></td>
                  </tr>
                ))}</tbody>
              </table></div>
            )}
          </section>

          {editing && createPortal((
            <>
              <div className="drawer-overlay" onClick={() => setEditing(null)} />
              <aside className="customer-drawer" role="dialog" aria-modal="true" aria-label={`Edit ${editing.name}`}>
                <div className="drawer-head">
                  <div>
                    <span className="eyebrow">Plan · {editing.code}</span>
                    <h3>Edit {editing.name}</h3>
                    <div className="badge badge-info">Pricing &amp; entitlements</div>
                  </div>
                  <button className="icon-btn" onClick={() => setEditing(null)} aria-label="Close">×</button>
                </div>
                <form className="drawer-body" onSubmit={savePlan}>
                  <label>Name<input value={editForm.name} onChange={(e) => setEditForm({ ...editForm, name: e.target.value })} required /></label>
                  <label>Description<textarea rows={2} value={editForm.description} onChange={(e) => setEditForm({ ...editForm, description: e.target.value })} /></label>
                  <div className="form-grid">
                    <label>Price<input inputMode="decimal" value={editForm.price} onChange={(e) => setEditForm({ ...editForm, price: e.target.value })} required /></label>
                    <label>Billing interval<select value={editForm.billing_interval} onChange={(e) => setEditForm({ ...editForm, billing_interval: e.target.value })}><option value="monthly">Monthly</option><option value="yearly">Yearly</option></select></label>
                    <label>GST rate %<input inputMode="decimal" value={editForm.tax_rate} onChange={(e) => setEditForm({ ...editForm, tax_rate: e.target.value })} /></label>
                    <label>HSN/SAC<input value={editForm.hsn_sac} onChange={(e) => setEditForm({ ...editForm, hsn_sac: e.target.value })} /></label>
                    <label>Reference trial days<input type="number" min={0} max={90} value={editForm.trial_days} onChange={(e) => setEditForm({ ...editForm, trial_days: e.target.value })} /></label>
                    <label>Status<select value={editForm.status} onChange={(e) => setEditForm({ ...editForm, status: e.target.value })}><option value="active">Active</option><option value="inactive">Inactive</option></select></label>
                    <label>Users limit<input inputMode="numeric" value={editForm.users} onChange={(e) => setEditForm({ ...editForm, users: e.target.value })} placeholder="Unlimited" /></label>
                    <label>Locations limit<input inputMode="numeric" value={editForm.locations} onChange={(e) => setEditForm({ ...editForm, locations: e.target.value })} placeholder="Unlimited" /></label>
                  </div>
                  <label>Limit enforcement<select value={editForm.enforcement} onChange={(e) => setEditForm({ ...editForm, enforcement: e.target.value })}>{enforcements.map((mode) => <option key={mode} value={mode}>{humanize(mode)}</option>)}</select></label>
                  <label className="checkbox"><input type="checkbox" checked={editForm.notification_templates} onChange={(e) => setEditForm({ ...editForm, notification_templates: e.target.checked })} /> Allow organizations on this plan to request notification template changes</label>
                  <p className="muted small">Changes apply to new and existing subscriptions on this plan.</p>
                  <div className="form-actions">
                    <button className="btn btn-primary" type="submit">Save plan</button>
                    <button className="btn btn-ghost" type="button" onClick={() => setEditing(null)}>Cancel</button>
                  </div>
                </form>
              </aside>
            </>
          ), document.body)}

          <section className="card">
            <div className="card-head"><div><h3>Create plan</h3><p className="muted">Add a new tier with pricing and seat/location limits.</p></div></div>
            <form className="inline-form" onSubmit={createPlan}>
              <label>Code<input value={planForm.code} onChange={(e) => setPlanForm({ ...planForm, code: e.target.value })} required /></label>
              <label>Name<input value={planForm.name} onChange={(e) => setPlanForm({ ...planForm, name: e.target.value })} required /></label>
              <label>Price<input inputMode="decimal" value={planForm.price} onChange={(e) => setPlanForm({ ...planForm, price: e.target.value })} /></label>
              <label>Interval<select value={planForm.billing_interval} onChange={(e) => setPlanForm({ ...planForm, billing_interval: e.target.value })}><option value="monthly">Monthly</option><option value="yearly">Yearly</option></select></label>
              <label>GST rate %<input inputMode="decimal" value={planForm.tax_rate} onChange={(e) => setPlanForm({ ...planForm, tax_rate: e.target.value })} /></label>
              <label>HSN/SAC<input value={planForm.hsn_sac} onChange={(e) => setPlanForm({ ...planForm, hsn_sac: e.target.value })} /></label>
              <label>Reference trial days<input inputMode="numeric" value={planForm.trial_days} onChange={(e) => setPlanForm({ ...planForm, trial_days: e.target.value })} /></label>
              <label>Users<input inputMode="numeric" value={planForm.users} onChange={(e) => setPlanForm({ ...planForm, users: e.target.value })} placeholder="∞" /></label>
              <label>Locations<input inputMode="numeric" value={planForm.locations} onChange={(e) => setPlanForm({ ...planForm, locations: e.target.value })} placeholder="∞" /></label>
                            <label className="checkbox"><input type="checkbox" checked={planForm.notification_templates} onChange={(e) => setPlanForm({ ...planForm, notification_templates: e.target.checked })} /> Template editing</label>
              <button className="btn btn-primary" type="submit">Create plan</button>
            </form>
          </section>
        </>
      )}
    </div>
  );
}

function GrowthChart({ series }: { series: PlatformMetrics["series"] }) {
  const max = Math.max(...series.map((point) => Math.max(point.new_tenants, point.churned_tenants)), 1);
  return (
    <div className="card chart-card">
      <div className="card-head">
        <div><h3>Tenant growth</h3><p className="muted">New vs churned tenants · last 12 months</p></div>
        <div className="admin-legend"><span><i className="dot new" />New</span><span><i className="dot churn" />Churned</span></div>
      </div>
      <div className="admin-growth-chart">
        {series.map((point) => (
          <div className="admin-month" key={point.month} title={`${monthLabel(point.month)}: ${point.new_tenants} new, ${point.churned_tenants} churned`}>
            <div className="admin-pair">
              <span className="admin-bar new" style={{ height: `${(point.new_tenants / max) * 100}%` }} />
              <span className="admin-bar churn" style={{ height: `${(point.churned_tenants / max) * 100}%` }} />
            </div>
            <span className="admin-month-label">{monthLabel(point.month)}</span>
          </div>
        ))}
      </div>
    </div>
  );
}

function OrdersChart({ series }: { series: PlatformMetrics["series"] }) {
  const max = Math.max(...series.map((point) => point.orders), 1);
  return (
    <div className="card chart-card">
      <div className="card-head"><div><h3>Orders received</h3><p className="muted">Monthly order volume · last 12 months</p></div></div>
      <div className="bar-chart admin-bar-chart">
        {series.map((point) => (
          <div className="bar-col" key={point.month} title={`${monthLabel(point.month)}: ${point.orders} orders · ${formatMoney(point.gmv)}`}>
            <div className="bar-track"><div className="bar-fill" style={{ height: `${Math.max((point.orders / max) * 100, point.orders > 0 ? 4 : 0)}%` }} /></div>
            <span className="bar-label">{monthLabel(point.month)}</span>
          </div>
        ))}
      </div>
    </div>
  );
}

function monthLabel(month: string) {
  const [year, value] = month.split("-").map(Number);
  if (!year || !value) return month;
  return new Date(year, value - 1, 1).toLocaleDateString("en-US", { month: "short" });
}

function Kpi({ label, value, hint }: { label: string; value: string; hint: string }) {
  return (
    <div className="kpi">
      <span className="kpi-label">{label}</span>
      <strong className="kpi-value">{value}</strong>
      <span className="kpi-hint">{hint}</span>
    </div>
  );
}
