import { FormEvent, useEffect, useState } from "react";
import { api, ApiError, Customer, Sample, SampleRevision, samplesApi } from "./api";
import { formatDate, humanize, statusTone, todayISO } from "./format";

export function ProductionSamples({ canEdit }: { canEdit: boolean }) {
  const [samples, setSamples] = useState<Sample[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [selected, setSelected] = useState<Sample | null>(null);
  const [revisions, setRevisions] = useState<SampleRevision[]>([]);
  const [status, setStatus] = useState("");
  const [search, setSearch] = useState("");
  const [showForm, setShowForm] = useState(false);
  const [notes, setNotes] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [form, setForm] = useState({
    customer_id: "", style_name: "", description: "", requested_date: todayISO(), due_date: "",
  });

  async function load(filterStatus = status, filterSearch = search) {
    setError(null);
    try {
      const [sampleRes, customerRes] = await Promise.all([
        samplesApi.list(filterStatus, filterSearch), api.customers(),
      ]);
      setSamples(sampleRes.data); setCustomers(customerRes.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load samples.");
    }
  }

  useEffect(() => { void load("", ""); }, []);

  async function openSample(id: string) {
    setError(null);
    try {
      const detail = (await samplesApi.get(id)).data;
      setSelected(detail.sample); setRevisions(detail.revisions); setNotes("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not open the sample.");
    }
  }

  async function createSample(event: FormEvent) {
    event.preventDefault(); setBusy(true); setError(null); setNotice(null);
    try {
      const created = (await samplesApi.create({
        customer_id: form.customer_id || undefined,
        style_name: form.style_name,
        description: form.description,
        requested_date: form.requested_date,
        due_date: form.due_date || undefined,
      })).data;
      setNotice(`${created.sample_number} requested.`);
      setForm({ customer_id: "", style_name: "", description: "", requested_date: todayISO(), due_date: "" });
      setShowForm(false);
      await load();
      await openSample(created.id);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the sample.");
    } finally { setBusy(false); }
  }

  async function refreshSelected(id: string) {
    await load();
    await openSample(id);
  }

  async function submitRevision() {
    if (!selected) return;
    setBusy(true); setError(null); setNotice(null);
    try {
      await samplesApi.submit(selected.id);
      setNotice(`Revision ${selected.current_revision} submitted for approval.`);
      await refreshSelected(selected.id);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not submit the sample.");
    } finally { setBusy(false); }
  }

  async function decide(decision: "approve" | "reject") {
    if (!selected) return;
    if (decision === "reject" && !notes.trim()) {
      setError("Add reviewer notes before rejecting a sample.");
      return;
    }
    setBusy(true); setError(null); setNotice(null);
    try {
      await samplesApi.decide(selected.id, decision, notes);
      setNotice(decision === "approve" ? "Sample approved." : "Sample rejected — start a revision to resubmit.");
      await refreshSelected(selected.id);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record the decision.");
    } finally { setBusy(false); }
  }

  async function addRevision() {
    if (!selected) return;
    setBusy(true); setError(null); setNotice(null);
    try {
      const result = await samplesApi.addRevision(selected.id, notes);
      setNotice(`Revision ${result.data.revision_number} started.`);
      await refreshSelected(selected.id);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not start a revision.");
    } finally { setBusy(false); }
  }

  const canRevise = selected && !["approved", "cancelled"].includes(selected.status);
  const canSubmit = canRevise && ["requested", "in_development", "rejected"].includes(selected?.status ?? "");
  const canDecide = selected?.status === "submitted";

  return (
    <div className="page-stack">
      <section className="card">
        <div className="card-head">
          <div><h3>Samples and development</h3><p className="muted">Track sample requests from first prototype through approval and revisions.</p></div>
          {canEdit && <button className="btn btn-primary" onClick={() => setShowForm((value) => !value)}>{showForm ? "Close" : "New sample request"}</button>}
        </div>
        {error && <div className="alert alert-error" role="alert">{error}</div>}
        {notice && <div className="alert alert-success">{notice}</div>}
        {showForm && canEdit && (
          <form className="inline-form" onSubmit={createSample}>
            <label>Style<input value={form.style_name} onChange={(event) => setForm({ ...form, style_name: event.target.value })} placeholder="Autumn kurta" required /></label>
            <label>Customer<select value={form.customer_id} onChange={(event) => setForm({ ...form, customer_id: event.target.value })}>
              <option value="">No customer</option>
              {customers.map((customer) => <option key={customer.id} value={customer.id}>{customer.name}</option>)}
            </select></label>
            <label>Requested<input type="date" value={form.requested_date} onChange={(event) => setForm({ ...form, requested_date: event.target.value })} /></label>
            <label>Due<input type="date" value={form.due_date} onChange={(event) => setForm({ ...form, due_date: event.target.value })} /></label>
            <label className="grow">Brief<input value={form.description} onChange={(event) => setForm({ ...form, description: event.target.value })} placeholder="Fabric, colours, trims" /></label>
            <button className="btn btn-primary" type="submit" disabled={busy}>Create request</button>
          </form>
        )}
        <div className="inline-form">
          <label>Status<select value={status} onChange={(event) => { setStatus(event.target.value); void load(event.target.value, search); }}>
            <option value="">All statuses</option>
            {["requested", "in_development", "submitted", "approved", "rejected", "cancelled"].map((value) => <option key={value} value={value}>{humanize(value)}</option>)}
          </select></label>
          <label className="grow">Search<input value={search} onChange={(event) => setSearch(event.target.value)} onKeyDown={(event) => { if (event.key === "Enter") void load(status, search); }} placeholder="Style, number or customer" /></label>
          <button className="btn btn-ghost" type="button" onClick={() => void load(status, search)}>Search</button>
        </div>
        {samples.length === 0 ? <p className="muted">No sample requests yet.</p> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Sample</th><th>Style</th><th>Customer</th><th>Status</th><th className="num">Revision</th><th>Due</th><th /></tr></thead>
            <tbody>{samples.map((sample) => (
              <tr key={sample.id}>
                <td>{sample.sample_number}</td>
                <td>{sample.style_name}</td>
                <td>{sample.customer_name ?? "—"}</td>
                <td><span className={`badge ${statusTone(sample.status)}`}>{humanize(sample.status)}</span></td>
                <td className="num">v{sample.current_revision}</td>
                <td>{sample.due_date ? formatDate(sample.due_date) : "—"}</td>
                <td><button className="link small" onClick={() => void openSample(sample.id)}>Open</button></td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      {selected && (
        <section className="card">
          <div className="card-head">
            <div><h3>{selected.sample_number} · {selected.style_name}</h3>
              <p className="muted">{selected.customer_name ?? "No customer"} · revision {selected.current_revision} · requested {formatDate(selected.requested_date)}</p></div>
            <span className={`badge ${statusTone(selected.status)}`}>{humanize(selected.status)}</span>
          </div>
          {selected.description && <p>{selected.description}</p>}
          {selected.rejection_reason && <div className="alert alert-error">Rejection feedback: {selected.rejection_reason}</div>}
          {canEdit && (
            <div className="inline-form">
              <label className="grow">Notes / reviewer feedback
                <input value={notes} onChange={(event) => setNotes(event.target.value)} placeholder="Fit, fabric or trim feedback" />
              </label>
              {canSubmit && <button className="btn btn-primary" onClick={() => void submitRevision()} disabled={busy}>Submit revision</button>}
              {canRevise && <button className="btn btn-ghost" onClick={() => void addRevision()} disabled={busy}>Start new revision</button>}
              {canDecide && <button className="btn btn-primary" onClick={() => void decide("approve")} disabled={busy}>Approve</button>}
              {canDecide && <button className="btn btn-ghost" onClick={() => void decide("reject")} disabled={busy}>Reject</button>}
            </div>
          )}
          <h4>Revision history</h4>
          {revisions.length === 0 ? <p className="muted">No revisions recorded.</p> : (
            <div className="table-wrap"><table>
              <thead><tr><th className="num">Revision</th><th>Status</th><th>Notes</th><th>Reviewer notes</th><th>Decided</th></tr></thead>
              <tbody>{revisions.map((revision) => (
                <tr key={revision.id}>
                  <td className="num">v{revision.revision_number}</td>
                  <td><span className={`badge ${statusTone(revision.status)}`}>{humanize(revision.status)}</span></td>
                  <td>{revision.notes ?? "—"}</td>
                  <td>{revision.reviewer_notes ?? "—"}</td>
                  <td>{revision.decided_at ? formatDate(revision.decided_at) : revision.submitted_at ? "Submitted" : "—"}</td>
                </tr>
              ))}</tbody>
            </table></div>
          )}
        </section>
      )}
    </div>
  );
}
