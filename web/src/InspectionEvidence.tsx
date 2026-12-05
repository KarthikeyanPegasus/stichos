import { ChangeEvent, FormEvent, useEffect, useState } from "react";
import { ApiError, CAPAAction, evidenceApi, filesApi, InspectionPhoto, Me } from "./api";
import { todayISO } from "./format";

type Props = { me: Me; inspectionID: string; inspectionNumber: string; onClose: () => void };

export function InspectionEvidence({ me, inspectionID, inspectionNumber, onClose }: Props) {
  const [photos, setPhotos] = useState<InspectionPhoto[]>([]);
  const [capas, setCapas] = useState<CAPAAction[]>([]);
  const [photoForm, setPhotoForm] = useState({ caption: "", annotation: "" });
  const [file, setFile] = useState<File | null>(null);
  const [capaForm, setCapaForm] = useState({ title: "", problem: "", root_cause: "", corrective_action: "", preventive_action: "", due_date: todayISO() });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const canEdit = me.permissions.includes("quality.edit");

  async function load() {
    try {
      const [photoRes, capaRes] = await Promise.all([evidenceApi.photos(inspectionID), evidenceApi.capa()]);
      setPhotos(photoRes.data);
      setCapas(capaRes.data.filter((capa) => capa.inspection_id === inspectionID));
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load evidence."); }
  }
  useEffect(() => { void load(); }, [inspectionID]);

  async function addPhoto(event: FormEvent) {
    event.preventDefault(); setBusy(true); setError(null); setNotice(null);
    try {
      if (!file) { setError("Choose a photo file."); return; }
      const attachment = await filesApi.upload("qc_inspection", inspectionID, file);
      let annotation: Record<string, unknown> = {};
      if (photoForm.annotation.trim()) {
        try { annotation = JSON.parse(photoForm.annotation); }
        catch { setError("Annotation must be valid JSON."); return; }
      }
      await evidenceApi.addPhoto(inspectionID, { attachment_id: attachment.data.id,
        caption: photoForm.caption, annotation });
      setFile(null); setPhotoForm({ caption: "", annotation: "" });
      setNotice("Photo evidence linked."); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the photo."); }
    finally { setBusy(false); }
  }

  async function createCapa(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    try {
      await evidenceApi.createCAPA({ ...capaForm, source_type: "inspection", inspection_id: inspectionID });
      setNotice("CAPA created.");
      setCapaForm({ ...capaForm, title: "", problem: "", root_cause: "", corrective_action: "", preventive_action: "" });
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the CAPA."); }
  }

  async function updateCapa(capa: CAPAAction, status: string) {
    try { await evidenceApi.updateCAPA(capa.id, { status }); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update the CAPA."); }
  }

  function chooseFile(event: ChangeEvent<HTMLInputElement>) { setFile(event.target.files?.[0] ?? null); }

  return (
    <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <div className="modal-card" role="dialog" aria-modal="true" aria-label={`Evidence for ${inspectionNumber}`}>
        <div className="card-head"><div><h3>Evidence & CAPA · {inspectionNumber}</h3><p className="muted">Attach inspection photos and annotations, then track corrective and preventive actions.</p></div><button className="icon-btn" onClick={onClose} aria-label="Close">×</button></div>
        {error && <div className="alert alert-error">{error}</div>}
        {notice && <div className="alert alert-success">{notice}</div>}
        <div className="subsection">
          <h4>Photos & annotations</h4>
          {photos.length === 0 ? <p className="muted">No photos attached.</p> : (
            <ul className="compact-list">{photos.map((photo) => (
              <li key={photo.id}><div><a className="link" href={photo.download_url} download>{photo.filename}</a>
                <span className="muted small"> · {photo.caption || "no caption"}</span>
                {Object.keys(photo.annotation ?? {}).length > 0 && <div className="muted small mono">{JSON.stringify(photo.annotation)}</div>}</div>
                {canEdit && <button className="link small" onClick={async () => { await evidenceApi.removePhoto(photo.id); await load(); }}>Delete</button>}</li>
            ))}</ul>
          )}
          {canEdit && (
            <form className="inline-form" onSubmit={addPhoto}>
              <label>Photo<input type="file" accept="image/*" onChange={chooseFile} /></label>
              <label>Caption<input value={photoForm.caption} onChange={(event) => setPhotoForm({ ...photoForm, caption: event.target.value })} /></label>
              <label className="grow">Annotation JSON<input value={photoForm.annotation} onChange={(event) => setPhotoForm({ ...photoForm, annotation: event.target.value })} placeholder='{"x":120,"y":80}' /></label>
              <button className="btn btn-ghost btn-sm" type="submit" disabled={busy}>{busy ? "Uploading…" : "Attach photo"}</button>
            </form>
          )}
        </div>

        <div className="subsection">
          <h4>CAPA actions</h4>
          {capas.length === 0 ? <p className="muted">No CAPA linked to this inspection.</p> : (
            <div className="table-wrap"><table>
              <thead><tr><th>CAPA</th><th>Problem</th><th>Root cause</th><th>Status</th><th /></tr></thead>
              <tbody>{capas.map((capa) => (
                <tr key={capa.id}><td className="mono">{capa.capa_number}<div className="muted small">{capa.title}</div></td>
                  <td>{capa.problem}</td><td>{capa.root_cause || "—"}</td>
                  <td><span className={`badge ${capa.status === "closed" ? "badge-success" : "badge-warning"}`}>{capa.status}</span></td>
                  <td className="row-actions">{canEdit && capa.status !== "closed" && <>
                    {capa.status === "open" && <button className="link small" onClick={() => void updateCapa(capa, "in_progress")}>Start</button>}
                    {capa.status === "in_progress" && <button className="link small" onClick={() => void updateCapa(capa, "verification")}>Verify</button>}
                    <button className="link small" onClick={() => void updateCapa(capa, "closed")}>Close</button>
                  </>}</td></tr>
              ))}</tbody>
            </table></div>
          )}
          {canEdit && (
            <form className="stack" onSubmit={createCapa}>
              <div className="form-grid">
                <label>Title<input value={capaForm.title} onChange={(event) => setCapaForm({ ...capaForm, title: event.target.value })} required /></label>
                <label>Due<input type="date" value={capaForm.due_date} onChange={(event) => setCapaForm({ ...capaForm, due_date: event.target.value })} /></label>
                <label className="span-2">Problem<textarea rows={2} value={capaForm.problem} onChange={(event) => setCapaForm({ ...capaForm, problem: event.target.value })} required /></label>
                <label>Root cause<input value={capaForm.root_cause} onChange={(event) => setCapaForm({ ...capaForm, root_cause: event.target.value })} /></label>
                <label>Corrective action<input value={capaForm.corrective_action} onChange={(event) => setCapaForm({ ...capaForm, corrective_action: event.target.value })} /></label>
                <label className="span-2">Preventive action<input value={capaForm.preventive_action} onChange={(event) => setCapaForm({ ...capaForm, preventive_action: event.target.value })} /></label>
              </div>
              <div className="form-actions"><button className="btn btn-primary" type="submit">Create CAPA</button></div>
            </form>
          )}
        </div>
      </div>
    </div>
  );
}
