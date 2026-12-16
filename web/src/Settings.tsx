import { ChangeEvent, FormEvent, useEffect, useState } from "react";
import { adminApi, api, ApiError, authApi, BusinessProfile, configApi, filesApi, ImportJobDetail, ImportPreview, Invitation, Location, Me, NumberingConfig, PermissionInfo, Plan, ScheduledExport, Subscription, SubscriptionInvoice, TenantMember, TenantRole, TenantShift, scheduledExportApi } from "./api";
import { formatDate, formatMoney, humanize, statusTone } from "./format";
import { BusinessProfileForm } from "./BusinessProfileForm";
import { WorkforceSettings } from "./WorkforceSettings";
import { IntegrationsSettings } from "./IntegrationsSettings";
import { MCPSettings } from "./MCPSettings";
import { StorefrontSettings } from "./StorefrontSettings";
import { AdoptionChecklist } from "./AdoptionChecklist";
import { ComplianceSettings } from "./ComplianceSettings";
import { OpeningBalances } from "./OpeningBalances";
import { InvoiceTemplateSettings } from "./InvoiceTemplateSettings";
import { VerticalTemplateSettings } from "./VerticalTemplateSettings";
import { InboundChannelSettings } from "./InboundChannelSettings";
import { HardwareSettings } from "./HardwareSettings";
import { OrderApprovalSettings } from "./OrderApprovalSettings";
import { DiscountSchemeSettings } from "./DiscountSchemeSettings";
import { UsageMetering } from "./UsageMetering";
import { TenantDomainSettings } from "./TenantDomainSettings";
import { UnitConversionsSettings } from "./UnitConversionsSettings";
import { LanguageSettings } from "./LanguageSettings";
import { TaxRegimeSettings } from "./TaxRegimeSettings";
import { Support } from "./Support";
import { loadRazorpayCheckout } from "./razorpay";
import { NotificationSettings } from "./NotificationSettings";

type SettingsPage = "customers" | "inventory" | "orders" | "production";

export type SettingsSection = "general" | "team" | "workforce" | "operations" | "integrations" | "notifications" | "storefront" | "mcp" | "billing" | "data" | "security" | "compliance" | "support";

type Props = { me: Me; onNavigate?: (page: SettingsPage) => void; initialSection?: SettingsSection; onSectionHandled?: () => void };

const settingsSections: { key: SettingsSection; label: string; hint: string }[] = [
  { key: "general", label: "General", hint: "Profile, locations and workspace" },
  { key: "team", label: "Team & access", hint: "Members, roles and invitations" },
  { key: "workforce", label: "Workforce", hint: "Working hours, holidays and leave" },
  { key: "operations", label: "Operations", hint: "Production defaults and numbering" },
  { key: "integrations", label: "Integrations", hint: "Payments, calendars and notifications" },
  { key: "notifications", label: "Notifications", hint: "Events, recipients, customer alerts and history" },
  { key: "storefront", label: "Storefront", hint: "Public order page and theme" },
  { key: "mcp", label: "MCP", hint: "Expose Sewio to AI agents" },
  { key: "billing", label: "Plan", hint: "Subscription and usage" },
  { key: "data", label: "Data", hint: "Import, export and schedules" },
  { key: "security", label: "Security", hint: "Multi-factor authentication" },
  { key: "compliance", label: "Compliance", hint: "DPA, subprocessors and privacy requests" },
  { key: "support", label: "Support", hint: "Tickets, replies and SLA" },
];

export function Settings({ me, onNavigate, initialSection, onSectionHandled }: Props) {
  const [section, setSection] = useState<SettingsSection>(
    () => (localStorage.getItem("sewio.settings.section") as SettingsSection) || "general"
  );
  const [profile, setProfile] = useState<BusinessProfile | null>(null);
  const [locations, setLocations] = useState<Location[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [locationName, setLocationName] = useState("");
  const [locationType, setLocationType] = useState("workshop");
  const [locationDefault, setLocationDefault] = useState(false);
  const [savingLocation, setSavingLocation] = useState(false);
  const [locationSaved, setLocationSaved] = useState(false);
  const [subscription, setSubscription] = useState<Subscription | null>(null);
  const [subscriptionInvoices, setSubscriptionInvoices] = useState<SubscriptionInvoice[]>([]);
  const [plans, setPlans] = useState<Plan[]>([]);
  const [invitations, setInvitations] = useState<Invitation[]>([]);
  const [inviteEmail, setInviteEmail] = useState("");
  const [inviteRole, setInviteRole] = useState("worker");
  const [inviteURL, setInviteURL] = useState("");
  const [members, setMembers] = useState<TenantMember[]>([]);
  const [roles, setRoles] = useState<TenantRole[]>([]);
  const [permissions, setPermissions] = useState<PermissionInfo[]>([]);
  const [roleForm, setRoleForm] = useState({ code: "", name: "", description: "", permissions: "" });
  const [memberRoles, setMemberRoles] = useState<Record<string, string>>({});
  const [preferences, setPreferences] = useState<Record<string, unknown>>({});
  const [numbering, setNumbering] = useState<NumberingConfig[]>([]);
  const [numberingForm, setNumberingForm] = useState({ document_type: "invoice", prefix: "INV-", suffix: "", padding: "5", reset_policy: "never" });
  const [shifts, setShifts] = useState<TenantShift[]>([]);
  const [shiftForm, setShiftForm] = useState({ name: "", start_time: "09:00", end_time: "18:00" });
  const [checkoutPlan, setCheckoutPlan] = useState("");
  const [couponCode, setCouponCode] = useState("");
  const [checkoutSaving, setCheckoutSaving] = useState(false);
  const [importJob, setImportJob] = useState<ImportJobDetail | null>(null);
  const [importPreview, setImportPreview] = useState<ImportPreview | null>(null);
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importMapping, setImportMapping] = useState<Record<string, string>>({});
  const [importType, setImportType] = useState("customers");
  const [scheduledExports, setScheduledExports] = useState<ScheduledExport[]>([]);
  const [scheduleForm, setScheduleForm] = useState({ dataset: "customers", format: "csv", frequency: "weekly", email: "" });
  const [importing, setImporting] = useState(false);
  const [exporting, setExporting] = useState("");
  const [exportFormat, setExportFormat] = useState("csv");
  const [mfaSetup, setMfaSetup] = useState<{ secret: string; otpauth_url: string } | null>(null);
  const [mfaCode, setMfaCode] = useState("");
  const [mfaPassword, setMfaPassword] = useState("");

  const canManage =
    me.permissions.includes("settings.manage") || me.permissions.includes("onboarding.manage");

  const locationLimit = subscription?.entitlements.find((e) => e.feature_key === "locations")?.limit_value;
  const locationLimitReached = locationLimit != null && locations.length >= locationLimit;

  useEffect(() => {
    void load();
  }, []);

  useEffect(() => {
    localStorage.setItem("sewio.settings.section", section);
  }, [section]);

  useEffect(() => {
    if (!initialSection) return;
    setSection(initialSection);
    onSectionHandled?.();
  }, [initialSection]);

  const canSupport = me.permissions.includes("support.view");
  const canNotifications = me.permissions.includes("settings.notifications");
  const featureEnabled = (key: string) => me.features?.[key] !== false;
  const visibleSections = settingsSections.filter((item) => {
    if (item.key === "support") return canSupport;
    if (item.key === "notifications") return canNotifications;
    if (item.key === "workforce") return featureEnabled("module.workforce");
    if (item.key === "storefront") return featureEnabled("module.storefront");
    if (item.key === "integrations") return featureEnabled("module.integrations");
    if (item.key === "mcp") return featureEnabled("module.api");
    if (item.key === "compliance") return featureEnabled("module.compliance");
    return true;
  });

  useEffect(() => {
    if (!visibleSections.some((item) => item.key === section)) setSection("general");
  }, [section, canSupport, canNotifications, visibleSections.map((item) => item.key).join(",")]);

  async function load() {
    try {
      const workforceEnabled = featureEnabled("module.workforce");
      const [business, locs, subRes, planRes, invoiceRes, inviteRes, scheduleRes, memberRes, roleRes, permissionRes, prefRes, numberingRes, shiftRes] = await Promise.all([
        api.businessProfile(), api.locations(),
        adminApi.subscription().catch(() => null),
        adminApi.plans().catch(() => null),
        adminApi.subscriptionInvoices().catch(() => null),
        canManage ? adminApi.invitations().catch(() => null) : Promise.resolve(null),
        scheduledExportApi.list().catch(() => null),
        adminApi.members().catch(() => null),
        adminApi.roles().catch(() => null),
        adminApi.permissions().catch(() => null),
        configApi.preferences().catch(() => null),
        configApi.numbering().catch(() => null),
        workforceEnabled ? configApi.shifts().catch(() => null) : Promise.resolve(null),
      ]);
      setProfile(business.data);
      setLocations(locs.data);
      setSubscription(subRes?.data ?? null);
      setPlans(planRes?.data ?? []);
      setSubscriptionInvoices(invoiceRes?.data ?? []);
      const activePlanID = planRes?.data?.find((plan) => plan.code === subRes?.data?.plan.code)?.id;
      setCheckoutPlan((current) => activePlanID || current || planRes?.data?.[0]?.id || "");
      setInvitations(inviteRes?.data ?? []);
      setScheduledExports(scheduleRes?.data ?? []);
      setMembers(memberRes?.data ?? []);
      setRoles(roleRes?.data ?? []);
      setPermissions(permissionRes?.data ?? []);
      setPreferences(prefRes?.data ?? {});
      setNumbering(numberingRes?.data ?? []);
      setShifts(shiftRes?.data ?? []);
      setMemberRoles((prev) => {
        const next = { ...prev };
        for (const member of memberRes?.data ?? []) {
          if (!next[member.membership_id] && member.roles.length > 0) next[member.membership_id] = member.roles[0].id;
        }
        return next;
      });
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load settings.");
    }
  }

  async function addLocation(event: FormEvent) {
    event.preventDefault();
    setSavingLocation(true);
    setError(null);
    setLocationSaved(false);
    try {
      await api.createLocation({
        name: locationName,
        location_type: locationType,
        is_default: locationDefault,
      });
      setLocationName("");
      setLocationDefault(false);
      setLocationSaved(true);
      const locs = await api.locations();
      setLocations(locs.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the location.");
    } finally {
      setSavingLocation(false);
    }
  }

  async function checkoutSubscription(event: FormEvent) {
    event.preventDefault();
    if (!checkoutPlan) return;
    await startCheckout(checkoutPlan);
  }

  async function startCheckout(planId: string) {
    setCheckoutPlan(planId);
    setCheckoutSaving(true); setError(null); setNotice(null);
    try {
      const order = await adminApi.createRazorpayPlanOrder(planId, couponCode.trim());
      if (order.data.activated) {
        const fresh = await adminApi.subscription();
        setSubscription(fresh.data);
        setNotice("Plan activated.");
        setCouponCode("");
        setCheckoutSaving(false);
        return;
      }
      if (!order.data.order_id || !order.data.key_id) {
        throw new Error("Razorpay checkout is not configured for this workspace.");
      }
      await loadRazorpayCheckout();
      if (!window.Razorpay) throw new Error("Razorpay Checkout could not be loaded.");
      const checkoutId = order.data.checkout_id;
      const checkout = new window.Razorpay({
        key: order.data.key_id,
        order_id: order.data.order_id,
        amount: order.data.amount,
        currency: order.data.currency,
        name: order.data.name ?? "Sewio",
        description: order.data.description ?? "Sewio subscription",
        handler: async (response) => {
          try {
            await adminApi.verifyRazorpayPlanPayment({
              checkout_id: checkoutId,
              razorpay_order_id: response.razorpay_order_id,
              razorpay_payment_id: response.razorpay_payment_id,
              razorpay_signature: response.razorpay_signature,
            });
            const fresh = await adminApi.subscription();
            setSubscription(fresh.data);
            setNotice("Payment received. Your plan is now active.");
            setCouponCode("");
          } catch (err) {
            setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Payment verification failed.");
          } finally {
            setCheckoutSaving(false);
          }
        },
        modal: {
          ondismiss: () => {
            setCheckoutSaving(false);
            setNotice("Checkout cancelled. Your plan was not changed.");
          },
        },
        "payment.failed": (resp) => {
          setError(resp.error?.description ?? "Payment failed. Please try again.");
          setCheckoutSaving(false);
        },
      });
      checkout.open();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not start checkout.");
      setCheckoutSaving(false);
    }
  }

  async function cancelSubscription() {
    if (!window.confirm("Schedule cancellation at the end of the current billing period?")) return;
    setError(null);
    try {
      await adminApi.cancelSubscription();
      const fresh = await adminApi.subscription();
      setSubscription(fresh.data);
      setNotice("Cancellation scheduled at period end.");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not schedule cancellation.");
    }
  }

  async function resumeSubscription() {
    setError(null);
    try {
      await adminApi.resumeSubscription();
      const fresh = await adminApi.subscription();
      setSubscription(fresh.data);
      setNotice("Subscription renewal resumed.");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not resume the subscription.");
    }
  }

  async function emailSubscriptionInvoice(invoice: SubscriptionInvoice) {
    const email = window.prompt(`Email ${invoice.invoice_number} to:`, invoice.emailed_to ?? "");
    if (email === null) return;
    setError(null);
    try {
      const result = await adminApi.emailSubscriptionInvoice(invoice.id, email.trim());
      setNotice(`Invoice queued to ${result.data.to}.`);
      const fresh = await adminApi.subscriptionInvoices();
      setSubscriptionInvoices(fresh.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not queue the invoice email.");
    }
  }

  async function retrySubscriptionInvoice(invoiceID: string) {
    setError(null); setNotice(null);
    try {
      const result = await adminApi.retrySubscriptionInvoice(invoiceID);
      if (result.data.status === "requires_action" && result.data.checkout_url) {
        window.location.assign(result.data.checkout_url);
        return;
      }
      setNotice(result.data.failure_reason ?? `Automatic charge status: ${humanize(result.data.status)}.`);
      const fresh = await adminApi.subscriptionInvoices();
      setSubscriptionInvoices(fresh.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not retry the charge.");
    }
  }

  async function invite(event: FormEvent) {
    event.preventDefault(); setError(null);
    try {
      const result = await adminApi.invite(inviteEmail, inviteRole);
      setInviteURL(result.data.invite_url); setInviteEmail(""); setNotice("Invitation created.");
      const list = await adminApi.invitations(); setInvitations(list.data);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create invitation."); }
  }

  async function revokeInvitation(inv: Invitation) {
    setError(null);
    try { await adminApi.revokeInvitation(inv.id); const list = await adminApi.invitations(); setInvitations(list.data); setNotice("Invitation revoked."); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not revoke invitation."); }
  }

  async function startMFASetup() {
    setError(null);
    try { setMfaSetup((await authApi.mfaSetup()).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not start MFA setup."); }
  }

  async function enableMFA() {
    setError(null);
    try { await authApi.mfaEnable(mfaCode); setNotice("MFA enabled. Sign in will now require an authenticator code."); setMfaSetup(null); setMfaCode(""); window.location.reload(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not enable MFA."); }
  }

  async function disableMFA() {
    setError(null);
    try { await authApi.mfaDisable(mfaPassword); setNotice("MFA disabled."); setMfaPassword(""); window.location.reload(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not disable MFA."); }
  }

  async function createScheduledExport(event: FormEvent) {
    event.preventDefault(); setError(null);
    try {
      await scheduledExportApi.create(scheduleForm.dataset, scheduleForm.format, scheduleForm.frequency, scheduleForm.email);
      const list = await scheduledExportApi.list(); setScheduledExports(list.data); setNotice("Scheduled export created.");
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not schedule export."); }
  }

  async function deleteScheduledExport(item: ScheduledExport) {
    setError(null);
    try { await scheduledExportApi.remove(item.id); const list = await scheduledExportApi.list(); setScheduledExports(list.data); setNotice("Scheduled export deleted."); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete schedule."); }
  }

  async function savePreferences(event: FormEvent) {
    event.preventDefault(); setError(null);
    try {
      await configApi.savePreferences(preferences);
      setNotice("Workspace preferences saved.");
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save preferences."); }
  }

  async function saveNumbering(event: FormEvent) {
    event.preventDefault(); setError(null);
    try {
      await configApi.saveNumbering(numberingForm.document_type, {
        prefix: numberingForm.prefix, suffix: numberingForm.suffix,
        padding: Number(numberingForm.padding) || 5, reset_policy: numberingForm.reset_policy,
      });
      setNumbering((await configApi.numbering()).data);
      setNotice(`Numbering saved for ${numberingForm.document_type}.`);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save numbering."); }
  }

  async function createShift(event: FormEvent) {
    event.preventDefault(); setError(null);
    try {
      await configApi.createShift({ ...shiftForm });
      setShifts((await configApi.shifts()).data);
      setShiftForm({ name: "", start_time: "09:00", end_time: "18:00" });
      setNotice("Shift added.");
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add shift."); }
  }

  async function removeShift(shift: TenantShift) {
    if (!window.confirm(`Delete shift ${shift.name}?`)) return;
    setError(null);
    try {
      await configApi.deleteShift(shift.id);
      setShifts((await configApi.shifts()).data);
      setNotice("Shift deleted.");
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not delete shift."); }
  }

  async function saveMemberRole(member: TenantMember) {
    const roleID = memberRoles[member.membership_id];
    if (!roleID) return;
    setError(null);
    try {
      await adminApi.setMemberRoles(member.membership_id, [roleID]);
      setNotice(`Roles updated for ${member.display_name}.`);
      setMembers((await adminApi.members()).data);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update roles."); }
  }

  async function toggleMember(member: TenantMember) {
    setError(null);
    try {
      if (member.status === "active") await adminApi.suspendMember(member.membership_id);
      else await adminApi.activateMember(member.membership_id);
      setMembers((await adminApi.members()).data);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update membership."); }
  }

  async function removeMember(member: TenantMember) {
    setError(null);
    try {
      await adminApi.removeMember(member.membership_id);
      setNotice(`${member.display_name} removed.`);
      setMembers((await adminApi.members()).data);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not remove member."); }
  }

  async function createRole(event: FormEvent) {
    event.preventDefault(); setError(null);
    try {
      await adminApi.createRole({
        code: roleForm.code, name: roleForm.name, description: roleForm.description,
        permissions: roleForm.permissions.split(",").map((value) => value.trim()).filter(Boolean),
      });
      setNotice("Role created."); setRoleForm({ code: "", name: "", description: "", permissions: "" });
      setRoles((await adminApi.roles()).data);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create role."); }
  }

  async function deleteRole(role: TenantRole) {
    setError(null);
    try { await adminApi.deleteRole(role.id); setRoles((await adminApi.roles()).data); setNotice("Role deleted."); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not delete role."); }
  }

  async function uploadImport(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    if (!file) return;
    setImporting(true); setError(null); setImportJob(null); setImportPreview(null);
    try {
      const preview = (await filesApi.previewImport(importType, file)).data;
      setImportFile(file); setImportPreview(preview); setImportMapping(preview.suggested_mapping);
      setNotice(`Detected ${preview.headers.length} column(s). Review the mapping, then validate ${preview.total_rows} row(s).`);
    }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not read the import file."); }
    finally { setImporting(false); event.target.value = ""; }
  }

  async function validateImport() {
    if (!importFile) return;
    setImporting(true); setError(null);
    try {
      setImportJob((await filesApi.uploadImport(importType, importFile, importMapping)).data);
      setNotice("File validated with the selected mapping. Review errors and confirm the import.");
    }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not validate the CSV."); }
    finally { setImporting(false); }
  }

  async function rollbackImport() {
    if (!importJob || !window.confirm(`Roll back ${importJob.job.imported_rows} imported record(s)? This removes the records created by this import.`)) return;
    setImporting(true); setError(null);
    try { setImportJob((await filesApi.rollbackImport(importJob.job.id)).data); setNotice("Import rolled back."); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not roll back the import."); }
    finally { setImporting(false); }
  }

  async function confirmImport() {
    if (!importJob) return;
    setImporting(true); setError(null);
    try { setImportJob((await filesApi.confirmImport(importJob.job.id)).data); setNotice("Import completed."); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not confirm import."); }
    finally { setImporting(false); }
  }

  async function exportData(dataset: string) {
    setExporting(dataset); setError(null);
    try {
      const result = await filesApi.createExport(dataset, exportFormat);
      window.location.assign(result.data.download_url);
      setNotice(`${result.data.row_count} row(s) exported.`);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not create export."); }
    finally { setExporting(""); }
  }

  return (
    <div className="page-stack">
      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      <div className="settings-tabs" role="tablist" aria-label="Settings sections">
        {visibleSections.map((item) => (
          <button
            key={item.key}
            role="tab"
            aria-selected={section === item.key}
            className={`settings-tab${section === item.key ? " active" : ""}`}
            onClick={() => setSection(item.key)}
            title={item.hint}
          >
            {item.label}
          </button>
        ))}
      </div>

      {section === "general" && <>
      <AdoptionChecklist me={me} onOpenSection={setSection} onNavigate={onNavigate} />
      <LanguageSettings me={me} />
      <TaxRegimeSettings me={me} />
      <section className="card">
        <div className="card-head">
          <div>
            <h3>Business profile</h3>
            <p className="muted">Legal identity, tax registration and document header details.</p>
          </div>
        </div>
        {canManage ? (
          <BusinessProfileForm initial={profile} onSaved={setProfile} />
        ) : (
          <dl className="detail-grid">
            <dt>Business name</dt><dd>{profile?.business_name ?? "—"}</dd>
            <dt>Legal name</dt><dd>{profile?.legal_name ?? "—"}</dd>
            <dt>Business type</dt><dd>{profile?.business_type ?? "—"}</dd>
            <dt>GSTIN</dt><dd>{profile?.gstin ?? "—"}</dd>
            <dt>Contact</dt><dd>{profile?.phone ?? profile?.email ?? "—"}</dd>
          </dl>
        )}
      </section>

      <section className="card">
        <div className="card-head">
          <div>
            <h3>Locations and workshops</h3>
            <p className="muted">Warehouses, workshops and offices used by inventory and production.</p>
          </div>
        </div>

        <div className="location-summary">
          <span className="muted small">
            {locations.length}
            {locationLimit != null ? ` of ${locationLimit}` : ""} location{locations.length === 1 ? "" : "s"} configured
            {subscription ? ` · ${subscription.plan.name} plan` : ""}
          </span>
          {locationLimitReached && <span className="badge badge-warning">Plan limit reached</span>}
        </div>

        {locations.length === 0 ? (
          <p className="muted">No locations yet. Add your main workshop to complete setup.</p>
        ) : (
          <ul className="location-list">
            {locations.map((location) => (
              <li key={location.id}>
                <div>
                  <strong>{location.name}</strong>
                  <span className="muted small">{location.code} · {location.location_type}</span>
                </div>
                {location.is_default && <span className="badge badge-info">Default</span>}
              </li>
            ))}
          </ul>
        )}

        {canManage && locationLimitReached ? (
          <div className="alert alert-warning">
            <strong>{subscription?.plan.name} plan limit reached.</strong> This plan includes{" "}
            {locationLimit} location{locationLimit === 1 ? "" : "s"}. Upgrade your plan to add more workshops, warehouses or offices.
            <div className="form-actions">
              <button className="btn btn-primary btn-sm" onClick={() => setSection("billing")}>View plans</button>
            </div>
          </div>
        ) : canManage && (
          <form className="inline-form" onSubmit={addLocation}>
            <label>
              Location name
              <input
                value={locationName}
                onChange={(e) => setLocationName(e.target.value)}
                placeholder="Main Workshop"
                required
              />
            </label>
            <label>
              Type
              <select value={locationType} onChange={(e) => setLocationType(e.target.value)}>
                <option value="workshop">Workshop</option>
                <option value="warehouse">Warehouse</option>
                <option value="office">Office</option>
                <option value="store">Store</option>
              </select>
            </label>
            <label className="checkbox">
              <input
                type="checkbox"
                checked={locationDefault}
                onChange={(e) => setLocationDefault(e.target.checked)}
              />
              Default location
            </label>
            <button className="btn btn-primary" type="submit" disabled={savingLocation}>
              {savingLocation ? "Adding…" : "Add location"}
            </button>
          </form>
        )}
        {locationSaved && <div className="alert alert-success">Location added.</div>}
      </section>
      </>}

      {section === "billing" && (<>
      <section className="card">
        <div className="card-head"><div><h3>Subscription</h3><p className="muted">Plan, trial and usage limits.</p></div></div>
        {!subscription ? <p className="muted">Subscription information is not available.</p> : (
          <div className="detail-grid">
            <dt>Plan</dt><dd><strong>{subscription.plan.name}</strong></dd>
            <dt>Status</dt><dd><span className="badge badge-info">{subscription.status}</span></dd>
            <dt>Price</dt><dd>{formatMoney(subscription.plan.price)} / {subscription.plan.code === "enterprise" ? "month" : "month"}</dd>
            <dt>Users</dt><dd>{subscription.usage.users}{limitLabel(subscription.entitlements.find((e) => e.feature_key === "users")?.limit_value)}</dd>
            <dt>Locations</dt><dd>{subscription.usage.locations}{limitLabel(subscription.entitlements.find((e) => e.feature_key === "locations")?.limit_value)}</dd>
            <dt>Trial ends</dt><dd>{subscription.trial_end ? formatDate(subscription.trial_end.slice(0, 10)) : "—"}</dd>
            <dt>Renewal</dt><dd>{subscription.cancel_at_period_end ? "Cancels at period end" : subscription.period_end ? formatDate(subscription.period_end.slice(0, 10)) : "—"}</dd>
          </div>
        )}
        {subscription && ["past_due", "expired", "suspended"].includes(subscription.status) && (
          <div className="alert alert-warning" role="status">
            {subscription.status === "past_due"
              ? "Your subscription is past due. Pay the renewal invoice to avoid suspension."
              : "This workspace subscription is not active. Choose a plan and complete checkout."}
          </div>
        )}
        {canManage && subscription && (
          <div className="form-actions">
            {subscription.cancel_at_period_end
              ? <button type="button" className="btn btn-ghost btn-sm" onClick={() => void resumeSubscription()}>Resume renewal</button>
              : <button type="button" className="btn btn-ghost btn-sm" onClick={() => void cancelSubscription()}>Cancel at period end</button>}
          </div>
        )}
        {canManage && (
          <form className="plan-checkout" onSubmit={checkoutSubscription}>
            <div className="card-head plan-checkout-head">
              <div><h4>Buy or change plan</h4><p className="muted">Select a plan and pay securely with Razorpay. Your plan activates as soon as payment is verified.</p></div>
            </div>
            {plans.length === 0 ? (
              <p className="muted small">Plans are unavailable right now. Refresh the page to try again.</p>
            ) : (
              <>
                <div className="plan-checkout-grid">
                  {plans.map((plan) => {
                    const current = subscription?.plan.code === plan.code;
                    return (
                      <div
                        key={plan.id}
                        className={`plan-choice${current ? " current" : ""}${checkoutPlan === plan.id ? " selected" : ""}`}
                        onClick={() => setCheckoutPlan(plan.id)}
                      >
                        <span>{plan.name}{current ? " · current" : ""}</span>
                        <strong>{formatMoney(plan.price, plan.currency ?? "INR")}</strong>
                        <small>{plan.billing_interval}{plan.description ? ` · ${plan.description}` : ""}</small>
                        <button
                          type="button"
                          className="btn btn-primary btn-sm plan-buy"
                          disabled={checkoutSaving}
                          onClick={(event) => { event.stopPropagation(); void startCheckout(plan.id); }}
                        >
                          {current && subscription?.status !== "trial" ? "Renew" : "Buy plan"}
                        </button>
                      </div>
                    );
                  })}
                </div>
                <div className="inline-form">
                  <label>Coupon code<input value={couponCode} onChange={(e) => setCouponCode(e.target.value.toUpperCase())} placeholder="Optional" /></label>
                  <button className="btn btn-ghost" type="submit" disabled={checkoutSaving || !checkoutPlan}>
                    {checkoutSaving ? "Opening checkout…" : "Continue to checkout"}
                  </button>
                </div>
              </>
            )}
            <p className="muted small">Payment is handled securely by Razorpay (Standard Checkout). Plans activate automatically once the payment signature is verified; zero-value checkouts activate immediately.</p>
          </form>
        )}

        <div className="subsection">
          <div className="card-head"><div><h4>Subscription invoices</h4><p className="muted">Sewio subscription charges for this workspace.</p></div><span className="muted small">{subscriptionInvoices.length}</span></div>
          {subscriptionInvoices.length === 0 ? (
            <p className="muted small">No subscription invoices yet.</p>
          ) : (
            <div className="table-wrap"><table>
              <thead><tr><th>Invoice</th><th>Date</th><th>Description</th><th className="num">Total</th><th>Status</th><th>Automatic charge</th><th>Document</th></tr></thead>
              <tbody>{subscriptionInvoices.map((invoice) => (
                <tr key={invoice.id}>
                  <td className="mono">{invoice.invoice_number}</td>
                  <td>{formatDate(invoice.invoice_date)}</td>
                  <td>{invoice.description}</td>
                  <td className="num">{formatMoney(invoice.total, invoice.currency)}</td>
                  <td><span className={`badge ${statusTone(invoice.status)}`}>{invoice.status}</span></td>
                  <td>
                    {invoice.status === "issued" ? (
                      <div className="row-actions">
                        <button className="link small" onClick={() => void retrySubscriptionInvoice(invoice.id)}>Retry now</button>
                        <span className="muted small">
                          {invoice.retry_count > 0 ? `${invoice.retry_count} attempt${invoice.retry_count === 1 ? "" : "s"}` : "Not attempted"}
                          {invoice.next_retry_at ? ` · next ${formatDate(invoice.next_retry_at.slice(0, 10))}` : ""}
                        </span>
                      </div>
                    ) : invoice.paid_at ? <span className="muted small">Paid {formatDate(invoice.paid_at.slice(0, 10))}</span> : "—"}
                  </td>
                  <td><div className="row-actions">
                    <a className="link small" href={adminApi.subscriptionInvoicePDFURL(invoice.id)} target="_blank" rel="noreferrer">PDF</a>
                    {canManage && <button className="link small" onClick={() => void emailSubscriptionInvoice(invoice)}>Email</button>}
                  </div></td>
                </tr>
              ))}</tbody>
            </table></div>
          )}
        </div>
      </section>
      <UsageMetering me={me} />
      </>
      )}

      {section === "operations" && (
      <section className="card">
        <div className="card-head"><div><h3>Production & numbering</h3><p className="muted">Workspace defaults for production entries, invoice text and document number formats.</p></div></div>
        {canManage && (
          <form className="stack" onSubmit={savePreferences}>
            <div className="form-grid">
              <label className="checkbox span-2"><input type="checkbox" checked={Boolean(preferences["production.entry_requires_worker"])} onChange={(e) => setPreferences({ ...preferences, "production.entry_requires_worker": e.target.checked })} /> Require a worker on every production entry</label>
              <label className="span-2">Invoice terms<textarea rows={2} value={String(preferences["billing.invoice_terms"] ?? "")} onChange={(e) => setPreferences({ ...preferences, "billing.invoice_terms": e.target.value })} /></label>
              <label>Invoice footer<input value={String(preferences["billing.invoice_footer"] ?? "")} onChange={(e) => setPreferences({ ...preferences, "billing.invoice_footer": e.target.value })} /></label>
              <label>Notification digest<select value={String(preferences["notifications.digest"] ?? "never")} onChange={(e) => setPreferences({ ...preferences, "notifications.digest": e.target.value })}><option value="daily">Daily</option><option value="weekly">Weekly</option><option value="never">Never</option></select></label>
              <label>Supplier GST state code<input value={String(preferences["gst.state_code"] ?? "")} onChange={(e) => setPreferences({ ...preferences, "gst.state_code": e.target.value })} placeholder="33" maxLength={2} /><span className="muted small">Two-digit GST state code; drives CGST/SGST vs IGST on invoices.</span></label>
              <label>E-invoice provider<input value={String(preferences["gst.einvoice_provider"] ?? "")} onChange={(e) => setPreferences({ ...preferences, "gst.einvoice_provider": e.target.value })} placeholder="cleartax / custom / none" /></label>
              <label>E-invoice client ID<input value={String(preferences["gst.einvoice_client_id"] ?? "")} onChange={(e) => setPreferences({ ...preferences, "gst.einvoice_client_id": e.target.value })} /></label>
              <label>E-invoice client secret<input type="password" value={String(preferences["gst.einvoice_client_secret"] ?? "")} onChange={(e) => setPreferences({ ...preferences, "gst.einvoice_client_secret": e.target.value })} /></label>
              <label>E-way bill provider<input value={String(preferences["gst.eway_provider"] ?? "")} onChange={(e) => setPreferences({ ...preferences, "gst.eway_provider": e.target.value })} placeholder="cleartax / custom / none" /></label>
              <label>E-way bill API key<input type="password" value={String(preferences["gst.eway_api_key"] ?? "")} onChange={(e) => setPreferences({ ...preferences, "gst.eway_api_key": e.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit">Save preferences</button></div>
          </form>
        )}
        <InvoiceTemplateSettings me={me} />
        <VerticalTemplateSettings me={me} />
        <InboundChannelSettings me={me} />
        <HardwareSettings me={me} />
        <OrderApprovalSettings me={me} />
        <DiscountSchemeSettings me={me} />
        <UnitConversionsSettings me={me} />
        <div className="subsection">
          <div className="card-head">
            <div>
              <h4>Shift timings</h4>
              <p className="muted">{shifts.length} shift{shifts.length === 1 ? "" : "s"} configured. These are offered when recording production.</p>
            </div>
          </div>
          {shifts.length === 0 ? (
            <p className="muted">No shifts yet. Add the first shift below.</p>
          ) : (
            <ul className="compact-list">
              {shifts.map((shift) => (
                <li key={shift.id}>
                  <div>
                    <strong>{shift.name}</strong>
                    <span className="muted small"> · {shift.start_time}–{shift.end_time} · sequence {shift.sequence}</span>
                  </div>
                  {canManage && <button className="link" onClick={() => void removeShift(shift)}>Delete</button>}
                </li>
              ))}
            </ul>
          )}
          {canManage && (
            <form className="inline-form" onSubmit={createShift}>
              <label>Shift name<input value={shiftForm.name} onChange={(e) => setShiftForm({ ...shiftForm, name: e.target.value })} placeholder="Shift A" required /></label>
              <label>Start<input type="time" value={shiftForm.start_time} onChange={(e) => setShiftForm({ ...shiftForm, start_time: e.target.value })} required /></label>
              <label>End<input type="time" value={shiftForm.end_time} onChange={(e) => setShiftForm({ ...shiftForm, end_time: e.target.value })} required /></label>
              <button className="btn btn-primary" type="submit">Add shift</button>
            </form>
          )}
        </div>
        <h4>Document numbering</h4>
        {numbering.length > 0 && <div className="table-wrap"><table><thead><tr><th>Document</th><th>Prefix</th><th>Suffix</th><th className="num">Padding</th><th>Reset</th><th className="num">Next</th></tr></thead>
          <tbody>{numbering.map((row) => <tr key={row.document_type}><td><strong>{humanize(row.document_type)}</strong></td><td className="mono">{row.prefix || "—"}</td><td className="mono">{row.suffix || "—"}</td><td className="num">{row.padding}</td><td>{row.reset_policy}</td><td className="num">{row.next_number}</td></tr>)}</tbody>
        </table></div>}
        {canManage && (
          <form className="inline-form" onSubmit={saveNumbering}>
            <label>Document type<input value={numberingForm.document_type} onChange={(e) => setNumberingForm({ ...numberingForm, document_type: e.target.value })} required /></label>
            <label>Prefix<input value={numberingForm.prefix} onChange={(e) => setNumberingForm({ ...numberingForm, prefix: e.target.value })} /></label>
            <label>Suffix<input value={numberingForm.suffix} onChange={(e) => setNumberingForm({ ...numberingForm, suffix: e.target.value })} /></label>
            <label>Padding<input value={numberingForm.padding} onChange={(e) => setNumberingForm({ ...numberingForm, padding: e.target.value })} /></label>
            <label>Reset<select value={numberingForm.reset_policy} onChange={(e) => setNumberingForm({ ...numberingForm, reset_policy: e.target.value })}><option value="never">Never</option><option value="yearly">Yearly</option><option value="monthly">Monthly</option></select></label>
            <button className="btn btn-primary" type="submit">Save numbering</button>
          </form>
        )}
      </section>
      )}

      {section === "workforce" && featureEnabled("module.workforce") && <WorkforceSettings me={me} />}

      {section === "integrations" && <IntegrationsSettings me={me} />}

      {section === "notifications" && <NotificationSettings me={me} />}
      {section === "storefront" && <><StorefrontSettings me={me} /><TenantDomainSettings me={me} /></>}
      {section === "mcp" && <MCPSettings me={me} />}

      {section === "team" && <>
      <section className="card">
        <div className="card-head"><div><h3>Members & roles</h3><p className="muted">Assign roles, suspend access, and manage the workspace RBAC catalogue.</p></div></div>
        {canManage && (
          <form className="inline-form" onSubmit={createRole}>
            <label>Code<input value={roleForm.code} onChange={(e) => setRoleForm({ ...roleForm, code: e.target.value })} placeholder="auditor" required /></label>
            <label>Name<input value={roleForm.name} onChange={(e) => setRoleForm({ ...roleForm, name: e.target.value })} required /></label>
            <label className="grow">Permissions (comma-separated)<input value={roleForm.permissions} onChange={(e) => setRoleForm({ ...roleForm, permissions: e.target.value })} list="permission-codes" placeholder="reports.view, inventory.view" required /></label>
            <datalist id="permission-codes">{permissions.map((perm) => <option key={perm.code} value={perm.code} />)}</datalist>
            <button className="btn btn-primary" type="submit">Create role</button>
          </form>
        )}
        <div className="table-wrap"><table><thead><tr><th>Member</th><th>Status</th><th>Role</th><th /></tr></thead>
          <tbody>{members.map((member) => <tr key={member.membership_id}>
            <td><strong>{member.display_name}</strong><div className="muted small">{member.email}</div></td>
            <td><span className={`badge ${statusTone(member.status)}`}>{humanize(member.status)}</span></td>
            <td>{canManage ? <select value={memberRoles[member.membership_id] ?? ""} onChange={(e) => setMemberRoles({ ...memberRoles, [member.membership_id]: e.target.value })}>
              {roles.map((role) => <option key={role.id} value={role.id}>{role.name}</option>)}
            </select> : member.roles.map((role) => role.name).join(", ")}</td>
            <td className="row-actions">
              {canManage && <button className="link" onClick={() => void saveMemberRole(member)}>Save role</button>}
              {canManage && <button className="link" onClick={() => void toggleMember(member)}>{member.status === "active" ? "Suspend" : "Activate"}</button>}
              {canManage && <button className="link" onClick={() => void removeMember(member)}>Remove</button>}
            </td>
          </tr>)}</tbody>
        </table></div>
        <h4>Roles</h4>
        <div className="table-wrap"><table><thead><tr><th>Role</th><th>Permissions</th><th className="num">Members</th><th /></tr></thead>
          <tbody>{roles.map((role) => <tr key={role.id}><td><strong>{role.name}</strong><div className="muted small">{role.code}{role.is_system ? " · system" : ""}</div></td><td className="small">{role.permissions.join(", ")}</td><td className="num">{role.member_count}</td>
            <td className="row-actions">{canManage && !role.is_system && <button className="link" onClick={() => void deleteRole(role)}>Delete</button>}</td></tr>)}</tbody>
        </table></div>
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Team invitations</h3><p className="muted">Invitations expire after seven days. Email delivery is not configured yet, so the invite link is shown here.</p></div></div>
        {canManage && (
          <form className="inline-form" onSubmit={invite}>
            <label className="grow">Email<input type="email" value={inviteEmail} onChange={(e) => setInviteEmail(e.target.value)} required /></label>
            <label>Role<select value={inviteRole} onChange={(e) => setInviteRole(e.target.value)}>
              <option value="manager">Manager</option><option value="sales">Sales</option><option value="accountant">Accountant</option>
              <option value="storekeeper">Storekeeper</option><option value="production">Production</option><option value="quality">Quality</option>
              <option value="dispatch">Dispatch</option><option value="worker">Worker</option>
            </select></label>
            <button className="btn btn-primary" type="submit">Invite</button>
          </form>
        )}
        {inviteURL && <div className="alert alert-success"><strong>Invite link:</strong> <span className="mono small">{inviteURL}</span></div>}
        {invitations.length === 0 ? <p className="muted">No invitations sent.</p> : (
          <div className="table-wrap"><table><thead><tr><th>Email</th><th>Status</th><th>Expires</th><th>Created</th><th /></tr></thead>
            <tbody>{invitations.map((inv) => <tr key={inv.id}><td>{inv.email}</td><td><span className={`badge ${statusTone(inv.status)}`}>{humanize(inv.status)}</span></td><td>{formatDate(inv.expires_at.slice(0,10))}</td><td>{formatDate(inv.created_at.slice(0,10))}</td><td className="row-actions">{canManage && inv.status === "pending" && <button className="btn btn-ghost btn-sm" onClick={() => void revokeInvitation(inv)}>Revoke</button>}</td></tr>)}</tbody>
          </table></div>
        )}
      </section>
      </>}

      {section === "data" && <>
      <section className="card">
        <div className="card-head"><div><h3>Scheduled exports</h3><p className="muted">Generate CSV or Excel exports automatically and notify the creator when ready.</p></div></div>
        {canManage && (
          <form className="inline-form" onSubmit={createScheduledExport}>
            <label>Dataset<select value={scheduleForm.dataset} onChange={(e) => setScheduleForm({ ...scheduleForm, dataset: e.target.value })}>
              <option value="customers">Customers</option><option value="orders">Orders</option>
              <option value="invoices">Invoices</option><option value="stock_ledger">Stock ledger</option>
            </select></label>
            <label>Format<select value={scheduleForm.format} onChange={(e) => setScheduleForm({ ...scheduleForm, format: e.target.value })}><option value="csv">CSV</option><option value="xlsx">Excel</option></select></label>
            <label>Frequency<select value={scheduleForm.frequency} onChange={(e) => setScheduleForm({ ...scheduleForm, frequency: e.target.value })}><option value="daily">Daily</option><option value="weekly">Weekly</option><option value="monthly">Monthly</option></select></label>
            <label>Email to<input type="email" value={scheduleForm.email} onChange={(e) => setScheduleForm({ ...scheduleForm, email: e.target.value })} placeholder="finance@example.com" /></label>
            <button className="btn btn-primary" type="submit">Schedule export</button>
          </form>
        )}
        {scheduledExports.length === 0 ? <p className="muted">No scheduled exports.</p> : (
          <div className="table-wrap"><table><thead><tr><th>Dataset</th><th>Format</th><th>Frequency</th><th>Next run</th><th /></tr></thead>
            <tbody>{scheduledExports.map((item) => <tr key={item.id}><td>{humanize(item.dataset)}<div className="muted small">{item.email || "In-app only"}</div></td><td>{item.format}</td><td>{item.frequency}</td><td>{formatDate(item.next_run_at.slice(0, 10))}</td><td className="row-actions"><button className="btn btn-danger-ghost btn-sm" onClick={() => void deleteScheduledExport(item)}>Delete</button></td></tr>)}</tbody>
          </table></div>
        )}
      </section>
      </>}

      {section === "security" && (
      <section className="card">
        <div className="card-head"><div><h3>Security</h3><p className="muted">Multi-factor authentication protects sign-in with an authenticator app.</p></div></div>
        {me.user.mfa_enabled ? (
          <div className="form-actions">
            <span className="badge badge-success">MFA enabled</span>
            <input type="password" placeholder="Password to disable" value={mfaPassword} onChange={(e) => setMfaPassword(e.target.value)} />
            <button className="btn btn-danger-ghost" onClick={disableMFA}>Disable MFA</button>
          </div>
        ) : (
          <>
            {!mfaSetup ? (
              <button className="btn btn-primary" onClick={startMFASetup}>Enable MFA</button>
            ) : (
              <div className="stack">
                <div className="alert alert-info">Add this secret to your authenticator app, then enter the 6-digit code.</div>
                <div className="detail-grid compact"><dt>Secret</dt><dd className="mono">{mfaSetup.secret}</dd><dt>URI</dt><dd className="mono small">{mfaSetup.otpauth_url}</dd></div>
                <div className="inline-form">
                  <label>Authenticator code<input value={mfaCode} onChange={(e) => setMfaCode(e.target.value)} inputMode="numeric" maxLength={6} /></label>
                  <button className="btn btn-primary" onClick={enableMFA}>Confirm MFA</button>
                </div>
              </div>
            )}
          </>
        )}
      </section>
      )}

      {section === "compliance" && <ComplianceSettings me={me} />}

      {section === "data" && <>
      <section className="card">
        <div className="card-head"><div><h3>Data import and export</h3><p className="muted">Import customers from CSV or Excel (.xlsx), or export tenant data as CSV.</p></div></div>
        {canManage && (
          <div className="inline-form">
            <label className="grow">
              Import type
              <select value={importType} onChange={(e) => { setImportType(e.target.value); setImportJob(null); setImportPreview(null); setImportFile(null); }}>
                <option value="customers">Customers</option>
                <option value="suppliers">Suppliers</option>
                <option value="products">Products</option>
                <option value="materials">Materials</option>
                <option value="opening_stock">Opening stock</option>
                <option value="orders">Orders</option>
                <option value="invoices">Draft invoices</option>
                <option value="goods_receipts">Goods receipts</option>
              </select>
              CSV or Excel file
              <input type="file" accept=".csv,.xlsx,.xlsm,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" onChange={uploadImport} disabled={importing} />
            </label>
            {importPreview && !importJob && (
              <button className="btn btn-primary" onClick={validateImport} disabled={importing}>
                Validate {importPreview.total_rows} row(s)
              </button>
            )}
            {importJob && importJob.job.status === "validated" && (
              <button className="btn btn-primary" onClick={confirmImport} disabled={importing}>
                Import {importJob.job.valid_rows} valid row(s)
              </button>
            )}
            {importJob && importJob.job.imported_rows > 0 && !importJob.job.rollback_status && (
              <button className="btn btn-ghost" onClick={rollbackImport} disabled={importing}>Roll back import</button>
            )}
          </div>
        )}
        {importPreview && !importJob && (
          <div className="subsection">
            <div className="card-head"><div><h4>Map columns</h4><p className="muted">Match each field to a column from {importPreview.file_name}. Suggested matches are pre-selected.</p></div></div>
            <div className="mapping-grid">
              {importPreview.fields.map((field) => (
                <label key={field.key}>{field.key.replaceAll("_", " ")}{field.required ? " *" : ""}
                  <select value={importMapping[field.key] ?? ""} onChange={(e) => setImportMapping({ ...importMapping, [field.key]: e.target.value })}>
                    <option value="">— skip —</option>
                    {importPreview.headers.map((header) => <option key={header} value={header}>{header}</option>)}
                  </select>
                </label>
              ))}
            </div>
          </div>
        )}
        {importJob && (
          <div className={`alert ${importJob.job.status === "failed" || importJob.job.rollback_status === "partial" ? "alert-error" : "alert-success"}`}>
            <strong>{importJob.job.file_name}</strong>: {importJob.job.valid_rows} valid, {importJob.job.error_rows} error(s), {importJob.job.imported_rows} imported.
            {importJob.job.rollback_status && <div>{importJob.job.rollback_message ?? `Rollback ${importJob.job.rollback_status}.`}</div>}
            <ul>{importJob.rows.filter((row) => row.error).map((row) => <li key={row.row_number}>Row {row.row_number}: {row.error}</li>)}</ul>
            {importJob.job.valid_rows > 0 && <details><summary>Validation report ({importJob.rows.length} row(s))</summary>
              <ul>{importJob.rows.slice(0, 25).map((row) => <li key={row.row_number}>Row {row.row_number}: {row.status}{row.error ? ` — ${row.error}` : ""}</li>)}</ul></details>}
          </div>
        )}
        <div className="form-actions">
          <label className="inline-label">Export format
            <select value={exportFormat} onChange={(e) => setExportFormat(e.target.value)}>
              <option value="csv">CSV</option><option value="xlsx">Excel (.xlsx)</option>
            </select>
          </label>
          {["customers", "orders", "invoices", "stock_ledger"].map((dataset) => (
            <button key={dataset} className="btn btn-ghost" onClick={() => void exportData(dataset)} disabled={!!exporting}>
              {exporting === dataset ? "Preparing…" : `Export ${humanize(dataset)}`}
            </button>
          ))}
        </div>
      </section>
      </>}

      {section === "data" && <OpeningBalances me={me} />}

      {section === "support" && <Support me={me} />}

      {section === "general" && (
      <section className="card">
        <div className="card-head">
          <div>
            <h3>Workspace</h3>
            <p className="muted">Plan, currency and timezone.</p>
          </div>
        </div>
        <dl className="detail-grid">
          <dt>Workspace</dt>
          <dd>{me.active_tenant?.display_name}</dd>
          <dt>Status</dt>
          <dd><span className="badge badge-info">{me.active_tenant?.status.replace(/_/g, " ")}</span></dd>
          <dt>Currency</dt>
          <dd>{me.active_tenant?.currency}</dd>
          <dt>Timezone</dt>
          <dd>{me.active_tenant?.timezone}</dd>
          <dt>Your roles</dt>
          <dd>{me.membership?.roles.join(", ") || "—"}</dd>
        </dl>
      </section>
      )}
    </div>
  );
}

function limitLabel(limit?: number) {
  return limit === undefined ? " (unlimited)" : ` / ${limit}`;
}
