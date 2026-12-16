import { FormEvent, useEffect, useMemo, useState } from "react";
import { ApiError, CRMRecord, crmApi } from "./api";
import { formatDate, formatMoney, humanize } from "./format";

type Notify = {
  setError: (value: string | null) => void;
  setNotice: (value: string | null) => void;
};
type NotifyProps = { notify: Notify };

type CrmSection =
  | "overview" | "leads" | "companies" | "followups" | "campaigns"
  | "coupons" | "tasks" | "offers" | "features" | "reports" | "settings";

const NAV: { key: CrmSection; label: string }[] = [
  { key: "overview", label: "Overview" },
  { key: "leads", label: "Leads" },
  { key: "companies", label: "Companies" },
  { key: "followups", label: "Follow-ups" },
  { key: "campaigns", label: "Email Campaigns" },
  { key: "coupons", label: "Coupons & Promotions" },
  { key: "tasks", label: "Tasks & Reminders" },
  { key: "offers", label: "Offers & Pricing" },
  { key: "features", label: "Feature Requests" },
  { key: "reports", label: "Reports" },
  { key: "settings", label: "CRM Settings" },
];

const IMPORT_FIELDS = [
  "company_name", "contact_name", "designation", "email", "phone", "whatsapp",
  "website", "city", "state", "country", "business_category", "company_size",
  "employee_count", "source", "source_url", "original_lead_score", "notes",
];

function errText(err: unknown, fallback: string) {
  return err instanceof ApiError ? err.details?.[0]?.message ?? err.message : fallback;
}

function tone(status?: string | null) {
  switch (status) {
    case "converted": case "accepted": case "available": case "sent": case "completed": case "active": case "paid":
      return "badge-success";
    case "not_interested": case "lost": case "rejected": case "failed": case "bounced": case "cancelled": case "suppressed":
      return "badge-danger";
    case "new": case "research_pending": case "contact_identified": case "first_email_sent": case "follow_up_pending":
    case "draft": case "pending": case "paused": case "negotiation": case "viewed":
      return "badge-warning";
    default:
      return "badge-info";
  }
}

function dt(value?: string | null) {
  if (!value) return "—";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  return d.toLocaleString("en-IN", { day: "2-digit", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });
}

function scoreLabel(lead: CRMRecord) {
  return `${lead.current_lead_score ?? 0}${lead.score_source === "manual" ? " · manual" : " · auto"}`;
}

function buildQuery(filters: Record<string, string>) {
  const params = new URLSearchParams();
  Object.entries(filters).forEach(([key, value]) => { if (value) params.set(key, value); });
  return params.toString();
}

// ---------------------------------------------------------------------------
// Shell
// ---------------------------------------------------------------------------

export function Crm() {
  const [section, setSection] = useState<CrmSection>("overview");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const notify = { setError, setNotice };

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div>
          <span className="eyebrow">Super admin</span>
          <h2>Sales &amp; CRM</h2>
          <p className="muted">Prospect database, qualification, offers and automated follow-ups from first contact to paying customer.</p>
        </div>
      </section>
      <nav className="crm-nav" aria-label="Sales and CRM sections">
        {NAV.map((item) => (
          <button key={item.key} className={section === item.key ? "active" : ""} onClick={() => { setError(null); setNotice(null); setSection(item.key); }}>
            {item.label}
          </button>
        ))}
      </nav>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {section === "overview" && <OverviewSection notify={notify} />}
      {section === "leads" && <LeadsSection notify={notify} />}
      {section === "companies" && <CompaniesSection notify={notify} />}
      {section === "followups" && <FollowupsSection notify={notify} />}
      {section === "campaigns" && <CampaignsSection notify={notify} />}
      {section === "coupons" && <CouponsSection notify={notify} />}
      {section === "tasks" && <TasksSection notify={notify} />}
      {section === "offers" && <OffersSection notify={notify} />}
      {section === "features" && <FeaturesSection notify={notify} />}
      {section === "reports" && <ReportsSection notify={notify} />}
      {section === "settings" && <SettingsSection notify={notify} />}
    </div>
  );
}

// ---------------------------------------------------------------------------
// Overview / Reports / filters
// ---------------------------------------------------------------------------

type Filters = {
  city: string; state: string; business_category: string; status: string;
  qualification: string; assigned_to: string; source: string;
  min_score: string; max_score: string; from: string; to: string;
};

const EMPTY_FILTERS: Filters = {
  city: "", state: "", business_category: "", status: "", qualification: "",
  assigned_to: "", source: "", min_score: "", max_score: "", from: "", to: "",
};

function FilterBar({ filters, setFilters, options, onApply }: {
  filters: Filters; setFilters: (f: Filters) => void; options: CRMRecord | null; onApply: () => void;
}) {
  const list = (key: string) => (options?.[key] as CRMRecord[] | undefined) ?? [];
  return (
    <div className="crm-filter-grid">
      <label>City<select value={filters.city} onChange={(e) => setFilters({ ...filters, city: e.target.value })}>
        <option value="">All cities</option>
        {list("cities").map((c) => <option key={String(c.city)} value={String(c.city)}>{String(c.city)}</option>)}
      </select></label>
      <label>State<select value={filters.state} onChange={(e) => setFilters({ ...filters, state: e.target.value })}>
        <option value="">All states</option>
        {list("states").map((c) => <option key={String(c.state)} value={String(c.state)}>{String(c.state)}</option>)}
      </select></label>
      <label>Business category<select value={filters.business_category} onChange={(e) => setFilters({ ...filters, business_category: e.target.value })}>
        <option value="">All categories</option>
        {list("business_categories").map((c) => <option key={String(c.business_category)} value={String(c.business_category)}>{String(c.business_category)}</option>)}
      </select></label>
      <label>Stage<select value={filters.status} onChange={(e) => setFilters({ ...filters, status: e.target.value })}>
        <option value="">All stages</option>
        {list("stages").map((s) => <option key={String(s.code)} value={String(s.code)}>{String(s.name)}</option>)}
      </select></label>
      <label>Assigned rep<select value={filters.assigned_to} onChange={(e) => setFilters({ ...filters, assigned_to: e.target.value })}>
        <option value="">Anyone</option>
        <option value="unassigned">Unassigned</option>
        {list("representatives").map((r) => <option key={String(r.id)} value={String(r.id)}>{String(r.display_name)}</option>)}
      </select></label>
      <label>Lead source<select value={filters.source} onChange={(e) => setFilters({ ...filters, source: e.target.value })}>
        <option value="">All sources</option>
        {list("sources").map((s) => <option key={String(s.source)} value={String(s.source)}>{String(s.source)}</option>)}
      </select></label>
      <label>Min score<input type="number" min={0} max={100} value={filters.min_score} onChange={(e) => setFilters({ ...filters, min_score: e.target.value })} /></label>
      <label>Max score<input type="number" min={0} max={100} value={filters.max_score} onChange={(e) => setFilters({ ...filters, max_score: e.target.value })} /></label>
      <label>From date<input type="date" value={filters.from} onChange={(e) => setFilters({ ...filters, from: e.target.value })} /></label>
      <label>To date<input type="date" value={filters.to} onChange={(e) => setFilters({ ...filters, to: e.target.value })} /></label>
      <div className="crm-filter-actions">
        <button className="btn btn-primary btn-sm" onClick={onApply}>Apply filters</button>
        <button className="btn btn-ghost btn-sm" onClick={() => { setFilters(EMPTY_FILTERS); onApply(); }}>Reset</button>
      </div>
    </div>
  );
}

function Bars({ title, rows, labelKey }: { title: string; rows: CRMRecord[]; labelKey: string }) {
  const max = Math.max(1, ...rows.map((r) => Number(r.count ?? 0)));
  return (
    <div className="card">
      <div className="card-head"><div><h4>{title}</h4></div></div>
      {rows.length === 0 && <p className="muted small">No data for the current filters.</p>}
      <div className="crm-bars">
        {rows.map((row, idx) => (
          <div key={idx} className="crm-bar-row">
            <span>{row.name ? String(row.name) : String(row[labelKey] ?? "Unknown")}</span>
            <div className="crm-bar-track"><div className="crm-bar-fill" style={{ width: `${(Number(row.count ?? 0) / max) * 100}%` }} /></div>
            <strong>{Number(row.count ?? 0)}</strong>
          </div>
        ))}
      </div>
    </div>
  );
}

function OverviewSection({ notify, reportsMode = false }: NotifyProps & { reportsMode?: boolean }) {
  const [data, setData] = useState<CRMRecord | null>(null);
  const [options, setOptions] = useState<CRMRecord | null>(null);
  const [filters, setFilters] = useState<Filters>(EMPTY_FILTERS);
  const [audit, setAudit] = useState<CRMRecord[]>([]);
  const [busy, setBusy] = useState(false);

  async function load(query = buildQuery(filters)) {
    setBusy(true); notify.setError(null);
    try {
      const [overview, opts] = await Promise.all([crmApi.overview(query), crmApi.filterOptions()]);
      setData(overview.data);
      setOptions(opts.data);
      if (reportsMode) setAudit((await crmApi.auditLogs().catch(() => ({ data: [] as CRMRecord[] }))).data);
    } catch (err) { notify.setError(errText(err, "Could not load CRM overview.")); }
    finally { setBusy(false); }
  }

  useEffect(() => { void load(buildQuery(EMPTY_FILTERS)); }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const kpis = (data?.kpis as CRMRecord | undefined) ?? {};
  const metrics = (data?.email_metrics as CRMRecord | undefined) ?? {};
  const query = buildQuery(filters);

  return (
    <>
      <section className="card">
        <div className="card-head">
          <div><h3>Filters</h3><p className="muted">Slice pipeline, acquisition and revenue metrics.</p></div>
          <div className="crm-actions">
            <button className="btn btn-ghost btn-sm" onClick={() => void crmApi.exportLeads(query + "&format=csv")}>Export CSV</button>
            <button className="btn btn-ghost btn-sm" onClick={() => void crmApi.exportLeads(query + "&format=xlsx")}>Export XLSX</button>
          </div>
        </div>
        <FilterBar filters={filters} setFilters={setFilters} options={options} onApply={() => void load(query)} />
      </section>

      <section className="kpi-grid" aria-label="CRM metrics">
        <Kpi label="Total leads" value={String(kpis.total_leads ?? 0)} hint={`${kpis.new_leads_this_month ?? 0} new this month`} />
        <Kpi label="Qualified leads" value={String(kpis.qualified_leads ?? 0)} hint="Excellent / good fit" />
        <Kpi label="Pipeline stage" value={`${kpis.converted_customers ?? 0} converted`} hint={`${kpis.conversion_rate ?? 0}% conversion rate`} />
        <Kpi label="Revenue attributed" value={formatMoney(kpis.revenue_attributed)} hint={`Avg ${kpis.avg_time_to_conversion_days ?? 0} days to convert`} />
        <Kpi label="Leads using Excel" value={String(kpis.leads_using_excel ?? 0)} hint="Confirmed via discovery" />
        <Kpi label="Manual processes" value={String(kpis.leads_using_manual_processes ?? 0)} hint="Excel / paper confirmed" />
        <Kpi label="Demos scheduled" value={String(kpis.demos_scheduled ?? 0)} hint={`${kpis.trials_active ?? 0} active trials`} />
        <Kpi label="Lost / not interested" value={String(kpis.lost_leads ?? 0)} hint={`${kpis.offers_sent ?? 0} offers sent`} />
        <Kpi label="Follow-ups due today" value={String(kpis.followups_due_today ?? 0)} hint={`${kpis.overdue_followups ?? 0} overdue`} />
        <Kpi label="Emails sent" value={String(metrics.sent ?? 0)} hint={`${metrics.bounced ?? 0} bounced · ${metrics.bounce_rate ?? 0}% bounce rate`} />
        <Kpi label="Emails failed" value={String(metrics.failed ?? 0)} hint={`${metrics.suppressed ?? 0} suppressed`} />
        <Kpi label="Delivered" value={String(metrics.delivered ?? 0)} hint="Provider delivery confirmation" />
      </section>

      {busy && <p className="muted small">Loading…</p>}

      <section className="crm-chart-grid">
        <Bars title="Leads by city" rows={(data?.leads_by_city as CRMRecord[]) ?? []} labelKey="city" />
        <Bars title="Leads by industry" rows={(data?.leads_by_industry as CRMRecord[]) ?? []} labelKey="business_category" />
        <Bars title="Pipeline stages" rows={(data?.leads_by_stage as CRMRecord[]) ?? []} labelKey="name" />
        <div className="card">
          <div className="card-head"><div><h4>Monthly acquisition</h4></div></div>
          <div className="table-wrap"><table>
            <thead><tr><th>Month</th><th className="num">Leads</th><th className="num">Converted</th></tr></thead>
            <tbody>
              {((data?.leads_by_month as CRMRecord[]) ?? []).map((row, i) => (
                <tr key={i}><td>{String(row.month)}</td><td className="num">{String(row.leads)}</td><td className="num">{String(row.converted)}</td></tr>
              ))}
            </tbody>
          </table></div>
        </div>
      </section>

      {reportsMode && (
        <AuditLogList rows={audit} />
      )}
    </>
  );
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

function ReportsSection({ notify }: NotifyProps) {
  return <OverviewSection notify={notify} reportsMode />;
}

function AuditLogList({ rows }: { rows: CRMRecord[] }) {
  return (
    <section className="card">
      <div className="card-head"><div><h3>CRM audit trail</h3><p className="muted">Important CRM actions are recorded with actor and timestamp.</p></div></div>
      <div className="table-wrap"><table>
        <thead><tr><th>When</th><th>Actor</th><th>Action</th><th>Entity</th><th>Reason</th></tr></thead>
        <tbody>
          {rows.slice(0, 100).map((row) => (
            <tr key={String(row.id)}>
              <td>{dt(row.created_at)}</td><td>{String(row.actor_name ?? "System")}</td>
              <td><code>{String(row.action)}</code></td><td>{String(row.entity_type)}</td><td>{String(row.reason ?? "")}</td>
            </tr>
          ))}
        </tbody>
      </table></div>
    </section>
  );
}

// ---------------------------------------------------------------------------
// Leads + import
// ---------------------------------------------------------------------------

function LeadsSection({ notify }: NotifyProps) {
  const [leads, setLeads] = useState<CRMRecord[]>([]);
  const [meta, setMeta] = useState<CRMRecord>({ total: 0, page: 1, limit: 50 });
  const [options, setOptions] = useState<CRMRecord | null>(null);
  const [config, setConfig] = useState<CRMRecord | null>(null);
  const [filters, setFilters] = useState<Filters>(EMPTY_FILTERS);
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(1);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [mode, setMode] = useState<"list" | "new" | "import" | "detail">("list");
  const [leadID, setLeadID] = useState("");
  const [bulkStatus, setBulkStatus] = useState("");
  const [bulkRep, setBulkRep] = useState("");
  const [newForm, setNewForm] = useState({ company_name: "", contact_name: "", email: "", phone: "", city: "", business_category: "", source: "", notes: "" });

  async function load(p = page, nextFilters = filters, q = search) {
    notify.setError(null);
    try {
      const query = buildQuery({ ...nextFilters, q, page: String(p), limit: "50" });
      const res = await crmApi.leads(query);
      setLeads(res.data);
      setMeta(res.meta ?? { total: res.data.length, page: p, limit: 50 });
    } catch (err) { notify.setError(errText(err, "Could not load leads.")); }
  }

  async function loadMeta() {
    try {
      const [opts, cfg] = await Promise.all([crmApi.filterOptions(), crmApi.settings()]);
      setOptions(opts.data); setConfig(cfg.data);
    } catch { /* non-fatal */ }
  }

  useEffect(() => { void load(1, EMPTY_FILTERS, ""); void loadMeta(); }, []); // eslint-disable-line react-hooks/exhaustive-deps

  function apply(p = 1) { setPage(p); void load(p); }

  async function createLead(event: FormEvent) {
    event.preventDefault();
    notify.setError(null); notify.setNotice(null);
    try {
      await crmApi.createLead(newForm);
      notify.setNotice("Lead created.");
      setNewForm({ company_name: "", contact_name: "", email: "", phone: "", city: "", business_category: "", source: "", notes: "" });
      setMode("list");
      await load(1, EMPTY_FILTERS, "");
    } catch (err) { notify.setError(errText(err, "Could not create lead.")); }
  }

  function toggle(id: string) {
    setSelected((current) => {
      const next = new Set(current);
      if (next.has(id)) next.delete(id); else next.add(id);
      return next;
    });
  }

  async function bulkStatusApply() {
    if (!bulkStatus || selected.size === 0) return;
    notify.setError(null);
    try {
      for (const id of selected) await crmApi.changeLeadStatus(id, bulkStatus, "Bulk status update");
      notify.setNotice(`${selected.size} lead(s) updated to ${humanize(bulkStatus)}.`);
      setSelected(new Set()); setBulkStatus("");
      await load();
    } catch (err) { notify.setError(errText(err, "Bulk status update failed.")); }
  }

  async function bulkAssignApply() {
    if (!bulkRep || selected.size === 0) return;
    notify.setError(null);
    try {
      for (const id of selected) await crmApi.updateLead(id, { assigned_to: bulkRep });
      notify.setNotice(`${selected.size} lead(s) reassigned.`);
      setSelected(new Set()); setBulkRep("");
      await load();
    } catch (err) { notify.setError(errText(err, "Bulk assignment failed.")); }
  }

  if (mode === "detail") {
    return <LeadDetail leadID={leadID} config={config} options={options} notify={notify}
      onBack={() => { setMode("list"); void load(); }} />;
  }
  if (mode === "import") {
    return <ImportPanel notify={notify} onDone={() => { setMode("list"); void load(1, EMPTY_FILTERS, ""); }} />;
  }

  const totalPages = Math.max(1, Math.ceil(Number(meta.total ?? 0) / Number(meta.limit ?? 50)));
  const reps = (options?.representatives as CRMRecord[] | undefined) ?? [];

  return (
    <>
      <section className="card">
        <div className="card-head">
          <div><h3>Lead database</h3><p className="muted">{String(meta.total ?? 0)} leads match the current filters.</p></div>
          <div className="crm-actions">
            <button className="btn btn-primary btn-sm" onClick={() => setMode("new")}>New lead</button>
            <button className="btn btn-ghost btn-sm" onClick={() => setMode("import")}>Import XLSX / CSV</button>
            <button className="btn btn-ghost btn-sm" onClick={() => void crmApi.exportLeads(buildQuery({ ...filters, q: search }) + "&format=csv")}>Export CSV</button>
            <button className="btn btn-ghost btn-sm" onClick={() => void crmApi.exportLeads(buildQuery({ ...filters, q: search }) + "&format=xlsx")}>Export XLSX</button>
          </div>
        </div>
        <div className="crm-filter-grid">
          <label>Search<input placeholder="Company, contact, email, phone, city…" value={search} onChange={(e) => setSearch(e.target.value)} /></label>
        </div>
        <FilterBar filters={filters} setFilters={setFilters} options={options} onApply={() => apply(1)} />
      </section>

      {mode === "new" && (
        <section className="card">
          <div className="card-head"><div><h3>New lead</h3><p className="muted">Unknown fields stay empty. Discovery is filled after research or conversations.</p></div>
            <button className="btn btn-ghost btn-sm" onClick={() => setMode("list")}>Cancel</button></div>
          <form className="form-grid" onSubmit={createLead}>
            <label>Company name *<input required value={newForm.company_name} onChange={(e) => setNewForm({ ...newForm, company_name: e.target.value })} /></label>
            <label>Contact person<input value={newForm.contact_name} onChange={(e) => setNewForm({ ...newForm, contact_name: e.target.value })} /></label>
            <label>Email<input type="email" value={newForm.email} onChange={(e) => setNewForm({ ...newForm, email: e.target.value })} /></label>
            <label>Phone<input value={newForm.phone} onChange={(e) => setNewForm({ ...newForm, phone: e.target.value })} /></label>
            <label>City<input value={newForm.city} onChange={(e) => setNewForm({ ...newForm, city: e.target.value })} /></label>
            <label>Business category<input value={newForm.business_category} onChange={(e) => setNewForm({ ...newForm, business_category: e.target.value })} /></label>
            <label>Source<input value={newForm.source} onChange={(e) => setNewForm({ ...newForm, source: e.target.value })} /></label>
            <label>Notes<textarea rows={2} value={newForm.notes} onChange={(e) => setNewForm({ ...newForm, notes: e.target.value })} /></label>
            <div className="crm-filter-actions"><button className="btn btn-primary" type="submit">Create lead</button></div>
          </form>
        </section>
      )}

      <section className="card">
        {selected.size > 0 && (
          <div className="crm-bulk-bar">
            <strong>{selected.size} selected</strong>
            <select value={bulkStatus} onChange={(e) => setBulkStatus(e.target.value)}>
              <option value="">Change stage…</option>
              {((options?.stages as CRMRecord[] | undefined) ?? []).map((s) => <option key={String(s.code)} value={String(s.code)}>{String(s.name)}</option>)}
            </select>
            <button className="btn btn-ghost btn-sm" onClick={() => void bulkStatusApply()} disabled={!bulkStatus}>Apply stage</button>
            <select value={bulkRep} onChange={(e) => setBulkRep(e.target.value)}>
              <option value="">Assign rep…</option>
              {reps.map((r) => <option key={String(r.id)} value={String(r.id)}>{String(r.display_name)}</option>)}
            </select>
            <button className="btn btn-ghost btn-sm" onClick={() => void bulkAssignApply()} disabled={!bulkRep}>Assign</button>
            <button className="btn btn-ghost btn-sm" onClick={() => setSelected(new Set())}>Clear</button>
          </div>
        )}
        <div className="table-wrap"><table>
          <thead><tr>
            <th><input type="checkbox" aria-label="Select all leads" checked={leads.length > 0 && leads.every((l) => selected.has(String(l.id)))}
              onChange={(e) => setSelected(e.target.checked ? new Set(leads.map((l) => String(l.id))) : new Set())} /></th>
            <th>Lead</th><th>Company</th><th>Contact</th><th>Location</th><th>Stage</th><th>Score</th><th>Priority</th><th>Assigned</th><th>Next follow-up</th><th />
          </tr></thead>
          <tbody>
            {leads.map((lead) => (
              <tr key={String(lead.id)}>
                <td><input type="checkbox" aria-label={`Select ${lead.company_name}`} checked={selected.has(String(lead.id))} onChange={() => toggle(String(lead.id))} /></td>
                <td><strong>{String(lead.lead_number)}</strong><div className="muted small">{String(lead.source ?? "")}</div></td>
                <td>{String(lead.company_name)}<div className="muted small">{String(lead.business_category ?? "")}</div></td>
                <td>{String(lead.contact_name ?? "—")}<div className="muted small">{String(lead.email ?? lead.phone ?? "")}</div></td>
                <td>{[lead.city, lead.state].filter(Boolean).join(", ") || "—"}</td>
                <td><span className={`badge ${tone(String(lead.status_code))}`}>{String(lead.status_name ?? lead.status_code)}</span></td>
                <td>
                  <span className={`badge ${lead.score_source === "manual" ? "badge-warning" : "badge-info"}`}>Fit {scoreLabel(lead)}</span>
                  <div style={{ marginTop: "0.2rem" }}><span className="badge badge-neutral">Engagement {String(lead.engagement_score ?? 0)}</span></div>
                </td>
                <td>{humanize(String(lead.priority))}</td>
                <td>{String(lead.assigned_to_name ?? "Unassigned")}</td>
                <td>{lead.next_follow_up_at ? dt(String(lead.next_follow_up_at)) : "—"}</td>
                <td><button className="btn btn-ghost btn-sm" onClick={() => { setLeadID(String(lead.id)); setMode("detail"); }}>Open</button></td>
              </tr>
            ))}
            {leads.length === 0 && <tr><td colSpan={11} className="muted">No leads found. Import your prospect workbook to begin.</td></tr>}
          </tbody>
        </table></div>
        <div className="crm-pager">
          <button className="btn btn-ghost btn-sm" disabled={page <= 1} onClick={() => apply(page - 1)}>Previous</button>
          <span className="muted small">Page {page} of {totalPages}</span>
          <button className="btn btn-ghost btn-sm" disabled={page >= totalPages} onClick={() => apply(page + 1)}>Next</button>
        </div>
      </section>
    </>
  );
}

// ---------------------------------------------------------------------------
// Import panel
// ---------------------------------------------------------------------------

function ImportPanel({ notify, onDone }: NotifyProps & { onDone: () => void }) {
  const [detail, setDetail] = useState<CRMRecord | null>(null);
  const [mapping, setMapping] = useState<Record<string, string>>({});
  const [strategy, setStrategy] = useState("skip");
  const [history, setHistory] = useState<CRMRecord[]>([]);
  const [busy, setBusy] = useState(false);

  async function loadHistory() {
    try { setHistory((await crmApi.imports()).data); } catch { /* ignore */ }
  }
  useEffect(() => { void loadHistory(); }, []);

  async function upload(file: File | undefined) {
    if (!file) return;
    setBusy(true); notify.setError(null); notify.setNotice(null);
    try {
      const res = await crmApi.uploadImport(file);
      setDetail(res.data);
      setMapping({ ...((res.data.suggested_mapping as Record<string, string>) ?? {}) });
      setStrategy(String((res.data.job as CRMRecord)?.duplicate_strategy ?? "skip"));
      notify.setNotice("File parsed. Review the column mapping and duplicate preview before confirming.");
      await loadHistory();
    } catch (err) { notify.setError(errText(err, "Could not upload the file.")); }
    finally { setBusy(false); }
  }

  async function validate() {
    if (!detail) return;
    const job = detail.job as CRMRecord;
    setBusy(true); notify.setError(null);
    try {
      const res = await crmApi.mapImport(String(job.id), { column_mapping: mapping, duplicate_strategy: strategy });
      setDetail(res.data);
      notify.setNotice("Mapping validated and duplicates re-checked.");
    } catch (err) { notify.setError(errText(err, "Could not validate the mapping.")); }
    finally { setBusy(false); }
  }

  async function confirm() {
    if (!detail) return;
    const job = detail.job as CRMRecord;
    setBusy(true); notify.setError(null); notify.setNotice(null);
    try {
      const res = await crmApi.confirmImport(String(job.id), { duplicate_strategy: strategy });
      setDetail(res.data);
      const done = res.data.job as CRMRecord;
      notify.setNotice(`Import complete: ${done.imported_rows} imported, ${done.updated_rows} updated, ${done.skipped_rows} skipped, ${done.invalid_rows} invalid. No campaign was started.`);
      await loadHistory();
    } catch (err) { notify.setError(errText(err, "Could not confirm the import.")); }
    finally { setBusy(false); }
  }

  async function cancel() {
    if (!detail) return;
    const job = detail.job as CRMRecord;
    try {
      await crmApi.cancelImport(String(job.id));
      notify.setNotice("Import cancelled.");
      setDetail(null);
      await loadHistory();
    } catch (err) { notify.setError(errText(err, "Could not cancel import.")); }
  }

  const job = detail?.job as CRMRecord | undefined;
  const columns = (detail?.columns as string[] | undefined) ?? [];
  const rows = (detail?.rows as CRMRecord[] | undefined) ?? [];

  return (
    <>
      <section className="card">
        <div className="card-head">
          <div><h3>Import prospect workbook</h3><p className="muted">Upload XLSX or CSV. Preview, map columns, validate emails and phones, review duplicates, then confirm. Importing never starts an email campaign.</p></div>
          <button className="btn btn-ghost btn-sm" onClick={onDone}>Back to leads</button>
        </div>
        <div className="inline-form">
          <label>Workbook file<input type="file" accept=".xlsx,.xlsm,.csv" onChange={(e) => void upload(e.target.files?.[0])} disabled={busy} /></label>
          {job && job.status !== "completed" && job.status !== "cancelled" && (
            <button className="btn btn-ghost btn-sm" onClick={() => void cancel()}>Cancel import</button>
          )}
        </div>
      </section>

      {detail && job && (
        <section className="card">
          <div className="card-head">
            <div>
              <h3>{String(job.file_name)}</h3>
              <p className="muted">Uploaded {dt(String(job.created_at))} by {String(job.imported_by_name ?? "—")} · Status: <strong>{String(job.status)}</strong></p>
            </div>
            <div className="crm-actions">
              <span className="badge badge-info">Total {String(job.total_rows)}</span>
              <span className="badge badge-success">Valid {String(job.valid_rows)}</span>
              <span className="badge badge-danger">Invalid {String(job.invalid_rows)}</span>
              <span className="badge badge-warning">Duplicates {String(job.duplicate_rows)}</span>
              {Number(job.skipped_rows) > 0 && <span className="badge badge-neutral">Skipped {String(job.skipped_rows)}</span>}
              {Number(job.imported_rows) > 0 && <span className="badge badge-success">Imported {String(job.imported_rows)}</span>}
              {Number(job.updated_rows) > 0 && <span className="badge badge-info">Updated {String(job.updated_rows)}</span>}
            </div>
          </div>

          {job.status !== "completed" && job.status !== "cancelled" && (
            <>
              <h4>Column mapping</h4>
              <div className="crm-mapping-grid">
                {IMPORT_FIELDS.map((field) => (
                  <label key={field}>{humanize(field)}
                    <select value={mapping[field] ?? ""} onChange={(e) => setMapping({ ...mapping, [field]: e.target.value })}>
                      <option value="">Not mapped</option>
                      {columns.map((col) => <option key={col} value={col}>{col}</option>)}
                    </select>
                  </label>
                ))}
              </div>
              <div className="inline-form">
                <label>Duplicate handling
                  <select value={strategy} onChange={(e) => setStrategy(e.target.value)}>
                    <option value="skip">Skip duplicates (keep existing lead)</option>
                    <option value="update">Update existing lead / company with new data</option>
                  </select>
                </label>
                <button className="btn btn-ghost" onClick={() => void validate()} disabled={busy}>Validate mapping</button>
                <button className="btn btn-primary" onClick={() => void confirm()} disabled={busy || job.status !== "validated"}>Confirm import</button>
              </div>
            </>
          )}

          <h4>Preview</h4>
          <div className="table-wrap"><table>
            <thead><tr><th>Row</th><th>Status</th><th>Company</th><th>Contact</th><th>Email</th><th>Phone</th><th>City</th><th>Category</th><th>Details</th></tr></thead>
            <tbody>
              {rows.slice(0, 100).map((row) => {
                const data = (row.data as CRMRecord) ?? {};
                return (
                  <tr key={String(row.row_number)}>
                    <td>{String(row.row_number)}</td>
                    <td><span className={`badge ${row.status === "valid" || row.status === "imported" ? "badge-success" : row.status === "invalid" ? "badge-danger" : row.status === "duplicate" || row.status === "skipped" ? "badge-warning" : "badge-info"}`}>{humanize(String(row.status))}</span></td>
                    <td>{String(data.company_name ?? "")}</td>
                    <td>{String(data.contact_name ?? "")}</td>
                    <td>{String(data.email ?? "")}</td>
                    <td>{String(data.phone ?? "")}</td>
                    <td>{String(data.city ?? "")}</td>
                    <td>{String(data.business_category ?? "")}</td>
                    <td className="small">
                      {row.error ? String(row.error) : row.duplicate_reason ? `Duplicate (${humanize(String(row.duplicate_reason))})${row.duplicate_lead_number ? ` of ${row.duplicate_lead_number}` : ""}` : ""}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table></div>
          {detail.rows_truncated ? <p className="muted small">Showing first 100 rows of preview. All rows are validated and imported.</p> : null}
        </section>
      )}

      <section className="card">
        <div className="card-head"><div><h3>Import history</h3><p className="muted">Original filename, date, user and result for every import.</p></div></div>
        <div className="table-wrap"><table>
          <thead><tr><th>File</th><th>Date</th><th>User</th><th>Status</th><th className="num">Total</th><th className="num">Valid</th><th className="num">Invalid</th><th className="num">Duplicates</th><th className="num">Imported</th><th className="num">Updated</th><th className="num">Skipped</th></tr></thead>
          <tbody>
            {history.map((item) => (
              <tr key={String(item.id)}>
                <td>{String(item.file_name)}</td><td>{dt(String(item.created_at))}</td><td>{String(item.imported_by_name ?? "—")}</td>
                <td><span className={`badge ${tone(String(item.status))}`}>{humanize(String(item.status))}</span></td>
                <td className="num">{String(item.total_rows)}</td><td className="num">{String(item.valid_rows)}</td>
                <td className="num">{String(item.invalid_rows)}</td><td className="num">{String(item.duplicate_rows)}</td>
                <td className="num">{String(item.imported_rows)}</td><td className="num">{String(item.updated_rows)}</td><td className="num">{String(item.skipped_rows)}</td>
              </tr>
            ))}
            {history.length === 0 && <tr><td colSpan={11} className="muted">No imports yet.</td></tr>}
          </tbody>
        </table></div>
      </section>
    </>
  );
}

// ---------------------------------------------------------------------------
// Lead detail
// ---------------------------------------------------------------------------

type DetailTab = "overview" | "timeline" | "followups" | "meetings" | "offers" | "emails";

function LeadDetail({ leadID, config, options, notify, onBack }: {
  leadID: string; config: CRMRecord | null; options: CRMRecord | null; notify: Notify; onBack: () => void;
}) {
  const [lead, setLead] = useState<CRMRecord | null>(null);
  const [tab, setTab] = useState<DetailTab>("overview");
  const [busy, setBusy] = useState(false);
  const [reason, setReason] = useState("");
  const [editing, setEditing] = useState(false);
  const [editForm, setEditForm] = useState<Record<string, string>>({});
  const [manualScore, setManualScore] = useState("");
  const [discovery, setDiscovery] = useState<Record<string, any>>({});
  const [verified, setVerified] = useState<Record<string, any>>({});
  const [qualification, setQualification] = useState("");
  const [priority, setPriority] = useState("medium");
  const [featureForm, setFeatureForm] = useState({ name: "", description: "", business_justification: "", priority: "medium" });
  const [activityForm, setActivityForm] = useState({ activity_type: "note", subject: "", body: "" });
  const [followForm, setFollowForm] = useState({ type: "email", title: "", due_at: "", notes: "" });
  const [meetingForm, setMeetingForm] = useState({ title: "Sewio product demo", meeting_date: "", start_time: "11:00", duration_minutes: "30", platform: "Google Meet", meeting_url: "", notes: "" });
  const [meetingOutcomes, setMeetingOutcomes] = useState<Record<string, string>>({});
  const [offerForm, setOfferForm] = useState({ offer_name: "", plan_code: "", original_price: "3999", offered_price: "3499", billing_frequency: "monthly", trial_duration_days: "14", user_count: "10", branch_count: "1", additional_modules: "", valid_until: "", commercial_notes: "" });
  const [conversionForm, setConversionForm] = useState({ tenant_id: "", plan_code: "", subscription_value: "", payment_status: "pending", acquisition_source: "", notes: "" });

  async function load() {
    try {
      const res = await crmApi.lead(leadID);
      const d = res.data;
      setLead(d);
      setDiscovery({ ...((d.discovery as Record<string, any>) ?? {}) });
      setVerified({ ...((d.discovery_verified as Record<string, any>) ?? {}) });
      setQualification(String(d.qualification_label ?? ""));
      setPriority(String(d.priority ?? "medium"));
      setEditForm({
        company_name: String(d.company_name ?? ""), contact_name: String(d.contact_name ?? ""),
        designation: String(d.designation ?? ""), email: String(d.email ?? ""), phone: String(d.phone ?? ""),
        whatsapp: String(d.whatsapp ?? ""), website: String(d.website ?? d.company_website ?? ""),
        city: String(d.city ?? ""), state: String(d.state ?? ""), country: String(d.country ?? ""),
        business_category: String(d.business_category ?? ""), company_size: String(d.company_size ?? ""),
        employee_count: d.employee_count == null ? "" : String(d.employee_count),
        source: String(d.source ?? ""), source_url: String(d.source_url ?? ""),
        original_lead_score: d.original_lead_score == null ? "" : String(d.original_lead_score),
        notes: String(d.notes ?? ""),
      });
      if (d.conversion) {
        const cv = d.conversion as CRMRecord;
        setConversionForm({
          tenant_id: String(cv.tenant_id ?? ""), plan_code: String(cv.plan_code ?? ""),
          subscription_value: cv.subscription_value == null ? "" : String(cv.subscription_value),
          payment_status: String(cv.payment_status ?? "pending"), acquisition_source: String(cv.acquisition_source ?? ""), notes: "",
        });
      }
    } catch (err) { notify.setError(errText(err, "Could not load lead.")); }
  }
  useEffect(() => { void load(); }, [leadID]); // eslint-disable-line react-hooks/exhaustive-deps

  async function run(action: () => Promise<unknown>, success?: string) {
    setBusy(true); notify.setError(null); notify.setNotice(null);
    try {
      await action();
      if (success) notify.setNotice(success);
      await load();
    } catch (err) { notify.setError(errText(err, "Action failed.")); }
    finally { setBusy(false); }
  }

  if (!lead) return <section className="card"><p className="muted">Loading lead…</p></section>;

  const stages = (config?.pipeline_stages as CRMRecord[] | undefined) ?? (options?.stages as CRMRecord[] | undefined) ?? [];
  const discoveryDefs = (config?.settings?.discovery_fields as CRMRecord[] | undefined) ?? [];
  const plans = (options?.plans as CRMRecord[] | undefined) ?? [];
  const tenants = (options?.tenants as CRMRecord[] | undefined) ?? [];
  const reps = (options?.representatives as CRMRecord[] | undefined) ?? [];
  const activities = (lead.activities as CRMRecord[] | undefined) ?? [];
  const followUps = (lead.follow_ups as CRMRecord[] | undefined) ?? [];
  const meetings = (lead.meetings as CRMRecord[] | undefined) ?? [];
  const offers = (lead.offers as CRMRecord[] | undefined) ?? [];
  const features = (lead.feature_requests as CRMRecord[] | undefined) ?? [];
  const statusHistory = (lead.status_history as CRMRecord[] | undefined) ?? [];
  const emailLogs = (lead.email_logs as CRMRecord[] | undefined) ?? [];
  const recipients = (lead.campaign_recipients as CRMRecord[] | undefined) ?? [];
  const milestones = (lead.milestones as CRMRecord | undefined) ?? {};

  function saveEdit(event: FormEvent) {
    event.preventDefault();
    const payload: CRMRecord = { ...editForm };
    for (const key of ["employee_count", "original_lead_score"]) {
      payload[key] = editForm[key] === "" ? undefined : Number(editForm[key]);
    }
    void run(() => crmApi.updateLead(leadID, payload), "Lead updated.").then(() => setEditing(false));
  }

  function saveDiscovery() {
    void run(() => crmApi.updateLead(leadID, {
      discovery, discovery_verified: verified, qualification_label: qualification || null, priority,
    }), "Qualification and discovery saved.");
  }

  return (
    <>
      <section className="card">
        <div className="card-head">
          <div>
            <button className="btn btn-ghost btn-sm" onClick={onBack}>← Back to leads</button>
            <h3 style={{ marginTop: "0.5rem" }}>{String(lead.company_name)}</h3>
            <p className="muted">{String(lead.lead_number)} · {String(lead.contact_name ?? "No contact")} · {String(lead.email ?? lead.phone ?? "No contact details")}</p>
            <div className="crm-actions" style={{ marginTop: "0.4rem" }}>
              <span className={`badge ${tone(String(lead.status_code))}`}>{String(lead.status_name ?? lead.status_code)}</span>
              <span className={`badge ${lead.score_source === "manual" ? "badge-warning" : "badge-info"}`}>Fit score {scoreLabel(lead)}</span>
              <span className="badge badge-neutral">Engagement score {String(lead.engagement_score ?? 0)}</span>
              <span className="badge badge-neutral">{humanize(String(lead.priority))}</span>
              {lead.email_opt_out && <span className="badge badge-danger">Opted out</span>}
              {lead.email_bounced && <span className="badge badge-danger">Bounced</span>}
              {lead.replied_at && <span className="badge badge-success">Replied {formatDate(String(lead.replied_at))}</span>}
            </div>
          </div>
          <div className="crm-actions">
            <select value={String(lead.status_code)} onChange={(e) => void run(() => crmApi.changeLeadStatus(leadID, e.target.value, reason), "Status updated.")} disabled={busy}>
              {stages.map((s) => <option key={String(s.code)} value={String(s.code)}>{String(s.name)}</option>)}
            </select>
            <input placeholder="Status change reason" value={reason} onChange={(e) => setReason(e.target.value)} />
            <button className="btn btn-ghost btn-sm" disabled={busy} onClick={() => void run(() => crmApi.replyLead(leadID, "Marked as replied"), "Reply recorded; automated follow-ups stopped.")}>Mark replied</button>
            {lead.sequence_paused
              ? <button className="btn btn-ghost btn-sm" disabled={busy} onClick={() => void run(() => crmApi.leadSequence(leadID, "resume"), "Sequence resumed.")}>Resume sequence</button>
              : <button className="btn btn-ghost btn-sm" disabled={busy} onClick={() => void run(() => crmApi.leadSequence(leadID, "pause", "Paused by admin"), "Sequence paused.")}>Pause sequence</button>}
          </div>
        </div>

        <div className="segmented crm-subnav">
          {(["overview", "timeline", "followups", "meetings", "offers", "emails"] as DetailTab[]).map((t) => (
            <button key={t} className={tab === t ? "active" : ""} onClick={() => setTab(t)}>
              {t === "followups" ? "Follow-ups" : t === "emails" ? "Emails & history" : humanize(t)}
            </button>
          ))}
        </div>
      </section>

      {tab === "overview" && (
        <>
          <div className="two-col">
            <section className="card">
              <div className="card-head"><div><h4>Company &amp; contact</h4></div>
                <button className="btn btn-ghost btn-sm" onClick={() => setEditing(!editing)}>{editing ? "Cancel" : "Edit"}</button></div>
              {!editing ? (
                <dl className="crm-dl">
                  <div><dt>Contact</dt><dd>{String(lead.contact_name ?? "—")} {lead.designation ? `· ${lead.designation}` : ""}</dd></div>
                  <div><dt>Email</dt><dd>{String(lead.email ?? "—")}</dd></div>
                  <div><dt>Phone / WhatsApp</dt><dd>{String(lead.phone ?? "—")} / {String(lead.whatsapp ?? "—")}</dd></div>
                  <div><dt>Website</dt><dd>{String(lead.company_website ?? lead.website ?? "—")}</dd></div>
                  <div><dt>Location</dt><dd>{[lead.city, lead.state, lead.country].filter(Boolean).join(", ") || "—"}</dd></div>
                  <div><dt>Business category</dt><dd>{String(lead.business_category ?? "—")}</dd></div>
                  <div><dt>Company size / employees</dt><dd>{String(lead.company_size ?? "—")} / {lead.employee_count == null ? "—" : String(lead.employee_count)}</dd></div>
                  <div><dt>Source</dt><dd>{String(lead.source ?? "—")} {lead.source_url ? <a href={String(lead.source_url)} target="_blank" rel="noreferrer">source URL</a> : null}</dd></div>
                  <div><dt>Original / fit score</dt><dd>{lead.original_lead_score == null ? "—" : String(lead.original_lead_score)} / {String(lead.current_lead_score)} ({String(lead.score_source)})</dd></div>
                  <div><dt>Engagement score</dt><dd>{String(lead.engagement_score ?? 0)} / 100 (tracked actions; separate from company fit)</dd></div>
                  <div><dt>Assigned rep</dt><dd>{String(lead.assigned_to_name ?? "Unassigned")}</dd></div>
                  <div><dt>Created</dt><dd>{dt(String(lead.created_at))}</dd></div>
                  <div><dt>Last contacted</dt><dd>{dt(lead.last_contacted_at ? String(lead.last_contacted_at) : null)}</dd></div>
                  <div><dt>Next follow-up</dt><dd>{dt(lead.next_follow_up_at ? String(lead.next_follow_up_at) : null)}</dd></div>
                  <div><dt>Notes</dt><dd style={{ whiteSpace: "pre-wrap" }}>{String(lead.notes ?? "—")}</dd></div>
                </dl>
              ) : (
                <form className="form-grid" onSubmit={saveEdit}>
                  {(["company_name", "contact_name", "designation", "email", "phone", "whatsapp", "website", "city", "state", "country", "business_category", "company_size", "employee_count", "source", "source_url", "original_lead_score"] as const).map((field) => (
                    <label key={field}>{humanize(field)}
                      <input type={field === "email" ? "email" : ["employee_count", "original_lead_score"].includes(field) ? "number" : "text"}
                        value={editForm[field] ?? ""} onChange={(e) => setEditForm({ ...editForm, [field]: e.target.value })} />
                    </label>
                  ))}
                  <label>Notes<textarea rows={3} value={editForm.notes ?? ""} onChange={(e) => setEditForm({ ...editForm, notes: e.target.value })} /></label>
                  <div className="crm-filter-actions"><button className="btn btn-primary" type="submit" disabled={busy}>Save changes</button></div>
                </form>
              )}
              <div className="inline-form">
                <label>Assign rep<select value={String(lead.assigned_to ?? "")} onChange={(e) => void run(() => crmApi.updateLead(leadID, { assigned_to: e.target.value }), "Assigned.")}>
                  <option value="">Unassigned</option>
                  {reps.map((r) => <option key={String(r.id)} value={String(r.id)}>{String(r.display_name)}</option>)}
                </select></label>
              </div>
            </section>

            <section className="card">
              <div className="card-head"><div><h4>Qualification &amp; discovery</h4><p className="muted">Only confirmed fields earn lead score points.</p></div></div>
              <div className="form-grid">
                <label>Qualification label<select value={qualification} onChange={(e) => setQualification(e.target.value)}>
                  <option value="">Not set</option>
                  {["excellent_fit", "good_fit", "possible_fit", "poor_fit", "not_qualified"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
                </select></label>
                <label>Priority<select value={priority} onChange={(e) => setPriority(e.target.value)}>
                  {["low", "medium", "high", "urgent"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
                </select></label>
              </div>
              <div className="crm-discovery">
                {discoveryDefs.map((field) => {
                  const key = String(field.key);
                  const type = String(field.type ?? "text");
                  return (
                    <div key={key} className="crm-discovery-row">
                      <span>{String(field.label ?? key)}</span>
                      {type === "boolean" ? (
                        <input type="checkbox" checked={Boolean(discovery[key])}
                          onChange={(e) => setDiscovery({ ...discovery, [key]: e.target.checked })} />
                      ) : (
                        <input type={type === "number" ? "number" : "text"} value={String(discovery[key] ?? "")}
                          onChange={(e) => setDiscovery({ ...discovery, [key]: e.target.value })} />
                      )}
                      <label className="inline-check"><input type="checkbox" checked={Boolean(verified[key])}
                        onChange={(e) => setVerified({ ...verified, [key]: e.target.checked })} /> Confirmed</label>
                    </div>
                  );
                })}
              </div>
              <div className="inline-form"><button className="btn btn-primary" onClick={saveDiscovery} disabled={busy}>Save qualification</button></div>

              <h4 style={{ marginTop: "1rem" }}>Lead score</h4>
              <div className="inline-form">
                <label>Manual score (0–100)<input type="number" min={0} max={100} value={manualScore} onChange={(e) => setManualScore(e.target.value)} /></label>
                <button className="btn btn-ghost btn-sm" disabled={busy || manualScore === ""} onClick={() => void run(() => crmApi.scoreLead(leadID, { mode: "manual", manual_score: Number(manualScore) }), "Manual score applied.")}>Set manual score</button>
                <button className="btn btn-ghost btn-sm" disabled={busy} onClick={() => void run(() => crmApi.scoreLead(leadID, { mode: "auto" }), "Score recalculated automatically.")}>Recalculate automatically</button>
              </div>
            </section>
          </div>

          <div className="two-col">
            <section className="card">
              <div className="card-head"><div><h4>Feature requirements</h4><p className="muted">Grouped into the central feature-request database.</p></div></div>
              <div className="table-wrap"><table>
                <thead><tr><th>Feature</th><th>Priority</th><th>Status</th><th>Available</th><th /></tr></thead>
                <tbody>
                  {features.map((f) => (
                    <tr key={String(f.id)}>
                      <td>{String(f.name)}<div className="muted small">{String(f.description ?? "")}</div></td>
                      <td>{humanize(String(f.priority))}</td>
                      <td><span className={`badge ${tone(String(f.current_status))}`}>{humanize(String(f.current_status))}</span></td>
                      <td>{f.available_in_sewio ? "Yes" : "No"}{f.requires_paid_customization ? " · paid customization" : ""}</td>
                      <td><button className="btn btn-danger-ghost btn-sm" onClick={() => void run(() => crmApi.removeLeadFeature(leadID, String(f.id)), "Feature removed from lead.")}>Remove</button></td>
                    </tr>
                  ))}
                </tbody>
              </table></div>
              <form className="form-grid" onSubmit={(e) => { e.preventDefault(); void run(() => crmApi.addLeadFeature(leadID, featureForm), "Feature requirement saved.").then(() => setFeatureForm({ name: "", description: "", business_justification: "", priority: "medium" })); }}>
                <label>Feature name<input required value={featureForm.name} onChange={(e) => setFeatureForm({ ...featureForm, name: e.target.value })} /></label>
                <label>Priority<select value={featureForm.priority} onChange={(e) => setFeatureForm({ ...featureForm, priority: e.target.value })}>
                  {["low", "medium", "high", "urgent"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
                </select></label>
                <label>Description<input value={featureForm.description} onChange={(e) => setFeatureForm({ ...featureForm, description: e.target.value })} /></label>
                <label>Business justification<input value={featureForm.business_justification} onChange={(e) => setFeatureForm({ ...featureForm, business_justification: e.target.value })} /></label>
                <div className="crm-filter-actions"><button className="btn btn-primary btn-sm" type="submit" disabled={busy}>Add feature requirement</button></div>
              </form>
            </section>

            <section className="card">
              <div className="card-head"><div><h4>Conversion &amp; onboarding</h4><p className="muted">Link to the real Sewio tenant. CRM never creates duplicate organizations.</p></div></div>
              <div className="crm-milestones">
                {["first_contacted", "first_response", "demo_completed", "trial_started", "offer_accepted", "account_created", "first_payment_received"].map((key) => (
                  <span key={key} className={`badge ${milestones[key] ? "badge-success" : "badge-neutral"}`}>{humanize(key)}: {milestones[key] ? formatDate(String(milestones[key])) : "—"}</span>
                ))}
              </div>
              {lead.converted_at ? (
                <div className="stack" style={{ marginTop: "0.8rem" }}>
                  <dl className="crm-dl">
                    <div><dt>Tenant</dt><dd>{String((lead.conversion as CRMRecord)?.tenant_name ?? lead.conversion_tenant_id)}</dd></div>
                    <div><dt>Converted</dt><dd>{dt(String(lead.converted_at))}</dd></div>
                    <div><dt>Plan</dt><dd>{String(lead.conversion_plan_name ?? lead.conversion_plan_code ?? "—")}</dd></div>
                    <div><dt>Subscription value</dt><dd>{formatMoney(lead.subscription_value)}</dd></div>
                    <div><dt>Payment status</dt><dd>{humanize(String(lead.payment_status ?? "unknown"))}</dd></div>
                    <div><dt>Acquisition source</dt><dd>{String(lead.acquisition_source ?? lead.source ?? "—")}</dd></div>
                  </dl>
                  <form className="form-grid" onSubmit={(e) => { e.preventDefault(); void run(() => crmApi.updateConversion(leadID, {
                    plan_code: conversionForm.plan_code || undefined,
                    subscription_value: conversionForm.subscription_value === "" ? undefined : Number(conversionForm.subscription_value),
                    payment_status: conversionForm.payment_status, notes: conversionForm.notes || undefined,
                  }), "Conversion updated."); }}>
                    <label>Payment status<select value={conversionForm.payment_status} onChange={(e) => setConversionForm({ ...conversionForm, payment_status: e.target.value })}>
                      {["pending", "paid", "failed", "refunded"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
                    </select></label>
                    <label>Plan<select value={conversionForm.plan_code} onChange={(e) => setConversionForm({ ...conversionForm, plan_code: e.target.value })}>
                      <option value="">Keep current</option>
                      {plans.map((p) => <option key={String(p.code)} value={String(p.code)}>{String(p.name)}</option>)}
                    </select></label>
                    <label>Subscription value<input type="number" value={conversionForm.subscription_value} onChange={(e) => setConversionForm({ ...conversionForm, subscription_value: e.target.value })} /></label>
                    <label>Notes<input value={conversionForm.notes} onChange={(e) => setConversionForm({ ...conversionForm, notes: e.target.value })} /></label>
                    <div className="crm-filter-actions"><button className="btn btn-ghost btn-sm" type="submit" disabled={busy}>Update payment / subscription</button></div>
                  </form>
                </div>
              ) : (
                <form className="form-grid" onSubmit={(e) => { e.preventDefault(); void run(() => crmApi.convertLead(leadID, {
                  tenant_id: conversionForm.tenant_id, plan_code: conversionForm.plan_code || undefined,
                  subscription_value: conversionForm.subscription_value === "" ? undefined : Number(conversionForm.subscription_value),
                  payment_status: conversionForm.payment_status, acquisition_source: conversionForm.acquisition_source,
                  notes: conversionForm.notes || undefined,
                }), "Lead converted and linked to the tenant."); }}>
                  <label>Existing Sewio tenant *<select required value={conversionForm.tenant_id} onChange={(e) => { const id = e.target.value; const tenant = tenants.find((t) => String(t.id) === id); setConversionForm({ ...conversionForm, tenant_id: id, plan_code: String(tenant?.plan_code ?? conversionForm.plan_code) }); }}>
                    <option value="">Select tenant…</option>
                    {tenants.map((t) => <option key={String(t.id)} value={String(t.id)}>{String(t.name)} ({String(t.slug)})</option>)}
                  </select></label>
                  <label>Plan<select value={conversionForm.plan_code} onChange={(e) => setConversionForm({ ...conversionForm, plan_code: e.target.value })}>
                    <option value="">No plan selected</option>
                    {plans.map((p) => <option key={String(p.code)} value={String(p.code)}>{String(p.name)}</option>)}
                  </select></label>
                  <label>Subscription value<input type="number" value={conversionForm.subscription_value} onChange={(e) => setConversionForm({ ...conversionForm, subscription_value: e.target.value })} /></label>
                  <label>Payment status<select value={conversionForm.payment_status} onChange={(e) => setConversionForm({ ...conversionForm, payment_status: e.target.value })}>
                    {["pending", "paid", "failed", "refunded"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
                  </select></label>
                  <label>Acquisition source<input value={conversionForm.acquisition_source} onChange={(e) => setConversionForm({ ...conversionForm, acquisition_source: e.target.value })} /></label>
                  <label>Notes<input value={conversionForm.notes} onChange={(e) => setConversionForm({ ...conversionForm, notes: e.target.value })} /></label>
                  <div className="crm-filter-actions"><button className="btn btn-primary" type="submit" disabled={busy}>Record conversion</button></div>
                </form>
              )}
            </section>
          </div>
        </>
      )}

      {tab === "overview" && (
        <div className="two-col">
          <section className="card">
            <div className="card-head"><div><h4>Signup attribution</h4><p className="muted">Opaque click tokens and email matching; first-touch, last-touch and attributed campaign.</p></div></div>
            <div className="table-wrap"><table>
              <thead><tr><th>Registered email</th><th>Status</th><th>Method</th><th>Source</th><th>Attributed campaign</th><th>Coupon</th><th>Signed up</th></tr></thead>
              <tbody>{((lead.attributions as CRMRecord[] | undefined) ?? []).map((a) => (
                <tr key={String(a.id)}>
                  <td>{String(a.registered_email)}</td>
                  <td><span className={`badge ${tone(String(a.status))}`}>{humanize(String(a.status))}</span></td>
                  <td>{humanize(String(a.match_method))}</td><td>{humanize(String(a.registration_source))}</td>
                  <td>{String(a.attributed_campaign_name ?? "—")}</td><td>{String(a.coupon_code ?? "—")}</td>
                  <td>{dt(String(a.signup_at))}</td>
                </tr>
              ))}
              {((lead.attributions as CRMRecord[] | undefined) ?? []).length === 0 && <tr><td colSpan={7} className="muted">No signup attribution recorded for this lead yet.</td></tr>}
              </tbody>
            </table></div>
          </section>
          <section className="card">
            <div className="card-head"><div><h4>Coupons &amp; redemptions</h4></div></div>
            <div className="table-wrap"><table>
              <thead><tr><th>Coupon</th><th>Campaign</th><th>Status</th><th>Emailed</th><th>Clicked</th><th>Redeemed</th></tr></thead>
              <tbody>{((lead.coupon_assignments as CRMRecord[] | undefined) ?? []).map((a) => (
                <tr key={String(a.id)}>
                  <td><code>{String(a.code)}</code></td><td>{String(a.coupon_campaign_name)}</td>
                  <td><span className={`badge ${tone(String(a.status))}`}>{humanize(String(a.status))}</span></td>
                  <td>{dt(a.emailed_at ? String(a.emailed_at) : null)}</td>
                  <td>{dt(a.clicked_at ? String(a.clicked_at) : null)}</td>
                  <td>{dt(a.redeemed_at ? String(a.redeemed_at) : null)}</td>
                </tr>
              ))}
              {((lead.coupon_assignments as CRMRecord[] | undefined) ?? []).length === 0 && <tr><td colSpan={6} className="muted">No coupons assigned.</td></tr>}
              </tbody>
            </table></div>
            <div className="table-wrap" style={{ marginTop: "0.8rem" }}><table>
              <thead><tr><th>Redemption</th><th>Plan</th><th className="num">Original</th><th className="num">Discount</th><th className="num">Final</th><th>Payment</th><th>Status</th></tr></thead>
              <tbody>{((lead.coupon_redemptions as CRMRecord[] | undefined) ?? []).map((r) => (
                <tr key={String(r.id)}>
                  <td><code>{String(r.coupon_code)}</code><div className="muted small">{String(r.coupon_campaign_name)}</div></td>
                  <td>{String(r.plan_code ?? "—")}</td><td className="num">{formatMoney(r.original_price)}</td>
                  <td className="num">{formatMoney(r.discount_applied)}</td><td className="num">{formatMoney(r.final_price)}</td>
                  <td><span className={`badge ${r.payment_status === "paid" ? "badge-success" : "badge-warning"}`}>{humanize(String(r.payment_status))}</span></td>
                  <td>{humanize(String(r.redemption_status))}</td>
                </tr>
              ))}
              {((lead.coupon_redemptions as CRMRecord[] | undefined) ?? []).length === 0 && <tr><td colSpan={7} className="muted">No coupon redemptions.</td></tr>}
              </tbody>
            </table></div>
          </section>
        </div>
      )}

      {tab === "timeline" && (
        <div className="two-col">
          <section className="card">
            <div className="card-head"><div><h4>Add activity</h4></div></div>
            <form className="form-grid" onSubmit={(e) => { e.preventDefault(); void run(() => crmApi.addLeadActivity(leadID, activityForm), "Activity logged.").then(() => setActivityForm({ activity_type: "note", subject: "", body: "" })); }}>
              <label>Type<select value={activityForm.activity_type} onChange={(e) => setActivityForm({ ...activityForm, activity_type: e.target.value })}>
                {["note", "call", "email", "whatsapp", "meeting", "research", "task", "commercial_discussion"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
              </select></label>
              <label>Subject<input value={activityForm.subject} onChange={(e) => setActivityForm({ ...activityForm, subject: e.target.value })} /></label>
              <label>Details<textarea rows={3} value={activityForm.body} onChange={(e) => setActivityForm({ ...activityForm, body: e.target.value })} /></label>
              <div className="crm-filter-actions"><button className="btn btn-primary btn-sm" type="submit" disabled={busy}>Log activity</button></div>
            </form>
            <h4 style={{ marginTop: "1rem" }}>Status history</h4>
            <div className="crm-timeline">
              {statusHistory.map((h) => (
                <div key={String(h.id)} className="crm-timeline-item">
                  <strong>{humanize(String(h.from_status_code ?? "—"))} → {humanize(String(h.to_status_code))}</strong>
                  <span className="muted small">{dt(String(h.changed_at))} · {String(h.changed_by_name ?? "System")}{h.reason ? ` · ${h.reason}` : ""}</span>
                </div>
              ))}
            </div>
          </section>
          <section className="card">
            <div className="card-head"><div><h4>Communication &amp; activity timeline</h4></div></div>
            <div className="crm-timeline">
              {activities.map((a) => (
                <div key={String(a.id)} className="crm-timeline-item">
                  <div><span className="badge badge-info">{humanize(String(a.activity_type))}</span> <strong>{String(a.subject ?? "")}</strong></div>
                  {a.body ? <p className="small" style={{ whiteSpace: "pre-wrap" }}>{String(a.body)}</p> : null}
                  <span className="muted small">{dt(String(a.occurred_at))} · {String(a.created_by_name ?? "System")}</span>
                </div>
              ))}
              {activities.length === 0 && <p className="muted small">No activities yet.</p>}
            </div>
          </section>
        </div>
      )}

      {tab === "followups" && (
        <div className="two-col">
          <section className="card">
            <div className="card-head"><div><h4>Schedule follow-up</h4></div></div>
            <form className="form-grid" onSubmit={(e) => { e.preventDefault(); const payload = { lead_id: leadID, ...followForm, due_at: new Date(followForm.due_at).toISOString() }; void run(() => crmApi.createFollowUp(payload), "Follow-up scheduled.").then(() => setFollowForm({ type: "email", title: "", due_at: "", notes: "" })); }}>
              <label>Type<select value={followForm.type} onChange={(e) => setFollowForm({ ...followForm, type: e.target.value })}>
                {["email", "phone_call", "whatsapp", "product_demo", "in_person_meeting", "internal_research", "commercial_discussion"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
              </select></label>
              <label>Title<input required value={followForm.title} onChange={(e) => setFollowForm({ ...followForm, title: e.target.value })} /></label>
              <label>Due date &amp; time<input type="datetime-local" required value={followForm.due_at} onChange={(e) => setFollowForm({ ...followForm, due_at: e.target.value })} /></label>
              <label>Notes<input value={followForm.notes} onChange={(e) => setFollowForm({ ...followForm, notes: e.target.value })} /></label>
              <div className="crm-filter-actions"><button className="btn btn-primary btn-sm" type="submit" disabled={busy}>Schedule</button></div>
            </form>
          </section>
          <section className="card">
            <div className="card-head"><div><h4>Follow-up timeline</h4></div></div>
            <div className="table-wrap"><table>
              <thead><tr><th>Due</th><th>Type</th><th>Title</th><th>Status</th><th /></tr></thead>
              <tbody>
                {followUps.map((f) => (
                  <tr key={String(f.id)}>
                    <td>{dt(String(f.due_at))}</td><td>{humanize(String(f.type))}</td>
                    <td>{String(f.title)}<div className="muted small">{String(f.notes ?? "")}</div></td>
                    <td><span className={`badge ${f.status === "completed" ? "badge-success" : f.status === "cancelled" ? "badge-danger" : "badge-warning"}`}>{humanize(String(f.status))}</span></td>
                    <td>{f.status === "open" && <button className="btn btn-ghost btn-sm" disabled={busy} onClick={() => { const outcome = window.prompt("Outcome / notes for completed follow-up", "") ?? ""; void run(() => crmApi.completeFollowUp(String(f.id), outcome), "Follow-up completed."); }}>Complete</button>}</td>
                  </tr>
                ))}
              </tbody>
            </table></div>
          </section>
        </div>
      )}

      {tab === "meetings" && (
        <div className="two-col">
          <section className="card">
            <div className="card-head"><div><h4>Schedule demo / meeting</h4></div></div>
            <form className="form-grid" onSubmit={(e) => { e.preventDefault(); void run(() => crmApi.createMeeting({ lead_id: leadID, ...meetingForm, duration_minutes: Number(meetingForm.duration_minutes) }), "Meeting scheduled; active sequences paused."); }}>
              <label>Title<input value={meetingForm.title} onChange={(e) => setMeetingForm({ ...meetingForm, title: e.target.value })} /></label>
              <label>Date<input type="date" required value={meetingForm.meeting_date} onChange={(e) => setMeetingForm({ ...meetingForm, meeting_date: e.target.value })} /></label>
              <label>Start time<input type="time" required value={meetingForm.start_time} onChange={(e) => setMeetingForm({ ...meetingForm, start_time: e.target.value })} /></label>
              <label>Duration (minutes)<input type="number" min={5} value={meetingForm.duration_minutes} onChange={(e) => setMeetingForm({ ...meetingForm, duration_minutes: e.target.value })} /></label>
              <label>Platform<input value={meetingForm.platform} onChange={(e) => setMeetingForm({ ...meetingForm, platform: e.target.value })} /></label>
              <label>Meeting URL<input value={meetingForm.meeting_url} onChange={(e) => setMeetingForm({ ...meetingForm, meeting_url: e.target.value })} /></label>
              <label>Notes<input value={meetingForm.notes} onChange={(e) => setMeetingForm({ ...meetingForm, notes: e.target.value })} /></label>
              <div className="crm-filter-actions"><button className="btn btn-primary btn-sm" type="submit" disabled={busy}>Schedule meeting</button></div>
            </form>
          </section>
          <section className="card">
            <div className="card-head"><div><h4>Meetings &amp; demonstrations</h4></div></div>
            <div className="table-wrap"><table>
              <thead><tr><th>Date</th><th>Title</th><th>Platform</th><th>Status / outcome</th><th>Complete</th></tr></thead>
              <tbody>
                {meetings.map((m) => (
                  <tr key={String(m.id)}>
                    <td>{formatDate(String(m.meeting_date))} {String(m.start_time ?? "").slice(0, 5)}<div className="muted small">{String(m.duration_minutes)} min</div></td>
                    <td>{String(m.title)}<div className="muted small">{String(m.notes ?? "")}</div></td>
                    <td>{String(m.platform ?? "—")}{m.meeting_url ? <div className="small"><a href={String(m.meeting_url)} target="_blank" rel="noreferrer">Join link</a></div> : null}</td>
                    <td><span className={`badge ${tone(String(m.status))}`}>{humanize(String(m.status))}</span>{m.outcome ? <div className="small">{humanize(String(m.outcome))}</div> : null}</td>
                    <td>{m.status === "scheduled" && (
                      <div className="crm-actions">
                        <select value={meetingOutcomes[String(m.id)] ?? "interested"} onChange={(e) => setMeetingOutcomes({ ...meetingOutcomes, [String(m.id)]: e.target.value })}>
                          {["interested", "needs_more_information", "trial_requested", "offer_requested", "not_interested", "reschedule"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
                        </select>
                        <button className="btn btn-ghost btn-sm" disabled={busy} onClick={() => void run(() => crmApi.completeMeeting(String(m.id), { outcome: meetingOutcomes[String(m.id)] ?? "interested" }), "Meeting completed; follow-up created when appropriate.")}>Complete</button>
                      </div>
                    )}</td>
                  </tr>
                ))}
              </tbody>
            </table></div>
          </section>
        </div>
      )}

      {tab === "offers" && (
        <>
          <section className="card">
            <div className="card-head"><div><h4>Create customised offer</h4><p className="muted">Accepting an offer records a milestone only; it never changes subscription or billing state.</p></div></div>
            <form className="form-grid" onSubmit={(e) => { e.preventDefault(); void run(() => crmApi.createOffer({
              lead_id: leadID, offer_name: offerForm.offer_name, plan_code: offerForm.plan_code || undefined,
              original_price: Number(offerForm.original_price), offered_price: Number(offerForm.offered_price),
              billing_frequency: offerForm.billing_frequency, trial_duration_days: Number(offerForm.trial_duration_days),
              user_count: offerForm.user_count ? Number(offerForm.user_count) : undefined,
              branch_count: offerForm.branch_count ? Number(offerForm.branch_count) : undefined,
              additional_modules: offerForm.additional_modules.split(",").map((m) => m.trim()).filter(Boolean),
              valid_until: offerForm.valid_until || undefined, commercial_notes: offerForm.commercial_notes,
            }), "Offer created.").then(() => setOfferForm({ ...offerForm, offer_name: "", commercial_notes: "" })); }}>
              <label>Offer name *<input required value={offerForm.offer_name} onChange={(e) => setOfferForm({ ...offerForm, offer_name: e.target.value })} /></label>
              <label>Subscription plan<select value={offerForm.plan_code} onChange={(e) => { const plan = plans.find((p) => String(p.code) === e.target.value); setOfferForm({ ...offerForm, plan_code: e.target.value, original_price: plan ? String(plan.price) : offerForm.original_price }); }}>
                <option value="">Custom / no plan</option>
                {plans.map((p) => <option key={String(p.code)} value={String(p.code)}>{String(p.name)} ({formatMoney(p.price)})</option>)}
              </select></label>
              <label>Original price<input type="number" min={0} value={offerForm.original_price} onChange={(e) => setOfferForm({ ...offerForm, original_price: e.target.value })} /></label>
              <label>Offered price<input type="number" min={0} value={offerForm.offered_price} onChange={(e) => setOfferForm({ ...offerForm, offered_price: e.target.value })} /></label>
              <label>Billing frequency<select value={offerForm.billing_frequency} onChange={(e) => setOfferForm({ ...offerForm, billing_frequency: e.target.value })}>
                {["monthly", "quarterly", "semi_annual", "annual", "one_time"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
              </select></label>
              <label>Trial duration (days)<input type="number" min={0} value={offerForm.trial_duration_days} onChange={(e) => setOfferForm({ ...offerForm, trial_duration_days: e.target.value })} /></label>
              <label>Users<input type="number" min={0} value={offerForm.user_count} onChange={(e) => setOfferForm({ ...offerForm, user_count: e.target.value })} /></label>
              <label>Branches / factories<input type="number" min={0} value={offerForm.branch_count} onChange={(e) => setOfferForm({ ...offerForm, branch_count: e.target.value })} /></label>
              <label>Additional modules (comma separated)<input value={offerForm.additional_modules} onChange={(e) => setOfferForm({ ...offerForm, additional_modules: e.target.value })} /></label>
              <label>Valid until<input type="date" value={offerForm.valid_until} onChange={(e) => setOfferForm({ ...offerForm, valid_until: e.target.value })} /></label>
              <label>Commercial notes<input value={offerForm.commercial_notes} onChange={(e) => setOfferForm({ ...offerForm, commercial_notes: e.target.value })} /></label>
              <div className="crm-filter-actions"><button className="btn btn-primary btn-sm" type="submit" disabled={busy}>Create offer</button></div>
            </form>
          </section>
          <section className="card">
            <div className="card-head"><div><h4>Offer history</h4></div></div>
            <div className="table-wrap"><table>
              <thead><tr><th>Offer</th><th>Plan</th><th className="num">Original</th><th className="num">Offered</th><th className="num">Discount</th><th>Valid until</th><th>Status</th><th>Update status</th></tr></thead>
              <tbody>
                {offers.map((o) => (
                  <tr key={String(o.id)}>
                    <td>{String(o.offer_name)}<div className="muted small">{String(o.billing_frequency)} · {String(o.trial_duration_days)}d trial · {String(o.user_count ?? "—")} users · {String(o.branch_count ?? "—")} branches</div></td>
                    <td>{String(o.plan_name ?? o.plan_code ?? "Custom")}</td>
                    <td className="num">{formatMoney(o.original_price)}</td><td className="num">{formatMoney(o.offered_price)}</td>
                    <td className="num">{String(o.discount_percentage ?? 0)}% ({formatMoney(o.discount_amount)})</td>
                    <td>{o.valid_until ? formatDate(String(o.valid_until)) : "—"}</td>
                    <td><span className={`badge ${tone(String(o.status))}`}>{humanize(String(o.status))}</span></td>
                    <td>
                      <div className="crm-actions">
                        {["sent", "viewed", "negotiation", "accepted", "rejected", "expired"].map((status) => (
                          <button key={status} className="btn btn-ghost btn-sm" disabled={busy || o.status === status}
                            onClick={() => void run(() => crmApi.setOfferStatus(String(o.id), status), `Offer marked ${status}.`)}>{humanize(status)}</button>
                        ))}
                      </div>
                    </td>
                  </tr>
                ))}
                {offers.length === 0 && <tr><td colSpan={8} className="muted">No offers yet.</td></tr>}
              </tbody>
            </table></div>
          </section>
        </>
      )}

      {tab === "emails" && (
        <>
          <section className="card">
            <div className="card-head"><div><h4>Campaign participation</h4></div></div>
            <div className="table-wrap"><table>
              <thead><tr><th>Campaign</th><th>Campaign status</th><th>Recipient status</th><th>Step</th><th>Next send</th><th>Stop reason</th></tr></thead>
              <tbody>
                {recipients.map((r) => (
                  <tr key={String(r.id)}>
                    <td>{String(r.campaign_name)}</td><td>{humanize(String(r.campaign_status))}</td>
                    <td><span className={`badge ${tone(String(r.status))}`}>{humanize(String(r.status))}</span></td>
                    <td>{String(r.current_step)}</td><td>{dt(r.next_send_at ? String(r.next_send_at) : null)}</td><td>{String(r.stop_reason ?? "—")}</td>
                  </tr>
                ))}
                {recipients.length === 0 && <tr><td colSpan={6} className="muted">Not enrolled in any campaign.</td></tr>}
              </tbody>
            </table></div>
          </section>
          <section className="card">
            <div className="card-head"><div><h4>Email delivery history</h4></div></div>
            <div className="table-wrap"><table>
              <thead><tr><th>When</th><th>Template</th><th>Subject</th><th>Status</th><th>Provider</th><th>Error</th></tr></thead>
              <tbody>
                {emailLogs.map((l) => (
                  <tr key={String(l.id)}>
                    <td>{dt(String(l.created_at))}</td><td>{String(l.template_key ?? "—")}</td><td>{String(l.subject)}</td>
                    <td><span className={`badge ${tone(String(l.status))}`}>{humanize(String(l.status))}</span></td>
                    <td>{String(l.provider ?? "—")}</td><td className="small">{String(l.last_error ?? "")}</td>
                  </tr>
                ))}
                {emailLogs.length === 0 && <tr><td colSpan={6} className="muted">No emails sent to this lead yet.</td></tr>}
              </tbody>
            </table></div>
          </section>
        </>
      )}
    </>
  );
}

// ---------------------------------------------------------------------------
// Companies
// ---------------------------------------------------------------------------

function CompaniesSection({ notify }: NotifyProps) {
  const [companies, setCompanies] = useState<CRMRecord[]>([]);
  const [search, setSearch] = useState("");
  const [detail, setDetail] = useState<CRMRecord | null>(null);

  async function load() {
    notify.setError(null);
    try { setCompanies((await crmApi.companies(search)).data); }
    catch (err) { notify.setError(errText(err, "Could not load companies.")); }
  }
  useEffect(() => { void load(); }, []); // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <>
      <section className="card">
        <div className="card-head">
          <div><h3>Companies</h3><p className="muted">Normalized company records with linked leads, contacts, offers and meetings.</p></div>
          <div className="crm-actions">
            <input placeholder="Search companies…" value={search} onChange={(e) => setSearch(e.target.value)} />
            <button className="btn btn-ghost btn-sm" onClick={() => void load()}>Search</button>
          </div>
        </div>
        <div className="table-wrap"><table>
          <thead><tr><th>Company</th><th>Location</th><th>Category</th><th>Size</th><th className="num">Leads</th><th className="num">Converted</th><th className="num">Top score</th><th /></tr></thead>
          <tbody>
            {companies.map((c) => (
              <tr key={String(c.id)}>
                <td><strong>{String(c.name)}</strong><div className="muted small">{String(c.website ?? "")}</div></td>
                <td>{[c.city, c.state, c.country].filter(Boolean).join(", ") || "—"}</td>
                <td>{String(c.business_category ?? "—")}</td>
                <td>{String(c.company_size ?? "—")}{c.employee_count != null ? ` · ${String(c.employee_count)} emp` : ""}</td>
                <td className="num">{String(c.lead_count)}</td><td className="num">{String(c.converted_count)}</td><td className="num">{String(c.top_score ?? 0)}</td>
                <td><button className="btn btn-ghost btn-sm" onClick={async () => { try { setDetail((await crmApi.company(String(c.id))).data); } catch (err) { notify.setError(errText(err, "Could not load company.")); } }}>Open</button></td>
              </tr>
            ))}
            {companies.length === 0 && <tr><td colSpan={8} className="muted">No companies yet.</td></tr>}
          </tbody>
        </table></div>
      </section>

      {detail && (
        <section className="card">
          <div className="card-head">
            <div><h4>{String((detail.company as CRMRecord).name)}</h4><p className="muted">{[detail.company.city, detail.company.state, detail.company.country].filter(Boolean).join(", ")}</p></div>
            <button className="btn btn-ghost btn-sm" onClick={() => setDetail(null)}>Close</button>
          </div>
          <div className="two-col">
            <div>
              <h4>Leads</h4>
              <div className="table-wrap"><table>
                <thead><tr><th>Lead</th><th>Contact</th><th>Stage</th><th className="num">Score</th></tr></thead>
                <tbody>{(detail.leads as CRMRecord[]).map((l) => (
                  <tr key={String(l.id)}><td>{String(l.lead_number)}</td><td>{String(l.contact_name ?? "—")}</td>
                    <td><span className={`badge ${tone(String(l.status_code))}`}>{String(l.status_name)}</span></td><td className="num">{String(l.current_lead_score)}</td></tr>
                ))}</tbody>
              </table></div>
              <h4 style={{ marginTop: "1rem" }}>Contacts</h4>
              <div className="table-wrap"><table>
                <thead><tr><th>Name</th><th>Designation</th><th>Email</th><th>Phone</th></tr></thead>
                <tbody>{(detail.contacts as CRMRecord[]).map((c) => (
                  <tr key={String(c.id)}><td>{String(c.name ?? "—")}</td><td>{String(c.designation ?? "—")}</td><td>{String(c.email ?? "—")}</td><td>{String(c.phone ?? "—")}</td></tr>
                ))}</tbody>
              </table></div>
            </div>
            <div>
              <h4>Offers</h4>
              <div className="table-wrap"><table>
                <thead><tr><th>Offer</th><th className="num">Offered</th><th>Status</th><th>Valid until</th></tr></thead>
                <tbody>{(detail.offers as CRMRecord[]).map((o) => (
                  <tr key={String(o.id)}><td>{String(o.offer_name)}</td><td className="num">{formatMoney(o.offered_price)}</td>
                    <td><span className={`badge ${tone(String(o.status))}`}>{humanize(String(o.status))}</span></td><td>{o.valid_until ? formatDate(String(o.valid_until)) : "—"}</td></tr>
                ))}</tbody>
              </table></div>
              <h4 style={{ marginTop: "1rem" }}>Meetings</h4>
              <div className="table-wrap"><table>
                <thead><tr><th>Date</th><th>Title</th><th>Status / outcome</th></tr></thead>
                <tbody>{(detail.meetings as CRMRecord[]).map((m) => (
                  <tr key={String(m.id)}><td>{formatDate(String(m.meeting_date))} {String(m.start_time ?? "").slice(0, 5)}</td><td>{String(m.title)}</td>
                    <td>{humanize(String(m.outcome ?? m.status))}</td></tr>
                ))}</tbody>
              </table></div>
            </div>
          </div>
        </section>
      )}
    </>
  );
}

// ---------------------------------------------------------------------------
// Follow-ups
// ---------------------------------------------------------------------------

const FOLLOW_VIEWS = [
  { key: "today", label: "Today" }, { key: "overdue", label: "Overdue" },
  { key: "upcoming", label: "Upcoming" }, { key: "completed", label: "Completed" },
  { key: "no_next_action", label: "Leads without next action" },
];

function FollowupsSection({ notify }: NotifyProps) {
  const [view, setView] = useState("today");
  const [rows, setRows] = useState<CRMRecord[]>([]);
  const [leads, setLeads] = useState<CRMRecord[]>([]);
  const [form, setForm] = useState({ lead_id: "", type: "email", title: "", due_at: "", notes: "" });

  async function load(nextView = view) {
    notify.setError(null);
    try { setRows((await crmApi.followUps(`view=${encodeURIComponent(nextView)}`)).data); }
    catch (err) { notify.setError(errText(err, "Could not load follow-ups.")); }
  }
  useEffect(() => {
    void load();
    void crmApi.leads("limit=200").then((res) => setLeads(res.data)).catch(() => undefined);
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  async function create(event: FormEvent) {
    event.preventDefault();
    notify.setError(null); notify.setNotice(null);
    try {
      await crmApi.createFollowUp({ ...form, due_at: new Date(form.due_at).toISOString() });
      notify.setNotice("Follow-up created.");
      setForm({ lead_id: "", type: "email", title: "", due_at: "", notes: "" });
      await load();
    } catch (err) { notify.setError(errText(err, "Could not create follow-up.")); }
  }

  async function complete(row: CRMRecord) {
    const outcome = window.prompt("Outcome / notes", "") ?? "";
    try {
      await crmApi.completeFollowUp(String(row.id), outcome);
      notify.setNotice("Follow-up completed.");
      await load();
    } catch (err) { notify.setError(errText(err, "Could not complete follow-up.")); }
  }

  return (
    <>
      <section className="card">
        <div className="card-head"><div><h3>Follow-up management</h3><p className="muted">Today, overdue, upcoming, completed and leads without a next action.</p></div>
          <div className="segmented">
            {FOLLOW_VIEWS.map((v) => <button key={v.key} className={view === v.key ? "active" : ""} onClick={() => { setView(v.key); void load(v.key); }}>{v.label}</button>)}
          </div>
        </div>
        <div className="table-wrap"><table>
          <thead>{view === "no_next_action"
            ? <tr><th>Lead</th><th>Company</th><th>Stage</th><th className="num">Score</th><th>Assigned</th></tr>
            : <tr><th>Due</th><th>Lead</th><th>Company</th><th>Type</th><th>Title</th><th>Assigned</th><th>Status</th><th /></tr>}</thead>
          <tbody>
            {view === "no_next_action" ? rows.map((row) => (
              <tr key={String(row.id)}>
                <td>{String(row.lead_number)}</td><td>{String(row.company_name)}<div className="muted small">{String(row.contact_name ?? "")}</div></td>
                <td><span className={`badge ${tone(String(row.status_code))}`}>{String(row.status_name)}</span></td>
                <td className="num">{String(row.current_lead_score)}</td><td>{String(row.assigned_to_name ?? "Unassigned")}</td>
              </tr>
            )) : rows.map((row) => (
              <tr key={String(row.id)}>
                <td>{dt(String(row.due_at))}</td>
                <td>{String(row.lead_number)}</td><td>{String(row.company_name)}<div className="muted small">{String(row.contact_name ?? "")}</div></td>
                <td>{humanize(String(row.type))}</td><td>{String(row.title)}<div className="muted small">{String(row.notes ?? "")}</div></td>
                <td>{String(row.assigned_to_name ?? "Unassigned")}</td>
                <td><span className={`badge ${row.status === "completed" ? "badge-success" : row.status === "open" ? "badge-warning" : "badge-danger"}`}>{humanize(String(row.status))}</span>{row.outcome ? <div className="small">{String(row.outcome)}</div> : null}</td>
                <td>{row.status === "open" && <button className="btn btn-ghost btn-sm" onClick={() => void complete(row)}>Complete</button>}</td>
              </tr>
            ))}
            {rows.length === 0 && <tr><td colSpan={view === "no_next_action" ? 5 : 8} className="muted">Nothing to show for this view.</td></tr>}
          </tbody>
        </table></div>
      </section>

      <section className="card">
        <div className="card-head"><div><h4>Add follow-up</h4></div></div>
        <form className="form-grid" onSubmit={create}>
          <label>Lead<select required value={form.lead_id} onChange={(e) => setForm({ ...form, lead_id: e.target.value })}>
            <option value="">Select lead…</option>
            {leads.map((l) => <option key={String(l.id)} value={String(l.id)}>{String(l.company_name)} — {String(l.contact_name ?? l.email ?? "")}</option>)}
          </select></label>
          <label>Type<select value={form.type} onChange={(e) => setForm({ ...form, type: e.target.value })}>
            {["email", "phone_call", "whatsapp", "product_demo", "in_person_meeting", "internal_research", "commercial_discussion"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
          </select></label>
          <label>Title<input required value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} /></label>
          <label>Due date &amp; time<input type="datetime-local" required value={form.due_at} onChange={(e) => setForm({ ...form, due_at: e.target.value })} /></label>
          <label>Notes<input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} /></label>
          <div className="crm-filter-actions"><button className="btn btn-primary btn-sm" type="submit">Create follow-up</button></div>
        </form>
      </section>
    </>
  );
}

// ---------------------------------------------------------------------------
// Tasks & Reminders (meetings + reminder overview)
// ---------------------------------------------------------------------------

function TasksSection({ notify }: NotifyProps) {
  const [tasks, setTasks] = useState<Record<string, CRMRecord[]>>({});
  const [meetings, setMeetings] = useState<CRMRecord[]>([]);
  const [leads, setLeads] = useState<CRMRecord[]>([]);
  const [form, setForm] = useState({ lead_id: "", title: "Sewio product demo", meeting_date: "", start_time: "11:00", duration_minutes: "30", platform: "Google Meet", meeting_url: "", notes: "" });

  async function load() {
    notify.setError(null);
    try {
      const [today, overdue, upcoming, completed, meetingsRes] = await Promise.all([
        crmApi.followUps("view=today"), crmApi.followUps("view=overdue"),
        crmApi.followUps("view=upcoming"), crmApi.followUps("view=completed"),
        crmApi.meetings(),
      ]);
      setTasks({ today: today.data, overdue: overdue.data, upcoming: upcoming.data, completed: completed.data });
      setMeetings(meetingsRes.data);
    } catch (err) { notify.setError(errText(err, "Could not load tasks and reminders.")); }
  }
  useEffect(() => { void load(); void crmApi.leads("limit=200").then((r) => setLeads(r.data)).catch(() => undefined); }, []); // eslint-disable-line react-hooks/exhaustive-deps

  async function completeTask(row: CRMRecord) {
    const outcome = window.prompt("Outcome", "") ?? "";
    try { await crmApi.completeFollowUp(String(row.id), outcome); notify.setNotice("Follow-up completed."); await load(); }
    catch (err) { notify.setError(errText(err, "Could not complete task.")); }
  }

  async function scheduleMeeting(event: FormEvent) {
    event.preventDefault();
    try {
      await crmApi.createMeeting({ ...form, duration_minutes: Number(form.duration_minutes) });
      notify.setNotice("Meeting scheduled; active sequences paused.");
      setForm({ ...form, lead_id: "", notes: "" });
      await load();
    } catch (err) { notify.setError(errText(err, "Could not schedule meeting.")); }
  }

  const block = (key: string, title: string) => (
    <section className="card">
      <div className="card-head"><div><h4>{title}</h4></div><span className="badge badge-neutral">{(tasks[key] ?? []).length}</span></div>
      <div className="table-wrap"><table>
        <thead><tr><th>Due</th><th>Lead</th><th>Title</th><th>Type</th><th /></tr></thead>
        <tbody>
          {(tasks[key] ?? []).slice(0, 50).map((row) => (
            <tr key={String(row.id)}>
              <td>{dt(String(row.due_at))}</td><td>{String(row.company_name)}</td><td>{String(row.title)}</td><td>{humanize(String(row.type))}</td>
              <td>{row.status === "open" && <button className="btn btn-ghost btn-sm" onClick={() => void completeTask(row)}>Complete</button>}</td>
            </tr>
          ))}
          {(tasks[key] ?? []).length === 0 && <tr><td colSpan={5} className="muted">None.</td></tr>}
        </tbody>
      </table></div>
    </section>
  );

  return (
    <>
      <p className="muted small">Internal reminders for upcoming and overdue follow-ups are emailed to Super Admin users on the background schedule configured in CRM Settings.</p>
      <div className="crm-chart-grid">
        {block("today", "Today's follow-ups")}
        {block("overdue", "Overdue follow-ups")}
        {block("upcoming", "Upcoming follow-ups")}
        {block("completed", "Completed follow-ups")}
      </div>
      <section className="card">
        <div className="card-head"><div><h4>Schedule meeting / demo</h4></div></div>
        <form className="form-grid" onSubmit={scheduleMeeting}>
          <label>Lead<select required value={form.lead_id} onChange={(e) => setForm({ ...form, lead_id: e.target.value })}>
            <option value="">Select lead…</option>
            {leads.map((l) => <option key={String(l.id)} value={String(l.id)}>{String(l.company_name)}</option>)}
          </select></label>
          <label>Title<input value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} /></label>
          <label>Date<input type="date" required value={form.meeting_date} onChange={(e) => setForm({ ...form, meeting_date: e.target.value })} /></label>
          <label>Start time<input type="time" value={form.start_time} onChange={(e) => setForm({ ...form, start_time: e.target.value })} /></label>
          <label>Duration<input type="number" value={form.duration_minutes} onChange={(e) => setForm({ ...form, duration_minutes: e.target.value })} /></label>
          <label>Platform<input value={form.platform} onChange={(e) => setForm({ ...form, platform: e.target.value })} /></label>
          <label>Meeting URL<input value={form.meeting_url} onChange={(e) => setForm({ ...form, meeting_url: e.target.value })} /></label>
          <label>Notes<input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} /></label>
          <div className="crm-filter-actions"><button className="btn btn-primary btn-sm" type="submit">Schedule meeting</button></div>
        </form>
      </section>
      <section className="card">
        <div className="card-head"><div><h4>Meetings</h4></div></div>
        <div className="table-wrap"><table>
          <thead><tr><th>Date</th><th>Company</th><th>Title</th><th>Assigned</th><th>Status</th><th>Outcome</th></tr></thead>
          <tbody>
            {meetings.map((m) => (
              <tr key={String(m.id)}>
                <td>{formatDate(String(m.meeting_date))} {String(m.start_time ?? "").slice(0, 5)}</td><td>{String(m.company_name)}</td>
                <td>{String(m.title)}</td><td>{String(m.assigned_to_name ?? "—")}</td>
                <td><span className={`badge ${tone(String(m.status))}`}>{humanize(String(m.status))}</span></td>
                <td>{String(m.outcome ?? "—")}</td>
              </tr>
            ))}
          </tbody>
        </table></div>
      </section>
    </>
  );
}

// ---------------------------------------------------------------------------
// Email campaigns & templates
// ---------------------------------------------------------------------------

function CampaignsSection({ notify }: NotifyProps) {
  const [tab, setTab] = useState<"campaigns" | "templates" | "logs" | "suppressions" | "analytics">("campaigns");
  const [campaigns, setCampaigns] = useState<CRMRecord[]>([]);
  const [campaign, setCampaign] = useState<CRMRecord | null>(null);
  const [couponCampaigns, setCouponCampaigns] = useState<CRMRecord[]>([]);
  const [templates, setTemplates] = useState<CRMRecord[]>([]);
  const [logs, setLogs] = useState<CRMRecord[]>([]);
  const [suppressions, setSuppressions] = useState<CRMRecord>({ suppressions: [], unsubscribes: [] });
  const [leads, setLeads] = useState<CRMRecord[]>([]);
  const [settings, setSettings] = useState<CRMRecord>({});
  const [selectedLeads, setSelectedLeads] = useState<Set<string>>(new Set());
  const [leadSearch, setLeadSearch] = useState("");
  const [campaignForm, setCampaignForm] = useState({
    name: "", description: "", timezone: "Asia/Kolkata", daily_limit: "200",
    quiet_hours_start: "20", quiet_hours_end: "8", steps: "",
    coupon_campaign_id: "", open_tracking_enabled: true, click_tracking_enabled: true,
  });
  const [templateForm, setTemplateForm] = useState({ id: "", key: "", name: "", category: "general", subject: "", body: "", active: true });
  const [preview, setPreview] = useState<CRMRecord | null>(null);
  const [previewLead, setPreviewLead] = useState("");
  const [previewCouponCampaign, setPreviewCouponCampaign] = useState("");
  const [testTo, setTestTo] = useState("");
  const [suppressForm, setSuppressForm] = useState({ email: "", reason: "manual", notes: "" });

  async function loadAll() {
    notify.setError(null);
    try {
      const [cfg, c, t, l, s, leadRes, couponRes] = await Promise.all([
        crmApi.settings(), crmApi.campaigns(), crmApi.emailTemplates(), crmApi.emailLogs("limit=200"),
        crmApi.suppressions(), crmApi.leads("limit=200"), crmApi.couponCampaigns(),
      ]);
      setSettings((cfg.data.settings as CRMRecord) ?? {});
      setCampaigns(c.data); setTemplates(t.data); setLogs(l.data); setSuppressions(s.data); setLeads(leadRes.data);
      setCouponCampaigns(couponRes.data);
      setCampaignForm((current) => current.steps ? current : { ...current, steps: JSON.stringify((cfg.data.settings as CRMRecord)?.default_sequence ?? [], null, 2) });
    } catch (err) { notify.setError(errText(err, "Could not load email campaigns.")); }
  }
  useEffect(() => { void loadAll(); }, []); // eslint-disable-line react-hooks/exhaustive-deps

  async function openCampaign(id: string) {
    try { setCampaign((await crmApi.campaign(id)).data); }
    catch (err) { notify.setError(errText(err, "Could not load campaign.")); }
  }

  async function act(id: string, action: "activate" | "pause" | "cancel") {
    notify.setError(null); notify.setNotice(null);
    try {
      await crmApi.campaignAction(id, action);
      notify.setNotice(`Campaign ${action}d.`);
      await loadAll();
      await openCampaign(id);
    } catch (err) { notify.setError(errText(err, `Could not ${action} campaign.`)); }
  }

  async function createCampaign(event: FormEvent) {
    event.preventDefault();
    notify.setError(null); notify.setNotice(null);
    let steps: unknown;
    try { steps = JSON.parse(campaignForm.steps); } catch { notify.setError("Steps must be valid JSON."); return; }
    try {
      const res = await crmApi.createCampaign({
        name: campaignForm.name, description: campaignForm.description, timezone: campaignForm.timezone,
        daily_limit: Number(campaignForm.daily_limit), quiet_hours_start: Number(campaignForm.quiet_hours_start),
        quiet_hours_end: Number(campaignForm.quiet_hours_end), steps,
        lead_ids: Array.from(selectedLeads),
        coupon_campaign_id: campaignForm.coupon_campaign_id || undefined,
        open_tracking_enabled: campaignForm.open_tracking_enabled,
        click_tracking_enabled: campaignForm.click_tracking_enabled,
      });
      notify.setNotice("Campaign saved as draft. Review audience, template and schedule, then explicitly activate it.");
      setCampaign(res.data); setSelectedLeads(new Set()); setCampaignForm({ ...campaignForm, name: "", description: "" });
      await loadAll();
    } catch (err) { notify.setError(errText(err, "Could not create campaign.")); }
  }

  async function saveTemplate(event: FormEvent) {
    event.preventDefault();
    notify.setError(null); notify.setNotice(null);
    try {
      if (templateForm.id) {
        await crmApi.updateEmailTemplate(templateForm.id, {
          name: templateForm.name, category: templateForm.category, subject: templateForm.subject,
          body: templateForm.body, active: templateForm.active,
        });
        notify.setNotice("Template updated.");
      } else {
        await crmApi.createEmailTemplate({
          key: templateForm.key || undefined, name: templateForm.name, category: templateForm.category,
          subject: templateForm.subject, body: templateForm.body, active: templateForm.active,
        });
        notify.setNotice("Template created.");
      }
      setTemplateForm({ id: "", key: "", name: "", category: "general", subject: "", body: "", active: true });
      setTemplates((await crmApi.emailTemplates()).data);
    } catch (err) { notify.setError(errText(err, "Could not save template.")); }
  }

  async function doPreview() {
    if (!templateForm.id) return;
    notify.setError(null);
    try {
      setPreview((await crmApi.previewEmailTemplate(templateForm.id, {
        lead_id: previewLead, coupon_campaign_id: previewCouponCampaign || undefined,
      })).data);
    } catch (err) { notify.setError(errText(err, "Could not preview template.")); }
  }

  async function sendTest() {
    if (!templateForm.id) return;
    notify.setError(null); notify.setNotice(null);
    try {
      await crmApi.testEmailTemplate(templateForm.id, {
        to: testTo, lead_id: previewLead, coupon_campaign_id: previewCouponCampaign || undefined,
      });
      notify.setNotice("Test email sent.");
    } catch (err) { notify.setError(errText(err, "Could not send test email.")); }
  }

  async function addSuppression(event: FormEvent) {
    event.preventDefault();
    try {
      await crmApi.createSuppression(suppressForm);
      notify.setNotice("Suppression added and lead opted out.");
      setSuppressForm({ email: "", reason: "manual", notes: "" });
      setSuppressions((await crmApi.suppressions()).data);
    } catch (err) { notify.setError(errText(err, "Could not add suppression.")); }
  }

  const filteredLeads = useMemo(() => {
    const q = leadSearch.trim().toLowerCase();
    if (!q) return leads;
    return leads.filter((l) => `${l.company_name} ${l.email} ${l.city}`.toLowerCase().includes(q));
  }, [leads, leadSearch]);

  return (
    <>
      <section className="card">
        <div className="card-head">
          <div><h3>Email automation</h3><p className="muted">Templates, campaigns, delivery logs and suppression. Emails are delivered by background workers, never browser timers.</p></div>
          <div className="segmented">
            {(["campaigns", "templates", "logs", "suppressions", "analytics"] as const).map((key) => (
              <button key={key} className={tab === key ? "active" : ""} onClick={() => {
                setTab(key); void loadAll();
                if (key === "campaigns") void crmApi.campaigns().then((r) => setCampaigns(r.data)).catch(() => undefined);
              }}>{key === "analytics" ? "Analytics" : humanize(key)}</button>
            ))}
          </div>
        </div>
      </section>

      {tab === "campaigns" && (
        <>
          <section className="card">
            <div className="card-head"><div><h4>Create campaign (draft)</h4><p className="muted">Importing leads never starts emails. Activation requires an explicit Super Admin action with approved audience, template and schedule.</p></div></div>
            <form className="form-grid" onSubmit={createCampaign}>
              <label>Campaign name *<input required value={campaignForm.name} onChange={(e) => setCampaignForm({ ...campaignForm, name: e.target.value })} /></label>
              <label>Description<input value={campaignForm.description} onChange={(e) => setCampaignForm({ ...campaignForm, description: e.target.value })} /></label>
              <label>Timezone<input value={campaignForm.timezone} onChange={(e) => setCampaignForm({ ...campaignForm, timezone: e.target.value })} /></label>
              <label>Daily send limit<input type="number" min={1} value={campaignForm.daily_limit} onChange={(e) => setCampaignForm({ ...campaignForm, daily_limit: e.target.value })} /></label>
              <label>Quiet hours start (hour)<input type="number" min={0} max={23} value={campaignForm.quiet_hours_start} onChange={(e) => setCampaignForm({ ...campaignForm, quiet_hours_start: e.target.value })} /></label>
              <label>Quiet hours end (hour)<input type="number" min={0} max={23} value={campaignForm.quiet_hours_end} onChange={(e) => setCampaignForm({ ...campaignForm, quiet_hours_end: e.target.value })} /></label>
              <label>Linked coupon campaign (optional)
                <select value={campaignForm.coupon_campaign_id} onChange={(e) => setCampaignForm({ ...campaignForm, coupon_campaign_id: e.target.value })}>
                  <option value="">No coupon</option>
                  {couponCampaigns.map((cc) => <option key={String(cc.id)} value={String(cc.id)}>{String(cc.name)} ({humanize(String(cc.mode))}, {humanize(String(cc.discount_type))})</option>)}
                </select>
              </label>
              <div className="crm-actions">
                <label className="inline-check"><input type="checkbox" checked={campaignForm.open_tracking_enabled} onChange={(e) => setCampaignForm({ ...campaignForm, open_tracking_enabled: e.target.checked })} /> Open tracking pixel</label>
                <label className="inline-check"><input type="checkbox" checked={campaignForm.click_tracking_enabled} onChange={(e) => setCampaignForm({ ...campaignForm, click_tracking_enabled: e.target.checked })} /> Click tracking redirects</label>
              </div>
              <label style={{ gridColumn: "1 / -1" }}>Sequence steps (JSON: step_no, day_offset, template_key)
                <textarea rows={7} value={campaignForm.steps} onChange={(e) => setCampaignForm({ ...campaignForm, steps: e.target.value })} /></label>
              <div style={{ gridColumn: "1 / -1" }}>
                <div className="card-head"><div><h4>Audience ({selectedLeads.size} selected)</h4><p className="muted">Only leads with an email address can receive sequence emails. Suppressed, bounced, opted-out, converted, lost and not-interested leads are excluded or stopped automatically.</p></div>
                  <input placeholder="Filter leads…" value={leadSearch} onChange={(e) => setLeadSearch(e.target.value)} /></div>
                <div className="crm-audience-list">
                  {filteredLeads.map((l) => (
                    <label key={String(l.id)} className="inline-check">
                      <input type="checkbox" checked={selectedLeads.has(String(l.id))} onChange={() => {
                        setSelectedLeads((current) => { const next = new Set(current); if (next.has(String(l.id))) next.delete(String(l.id)); else next.add(String(l.id)); return next; });
                      }} />
                      {String(l.company_name)} · {String(l.email ?? "no email")} · {humanize(String(l.status_name ?? l.status_code))}
                    </label>
                  ))}
                </div>
              </div>
              <div className="crm-filter-actions"><button className="btn btn-primary" type="submit">Save campaign draft</button></div>
            </form>
          </section>

          <section className="card">
            <div className="card-head"><div><h4>Campaigns</h4></div></div>
            <div className="table-wrap"><table>
              <thead><tr><th>Name</th><th>Status</th><th>Timezone</th><th className="num">Recipients</th><th className="num">Active</th><th className="num">Completed</th><th className="num">Sent</th><th /></tr></thead>
              <tbody>
                {campaigns.map((c) => (
                  <tr key={String(c.id)}>
                    <td>{String(c.name)}<div className="muted small">{String(c.description ?? "")}</div></td>
                    <td><span className={`badge ${tone(String(c.status))}`}>{humanize(String(c.status))}</span></td>
                    <td>{String(c.timezone)}</td><td className="num">{String(c.recipient_count)}</td><td className="num">{String(c.active_count)}</td>
                    <td className="num">{String(c.completed_count)}</td><td className="num">{String(c.sent_count)}</td>
                    <td><button className="btn btn-ghost btn-sm" onClick={() => void openCampaign(String(c.id))}>Open</button></td>
                  </tr>
                ))}
                {campaigns.length === 0 && <tr><td colSpan={8} className="muted">No campaigns yet.</td></tr>}
              </tbody>
            </table></div>
          </section>

          {campaign && (
            <section className="card">
              <div className="card-head">
                <div><h4>{String(campaign.name)}</h4>
                  <p className="muted">Status: {humanize(String(campaign.status))} · Approved {dt(campaign.approved_at ? String(campaign.approved_at) : null)} · Activated {dt(campaign.activated_at ? String(campaign.activated_at) : null)}</p></div>
                <div className="crm-actions">
                  {(["activate", "pause", "cancel"] as const).map((action) => (
                    <button key={action} className={`btn btn-sm ${action === "activate" ? "btn-primary" : action === "cancel" ? "btn-danger-ghost" : "btn-ghost"}`}
                      onClick={() => void act(String(campaign.id), action)}>{humanize(action)} campaign</button>
                  ))}
                  <button className="btn btn-ghost btn-sm" onClick={() => setCampaign(null)}>Close</button>
                </div>
              </div>
              <h4>Recipients</h4>
              <div className="table-wrap"><table>
                <thead><tr><th>Lead</th><th>Company</th><th>Email</th><th>Status</th><th className="num">Step</th><th>Next send</th><th>Stop reason</th></tr></thead>
                <tbody>
                  {(campaign.recipients as CRMRecord[]).map((r) => (
                    <tr key={String(r.id)}>
                      <td>{String(r.lead_number)}</td><td>{String(r.company_name)}</td><td>{String(r.email ?? "—")}</td>
                      <td><span className={`badge ${tone(String(r.status))}`}>{humanize(String(r.status))}</span></td>
                      <td className="num">{String(r.current_step)}</td><td>{dt(r.next_send_at ? String(r.next_send_at) : null)}</td><td>{String(r.stop_reason ?? "—")}</td>
                    </tr>
                  ))}
                </tbody>
              </table></div>
              <h4 style={{ marginTop: "1rem" }}>Email logs</h4>
              <div className="table-wrap"><table>
                <thead><tr><th>When</th><th>To</th><th>Template</th><th>Status</th><th>Attempts</th><th>Error</th></tr></thead>
                <tbody>
                  {(campaign.email_logs as CRMRecord[]).map((l) => (
                    <tr key={String(l.id)}>
                      <td>{dt(String(l.created_at))}</td><td>{String(l.to_email)}</td><td>{String(l.template_key ?? "—")}</td>
                      <td><span className={`badge ${tone(String(l.status))}`}>{humanize(String(l.status))}</span></td>
                      <td>{String(l.attempt_count)}</td><td className="small">{String(l.last_error ?? "")}</td>
                    </tr>
                  ))}
                </tbody>
              </table></div>
            </section>
          )}
        </>
      )}

      {tab === "templates" && (
        <div className="two-col">
          <section className="card">
            <div className="card-head"><div><h4>Configured templates</h4></div>
              <button className="btn btn-ghost btn-sm" onClick={() => { setTemplateForm({ id: "", key: "", name: "", category: "general", subject: "", body: "", active: true }); setPreview(null); }}>New template</button></div>
            <div className="table-wrap"><table>
              <thead><tr><th>Template</th><th>Category</th><th>Status</th><th /></tr></thead>
              <tbody>
                {templates.map((t) => (
                  <tr key={String(t.id)}>
                    <td><strong>{String(t.name)}</strong><div className="muted small"><code>{String(t.key)}</code>{t.is_system ? " · system" : ""}</div></td>
                    <td>{String(t.category)}</td>
                    <td><span className={`badge ${t.active ? "badge-success" : "badge-neutral"}`}>{t.active ? "Active" : "Inactive"}</span></td>
                    <td><button className="btn btn-ghost btn-sm" onClick={() => {
                      setTemplateForm({ id: String(t.id), key: String(t.key), name: String(t.name), category: String(t.category), subject: String(t.subject), body: String(t.body), active: Boolean(t.active) });
                      setPreview(null);
                    }}>Edit</button></td>
                  </tr>
                ))}
              </tbody>
            </table></div>
          </section>
          <section className="card">
            <div className="card-head"><div><h4>{templateForm.id ? "Edit template" : "New template"}</h4></div></div>
            <form className="stack" onSubmit={saveTemplate}>
              {!templateForm.id && <label>Key (optional, auto from name)<input value={templateForm.key} onChange={(e) => setTemplateForm({ ...templateForm, key: e.target.value })} placeholder="e.g. follow_up_4" /></label>}
              <label>Name<input required value={templateForm.name} onChange={(e) => setTemplateForm({ ...templateForm, name: e.target.value })} /></label>
              <label>Category<input value={templateForm.category} onChange={(e) => setTemplateForm({ ...templateForm, category: e.target.value })} /></label>
              <label>Subject<input required value={templateForm.subject} onChange={(e) => setTemplateForm({ ...templateForm, subject: e.target.value })} /></label>
              <label>Body<textarea rows={10} required value={templateForm.body} onChange={(e) => setTemplateForm({ ...templateForm, body: e.target.value })} /></label>
              <label className="inline-check"><input type="checkbox" checked={templateForm.active} onChange={(e) => setTemplateForm({ ...templateForm, active: e.target.checked })} /> Active</label>
              <p className="muted small">Variables: {String((settings.template_variables as string[] | undefined)?.map((v) => `{{${v}}}`).join(", ") ?? "")}</p>
              <div className="crm-actions">
                <button className="btn btn-primary" type="submit">Save template</button>
                {templateForm.id && <button className="btn btn-danger-ghost" type="button" onClick={async () => {
                  if (!window.confirm("Deactivate/delete this custom template?")) return;
                  try { await crmApi.deleteEmailTemplate(templateForm.id); notify.setNotice("Template deleted."); setTemplateForm({ id: "", key: "", name: "", category: "general", subject: "", body: "", active: true }); setTemplates((await crmApi.emailTemplates()).data); }
                  catch (err) { notify.setError(errText(err, "Could not delete template.")); }
                }}>Delete custom template</button>}
              </div>
            </form>
            {templateForm.id && (
              <>
                <h4 style={{ marginTop: "1rem" }}>Preview &amp; test</h4>
                <div className="form-grid">
                  <label>Preview for lead<select value={previewLead} onChange={(e) => setPreviewLead(e.target.value)}>
                    <option value="">Sample data</option>
                    {leads.map((l) => <option key={String(l.id)} value={String(l.id)}>{String(l.company_name)}</option>)}
                  </select></label>
                  <label>Coupon campaign (for {"{{coupon_code}}"} variables)
                    <select value={previewCouponCampaign} onChange={(e) => setPreviewCouponCampaign(e.target.value)}>
                      <option value="">None / sample</option>
                      {couponCampaigns.map((cc) => <option key={String(cc.id)} value={String(cc.id)}>{String(cc.name)}</option>)}
                    </select>
                  </label>
                  <label>Test recipient email<input type="email" value={testTo} onChange={(e) => setTestTo(e.target.value)} placeholder="you@company.com" /></label>
                </div>
                <div className="crm-actions" style={{ marginTop: "0.5rem" }}>
                  <button className="btn btn-ghost btn-sm" type="button" onClick={() => void doPreview()}>Preview</button>
                  <button className="btn btn-ghost btn-sm" type="button" disabled={!testTo} onClick={() => void sendTest()}>Send test email</button>
                </div>
                {preview && (
                  <div className="crm-preview">
                    <strong>{String(preview.subject)}</strong>
                    <pre>{String(preview.body_with_footer ?? preview.body)}</pre>
                  </div>
                )}
              </>
            )}
          </section>
        </div>
      )}

      {tab === "logs" && (
        <section className="card">
          <div className="card-head"><div><h4>Email delivery log</h4></div></div>
          <div className="table-wrap"><table>
            <thead><tr><th>When</th><th>Recipient</th><th>Lead / company</th><th>Template</th><th>Status</th><th>Attempts</th><th>Provider</th><th>Error</th><th /></tr></thead>
            <tbody>
              {logs.map((l) => (
                <tr key={String(l.id)}>
                  <td>{dt(String(l.created_at))}</td><td>{String(l.to_email)}</td>
                  <td>{String(l.lead_number ?? "—")} {l.company_name ? `· ${String(l.company_name)}` : ""}</td>
                  <td>{String(l.template_key ?? "—")}</td>
                  <td><span className={`badge ${tone(String(l.status))}`}>{humanize(String(l.status))}</span>{l.sent_at ? <div className="muted small">{dt(String(l.sent_at))}</div> : null}</td>
                  <td>{String(l.attempt_count)}</td><td>{String(l.provider ?? "—")}</td><td className="small">{String(l.last_error ?? "")}</td>
                  <td>
                    {l.status === "sent" && <button className="btn btn-ghost btn-sm" onClick={async () => { try { await crmApi.markEmailDelivered(String(l.id)); notify.setNotice("Marked delivered."); await loadAll(); } catch (err) { notify.setError(errText(err, "Could not mark delivered.")); } }}>Delivered</button>}
                    {l.status !== "bounced" && l.status !== "suppressed" && <button className="btn btn-danger-ghost btn-sm" onClick={async () => { try { await crmApi.bounceEmailLog(String(l.id), "Reported bounce"); notify.setNotice("Bounce recorded and lead suppressed."); await loadAll(); } catch (err) { notify.setError(errText(err, "Could not record bounce.")); } }}>Bounce</button>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table></div>
        </section>
      )}

      {tab === "analytics" && <CampaignAnalyticsPanel />}

      {tab === "suppressions" && (
        <>
          <section className="card">
            <div className="card-head"><div><h4>Suppression list</h4><p className="muted">Unsubscribed, bounced, complained or manually suppressed contacts are never emailed.</p></div></div>
            <form className="inline-form" onSubmit={addSuppression}>
              <label>Email<input type="email" required value={suppressForm.email} onChange={(e) => setSuppressForm({ ...suppressForm, email: e.target.value })} /></label>
              <label>Reason<select value={suppressForm.reason} onChange={(e) => setSuppressForm({ ...suppressForm, reason: e.target.value })}>
                {["manual", "unsubscribe", "bounce", "complaint"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
              </select></label>
              <label>Notes<input value={suppressForm.notes} onChange={(e) => setSuppressForm({ ...suppressForm, notes: e.target.value })} /></label>
              <button className="btn btn-primary btn-sm" type="submit">Add suppression</button>
            </form>
          </section>
          <div className="two-col">
            <section className="card">
              <div className="card-head"><div><h4>Suppressions</h4></div></div>
              <div className="table-wrap"><table>
                <thead><tr><th>Email</th><th>Reason</th><th>Notes</th><th>Added</th><th /></tr></thead>
                <tbody>{((suppressions.suppressions as CRMRecord[] | undefined) ?? []).map((s) => (
                  <tr key={String(s.id)}><td>{String(s.email ?? "—")}</td><td>{humanize(String(s.reason))}</td><td>{String(s.notes ?? "")}</td><td>{dt(String(s.created_at))}</td>
                    <td><button className="btn btn-danger-ghost btn-sm" onClick={async () => { try { await crmApi.deleteSuppression(String(s.id)); notify.setNotice("Suppression removed."); setSuppressions((await crmApi.suppressions()).data); } catch (err) { notify.setError(errText(err, "Could not remove suppression.")); } }}>Remove</button></td></tr>
                ))}</tbody>
              </table></div>
            </section>
            <section className="card">
              <div className="card-head"><div><h4>Unsubscribe records</h4></div></div>
              <div className="table-wrap"><table>
                <thead><tr><th>Email</th><th>Source</th><th>Reason</th><th>When</th></tr></thead>
                <tbody>{((suppressions.unsubscribes as CRMRecord[] | undefined) ?? []).map((u) => (
                  <tr key={String(u.id)}><td>{String(u.email)}</td><td>{String(u.source)}</td><td>{String(u.reason ?? "—")}</td><td>{dt(String(u.created_at))}</td></tr>
                ))}</tbody>
              </table></div>
            </section>
          </div>
        </>
      )}
    </>
  );
}

// ---------------------------------------------------------------------------
// Offers
// ---------------------------------------------------------------------------

function CampaignAnalyticsPanel() {
  const [data, setData] = useState<CRMRecord | null>(null);
  const [options, setOptions] = useState<CRMRecord | null>(null);
  const [campaigns, setCampaigns] = useState<CRMRecord[]>([]);
  const [couponCampaigns, setCouponCampaigns] = useState<CRMRecord[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [filters, setFilters] = useState({
    campaign_id: "", from: "", to: "", city: "", state: "", business_category: "",
    lead_status: "", coupon_campaign_id: "", plan_code: "", assigned_to: "",
  });

  async function load() {
    setError(null);
    try {
      const [analytics, opts, campRes, couponRes] = await Promise.all([
        crmApi.campaignAnalytics(buildQuery(filters)), crmApi.filterOptions(),
        crmApi.campaigns(), crmApi.couponCampaigns(),
      ]);
      setData(analytics.data); setOptions(opts.data);
      setCampaigns(campRes.data); setCouponCampaigns(couponRes.data);
    } catch (err) { setError(errText(err, "Could not load campaign analytics.")); }
  }
  useEffect(() => { void load(); }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const summary = (data?.summary as CRMRecord | undefined) ?? {};
  const rows = (data?.campaigns as CRMRecord[] | undefined) ?? [];
  const plans = (options?.plans as CRMRecord[] | undefined) ?? [];
  const reps = (options?.representatives as CRMRecord[] | undefined) ?? [];

  return (
    <>
      <section className="card">
        <div className="card-head"><div><h3>Campaign analytics</h3><p className="muted">Email performance, engagement (opens are estimated), coupon distribution and conversion/revenue attribution.</p></div></div>
        {error && <div className="alert alert-error">{error}</div>}
        <div className="crm-filter-grid">
          <label>Campaign<select value={filters.campaign_id} onChange={(e) => setFilters({ ...filters, campaign_id: e.target.value })}>
            <option value="">All campaigns</option>
            {campaigns.map((c) => <option key={String(c.id)} value={String(c.id)}>{String(c.name)}</option>)}
          </select></label>
          <label>From date<input type="date" value={filters.from} onChange={(e) => setFilters({ ...filters, from: e.target.value })} /></label>
          <label>To date<input type="date" value={filters.to} onChange={(e) => setFilters({ ...filters, to: e.target.value })} /></label>
          <label>City<select value={filters.city} onChange={(e) => setFilters({ ...filters, city: e.target.value })}>
            <option value="">All cities</option>{((options?.cities as CRMRecord[] | undefined) ?? []).map((c) => <option key={String(c.city)} value={String(c.city)}>{String(c.city)}</option>)}
          </select></label>
          <label>State<select value={filters.state} onChange={(e) => setFilters({ ...filters, state: e.target.value })}>
            <option value="">All states</option>{((options?.states as CRMRecord[] | undefined) ?? []).map((c) => <option key={String(c.state)} value={String(c.state)}>{String(c.state)}</option>)}
          </select></label>
          <label>Industry<select value={filters.business_category} onChange={(e) => setFilters({ ...filters, business_category: e.target.value })}>
            <option value="">All industries</option>{((options?.business_categories as CRMRecord[] | undefined) ?? []).map((c) => <option key={String(c.business_category)} value={String(c.business_category)}>{String(c.business_category)}</option>)}
          </select></label>
          <label>Lead status<select value={filters.lead_status} onChange={(e) => setFilters({ ...filters, lead_status: e.target.value })}>
            <option value="">All stages</option>{((options?.stages as CRMRecord[] | undefined) ?? []).map((s) => <option key={String(s.code)} value={String(s.code)}>{String(s.name)}</option>)}
          </select></label>
          <label>Coupon campaign<select value={filters.coupon_campaign_id} onChange={(e) => setFilters({ ...filters, coupon_campaign_id: e.target.value })}>
            <option value="">All coupon campaigns</option>{couponCampaigns.map((c) => <option key={String(c.id)} value={String(c.id)}>{String(c.name)}</option>)}
          </select></label>
          <label>Subscription plan<select value={filters.plan_code} onChange={(e) => setFilters({ ...filters, plan_code: e.target.value })}>
            <option value="">All plans</option>{plans.map((p) => <option key={String(p.code)} value={String(p.code)}>{String(p.name)}</option>)}
          </select></label>
          <label>Sales rep<select value={filters.assigned_to} onChange={(e) => setFilters({ ...filters, assigned_to: e.target.value })}>
            <option value="">Anyone</option><option value="unassigned">Unassigned</option>
            {reps.map((r) => <option key={String(r.id)} value={String(r.id)}>{String(r.display_name)}</option>)}
          </select></label>
          <div className="crm-filter-actions">
            <button className="btn btn-primary btn-sm" onClick={() => void load()}>Apply filters</button>
            <button className="btn btn-ghost btn-sm" onClick={() => {
              const empty = { campaign_id: "", from: "", to: "", city: "", state: "", business_category: "", lead_status: "", coupon_campaign_id: "", plan_code: "", assigned_to: "" };
              setFilters(empty);
              void crmApi.campaignAnalytics("").then((res) => setData(res.data)).catch((err) => setError(errText(err, "Could not load analytics.")));
            }}>Reset</button>
          </div>
        </div>
        <p className="alert alert-info small" style={{ marginTop: "0.7rem" }}>
          {String(data?.open_metric_note ?? "Open metrics are estimated and are not definitive proof that an email was read.")}
        </p>
      </section>

      <section className="kpi-grid">
        <Kpi label="Emails attempted" value={String(summary.attempted ?? 0)} hint={`${summary.delivered ?? 0} delivered · ${summary.delivery_rate ?? 0}% delivery rate`} />
        <Kpi label="Bounced / failed" value={`${summary.bounced ?? 0} / ${summary.failed ?? 0}`} hint={`${summary.delivery_failure_rate ?? 0}% failure rate · ${summary.deferred ?? 0} deferred`} />
        <Kpi label="Unique opens (estimated)" value={String(summary.unique_opens ?? 0)} hint={`${summary.total_opens ?? 0} total opens · ${summary.unique_open_rate ?? 0}% of delivered`} />
        <Kpi label="Suspected automated opens" value={String(summary.suspected_automated_opens ?? 0)} hint="Privacy proxies / scanners; attribution uncertain" />
        <Kpi label="Unique clicks" value={String(summary.unique_clicks ?? 0)} hint={`${summary.total_clicks ?? 0} total clicks · ${summary.click_through_rate ?? 0}% CTR (delivered)`} />
        <Kpi label="Unsubscribed" value={String(summary.unsubscribed ?? 0)} hint={`${summary.unsubscribe_rate ?? 0}% of delivered`} />
        <Kpi label="Signup conversions" value={String(summary.signup_conversions ?? 0)} hint={`${summary.trial_registrations ?? 0} trials · ${summary.campaign_conversion_rate ?? 0}% of delivered`} />
        <Kpi label="Paying customers" value={String(summary.paying_customers ?? 0)} hint={`${summary.paying_conversion_rate ?? 0}% of signups`} />
        <Kpi label="Coupon performance" value={`${summary.coupon_assignments ?? 0} assigned`} hint={`${summary.coupon_redemptions ?? 0} redeemed · ${summary.successful_coupon_payments ?? 0} paid`} />
        <Kpi label="Revenue attributed" value={formatMoney(summary.revenue_attributed)} hint={`Avg ${formatMoney(summary.average_revenue_per_converted_lead)} per paying customer`} />
      </section>

      <section className="card">
        <div className="card-head"><div><h4>Per-campaign performance</h4><p className="muted">Rates use delivered emails as the engagement/conversion denominator (bounced and undeliverable excluded).</p></div></div>
        <div className="table-wrap"><table>
          <thead><tr>
            <th>Campaign</th><th className="num">Attempted</th><th className="num">Delivered</th><th className="num">Bounced</th>
            <th className="num">Unique opens*</th><th className="num">Total opens*</th><th className="num">Unique clicks</th>
            <th className="num">CTR %</th><th className="num">Unsubs</th><th className="num">Signups</th>
            <th className="num">Trials</th><th className="num">Paying</th><th className="num">Coupons applied</th>
            <th className="num">Coupon payments</th><th className="num">Revenue</th><th className="num">Conversion %</th>
          </tr></thead>
          <tbody>
            {rows.map((r) => (
              <tr key={String(r.campaign_id)}>
                <td>{String(r.campaign_name || r.campaign_id)}</td>
                <td className="num">{String(r.attempted ?? 0)}</td><td className="num">{String(r.delivered ?? 0)}</td>
                <td className="num">{String(r.bounced ?? 0)}</td>
                <td className="num">{String(r.unique_opens ?? 0)}<div className="muted small">{String(r.suspected_automated_opens ?? 0)} auto</div></td>
                <td className="num">{String(r.total_opens ?? 0)}</td><td className="num">{String(r.unique_clicks ?? 0)}</td>
                <td className="num">{String(r.click_through_rate ?? 0)}</td><td className="num">{String(r.unsubscribed ?? 0)}</td>
                <td className="num">{String(r.signup_conversions ?? 0)}</td><td className="num">{String(r.trial_registrations ?? 0)}</td>
                <td className="num">{String(r.paying_customers ?? 0)}</td><td className="num">{String(r.coupons_applied ?? 0)}</td>
                <td className="num">{String(r.successful_coupon_payments ?? 0)}</td>
                <td className="num">{formatMoney(r.revenue_attributed)}</td>
                <td className="num">{String(r.campaign_conversion_rate ?? 0)}</td>
              </tr>
            ))}
            {rows.length === 0 && <tr><td colSpan={16} className="muted">No campaign data for the selected filters.</td></tr>}
          </tbody>
        </table></div>
        <p className="muted small" style={{ marginTop: "0.5rem" }}>* Open metrics are estimated from tracking pixels/provider events; repeated opens may be counted as total opens while unique opens count an email once.</p>
      </section>
    </>
  );
}

function CouponsSection({ notify }: NotifyProps) {
  const [campaigns, setCampaigns] = useState<CRMRecord[]>([]);
  const [coupons, setCoupons] = useState<CRMRecord[]>([]);
  const [redemptions, setRedemptions] = useState<CRMRecord[]>([]);
  const [attributions, setAttributions] = useState<CRMRecord[]>([]);
  const [leads, setLeads] = useState<CRMRecord[]>([]);
  const [options, setOptions] = useState<CRMRecord | null>(null);
  const [detail, setDetail] = useState<CRMRecord | null>(null);
  const [selectedLeads, setSelectedLeads] = useState<Set<string>>(new Set());
  const [leadSearch, setLeadSearch] = useState("");
  const [generated, setGenerated] = useState<CRMRecord[]>([]);
  const [reconcileLeads, setReconcileLeads] = useState<Record<string, string>>({});
  const [validateForm, setValidateForm] = useState({ code: "", plan_code: "starter", email: "" });
  const [validateResult, setValidateResult] = useState<CRMRecord | null>(null);
  const [form, setForm] = useState({
    name: "", description: "", mode: "shared", code_prefix: "", shared_code: "",
    discount_type: "percentage", discount_value: "20", min_purchase_amount: "", max_discount_amount: "",
    applicable_plans: "", applicable_billing_frequencies: "monthly",
    starts_at: "", expires_at: "", max_redemptions: "", max_redemptions_per_customer: "1",
    business_categories: "", cities: "", states: "",
    new_customers_eligible: true, existing_customers_eligible: true,
    discount_duration: "one_time", status: "draft",
  });

  const splitList = (value: string) => value.split(",").map((v) => v.trim()).filter(Boolean);

  async function load() {
    notify.setError(null);
    try {
      const [campRes, couponRes, redemptionRes, attrRes, leadRes, opts] = await Promise.all([
        crmApi.couponCampaigns(), crmApi.coupons(), crmApi.couponRedemptions(),
        crmApi.attributions(), crmApi.leads("limit=200"), crmApi.filterOptions(),
      ]);
      setCampaigns(campRes.data); setCoupons(couponRes.data); setRedemptions(redemptionRes.data);
      setAttributions(attrRes.data); setLeads(leadRes.data); setOptions(opts.data);
      if (detail) {
        const fresh = (await crmApi.couponCampaign(String(detail.id)).catch(() => null))?.data;
        if (fresh) setDetail(fresh);
      }
    } catch (err) { notify.setError(errText(err, "Could not load coupons and promotions.")); }
  }
  useEffect(() => { void load(); }, []); // eslint-disable-line react-hooks/exhaustive-deps

  async function createCampaign(event: FormEvent) {
    event.preventDefault();
    notify.setError(null); notify.setNotice(null);
    const payload: CRMRecord = {
      name: form.name, description: form.description, mode: form.mode, code_prefix: form.code_prefix,
      shared_code: form.mode === "shared" ? form.shared_code : undefined,
      discount_type: form.discount_type, discount_value: form.discount_value,
      min_purchase_amount: form.min_purchase_amount || undefined, max_discount_amount: form.max_discount_amount || undefined,
      applicable_plans: splitList(form.applicable_plans), applicable_billing_frequencies: splitList(form.applicable_billing_frequencies),
      starts_at: form.starts_at || undefined, expires_at: form.expires_at || undefined,
      max_redemptions: form.max_redemptions === "" ? undefined : Number(form.max_redemptions),
      max_redemptions_per_customer: Number(form.max_redemptions_per_customer || "1"),
      eligible_segments: {
        business_categories: splitList(form.business_categories), cities: splitList(form.cities), states: splitList(form.states),
      },
      new_customers_eligible: form.new_customers_eligible, existing_customers_eligible: form.existing_customers_eligible,
      discount_duration: form.discount_duration, status: form.status,
    };
    try {
      const created = await crmApi.createCouponCampaign(payload);
      notify.setNotice(`Coupon campaign "${created.data.name}" created${created.data.shared_coupon_code ? ` with shared code ${created.data.shared_coupon_code}` : ""}.`);
      setForm({ ...form, name: "", description: "", shared_code: "" });
      await load();
    } catch (err) { notify.setError(errText(err, "Could not create coupon campaign.")); }
  }

  async function setStatus(campaign: CRMRecord, status: string) {
    try {
      await crmApi.updateCouponCampaign(String(campaign.id), { status });
      notify.setNotice(`Coupon campaign marked ${status}.`);
      await load();
    } catch (err) { notify.setError(errText(err, "Could not update coupon campaign.")); }
  }

  async function openDetail(id: string) {
    try {
      setDetail((await crmApi.couponCampaign(id)).data);
      setGenerated([]);
      setSelectedLeads(new Set());
    } catch (err) { notify.setError(errText(err, "Could not open coupon campaign.")); }
  }

  async function generateCoupons() {
    if (!detail || selectedLeads.size === 0) return;
    notify.setError(null); notify.setNotice(null);
    try {
      const res = await crmApi.generateCoupons(String(detail.id), { lead_ids: Array.from(selectedLeads) });
      setGenerated((res.data.coupons as CRMRecord[]) ?? []);
      notify.setNotice(`${selectedLeads.size} coupon(s) generated/assigned.`);
      setSelectedLeads(new Set());
      await load();
    } catch (err) { notify.setError(errText(err, "Could not generate coupons.")); }
  }

  async function changeCouponStatus(id: string, status: string) {
    try {
      await crmApi.updateCoupon(id, { status });
      notify.setNotice(`Coupon marked ${status}.`);
      await load();
    } catch (err) { notify.setError(errText(err, "Could not update coupon.")); }
  }

  async function validateCoupon(event: FormEvent) {
    event.preventDefault();
    setValidateResult(null);
    try {
      setValidateResult((await crmApi.validatePublicCoupon(validateForm)).data);
    } catch (err) { notify.setError(errText(err, "Could not validate coupon.")); }
  }

  async function reconcile(attributionID: string) {
    const leadID = reconcileLeads[attributionID];
    if (!leadID) return;
    try {
      await crmApi.reconcileAttribution(attributionID, { lead_id: leadID, reason: "Manually reconciled in Super Admin" });
      notify.setNotice("Attribution reconciled and lead linked.");
      await load();
    } catch (err) { notify.setError(errText(err, "Could not reconcile attribution.")); }
  }

  const filteredLeads = useMemo(() => {
    const q = leadSearch.trim().toLowerCase();
    if (!q) return leads;
    return leads.filter((l) => `${l.company_name} ${l.email} ${l.city}`.toLowerCase().includes(q));
  }, [leads, leadSearch]);
  const plans = (options?.plans as CRMRecord[] | undefined) ?? [];

  return (
    <>
      <section className="card">
        <div className="card-head"><div><h3>Coupons &amp; promotions</h3><p className="muted">Create shared or recipient-specific coupon campaigns, distribute them through CRM emails and track assignment, view, application, redemption and payment separately.</p></div></div>
        <form className="form-grid" onSubmit={createCampaign}>
          <label>Campaign name *<input required value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} /></label>
          <label>Status<select value={form.status} onChange={(e) => setForm({ ...form, status: e.target.value })}>
            {["draft", "active", "paused", "expired", "cancelled"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
          </select></label>
          <label>Generation mode
            <select value={form.mode} onChange={(e) => setForm({ ...form, mode: e.target.value })}>
              <option value="shared">Shared coupon (one code, limited redemptions)</option>
              <option value="unique">Unique coupon per recipient</option>
            </select>
          </label>
          <label>Coupon prefix<input value={form.code_prefix} onChange={(e) => setForm({ ...form, code_prefix: e.target.value })} placeholder="SEWIO" /></label>
          {form.mode === "shared" && <label>Shared code (optional; random if blank)<input value={form.shared_code} onChange={(e) => setForm({ ...form, shared_code: e.target.value })} placeholder="SEWIO20" /></label>}
          <label>Discount type
            <select value={form.discount_type} onChange={(e) => setForm({ ...form, discount_type: e.target.value })}>
              <option value="percentage">Percentage discount</option>
              <option value="fixed">Fixed amount discount</option>
              <option value="free_trial_extension">Free trial extension (days)</option>
              <option value="fixed_intro_price">Fixed introductory subscription price</option>
            </select>
          </label>
          <label>{form.discount_type === "free_trial_extension" ? "Trial extension days *" : form.discount_type === "percentage" ? "Discount % *" : "Discount / intro price (INR) *"}
            <input required value={form.discount_value} onChange={(e) => setForm({ ...form, discount_value: e.target.value })} /></label>
          <label>Minimum purchase amount<input value={form.min_purchase_amount} onChange={(e) => setForm({ ...form, min_purchase_amount: e.target.value })} /></label>
          <label>Maximum discount amount<input value={form.max_discount_amount} onChange={(e) => setForm({ ...form, max_discount_amount: e.target.value })} /></label>
          <label>Applicable plans (comma-separated codes)<input value={form.applicable_plans} onChange={(e) => setForm({ ...form, applicable_plans: e.target.value })} placeholder="starter,growth" /></label>
          <label>Applicable billing frequencies<input value={form.applicable_billing_frequencies} onChange={(e) => setForm({ ...form, applicable_billing_frequencies: e.target.value })} placeholder="monthly,yearly" /></label>
          <label>Start date<input type="date" value={form.starts_at} onChange={(e) => setForm({ ...form, starts_at: e.target.value })} /></label>
          <label>Expiration date<input type="date" value={form.expires_at} onChange={(e) => setForm({ ...form, expires_at: e.target.value })} /></label>
          <label>Maximum total redemptions<input type="number" min={0} value={form.max_redemptions} onChange={(e) => setForm({ ...form, max_redemptions: e.target.value })} /></label>
          <label>Maximum redemptions per customer<input type="number" min={1} value={form.max_redemptions_per_customer} onChange={(e) => setForm({ ...form, max_redemptions_per_customer: e.target.value })} /></label>
          <label>Eligible business categories (comma separated)<input value={form.business_categories} onChange={(e) => setForm({ ...form, business_categories: e.target.value })} placeholder="Garment Manufacturer,Exporter" /></label>
          <label>Eligible cities (comma separated)<input value={form.cities} onChange={(e) => setForm({ ...form, cities: e.target.value })} placeholder="Tiruppur,Coimbatore" /></label>
          <label>Eligible states (comma separated)<input value={form.states} onChange={(e) => setForm({ ...form, states: e.target.value })} /></label>
          <label>Discount duration<select value={form.discount_duration} onChange={(e) => setForm({ ...form, discount_duration: e.target.value })}>
            <option value="one_time">One-time</option>
          </select><small className="muted">Recurring coupon discounts are disabled until renewal billing integration safely re-applies discounts on renewal invoices.</small></label>
          <div className="crm-actions">
            <label className="inline-check"><input type="checkbox" checked={form.new_customers_eligible} onChange={(e) => setForm({ ...form, new_customers_eligible: e.target.checked })} /> New customers eligible</label>
            <label className="inline-check"><input type="checkbox" checked={form.existing_customers_eligible} onChange={(e) => setForm({ ...form, existing_customers_eligible: e.target.checked })} /> Existing customers eligible</label>
          </div>
          <label style={{ gridColumn: "1 / -1" }}>Description<textarea rows={2} value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} /></label>
          <div className="crm-filter-actions"><button className="btn btn-primary" type="submit">Create coupon campaign</button></div>
        </form>
      </section>

      <section className="card">
        <div className="card-head"><div><h4>Validate coupon &amp; preview pricing</h4><p className="muted">Pricing and eligibility are always calculated server-side; frontend never supplies discount amounts.</p></div></div>
        <form className="inline-form" onSubmit={validateCoupon}>
          <label>Coupon code<input required value={validateForm.code} onChange={(e) => setValidateForm({ ...validateForm, code: e.target.value.toUpperCase() })} /></label>
          <label>Plan<select value={validateForm.plan_code} onChange={(e) => setValidateForm({ ...validateForm, plan_code: e.target.value })}>
            {plans.map((p) => <option key={String(p.code)} value={String(p.code)}>{String(p.name)} ({formatMoney(p.price)})</option>)}
          </select></label>
          <label>Email (optional)<input type="email" value={validateForm.email} onChange={(e) => setValidateForm({ ...validateForm, email: e.target.value })} /></label>
          <button className="btn btn-ghost btn-sm" type="submit">Validate</button>
        </form>
        {validateResult && (
          <div className="crm-preview">
            <strong>{validateResult.valid ? "Coupon valid" : `Not valid: ${humanize(String(validateResult.reason))}`}</strong>
            {validateResult.valid && (
              <div className="crm-milestones" style={{ marginTop: "0.4rem" }}>
                <span className="badge badge-info">Code {String(validateResult.coupon_code)}</span>
                <span className="badge badge-neutral">{String(validateResult.discount_label)}</span>
                <span className="badge badge-neutral">Original {formatMoney(validateResult.original_price)}</span>
                <span className="badge badge-success">Discount {formatMoney(validateResult.discount_applied)}</span>
                <span className="badge badge-success">Final {formatMoney(validateResult.final_price)}</span>
                {Number(validateResult.trial_extension_days) > 0 && <span className="badge badge-warning">+{String(validateResult.trial_extension_days)} trial days</span>}
              </div>
            )}
          </div>
        )}
      </section>

      <section className="card">
        <div className="card-head"><div><h4>Coupon campaigns</h4></div></div>
        <div className="table-wrap"><table>
          <thead><tr><th>Campaign</th><th>Mode</th><th>Code</th><th>Discount</th><th>Validity</th><th>Limits</th><th>Status</th><th className="num">Assigned</th><th className="num">Emailed</th><th className="num">Viewed</th><th className="num">Applied</th><th className="num">Redeemed</th><th className="num">Paid</th><th className="num">Revenue</th><th /></tr></thead>
          <tbody>
            {campaigns.map((c) => (
              <tr key={String(c.id)}>
                <td><strong>{String(c.name)}</strong><div className="muted small">{String(c.description ?? "")}</div></td>
                <td>{humanize(String(c.mode))}</td>
                <td>{c.shared_coupon_code ? <code>{String(c.shared_coupon_code)}</code> : <span className="muted small">Unique per lead</span>}</td>
                <td>{humanize(String(c.discount_type))} {String(c.discount_value)}</td>
                <td>{c.starts_at ? formatDate(String(c.starts_at)) : "—"} → {c.expires_at ? formatDate(String(c.expires_at)) : "—"}</td>
                <td className="small">Max {c.max_redemptions ?? "∞"} total · {String(c.max_redemptions_per_customer)}/customer</td>
                <td><span className={`badge ${tone(String(c.status))}`}>{humanize(String(c.status))}</span></td>
                <td className="num">{String(c.assignments ?? 0)}</td><td className="num">{String(c.emailed ?? 0)}</td>
                <td className="num">{String(c.viewed ?? 0)}</td><td className="num">{String(c.applied ?? 0)}</td>
                <td className="num">{String(c.redeemed ?? 0)}</td><td className="num">{String(c.payments_completed ?? 0)}</td>
                <td className="num">{formatMoney(c.revenue)}</td>
                <td><div className="crm-actions">
                  <button className="btn btn-ghost btn-sm" onClick={() => void openDetail(String(c.id))}>Open</button>
                  {c.status !== "active" && <button className="btn btn-ghost btn-sm" onClick={() => void setStatus(c, "active")}>Activate</button>}
                  {c.status === "active" && <button className="btn btn-ghost btn-sm" onClick={() => void setStatus(c, "paused")}>Pause</button>}
                  {c.status !== "cancelled" && <button className="btn btn-danger-ghost btn-sm" onClick={() => void setStatus(c, "cancelled")}>Cancel</button>}
                </div></td>
              </tr>
            ))}
            {campaigns.length === 0 && <tr><td colSpan={15} className="muted">No coupon campaigns yet.</td></tr>}
          </tbody>
        </table></div>
      </section>

      {detail && (
        <section className="card">
          <div className="card-head">
            <div><h4>{String(detail.name)}</h4><p className="muted">{humanize(String(detail.mode))} · {humanize(String(detail.discount_type))} {String(detail.discount_value)} · Status {humanize(String(detail.status))}</p></div>
            <button className="btn btn-ghost btn-sm" onClick={() => { setDetail(null); setGenerated([]); }}>Close</button>
          </div>
          <h4>Generate / assign coupons</h4>
          <input placeholder="Filter leads…" value={leadSearch} onChange={(e) => setLeadSearch(e.target.value)} />
          <div className="crm-audience-list" style={{ marginTop: "0.4rem" }}>
            {filteredLeads.map((l) => (
              <label key={String(l.id)} className="inline-check">
                <input type="checkbox" checked={selectedLeads.has(String(l.id))} onChange={() => {
                  setSelectedLeads((current) => { const next = new Set(current); if (next.has(String(l.id))) next.delete(String(l.id)); else next.add(String(l.id)); return next; });
                }} />
                {String(l.company_name)} · {String(l.email ?? "no email")} · {String(l.lead_number)}
              </label>
            ))}
          </div>
          <div className="inline-form">
            <button className="btn btn-primary btn-sm" disabled={selectedLeads.size === 0} onClick={() => void generateCoupons()}>Generate / assign for {selectedLeads.size} lead(s)</button>
          </div>
          {generated.length > 0 && (
            <div className="crm-preview">
              <strong>Generated coupons</strong>
              <div className="crm-milestones" style={{ marginTop: "0.4rem" }}>
                {generated.map((g) => <span key={String(g.assignment_id)} className="badge badge-info"><code>{String(g.code)}</code> · {String(g.lead_id)}</span>)}
              </div>
            </div>
          )}
          <h4 style={{ marginTop: "1rem" }}>Coupons</h4>
          <div className="table-wrap"><table>
            <thead><tr><th>Code</th><th>Mode</th><th>Assigned lead</th><th>Assignment</th><th>Expires</th><th>Coupon status</th><th>Emailed</th><th>Clicked</th><th>Applied</th><th>Redeemed</th></tr></thead>
            <tbody>{((detail.coupons as CRMRecord[] | undefined) ?? []).map((c) => (
              <tr key={String(c.id)}>
                <td><code>{String(c.code)}</code></td><td>{humanize(String(c.mode))}</td>
                <td>{c.company_name ? `${String(c.company_name)} (${String(c.lead_number)})` : String(c.assigned_to_email ?? "—")}</td>
                <td><span className={`badge ${tone(String(c.assignment_status ?? c.status))}`}>{humanize(String(c.assignment_status ?? c.status))}</span></td>
                <td>{c.expires_at ? formatDate(String(c.expires_at)) : "—"}</td>
                <td>{humanize(String(c.status))}</td>
                <td>{dt(c.emailed_at ? String(c.emailed_at) : null)}</td><td>{dt(c.clicked_at ? String(c.clicked_at) : null)}</td>
                <td>{dt(c.applied_at ? String(c.applied_at) : null)}</td><td>{dt(c.redeemed_at ? String(c.redeemed_at) : null)}</td>
              </tr>
            ))}</tbody>
          </table></div>
          <h4 style={{ marginTop: "1rem" }}>Redemptions for this campaign</h4>
          <div className="table-wrap"><table>
            <thead><tr><th>Code</th><th>Lead</th><th>Tenant</th><th>Plan</th><th className="num">Original</th><th className="num">Discount</th><th className="num">Final</th><th>Payment</th><th>Status</th><th>Applied</th><th>Paid</th></tr></thead>
            <tbody>{((detail.redemptions as CRMRecord[] | undefined) ?? []).map((r) => (
              <tr key={String(r.id)}>
                <td><code>{String(r.coupon_code)}</code></td><td>{String(r.company_name ?? r.lead_number ?? "—")}</td>
                <td>{String(r.tenant_name ?? "—")}</td><td>{String(r.plan_code ?? "—")}</td>
                <td className="num">{formatMoney(r.original_price)}</td><td className="num">{formatMoney(r.discount_applied)}</td>
                <td className="num">{formatMoney(r.final_price)}</td>
                <td><span className={`badge ${r.payment_status === "paid" ? "badge-success" : "badge-warning"}`}>{humanize(String(r.payment_status))}</span></td>
                <td>{humanize(String(r.redemption_status))}</td>
                <td>{dt(String(r.applied_at))}</td><td>{dt(r.payment_completed_at ? String(r.payment_completed_at) : null)}</td>
              </tr>
            ))}</tbody>
          </table></div>
        </section>
      )}

      <section className="card">
        <div className="card-head"><div><h4>All coupons</h4></div></div>
        <div className="table-wrap"><table>
          <thead><tr><th>Code</th><th>Campaign</th><th>Lead</th><th>Status</th><th className="num">Applied</th><th className="num">Redeemed</th><th>Emailed</th><th>Clicked</th><th /></tr></thead>
          <tbody>
            {coupons.map((c) => (
              <tr key={String(c.id)}>
                <td><code>{String(c.code)}</code></td><td>{String(c.coupon_campaign_name)}</td>
                <td>{c.company_name ? String(c.company_name) : String(c.assigned_to_email ?? "Shared / unassigned")}</td>
                <td><span className={`badge ${tone(String(c.status))}`}>{humanize(String(c.status))}</span></td>
                <td className="num">{String(c.redemption_count ?? 0)}</td><td className="num">{String(c.redeemed_count ?? 0)}</td>
                <td>{dt(c.emailed_at ? String(c.emailed_at) : null)}</td><td>{dt(c.clicked_at ? String(c.clicked_at) : null)}</td>
                <td><div className="crm-actions">
                  {c.status !== "revoked" && <button className="btn btn-danger-ghost btn-sm" onClick={() => void changeCouponStatus(String(c.id), "revoked")}>Revoke</button>}
                  {c.status === "revoked" && <button className="btn btn-ghost btn-sm" onClick={() => void changeCouponStatus(String(c.id), "active")}>Reactivate</button>}
                </div></td>
              </tr>
            ))}
            {coupons.length === 0 && <tr><td colSpan={9} className="muted">No coupons generated yet.</td></tr>}
          </tbody>
        </table></div>
      </section>

      <section className="card">
        <div className="card-head"><div><h4>Coupon redemptions</h4><p className="muted">Application, redemption and payment completion are tracked separately.</p></div></div>
        <div className="table-wrap"><table>
          <thead><tr><th>Coupon</th><th>Campaign</th><th>Lead / tenant</th><th>Plan</th><th className="num">Original</th><th className="num">Discount</th><th className="num">Final</th><th>Payment</th><th>Redemption status</th><th>Applied</th><th>Payment completed</th></tr></thead>
          <tbody>
            {redemptions.map((r) => (
              <tr key={String(r.id)}>
                <td><code>{String(r.coupon_code)}</code></td><td>{String(r.coupon_campaign_name)}</td>
                <td>{String(r.company_name ?? r.lead_number ?? "—")}{r.tenant_name ? ` → ${String(r.tenant_name)}` : ""}</td>
                <td>{String(r.plan_code ?? "—")}</td><td className="num">{formatMoney(r.original_price)}</td>
                <td className="num">{formatMoney(r.discount_applied)}</td><td className="num">{formatMoney(r.final_price)}</td>
                <td><span className={`badge ${r.payment_status === "paid" ? "badge-success" : "badge-warning"}`}>{humanize(String(r.payment_status))}</span></td>
                <td>{humanize(String(r.redemption_status))}</td><td>{dt(String(r.applied_at))}</td>
                <td>{dt(r.payment_completed_at ? String(r.payment_completed_at) : null)}</td>
              </tr>
            ))}
            {redemptions.length === 0 && <tr><td colSpan={11} className="muted">No coupon redemptions yet.</td></tr>}
          </tbody>
        </table></div>
      </section>

      <section className="card">
        <div className="card-head"><div><h4>Signup attribution &amp; reconciliation</h4><p className="muted">Opaque click tokens and verified email matching; ambiguous signups are never merged automatically.</p></div></div>
        <div className="table-wrap"><table>
          <thead><tr><th>Registered email</th><th>Status</th><th>Method</th><th>Source</th><th>Lead</th><th>Attributed campaign</th><th>Coupon</th><th>Signed up</th><th>Reconcile</th></tr></thead>
          <tbody>
            {attributions.map((a) => (
              <tr key={String(a.id)}>
                <td>{String(a.registered_email)}</td>
                <td><span className={`badge ${tone(String(a.status))}`}>{humanize(String(a.status))}</span></td>
                <td>{humanize(String(a.match_method))}</td><td>{humanize(String(a.registration_source))}</td>
                <td>{String(a.lead_number ?? "—")}</td><td>{String(a.attributed_campaign_name ?? "—")}</td>
                <td>{String(a.coupon_code ?? "—")}</td><td>{dt(String(a.signup_at))}</td>
                <td>
                  {(a.status === "needs_review" || a.status === "unattributed") && (
                    <div className="crm-actions">
                      <select value={reconcileLeads[String(a.id)] ?? ""} onChange={(e) => setReconcileLeads({ ...reconcileLeads, [String(a.id)]: e.target.value })}>
                        <option value="">Select lead…</option>
                        {leads.map((l) => <option key={String(l.id)} value={String(l.id)}>{String(l.company_name)} — {String(l.lead_number)}</option>)}
                      </select>
                      <button className="btn btn-ghost btn-sm" disabled={!reconcileLeads[String(a.id)]} onClick={() => void reconcile(String(a.id))}>Link</button>
                    </div>
                  )}
                </td>
              </tr>
            ))}
            {attributions.length === 0 && <tr><td colSpan={9} className="muted">No signup attributions yet.</td></tr>}
          </tbody>
        </table></div>
      </section>
    </>
  );
}

function OffersSection({ notify }: NotifyProps) {
  const [offers, setOffers] = useState<CRMRecord[]>([]);
  const [leads, setLeads] = useState<CRMRecord[]>([]);
  const [options, setOptions] = useState<CRMRecord | null>(null);
  const [form, setForm] = useState({ lead_id: "", offer_name: "", plan_code: "", original_price: "3999", offered_price: "3499", billing_frequency: "monthly", trial_duration_days: "14", user_count: "", branch_count: "", additional_modules: "", valid_until: "", commercial_notes: "" });
  const [filter, setFilter] = useState("");

  async function load() {
    notify.setError(null);
    try {
      const [offerRes, leadRes, opts] = await Promise.all([crmApi.offers(filter ? `status=${encodeURIComponent(filter)}` : ""), crmApi.leads("limit=200"), crmApi.filterOptions()]);
      setOffers(offerRes.data); setLeads(leadRes.data); setOptions(opts.data);
    } catch (err) { notify.setError(errText(err, "Could not load offers.")); }
  }
  useEffect(() => { void load(); }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const plans = (options?.plans as CRMRecord[] | undefined) ?? [];

  async function create(event: FormEvent) {
    event.preventDefault();
    try {
      await crmApi.createOffer({
        lead_id: form.lead_id, offer_name: form.offer_name, plan_code: form.plan_code || undefined,
        original_price: Number(form.original_price), offered_price: Number(form.offered_price),
        billing_frequency: form.billing_frequency, trial_duration_days: Number(form.trial_duration_days),
        user_count: form.user_count ? Number(form.user_count) : undefined,
        branch_count: form.branch_count ? Number(form.branch_count) : undefined,
        additional_modules: form.additional_modules.split(",").map((m) => m.trim()).filter(Boolean),
        valid_until: form.valid_until || undefined, commercial_notes: form.commercial_notes,
      });
      notify.setNotice("Offer created.");
      setForm({ ...form, offer_name: "", commercial_notes: "" });
      await load();
    } catch (err) { notify.setError(errText(err, "Could not create offer.")); }
  }

  return (
    <>
      <section className="card">
        <div className="card-head"><div><h3>Offers &amp; pricing</h3><p className="muted">Customised commercial offers with history per company. Acceptance records a sales milestone only.</p></div>
          <div className="crm-actions">
            <select value={filter} onChange={(e) => setFilter(e.target.value)}>
              <option value="">All statuses</option>
              {["draft", "sent", "viewed", "negotiation", "accepted", "rejected", "expired"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
            </select>
            <button className="btn btn-ghost btn-sm" onClick={() => void load()}>Apply</button>
          </div>
        </div>
        <div className="table-wrap"><table>
          <thead><tr><th>Company</th><th>Offer</th><th>Plan</th><th className="num">Original</th><th className="num">Offered</th><th className="num">Discount</th><th>Validity</th><th>Status</th><th>Actions</th></tr></thead>
          <tbody>
            {offers.map((o) => (
              <tr key={String(o.id)}>
                <td>{String(o.company_name)}<div className="muted small">{String(o.lead_number)}</div></td>
                <td>{String(o.offer_name)}<div className="muted small">{String(o.billing_frequency)} · {String(o.trial_duration_days)}d trial</div></td>
                <td>{String(o.plan_name ?? o.plan_code ?? "Custom")}</td>
                <td className="num">{formatMoney(o.original_price)}</td><td className="num">{formatMoney(o.offered_price)}</td>
                <td className="num">{String(o.discount_percentage)}% ({formatMoney(o.discount_amount)})</td>
                <td>{o.valid_until ? formatDate(String(o.valid_until)) : "—"}</td>
                <td><span className={`badge ${tone(String(o.status))}`}>{humanize(String(o.status))}</span></td>
                <td><div className="crm-actions">
                  {["sent", "negotiation", "accepted", "rejected", "expired"].map((status) => (
                    <button key={status} className="btn btn-ghost btn-sm" disabled={o.status === status}
                      onClick={async () => { try { await crmApi.setOfferStatus(String(o.id), status); notify.setNotice(`Offer marked ${status}.`); await load(); } catch (err) { notify.setError(errText(err, "Could not update offer.")); } }}>{status}</button>
                  ))}
                </div></td>
              </tr>
            ))}
            {offers.length === 0 && <tr><td colSpan={9} className="muted">No offers yet.</td></tr>}
          </tbody>
        </table></div>
      </section>
      <section className="card">
        <div className="card-head"><div><h4>Create offer for a lead</h4></div></div>
        <form className="form-grid" onSubmit={create}>
          <label>Lead *<select required value={form.lead_id} onChange={(e) => setForm({ ...form, lead_id: e.target.value })}>
            <option value="">Select lead…</option>
            {leads.map((l) => <option key={String(l.id)} value={String(l.id)}>{String(l.company_name)} — {String(l.lead_number)}</option>)}
          </select></label>
          <label>Offer name *<input required value={form.offer_name} onChange={(e) => setForm({ ...form, offer_name: e.target.value })} /></label>
          <label>Plan<select value={form.plan_code} onChange={(e) => { const plan = plans.find((p) => String(p.code) === e.target.value); setForm({ ...form, plan_code: e.target.value, original_price: plan ? String(plan.price) : form.original_price }); }}>
            <option value="">Custom</option>
            {plans.map((p) => <option key={String(p.code)} value={String(p.code)}>{String(p.name)} ({formatMoney(p.price)})</option>)}
          </select></label>
          <label>Original price<input type="number" value={form.original_price} onChange={(e) => setForm({ ...form, original_price: e.target.value })} /></label>
          <label>Offered price<input type="number" value={form.offered_price} onChange={(e) => setForm({ ...form, offered_price: e.target.value })} /></label>
          <label>Billing frequency<select value={form.billing_frequency} onChange={(e) => setForm({ ...form, billing_frequency: e.target.value })}>
            {["monthly", "quarterly", "semi_annual", "annual", "one_time"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
          </select></label>
          <label>Trial duration (days)<input type="number" value={form.trial_duration_days} onChange={(e) => setForm({ ...form, trial_duration_days: e.target.value })} /></label>
          <label>Users<input type="number" value={form.user_count} onChange={(e) => setForm({ ...form, user_count: e.target.value })} /></label>
          <label>Branches<input type="number" value={form.branch_count} onChange={(e) => setForm({ ...form, branch_count: e.target.value })} /></label>
          <label>Additional modules<input value={form.additional_modules} onChange={(e) => setForm({ ...form, additional_modules: e.target.value })} /></label>
          <label>Valid until<input type="date" value={form.valid_until} onChange={(e) => setForm({ ...form, valid_until: e.target.value })} /></label>
          <label>Commercial notes<input value={form.commercial_notes} onChange={(e) => setForm({ ...form, commercial_notes: e.target.value })} /></label>
          <div className="crm-filter-actions"><button className="btn btn-primary" type="submit">Create offer</button></div>
        </form>
      </section>
    </>
  );
}

// ---------------------------------------------------------------------------
// Feature requests
// ---------------------------------------------------------------------------

function FeaturesSection({ notify }: NotifyProps) {
  const [features, setFeatures] = useState<CRMRecord[]>([]);
  const [form, setForm] = useState({ id: "", name: "", description: "", business_justification: "", priority: "medium", estimated_effort: "", current_status: "requested", available_in_sewio: false, included_in_standard: false, requires_paid_customization: false });

  async function load() {
    notify.setError(null);
    try { setFeatures((await crmApi.featureRequests()).data); }
    catch (err) { notify.setError(errText(err, "Could not load feature requests.")); }
  }
  useEffect(() => { void load(); }, []); // eslint-disable-line react-hooks/exhaustive-deps

  async function save(event: FormEvent) {
    event.preventDefault();
    try {
      if (form.id) {
        await crmApi.updateFeatureRequest(form.id, {
          description: form.description, business_justification: form.business_justification,
          priority: form.priority, estimated_effort: form.estimated_effort, current_status: form.current_status,
          available_in_sewio: form.available_in_sewio, included_in_standard: form.included_in_standard,
          requires_paid_customization: form.requires_paid_customization,
        });
        notify.setNotice("Feature request updated.");
      } else {
        await crmApi.createFeatureRequest({
          name: form.name, description: form.description, business_justification: form.business_justification,
          priority: form.priority, estimated_effort: form.estimated_effort, current_status: form.current_status,
          available_in_sewio: form.available_in_sewio, included_in_standard: form.included_in_standard,
          requires_paid_customization: form.requires_paid_customization,
        });
        notify.setNotice("Feature request saved.");
      }
      setForm({ id: "", name: "", description: "", business_justification: "", priority: "medium", estimated_effort: "", current_status: "requested", available_in_sewio: false, included_in_standard: false, requires_paid_customization: false });
      await load();
    } catch (err) { notify.setError(errText(err, "Could not save feature request.")); }
  }

  return (
    <div className="two-col">
      <section className="card">
        <div className="card-head"><div><h3>Central feature-request database</h3><p className="muted">Grouped by feature name. Ranked by number of requesting customers and open pipeline score to identify features that convert the most prospects.</p></div></div>
        <div className="table-wrap"><table>
          <thead><tr><th>Feature</th><th>Status</th><th>Priority</th><th>Effort</th><th className="num">Requesting</th><th className="num">Converted</th><th className="num">Pipeline score</th><th></th></tr></thead>
          <tbody>
            {features.map((f) => (
              <tr key={String(f.id)}>
                <td><strong>{String(f.name)}</strong><div className="muted small">{String(f.description ?? "")}</div>
                  <div className="small">{f.available_in_sewio ? "Available in Sewio" : "Not available"}{f.included_in_standard ? " · standard" : ""}{f.requires_paid_customization ? " · paid customization" : ""}</div></td>
                <td><span className={`badge ${tone(String(f.current_status))}`}>{humanize(String(f.current_status))}</span></td>
                <td>{humanize(String(f.priority))}</td><td>{String(f.estimated_effort ?? "—")}</td>
                <td className="num">{String(f.requesting_customers)}</td><td className="num">{String(f.converted_customers)}</td><td className="num">{String(f.open_pipeline_score)}</td>
                <td><button className="btn btn-ghost btn-sm" onClick={() => setForm({
                  id: String(f.id), name: String(f.name), description: String(f.description ?? ""),
                  business_justification: String(f.business_justification ?? ""), priority: String(f.priority),
                  estimated_effort: String(f.estimated_effort ?? ""), current_status: String(f.current_status),
                  available_in_sewio: Boolean(f.available_in_sewio), included_in_standard: Boolean(f.included_in_standard),
                  requires_paid_customization: Boolean(f.requires_paid_customization),
                })}>Edit</button></td>
              </tr>
            ))}
            {features.length === 0 && <tr><td colSpan={8} className="muted">No feature requests yet.</td></tr>}
          </tbody>
        </table></div>
      </section>
      <section className="card">
        <div className="card-head"><div><h4>{form.id ? "Edit feature request" : "Add feature request"}</h4></div>
          {form.id && <button className="btn btn-ghost btn-sm" onClick={() => setForm({ id: "", name: "", description: "", business_justification: "", priority: "medium", estimated_effort: "", current_status: "requested", available_in_sewio: false, included_in_standard: false, requires_paid_customization: false })}>Cancel edit</button>}</div>
        <form className="form-grid" onSubmit={save}>
          <label>Feature name *<input required disabled={Boolean(form.id)} value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} /></label>
          <label>Priority<select value={form.priority} onChange={(e) => setForm({ ...form, priority: e.target.value })}>
            {["low", "medium", "high", "urgent"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
          </select></label>
          <label>Status<select value={form.current_status} onChange={(e) => setForm({ ...form, current_status: e.target.value })}>
            {["requested", "under_evaluation", "planned", "in_development", "available", "rejected"].map((v) => <option key={v} value={v}>{humanize(v)}</option>)}
          </select></label>
          <label>Estimated development effort<input value={form.estimated_effort} onChange={(e) => setForm({ ...form, estimated_effort: e.target.value })} placeholder="e.g. 2 weeks" /></label>
          <label style={{ gridColumn: "1 / -1" }}>Description<textarea rows={2} value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} /></label>
          <label style={{ gridColumn: "1 / -1" }}>Business justification<textarea rows={2} value={form.business_justification} onChange={(e) => setForm({ ...form, business_justification: e.target.value })} /></label>
          <label className="inline-check"><input type="checkbox" checked={form.available_in_sewio} onChange={(e) => setForm({ ...form, available_in_sewio: e.target.checked })} /> Available in Sewio</label>
          <label className="inline-check"><input type="checkbox" checked={form.included_in_standard} onChange={(e) => setForm({ ...form, included_in_standard: e.target.checked })} /> Included in standard subscription</label>
          <label className="inline-check"><input type="checkbox" checked={form.requires_paid_customization} onChange={(e) => setForm({ ...form, requires_paid_customization: e.target.checked })} /> Requires paid customization</label>
          <div className="crm-filter-actions"><button className="btn btn-primary" type="submit">{form.id ? "Update feature" : "Save feature"}</button></div>
        </form>
      </section>
    </div>
  );
}

// ---------------------------------------------------------------------------
// CRM Settings
// ---------------------------------------------------------------------------

function SettingsSection({ notify }: NotifyProps) {
  const [form, setForm] = useState({
    timezone: "Asia/Kolkata", quiet_hours_start: "20", quiet_hours_end: "8", daily_send_limit: "200",
    reminder_hours_before: "24", sewio_website: "", default_sequence: "[]", discovery_fields: "[]",
    attribution_model: "last_touch", attribution_window_days: "30", signup_unmatched_action: "record_unattributed",
    tracking_link_ttl_days: "180", open_tracking_enabled: true, automation_rules: "{}",
    crm_event_retention_days: "180", crm_tracking_link_grace_days: "30",
    crm_webhook_receipt_retention_days: "30", crm_automation_log_retention_days: "365",
    crm_internal_notification_retention_days: "90", coupon_pending_redemption_ttl_minutes: "1440",
  });
  const [stages, setStages] = useState<CRMRecord[]>([]);
  const [weights, setWeights] = useState<CRMRecord[]>([]);
  const [engagementWeights, setEngagementWeights] = useState<CRMRecord[]>([]);
  const [stageForm, setStageForm] = useState({ code: "", name: "", sort_order: "150", is_terminal: false });
  const [imports, setImports] = useState<CRMRecord[]>([]);
  const [audit, setAudit] = useState<CRMRecord[]>([]);

  async function load() {
    notify.setError(null);
    try {
      const [cfg, imp, auditRes, engWeights] = await Promise.all([
        crmApi.settings(), crmApi.imports(), crmApi.auditLogs(), crmApi.engagementWeights(),
      ]);
      const s = (cfg.data.settings as CRMRecord) ?? {};
      setForm({
        timezone: String(s.timezone ?? "Asia/Kolkata"), quiet_hours_start: String(s.quiet_hours_start ?? 20),
        quiet_hours_end: String(s.quiet_hours_end ?? 8), daily_send_limit: String(s.daily_send_limit ?? 200),
        reminder_hours_before: String(s.reminder_hours_before ?? 24), sewio_website: String(s.sewio_website ?? ""),
        default_sequence: JSON.stringify(s.default_sequence ?? [], null, 2),
        discovery_fields: JSON.stringify(s.discovery_fields ?? [], null, 2),
        attribution_model: String(s.attribution_model ?? "last_touch"),
        attribution_window_days: String(s.attribution_window_days ?? 30),
        signup_unmatched_action: String(s.signup_unmatched_action ?? "record_unattributed"),
        tracking_link_ttl_days: String(s.tracking_link_ttl_days ?? 180),
        open_tracking_enabled: s.open_tracking_enabled !== false,
        automation_rules: JSON.stringify(s.automation_rules ?? {}, null, 2),
        crm_event_retention_days: String(s.crm_event_retention_days ?? 180),
        crm_tracking_link_grace_days: String(s.crm_tracking_link_grace_days ?? 30),
        crm_webhook_receipt_retention_days: String(s.crm_webhook_receipt_retention_days ?? 30),
        crm_automation_log_retention_days: String(s.crm_automation_log_retention_days ?? 365),
        crm_internal_notification_retention_days: String(s.crm_internal_notification_retention_days ?? 90),
        coupon_pending_redemption_ttl_minutes: String(s.coupon_pending_redemption_ttl_minutes ?? 1440),
      });
      setStages((cfg.data.pipeline_stages as CRMRecord[]) ?? []);
      setWeights((cfg.data.scoring_weights as CRMRecord[]) ?? []);
      setEngagementWeights(engWeights.data);
      setImports(imp.data); setAudit(auditRes.data);
    } catch (err) { notify.setError(errText(err, "Could not load CRM settings.")); }
  }
  useEffect(() => { void load(); }, []); // eslint-disable-line react-hooks/exhaustive-deps

  async function saveSettings(event: FormEvent) {
    event.preventDefault();
    let sequence: unknown; let fields: unknown; let rules: unknown;
    try {
      sequence = JSON.parse(form.default_sequence);
      fields = JSON.parse(form.discovery_fields);
      rules = JSON.parse(form.automation_rules);
    } catch { notify.setError("Default sequence, discovery fields and automation rules must be valid JSON."); return; }
    try {
      await crmApi.updateSettings({
        timezone: form.timezone, quiet_hours_start: Number(form.quiet_hours_start),
        quiet_hours_end: Number(form.quiet_hours_end), daily_send_limit: Number(form.daily_send_limit),
        reminder_hours_before: Number(form.reminder_hours_before), sewio_website: form.sewio_website,
        default_sequence: sequence, discovery_fields: fields,
        attribution_model: form.attribution_model, attribution_window_days: Number(form.attribution_window_days),
        signup_unmatched_action: form.signup_unmatched_action,
        tracking_link_ttl_days: Number(form.tracking_link_ttl_days),
        open_tracking_enabled: form.open_tracking_enabled, automation_rules: rules,
        crm_event_retention_days: Number(form.crm_event_retention_days),
        crm_tracking_link_grace_days: Number(form.crm_tracking_link_grace_days),
        crm_webhook_receipt_retention_days: Number(form.crm_webhook_receipt_retention_days),
        crm_automation_log_retention_days: Number(form.crm_automation_log_retention_days),
        crm_internal_notification_retention_days: Number(form.crm_internal_notification_retention_days),
        coupon_pending_redemption_ttl_minutes: Number(form.coupon_pending_redemption_ttl_minutes),
      });
      notify.setNotice("CRM settings saved.");
      await load();
    } catch (err) { notify.setError(errText(err, "Could not save settings.")); }
  }

  async function saveWeights() {
    try {
      await crmApi.updateWeights(weights.map((w) => ({ factor_key: w.factor_key, weight: Number(w.weight), enabled: Boolean(w.enabled) })));
      notify.setNotice("Scoring weights saved and automatic lead scores recalculated.");
      await load();
    } catch (err) { notify.setError(errText(err, "Could not save scoring weights.")); }
  }

  async function saveEngagementWeights() {
    try {
      await crmApi.updateEngagementWeights(engagementWeights.map((w) => ({ factor_key: w.factor_key, weight: Number(w.weight), enabled: Boolean(w.enabled) })));
      notify.setNotice("Engagement weights saved and lead engagement scores recalculated.");
      await load();
    } catch (err) { notify.setError(errText(err, "Could not save engagement weights.")); }
  }

  async function addStage(event: FormEvent) {
    event.preventDefault();
    try {
      await crmApi.createStage({ ...stageForm, sort_order: Number(stageForm.sort_order) });
      notify.setNotice("Pipeline stage added.");
      setStageForm({ code: "", name: "", sort_order: "150", is_terminal: false });
      await load();
    } catch (err) { notify.setError(errText(err, "Could not add stage.")); }
  }

  async function toggleStage(stage: CRMRecord) {
    try {
      await crmApi.updateStage(String(stage.code), { active: !stage.active });
      notify.setNotice(`Stage ${stage.code} ${stage.active ? "deactivated" : "activated"}.`);
      await load();
    } catch (err) { notify.setError(errText(err, "Could not update stage.")); }
  }

  return (
    <>
      <section className="card">
        <div className="card-head"><div><h3>General CRM settings</h3><p className="muted">Timezone (default Asia/Kolkata), quiet hours, sending limits, reminder lead time, dynamic website variable, default sequence and configurable discovery fields.</p></div></div>
        <form className="form-grid" onSubmit={saveSettings}>
          <label>Timezone<input value={form.timezone} onChange={(e) => setForm({ ...form, timezone: e.target.value })} /></label>
          <label>Sewio website variable<input value={form.sewio_website} onChange={(e) => setForm({ ...form, sewio_website: e.target.value })} placeholder="https://sewio.com" /></label>
          <label>Quiet hours start (0–23)<input type="number" min={0} max={23} value={form.quiet_hours_start} onChange={(e) => setForm({ ...form, quiet_hours_start: e.target.value })} /></label>
          <label>Quiet hours end (0–23)<input type="number" min={0} max={23} value={form.quiet_hours_end} onChange={(e) => setForm({ ...form, quiet_hours_end: e.target.value })} /></label>
          <label>Daily send limit<input type="number" min={1} value={form.daily_send_limit} onChange={(e) => setForm({ ...form, daily_send_limit: e.target.value })} /></label>
          <label>Reminder hours before due<input type="number" min={0} value={form.reminder_hours_before} onChange={(e) => setForm({ ...form, reminder_hours_before: e.target.value })} /></label>
          <label>Attribution model<select value={form.attribution_model} onChange={(e) => setForm({ ...form, attribution_model: e.target.value })}>
            <option value="last_touch">Last touch</option>
            <option value="first_touch">First touch</option>
          </select></label>
          <label>Attribution window (days)<input type="number" min={1} value={form.attribution_window_days} onChange={(e) => setForm({ ...form, attribution_window_days: e.target.value })} /></label>
          <label>Unmatched signup action<select value={form.signup_unmatched_action} onChange={(e) => setForm({ ...form, signup_unmatched_action: e.target.value })}>
            <option value="record_unattributed">Record unattributed registration</option>
            <option value="create_lead">Create new CRM lead</option>
          </select></label>
          <label>Tracking link / pixel TTL (days)<input type="number" min={1} value={form.tracking_link_ttl_days} onChange={(e) => setForm({ ...form, tracking_link_ttl_days: e.target.value })} /></label>
          <label className="inline-check"><input type="checkbox" checked={form.open_tracking_enabled} onChange={(e) => setForm({ ...form, open_tracking_enabled: e.target.checked })} /> Open tracking enabled by default (campaigns can disable it)</label>
          <label>CRM event / click retention (days)<input type="number" min={1} max={3650} value={form.crm_event_retention_days} onChange={(e) => setForm({ ...form, crm_event_retention_days: e.target.value })} /></label>
          <label>Expired link / token grace (days)<input type="number" min={1} max={3650} value={form.crm_tracking_link_grace_days} onChange={(e) => setForm({ ...form, crm_tracking_link_grace_days: e.target.value })} /></label>
          <label>Webhook receipt retention (days)<input type="number" min={1} max={3650} value={form.crm_webhook_receipt_retention_days} onChange={(e) => setForm({ ...form, crm_webhook_receipt_retention_days: e.target.value })} /></label>
          <label>Automation log retention (days)<input type="number" min={1} max={3650} value={form.crm_automation_log_retention_days} onChange={(e) => setForm({ ...form, crm_automation_log_retention_days: e.target.value })} /></label>
          <label>Internal notification retention (days)<input type="number" min={1} max={3650} value={form.crm_internal_notification_retention_days} onChange={(e) => setForm({ ...form, crm_internal_notification_retention_days: e.target.value })} /></label>
          <label>Pending coupon redemption TTL (minutes)<input type="number" min={1} max={525600} value={form.coupon_pending_redemption_ttl_minutes} onChange={(e) => setForm({ ...form, coupon_pending_redemption_ttl_minutes: e.target.value })} /></label>
          <label style={{ gridColumn: "1 / -1" }}>Automation rules (JSON)<textarea rows={7} value={form.automation_rules} onChange={(e) => setForm({ ...form, automation_rules: e.target.value })} /></label>
          <label style={{ gridColumn: "1 / -1" }}>Default sequence steps (JSON)<textarea rows={7} value={form.default_sequence} onChange={(e) => setForm({ ...form, default_sequence: e.target.value })} /></label>
          <label style={{ gridColumn: "1 / -1" }}>Discovery fields (JSON array of key/label/type)<textarea rows={9} value={form.discovery_fields} onChange={(e) => setForm({ ...form, discovery_fields: e.target.value })} /></label>
          <div className="crm-filter-actions"><button className="btn btn-primary" type="submit">Save settings</button></div>
        </form>
      </section>

      <section className="card">
        <div className="card-head"><div><h4>Engagement scoring weights (separate from company-fit score)</h4><p className="muted">Meaningful actions carry stronger weight; email opens carry a deliberately low weight because open tracking is estimated and unreliable.</p></div></div>
        <div className="table-wrap"><table>
          <thead><tr><th>Engagement signal</th><th className="num">Weight</th><th>Enabled</th></tr></thead>
          <tbody>
            {engagementWeights.map((w, idx) => (
              <tr key={String(w.factor_key)}>
                <td><strong>{String(w.label)}</strong><div className="muted small">{String(w.description ?? "")}</div></td>
                <td className="num"><input type="number" min={0} max={100} aria-label={`Engagement weight for ${String(w.label)}`} value={String(w.weight)}
                  onChange={(e) => { const next = [...engagementWeights]; next[idx] = { ...w, weight: e.target.value }; setEngagementWeights(next); }} style={{ width: 80 }} /></td>
                <td><input type="checkbox" aria-label={`Enable engagement signal ${String(w.label)}`} checked={Boolean(w.enabled)}
                  onChange={(e) => { const next = [...engagementWeights]; next[idx] = { ...w, enabled: e.target.checked }; setEngagementWeights(next); }} /></td>
              </tr>
            ))}
          </tbody>
        </table></div>
        <div className="inline-form"><button className="btn btn-primary btn-sm" onClick={() => void saveEngagementWeights()}>Save engagement weights</button></div>
      </section>

      <div className="two-col">
        <section className="card">
          <div className="card-head"><div><h4>Pipeline stages</h4><p className="muted">Configurable lead pipeline. Deactivate stages instead of deleting those in use.</p></div></div>
          <div className="table-wrap"><table>
            <thead><tr><th>Order</th><th>Stage</th><th>Code</th><th>Terminal</th><th>Active</th></tr></thead>
            <tbody>
              {stages.map((s) => (
                <tr key={String(s.code)}>
                  <td>{String(s.sort_order)}</td><td>{String(s.name)}</td><td><code>{String(s.code)}</code></td>
                  <td>{s.is_terminal ? "Yes" : "No"}</td>
                  <td><button className="btn btn-ghost btn-sm" onClick={() => void toggleStage(s)}>{s.active ? "Active" : "Inactive"}</button></td>
                </tr>
              ))}
            </tbody>
          </table></div>
          <form className="form-grid" style={{ marginTop: "0.8rem" }} onSubmit={addStage}>
            <label>Code<input required value={stageForm.code} onChange={(e) => setStageForm({ ...stageForm, code: e.target.value })} placeholder="site_visit" /></label>
            <label>Name<input required value={stageForm.name} onChange={(e) => setStageForm({ ...stageForm, name: e.target.value })} /></label>
            <label>Sort order<input type="number" value={stageForm.sort_order} onChange={(e) => setStageForm({ ...stageForm, sort_order: e.target.value })} /></label>
            <label className="inline-check"><input type="checkbox" checked={stageForm.is_terminal} onChange={(e) => setStageForm({ ...stageForm, is_terminal: e.target.checked })} /> Terminal stage</label>
            <div className="crm-filter-actions"><button className="btn btn-ghost btn-sm" type="submit">Add stage</button></div>
          </form>
        </section>

        <section className="card">
          <div className="card-head"><div><h4>Lead scoring weights</h4><p className="muted">Points are only awarded for confirmed discovery fields or concrete company data.</p></div></div>
          <div className="table-wrap"><table>
            <thead><tr><th>Factor</th><th className="num">Weight</th><th>Enabled</th></tr></thead>
            <tbody>
              {weights.map((w, idx) => (
                <tr key={String(w.factor_key)}>
                  <td><strong>{String(w.label)}</strong><div className="muted small">{String(w.description ?? "")}</div></td>
                  <td className="num"><input type="number" min={0} max={100} aria-label={`Fit weight for ${String(w.label)}`} value={String(w.weight)}
                    onChange={(e) => { const next = [...weights]; next[idx] = { ...w, weight: e.target.value }; setWeights(next); }} style={{ width: 80 }} /></td>
                  <td><input type="checkbox" aria-label={`Enable fit factor ${String(w.label)}`} checked={Boolean(w.enabled)}
                    onChange={(e) => { const next = [...weights]; next[idx] = { ...w, enabled: e.target.checked }; setWeights(next); }} /></td>
                </tr>
              ))}
            </tbody>
          </table></div>
          <div className="inline-form"><button className="btn btn-primary btn-sm" onClick={() => void saveWeights()}>Save scoring weights</button></div>
        </section>
      </div>

      <div className="two-col">
        <section className="card">
          <div className="card-head"><div><h4>Import history</h4></div></div>
          <div className="table-wrap"><table>
            <thead><tr><th>File</th><th>When</th><th>User</th><th>Result</th></tr></thead>
            <tbody>{imports.slice(0, 30).map((i) => (
              <tr key={String(i.id)}><td>{String(i.file_name)}</td><td>{dt(String(i.created_at))}</td><td>{String(i.imported_by_name ?? "—")}</td>
                <td>{humanize(String(i.status))} · +{String(i.imported_rows)} / ~{String(i.updated_rows)} / skip {String(i.skipped_rows)}</td></tr>
            ))}</tbody>
          </table></div>
        </section>
        <AuditLogList rows={audit} />
      </div>
    </>
  );
}
