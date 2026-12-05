import { FormEvent, useEffect, useState } from "react";
import { ApiError, api, complaintApi, Customer, CustomerComplaint, CustomerQualityAnalytics, Me } from "./api";
import { addDaysISO, formatDate, todayISO } from "./format";

export function Complaints({ me }: { me: Me }) {
  const [complaints, setComplaints] = useState<CustomerComplaint[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [analytics, setAnalytics] = useState<CustomerQualityAnalytics | null>(null);
  const [form, setForm] = useState({ customer_id: "", complaint_date: todayISO(), category: "quality", severity: "medium", description: "" });
  const [filter, setFilter] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canEdit = me.permissions.includes("quality.edit");

  async function load() {
    try {
      const [complaintRes, customerRes, analyticsRes] = await Promise.all([
        complaintApi.list(filter), api.customers(), complaintApi.analytics(addDaysISO(-90), todayISO()),
      ]);
      setComplaints(complaintRes.data); setCustomers(customerRes.data); setAnalytics(analyticsRes.data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load complaints."); }
  }
  useEffect(() => { void load(); }, [filter]);

  async function create(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      const result = await complaintApi.create(form);
      setForm({ ...form, description: "" });
      setNotice(`Complaint ${result.data.complaint_number} recorded.`);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record the complaint.");
    }
  }

  async function update(complaint: CustomerComplaint, patch: Record<string, unknown>) {
    setError(null); setNotice(null);
    try { await complaintApi.update(complaint.id, patch); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update the complaint."); }
  }

  return (
    <div className="stack">
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {analytics && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Quality analytics · last 90 days</h3><p className="muted">Complaint categories, severity, repeat customers and return dispositions.</p></div></div>
            <div className="kpi-grid">
              <div className="kpi"><span className="muted small">Complaints</span><strong>{analytics.complaints}</strong></div>
              <div className="kpi"><span className="muted small">Open</span><strong>{analytics.open_complaints}</strong></div>
              <div className="kpi"><span className="muted small">Returns</span><strong>{analytics.returns}</strong></div>
              <div className="kpi"><span className="muted small">Returned qty</span><strong>{analytics.returned_quantity}</strong></div>
            </div>
            <div className="two-col">
              <div><h4>By category</h4><ul className="compact-list">{analytics.by_category.map((row) => <li key={row.category}><span>{row.category}</span><strong>{row.count}</strong></li>)}</ul></div>
              <div><h4>By severity</h4><ul className="compact-list">{analytics.by_severity.map((row) => <li key={row.severity}><span>{row.severity}</span><strong>{row.count}</strong></li>)}</ul></div>
              <div><h4>Top customers</h4><ul className="compact-list">{analytics.top_customers.map((row) => <li key={row.customer_id}><span>{row.customer_name}</span><strong>{row.count}</strong></li>)}</ul></div>
              <div><h4>Return dispositions</h4><ul className="compact-list"><li><span>Restock</span><strong>{analytics.dispositions.restock}</strong></li><li><span>Rework</span><strong>{analytics.dispositions.rework}</strong></li><li><span>Scrap</span><strong>{analytics.dispositions.scrap}</strong></li></ul></div>
            </div>
          </section>
        </>
      )}

      <section className="card">
        <div className="card-head"><div><h3>Customer complaints</h3><p className="muted">{complaints.length} complaint{complaints.length === 1 ? "" : "s"}</p></div>
          <select value={filter} onChange={(event) => setFilter(event.target.value)}>
            <option value="">All statuses</option><option value="open">Open</option><option value="investigating">Investigating</option><option value="resolved">Resolved</option><option value="rejected">Rejected</option>
          </select>
        </div>
        {complaints.length === 0 ? <p className="muted">No complaints recorded.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Complaint</th><th>Customer</th><th>Date</th><th>Category</th><th>Severity</th><th>Status</th><th>Root cause / action</th><th /></tr></thead>
            <tbody>{complaints.map((complaint) => (
              <tr key={complaint.id}>
                <td className="mono">{complaint.complaint_number}<div className="muted small">{complaint.return_number || complaint.order_number || "—"}</div></td>
                <td>{complaint.customer_name}</td><td>{formatDate(complaint.complaint_date)}</td>
                <td>{complaint.category}</td>
                <td><span className={`badge ${complaint.severity === "critical" || complaint.severity === "high" ? "badge-danger" : "badge-warning"}`}>{complaint.severity}</span></td>
                <td><span className={`badge ${complaint.status === "resolved" ? "badge-success" : complaint.status === "rejected" ? "badge-neutral" : "badge-warning"}`}>{complaint.status}</span></td>
                <td className="muted small">{complaint.root_cause ? `${complaint.root_cause}${complaint.corrective_action ? ` · ${complaint.corrective_action}` : ""}` : "—"}</td>
                <td className="row-actions">{canEdit && complaint.status !== "resolved" && <>
                  {complaint.status === "open" && <button className="link small" onClick={() => void update(complaint, { status: "investigating" })}>Investigate</button>}
                  <button className="link small" onClick={() => void update(complaint, { status: "resolved", root_cause: complaint.root_cause || "Under review", corrective_action: complaint.corrective_action || "Corrective action recorded" })}>Resolve</button>
                </>}</td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      {canEdit && (
        <section className="card">
          <div className="card-head"><div><h4>Record complaint</h4><p className="muted">Capture customer feedback and route it to an owner.</p></div></div>
          <form className="stack" onSubmit={create}>
            <div className="form-grid">
              <label>Customer<select value={form.customer_id} onChange={(event) => setForm({ ...form, customer_id: event.target.value })} required>
                <option value="">Select customer</option>{customers.map((customer) => <option key={customer.id} value={customer.id}>{customer.name}</option>)}
              </select></label>
              <label>Date<input type="date" value={form.complaint_date} onChange={(event) => setForm({ ...form, complaint_date: event.target.value })} required /></label>
              <label>Category<select value={form.category} onChange={(event) => setForm({ ...form, category: event.target.value })}>
                <option value="quality">Quality</option><option value="delivery">Delivery</option><option value="quantity">Quantity</option><option value="packaging">Packaging</option><option value="service">Service</option><option value="other">Other</option>
              </select></label>
              <label>Severity<select value={form.severity} onChange={(event) => setForm({ ...form, severity: event.target.value })}>
                <option value="low">Low</option><option value="medium">Medium</option><option value="high">High</option><option value="critical">Critical</option>
              </select></label>
              <label className="span-2">Description<textarea rows={2} value={form.description} onChange={(event) => setForm({ ...form, description: event.target.value })} required /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit">Record complaint</button></div>
          </form>
        </section>
      )}
    </div>
  );
}
