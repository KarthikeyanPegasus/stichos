import { FormEvent, useEffect, useState } from "react";
import { adminApi, api, ApiError, BusinessProfile, configApi, Location, Me, TenantRole, TenantShift } from "./api";
import { sewioMark } from "./assets";

type Props = {
  me: Me;
  onComplete: () => Promise<void> | void;
};

const steps = [
  { key: "business", label: "Business", hint: "Legal identity and tax details" },
  { key: "locations", label: "Locations", hint: "Workshops, warehouses and units" },
  { key: "shifts", label: "Shifts", hint: "Working shifts for production" },
  { key: "team", label: "Team", hint: "Invite people to your workspace" },
  { key: "review", label: "Review", hint: "Confirm and activate" },
];

const emptyProfile: BusinessProfile = {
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

const shiftWindows = [
  ["09:00", "18:00"],
  ["18:00", "02:00"],
  ["02:00", "10:00"],
  ["10:00", "19:00"],
];

type ShiftDraft = { name: string; start_time: string; end_time: string };

export function OnboardingWizard({ me, onComplete }: Props) {
  const [step, setStep] = useState(0);
  const usesWorkforce = me.features?.["module.workforce"] !== false;
  const visibleSteps = usesWorkforce ? steps : steps.filter((item) => item.key !== "shifts");
  const stepIndex = Math.min(step, visibleSteps.length - 1);
  const activeStep = visibleSteps[stepIndex];
  const [profile, setProfile] = useState<BusinessProfile>(emptyProfile);
  const [locations, setLocations] = useState<Location[]>([]);
  const [shifts, setShifts] = useState<TenantShift[]>([]);
  const [roles, setRoles] = useState<TenantRole[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [locationForm, setLocationForm] = useState({ name: "", location_type: "workshop", is_default: true });
  const [shiftCount, setShiftCount] = useState(1);
  const [shiftDrafts, setShiftDrafts] = useState<ShiftDraft[]>([{ name: "Shift 1", start_time: "09:00", end_time: "18:00" }]);
  const [inviteForm, setInviteForm] = useState({ email: "", role_code: "worker" });
  const [invites, setInvites] = useState<{ email: string; role_code: string; invite_url?: string }[]>([]);

  const firstName = me.user.display_name.split(" ")[0] || "there";

  useEffect(() => {
    void load();
  }, []);

  async function load() {
    setLoading(true);
    setError(null);
    try {
      const [business, locs, shiftRes, roleRes] = await Promise.all([
        api.businessProfile().catch(() => null),
        api.locations().catch(() => null),
        usesWorkforce ? configApi.shifts().catch(() => null) : Promise.resolve(null),
        adminApi.roles().catch(() => null),
      ]);
      const loaded = business?.data ?? null;
      setProfile({ ...emptyProfile, ...(loaded ?? {}), address: { ...emptyProfile.address, ...(loaded?.address ?? {}) } });
      setLocations(locs?.data ?? []);
      setShifts(shiftRes?.data ?? []);
      setRoles((roleRes?.data ?? []).filter((role) => role.is_system));
      if (roleRes?.data?.length) {
        const worker = roleRes.data.find((role) => role.code === "worker") ?? roleRes.data[0];
        setInviteForm((current) => ({ ...current, role_code: worker.code }));
      }
      if ((shiftRes?.data ?? []).length > 0) {
        setShiftDrafts(shiftRes!.data.map((shift) => ({ name: shift.name, start_time: shift.start_time, end_time: shift.end_time })));
        setShiftCount(shiftRes!.data.length);
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load your workspace setup.");
    } finally {
      setLoading(false);
    }
  }

  function setProfileField<K extends keyof BusinessProfile>(key: K, value: BusinessProfile[K]) {
    setProfile((current) => ({ ...current, [key]: value }));
  }

  function setAddressField(key: keyof NonNullable<BusinessProfile["address"]>, value: string) {
    setProfile((current) => ({ ...current, address: { ...current.address, [key]: value } }));
  }

  function resizeShifts(count: number) {
    const safe = Math.min(Math.max(count, 1), 4);
    setShiftCount(safe);
    setShiftDrafts((current) => {
      const next = [...current];
      while (next.length < safe) {
        const index = next.length;
        const [start, end] = shiftWindows[index % shiftWindows.length];
        next.push({ name: `Shift ${index + 1}`, start_time: start, end_time: end });
      }
      return next.slice(0, safe);
    });
  }

  async function addLocation(event: FormEvent) {
    event.preventDefault();
    if (!locationForm.name.trim()) {
      setError("Give the location a name.");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await api.createLocation({
        name: locationForm.name.trim(),
        location_type: locationForm.location_type,
        is_default: locationForm.is_default,
      });
      const locs = await api.locations();
      setLocations(locs.data);
      setLocationForm({ name: "", location_type: "workshop", is_default: locs.data.length === 0 });
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the location.");
    } finally {
      setBusy(false);
    }
  }

  async function addInvite(event: FormEvent) {
    event.preventDefault();
    if (!inviteForm.email.includes("@")) {
      setError("Enter a valid email address.");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const result = await adminApi.invite(inviteForm.email.trim(), inviteForm.role_code);
      setInvites((current) => [...current, { email: result.data.email, role_code: result.data.role_code, invite_url: result.data.invite_url }]);
      setInviteForm((current) => ({ ...current, email: "" }));
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not send the invitation.");
    } finally {
      setBusy(false);
    }
  }

  async function next() {
    setError(null);
    setBusy(true);
    try {
      if (activeStep.key === "business") {
        if (!profile.business_name.trim()) throw new Error("Business name is required.");
        const saved = await api.saveBusinessProfile({
          business_name: profile.business_name,
          legal_name: profile.legal_name,
          business_type: profile.business_type,
          phone: profile.phone,
          email: profile.email,
          website: profile.website,
          gstin: profile.gstin,
          pan: profile.pan,
          address: profile.address,
          bank_details: profile.bank_details,
          invoice_footer: profile.invoice_footer,
          logo_attachment_id: profile.logo_attachment_id ?? undefined,
        });
        setProfile({ ...emptyProfile, ...saved.data, address: { ...emptyProfile.address, ...(saved.data.address ?? {}) } });
      }
      if (activeStep.key === "shifts") {
        for (const draft of shiftDrafts) {
          if (!draft.name.trim()) continue;
          const exists = shifts.some((shift) => shift.name.toLowerCase() === draft.name.trim().toLowerCase());
          if (exists) continue;
          await configApi.createShift({ name: draft.name.trim(), start_time: draft.start_time, end_time: draft.end_time });
        }
        setShifts((await configApi.shifts()).data);
      }
      setStep((current) => Math.min(current + 1, visibleSteps.length - 1));
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : err instanceof Error ? err.message : "Could not save this step.");
    } finally {
      setBusy(false);
    }
  }

  async function activate() {
    setBusy(true);
    setError(null);
    try {
      await api.completeOnboarding();
      await onComplete();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not activate the workspace.");
    } finally {
      setBusy(false);
    }
  }

  const canContinue = activeStep.key !== "locations" || locations.length > 0;

  if (loading) {
    return (
      <div className="splash">
        <img className="brand-logo lg" src={sewioMark} alt="" />
        <p>Preparing your setup…</p>
      </div>
    );
  }

  return (
    <div className="wizard-shell">
      <aside className="wizard-rail">
        <div className="sidebar-brand">
          <img className="brand-logo" src={sewioMark} alt="" />
          <div className="sidebar-brand-text">
            <strong>Sewio</strong>
            <span>{me.active_tenant?.display_name ?? "New workspace"}</span>
          </div>
        </div>
        <div className="wizard-rail-copy">
          <span className="eyebrow">Workspace setup</span>
          <h2>Welcome, {firstName}.</h2>
          <p>A few quick steps and your workspace is ready for orders and production.</p>
        </div>
        <ol className="wizard-steps">
          {visibleSteps.map((item, index) => (
            <li key={item.key} className={index === stepIndex ? "active" : index < stepIndex ? "done" : ""}>
              <span className="wizard-step-dot">{index < stepIndex ? "✓" : index + 1}</span>
              <span>
                <strong>{item.label}</strong>
                <small>{item.hint}</small>
              </span>
            </li>
          ))}
        </ol>
        <div className="wizard-progress">
          <div className="progress"><span style={{ width: `${((stepIndex + 1) / visibleSteps.length) * 100}%` }} /></div>
          <small className="muted">Step {stepIndex + 1} of {visibleSteps.length}</small>
        </div>
      </aside>

      <main className="wizard-main">
        <div className="wizard-card card">
          {error && <div className="alert alert-error" role="alert">{error}</div>}

          {activeStep.key === "business" && (
            <>
              <div className="card-head"><div><h3>Business profile</h3><p className="muted">This appears on invoices, challans and statements.</p></div></div>
              <div className="form-grid">
                <label className="span-2">Business name *<input value={profile.business_name} onChange={(e) => setProfileField("business_name", e.target.value)} required /></label>
                <label>Legal name<input value={profile.legal_name ?? ""} onChange={(e) => setProfileField("legal_name", e.target.value)} /></label>
                <label>Business type<select value={profile.business_type} onChange={(e) => setProfileField("business_type", e.target.value)}><option value="manufacturing">Manufacturing</option><option value="job_work">Job work / service</option><option value="trading">Trading</option><option value="mixed">Mixed</option></select></label>
                <label>Phone<input value={profile.phone ?? ""} onChange={(e) => setProfileField("phone", e.target.value)} placeholder="+91…" /></label>
                <label>Email<input type="email" value={profile.email ?? ""} onChange={(e) => setProfileField("email", e.target.value)} /></label>
                <label>GSTIN<input value={profile.gstin ?? ""} onChange={(e) => setProfileField("gstin", e.target.value.toUpperCase())} maxLength={15} /></label>
                <label>PAN<input value={profile.pan ?? ""} onChange={(e) => setProfileField("pan", e.target.value.toUpperCase())} maxLength={10} /></label>
                <label className="span-2">Address line 1<input value={profile.address?.line1 ?? ""} onChange={(e) => setAddressField("line1", e.target.value)} /></label>
                <label>City<input value={profile.address?.city ?? ""} onChange={(e) => setAddressField("city", e.target.value)} /></label>
                <label>State<input value={profile.address?.state ?? ""} onChange={(e) => setAddressField("state", e.target.value)} /></label>
                <label>Postal code<input value={profile.address?.postal_code ?? ""} onChange={(e) => setAddressField("postal_code", e.target.value)} /></label>
                <label>Country<input value={profile.address?.country ?? ""} onChange={(e) => setAddressField("country", e.target.value)} /></label>
              </div>
            </>
          )}

          {activeStep.key === "locations" && (
            <>
              <div className="card-head"><div><h3>Locations &amp; workshops</h3><p className="muted">Add at least one place where work happens.</p></div><span className="badge badge-info">{locations.length} added</span></div>
              {locations.length > 0 && (
                <ul className="compact-list">
                  {locations.map((location) => (
                    <li key={location.id}>
                      <div><strong>{location.name}</strong><span className="muted small"> · {humanize(location.location_type)}{location.is_default ? " · default" : ""}</span></div>
                      <span className="badge badge-success">Added</span>
                    </li>
                  ))}
                </ul>
              )}
              <form className="stack" onSubmit={addLocation}>
                <div className="form-grid">
                  <label>Location name *<input value={locationForm.name} onChange={(e) => setLocationForm({ ...locationForm, name: e.target.value })} placeholder="Main workshop" /></label>
                  <label>Type<select value={locationForm.location_type} onChange={(e) => setLocationForm({ ...locationForm, location_type: e.target.value })}><option value="workshop">Workshop</option><option value="warehouse">Warehouse</option><option value="office">Office</option><option value="store">Store</option></select></label>
                </div>
                <label className="checkbox"><input type="checkbox" checked={locationForm.is_default} onChange={(e) => setLocationForm({ ...locationForm, is_default: e.target.checked })} /> Use as the default location</label>
                <div className="form-actions"><button className="btn btn-ghost" type="submit" disabled={busy}>Add location</button></div>
              </form>
            </>
          )}

          {activeStep.key === "shifts" && (
            <>
              <div className="card-head"><div><h3>Shift timings</h3><p className="muted">Shifts are offered when recording production. You can change these later in Settings.</p></div></div>
              <label>Number of shifts<select value={shiftCount} onChange={(e) => resizeShifts(Number(e.target.value))}><option value={1}>1 shift</option><option value={2}>2 shifts</option><option value={3}>3 shifts</option><option value={4}>4 shifts</option></select></label>
              <div className="wizard-shifts">
                {shiftDrafts.map((shift, index) => (
                  <div className="wizard-shift" key={index}>
                    <label>Name<input value={shift.name} onChange={(e) => setShiftDrafts((current) => current.map((row, i) => i === index ? { ...row, name: e.target.value } : row))} /></label>
                    <label>Start<input type="time" value={shift.start_time} onChange={(e) => setShiftDrafts((current) => current.map((row, i) => i === index ? { ...row, start_time: e.target.value } : row))} /></label>
                    <label>End<input type="time" value={shift.end_time} onChange={(e) => setShiftDrafts((current) => current.map((row, i) => i === index ? { ...row, end_time: e.target.value } : row))} /></label>
                  </div>
                ))}
              </div>
              {shifts.length > 0 && <p className="muted small">{shifts.length} existing shift{shifts.length === 1 ? "" : "s"} will be kept; new names are added on continue.</p>}
            </>
          )}

          {activeStep.key === "team" && (
            <>
              <div className="card-head"><div><h3>Invite your team</h3><p className="muted">Optional. Owners, supervisors and workers can be added later.</p></div><span className="badge badge-neutral">{invites.length} invited</span></div>
              {invites.length > 0 && (
                <ul className="compact-list">
                  {invites.map((invite, index) => <li key={index}><div><strong>{invite.email}</strong><span className="muted small"> · {humanize(invite.role_code.replace(/_/g, " "))}</span></div><span className="badge badge-success">Invited</span></li>)}
                </ul>
              )}
              <form className="stack" onSubmit={addInvite}>
                <div className="form-grid">
                  <label>Email *<input type="email" value={inviteForm.email} onChange={(e) => setInviteForm({ ...inviteForm, email: e.target.value })} placeholder="teammate@company.com" /></label>
                  <label>Role<select value={inviteForm.role_code} onChange={(e) => setInviteForm({ ...inviteForm, role_code: e.target.value })}>{roles.map((role) => <option key={role.id} value={role.code}>{role.name}</option>)}</select></label>
                </div>
                <div className="form-actions"><button className="btn btn-ghost" type="submit" disabled={busy || !inviteForm.email}>Send invitation</button></div>
              </form>
            </>
          )}

          {activeStep.key === "review" && (
            <>
              <div className="card-head"><div><h3>Ready to activate</h3><p className="muted">Review your setup, then open the workspace.</p></div></div>
              <dl className="wizard-review">
                <dt>Business</dt><dd>{profile.business_name || "—"}</dd>
                <dt>Type</dt><dd>{humanize(profile.business_type)}</dd>
                <dt>GSTIN</dt><dd>{profile.gstin || "Not set"}</dd>
                <dt>Locations</dt><dd>{locations.length} ({locations.map((l) => l.name).join(", ") || "none"})</dd>
                {usesWorkforce && <><dt>Shifts</dt><dd>{shiftDrafts.map((shift) => `${shift.name} ${shift.start_time}–${shift.end_time}`).join(", ") || "none"}</dd></>}
                <dt>Team invitations</dt><dd>{invites.length > 0 ? invites.map((invite) => invite.email).join(", ") : "None"}</dd>
              </dl>
              <div className="alert alert-success">Activating opens the full workspace. Everything above can still be changed in Settings.</div>
            </>
          )}

          <div className="wizard-actions">
            <button className="btn btn-ghost" type="button" onClick={() => setStep((current) => Math.max(current - 1, 0))} disabled={stepIndex === 0 || busy}>Back</button>
            <div className="row-actions">
              {activeStep.key === "team" && <button className="btn btn-ghost" type="button" onClick={() => setStep(visibleSteps.length - 1)} disabled={busy}>Skip for now</button>}
              {stepIndex < visibleSteps.length - 1 ? (
                <button className="btn btn-primary" type="button" onClick={() => void next()} disabled={busy || !canContinue}>{busy ? "Saving…" : "Continue"}</button>
              ) : (
                <button className="btn btn-primary" type="button" onClick={() => void activate()} disabled={busy}>{busy ? "Activating…" : "Activate & open workspace"}</button>
              )}
            </div>
          </div>
        </div>
      </main>
    </div>
  );
}

function humanize(value?: string) {
  if (!value) return "—";
  return value.replace(/_/g, " ").replace(/\b\w/g, (letter) => letter.toUpperCase());
}
