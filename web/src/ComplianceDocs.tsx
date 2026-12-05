import { ChangeEvent, FormEvent, useEffect, useState } from "react";
import { ApiError, ComplianceDoc, complianceDocApi, filesApi, Me } from "./api";
import { formatDate, todayISO } from "./format";

type Props = { me: Me; deliveryID: string; deliveryNumber: string; onClose: () => void };

export function ComplianceDocs({ me, deliveryID, deliveryNumber, onClose }: Props) {
  const [docs, setDocs] = useState<ComplianceDoc[]>([]);
  const [form, setForm] = useState({
    doc_type: "test_certificate", document_number: "", title: "", issuer: "",
    issued_date: todayISO(), expiry_date: "", result: "pass", notes: "", visible_to_buyer: true,
  });
  const [file, setFile] = useState<File | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const canEdit = me.permissions.includes("dispatch.edit");

  async function load() {
    try { setDocs((await complianceDocApi.list(deliveryID)).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load compliance documents."); }
  }
  useEffect(() => { void load(); }, [deliveryID]);

  async function create(event: FormEvent) {
    event.preventDefault(); setBusy(true); setError(null);
    try {
      let attachmentID = "";
      if (file) attachmentID = (await filesApi.upload("delivery", deliveryID, file)).data.id;
      await complianceDocApi.create(deliveryID, { ...form, attachment_id: attachmentID });
      setForm({ ...form, document_number: "", title: "", issuer: "", expiry_date: "", notes: "" });
      setFile(null);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the document.");
    } finally { setBusy(false); }
  }

  async function remove(doc: ComplianceDoc) {
    if (!window.confirm(`Delete ${doc.title}?`)) return;
    try { await complianceDocApi.remove(deliveryID, doc.id); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete the document."); }
  }

  function chooseFile(event: ChangeEvent<HTMLInputElement>) {
    setFile(event.target.files?.[0] ?? null);
  }

  return (
    <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <div className="modal-card" role="dialog" aria-modal="true" aria-label={`Compliance documents for ${deliveryNumber}`}>
        <div className="card-head"><div><h3>Compliance documents · {deliveryNumber}</h3><p className="muted">Test certificates, certificates of analysis and compliance documents attached to this dispatch.</p></div><button className="icon-btn" onClick={onClose} aria-label="Close">×</button></div>
        {error && <div className="alert alert-error">{error}</div>}
        {docs.length === 0 ? <p className="muted">No compliance documents attached.</p> : (
          <ul className="compact-list">{docs.map((doc) => (
            <li key={doc.id}>
              <div>
                <strong>{doc.title}</strong>
                <span className={`badge ${doc.status === "expired" || doc.status === "failed" ? "badge-danger" : doc.status === "valid" ? "badge-success" : "badge-neutral"}`}>{doc.status}</span>
                <div className="muted small">{doc.doc_type.replace(/_/g, " ")} · {doc.document_number || "no number"} · {doc.issuer || "no issuer"} · result {doc.result}</div>
                <div className="muted small">{doc.expiry_date ? `Expires ${formatDate(doc.expiry_date)}` : "No expiry"} · {doc.visible_to_buyer ? "Visible to buyer" : "Internal only"}</div>
                {doc.download_url && <a className="link small" href={doc.download_url} download>{doc.attachment_name ?? "Download file"}</a>}
              </div>
              {canEdit && <button className="link small" onClick={() => void remove(doc)}>Delete</button>}
            </li>
          ))}</ul>
        )}
        {canEdit && (
          <form className="stack" onSubmit={create}>
            <div className="form-grid">
              <label>Type<select value={form.doc_type} onChange={(event) => setForm({ ...form, doc_type: event.target.value })}>
                <option value="test_certificate">Test certificate</option><option value="certificate_of_analysis">Certificate of analysis</option><option value="compliance_certificate">Compliance certificate</option><option value="inspection_report">Inspection report</option><option value="other">Other</option>
              </select></label>
              <label>Document number<input value={form.document_number} onChange={(event) => setForm({ ...form, document_number: event.target.value })} /></label>
              <label>Title<input value={form.title} onChange={(event) => setForm({ ...form, title: event.target.value })} required /></label>
              <label>Issuer<input value={form.issuer} onChange={(event) => setForm({ ...form, issuer: event.target.value })} /></label>
              <label>Issued<input type="date" value={form.issued_date} onChange={(event) => setForm({ ...form, issued_date: event.target.value })} /></label>
              <label>Expiry<input type="date" value={form.expiry_date} onChange={(event) => setForm({ ...form, expiry_date: event.target.value })} /></label>
              <label>Result<select value={form.result} onChange={(event) => setForm({ ...form, result: event.target.value })}>
                <option value="pass">Pass</option><option value="fail">Fail</option><option value="not_applicable">Not applicable</option>
              </select></label>
              <label>File<input type="file" onChange={chooseFile} /></label>
              <label className="checkbox span-2"><input type="checkbox" checked={form.visible_to_buyer} onChange={(event) => setForm({ ...form, visible_to_buyer: event.target.checked })} /> Visible to buyer portal</label>
              <label className="span-2">Notes<input value={form.notes} onChange={(event) => setForm({ ...form, notes: event.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={busy}>{busy ? "Saving…" : "Attach document"}</button><button className="btn btn-ghost" type="button" onClick={onClose}>Close</button></div>
          </form>
        )}
      </div>
    </div>
  );
}
