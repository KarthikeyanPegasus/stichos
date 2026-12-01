import { ChangeEvent, useEffect, useState } from "react";
import { ApiError, Attachment, Me, filesApi } from "./api";
import { formatDate } from "./format";

type Props = {
  me: Me;
  entityType: string;
  entityId: string;
};

export function Attachments({ me, entityType, entityId }: Props) {
  const [files, setFiles] = useState<Attachment[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const canView = me.permissions.includes("documents.view");
  const canUpload = me.permissions.includes("documents.create");
  const canDelete = me.permissions.includes("documents.delete");

  useEffect(() => { void load(); }, [entityType, entityId]);

  async function load() {
    if (!canView) return;
    try { setFiles((await filesApi.attachments(entityType, entityId)).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load attachments."); }
  }

  async function upload(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    if (!file) return;
    setBusy(true); setError(null);
    try { await filesApi.upload(entityType, entityId, file); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not upload file."); }
    finally { setBusy(false); event.target.value = ""; }
  }

  async function remove(file: Attachment) {
    if (!window.confirm(`Delete ${file.original_filename}?`)) return;
    setBusy(true); setError(null);
    try { await filesApi.remove(file.id); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete file."); }
    finally { setBusy(false); }
  }

  if (!canView) return null;

  return (
    <div className="subsection">
      <div className="card-head">
        <div><h4>Attachments</h4><p className="muted">Private files linked to this record, up to 10 MB each.</p></div>
        {canUpload && (
          <label className="btn btn-ghost btn-sm file-button">
            {busy ? "Uploading…" : "Upload file"}
            <input type="file" onChange={upload} hidden disabled={busy} />
          </label>
        )}
      </div>
      {error && <div className="alert alert-error">{error}</div>}
      {files.length === 0 ? <p className="muted small">No attachments.</p> : (
        <ul className="compact-list">
          {files.map((file) => (
            <li key={file.id}>
              <div>
                <a href={file.download_url} download className="link"><strong>{file.original_filename}</strong></a>
                <span className="muted small"> · {(file.size_bytes / 1024).toFixed(0)} KB · {file.mime_type} · {formatDate(file.created_at.slice(0, 10))}</span>
              </div>
              {canDelete && <button className="btn btn-danger-ghost btn-sm" onClick={() => void remove(file)} disabled={busy}>Delete</button>}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
