import { useEffect, useState } from "react";
import { ApiError, CommerceRun, commerceApi, Me } from "./api";

type Props = { me: Me };

export function CommerceSettings({ me }: Props) {
  const [provider, setProvider] = useState<"shopify" | "woocommerce">("shopify");
  const [from, setFrom] = useState("");
  const [runs, setRuns] = useState<CommerceRun[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const canImport = me.permissions.includes("orders.create");

  useEffect(() => {
    commerceApi.runs(provider).then((result) => setRuns(result.data)).catch(() => undefined);
  }, [provider]);

  async function importOrders() {
    setBusy(true); setError(null); setNotice(null);
    try {
      const result = await commerceApi.importOrders(provider, from);
      setNotice(`Imported ${result.data.imported}, skipped ${result.data.skipped}, failed ${result.data.failed}.`);
      if (result.data.errors.length > 0) setError(result.data.errors.join(" · "));
      setRuns((await commerceApi.runs(provider)).data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not import orders.");
    } finally { setBusy(false); }
  }

  return (
    <div className="subsection">
      <div className="card-head"><div><h4>Import orders</h4><p className="muted">Pull recent Shopify or WooCommerce orders into the workspace. Previously imported orders are skipped by external ID.</p></div>
        <select value={provider} onChange={(event) => setProvider(event.target.value as "shopify" | "woocommerce")}>
          <option value="shopify">Shopify</option><option value="woocommerce">WooCommerce</option>
        </select>
      </div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {canImport && (
        <div className="inline-form">
          <label>Import orders from<input type="date" value={from} onChange={(event) => setFrom(event.target.value)} /><span className="muted small">Leave blank for the last 30 days.</span></label>
          <button className="btn btn-primary btn-sm" type="button" onClick={() => void importOrders()} disabled={busy}>{busy ? "Importing…" : "Import now"}</button>
        </div>
      )}
      {runs.length > 0 && (
        <div className="table-wrap"><table>
          <thead><tr><th>Started</th><th className="num">Imported</th><th className="num">Skipped</th><th className="num">Failed</th><th>Status</th></tr></thead>
          <tbody>{runs.map((run) => (
            <tr key={run.id}>
              <td className="muted small">{new Date(run.created_at).toLocaleString()}</td>
              <td className="num">{run.imported}</td><td className="num">{run.skipped}</td><td className="num">{run.failed}</td>
              <td>{run.error_message ? <span className="badge badge-danger" title={run.error_message}>errors</span> : <span className="badge badge-success">ok</span>}</td>
            </tr>
          ))}</tbody>
        </table></div>
      )}
    </div>
  );
}
