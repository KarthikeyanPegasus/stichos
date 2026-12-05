import { FormEvent, useEffect, useState } from "react";
import { accountingConnectorApi, AccountingRun, ApiError, Me } from "./api";
import { formatDate, iso } from "./format";

type Props = { me: Me };

const commonAccounts = [
  "Accounts Receivable", "Sales", "GST Output", "Bank",
  "Purchases", "GST Input", "Accounts Payable",
];

type MappingRow = { local_account: string; external_account_id: string; external_name: string };

export function AccountingConnectorSettings({ me }: Props) {
  const canManage = me.permissions.includes("settings.manage");
  const canPush = me.permissions.includes("reports.export");
  const [provider, setProvider] = useState<"zoho_books" | "quickbooks">("zoho_books");
  const [mappings, setMappings] = useState<MappingRow[]>([]);
  const [runs, setRuns] = useState<AccountingRun[]>([]);
  const [period, setPeriod] = useState(() => {
    const today = new Date();
    const first = new Date(today.getFullYear(), today.getMonth(), 1);
    return { from: iso(first), to: iso(today) };
  });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [dryRun, setDryRun] = useState<{ vouchers: number; unmapped: string[]; ready: boolean } | null>(null);
  const [busy, setBusy] = useState(false);

  async function load(selected = provider) {
    try {
      const [mappingRes, runRes] = await Promise.all([
        accountingConnectorApi.mappings(selected).catch(() => null),
        accountingConnectorApi.runs(selected).catch(() => null),
      ]);
      const existing = mappingRes?.data ?? [];
      const byAccount = new Map(existing.map((mapping) => [mapping.local_account, mapping]));
      const rows = commonAccounts.map((account) => ({
        local_account: account,
        external_account_id: byAccount.get(account)?.external_account_id ?? "",
        external_name: byAccount.get(account)?.external_name ?? "",
      }));
      for (const mapping of existing) {
        if (!commonAccounts.includes(mapping.local_account)) {
          rows.push({ local_account: mapping.local_account, external_account_id: mapping.external_account_id, external_name: mapping.external_name });
        }
      }
      setMappings(rows);
      setRuns(runRes?.data ?? []);
    } catch { /* keep previous */ }
  }

  useEffect(() => { void load(provider); }, [provider]);

  async function saveMappings(event: FormEvent) {
    event.preventDefault(); setError(null); setNotice(null);
    const filled = mappings.filter((mapping) => mapping.local_account.trim() && mapping.external_account_id.trim());
    if (filled.length === 0) { setError("Enter at least one external account ID."); return; }
    try {
      await accountingConnectorApi.saveMappings(provider, filled);
      setNotice(`${filled.length} account mapping${filled.length === 1 ? "" : "s"} saved.`);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save mappings.");
    }
  }

  async function runPush(event: FormEvent, dry: boolean) {
    event.preventDefault(); setError(null); setNotice(null); setDryRun(null); setBusy(true);
    try {
      const result = await accountingConnectorApi.push({ provider, from: period.from, to: period.to, dry_run: dry });
      if (dry) {
        setDryRun({ vouchers: result.data.vouchers ?? 0, unmapped: result.data.unmapped_accounts ?? [], ready: Boolean(result.data.ready) });
      } else {
        setNotice(`Pushed ${result.data.pushed ?? 0}, failed ${result.data.failed ?? 0}, skipped ${result.data.skipped ?? 0}.`);
        if (result.data.errors?.length) setError(result.data.errors.join(" · "));
        setRuns((await accountingConnectorApi.runs(provider)).data);
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not push journals.");
    } finally { setBusy(false); }
  }

  return (
    <div className="subsection">
      <div className="card-head"><div><h4>Journal push and account mapping</h4><p className="muted">Map each local ledger account to its Zoho Books or QuickBooks account ID, then push balanced journal vouchers. Vouchers already pushed are skipped.</p></div>
        <select value={provider} onChange={(event) => setProvider(event.target.value as "zoho_books" | "quickbooks")}>
          <option value="zoho_books">Zoho Books</option><option value="quickbooks">QuickBooks Online</option>
        </select>
      </div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {dryRun && (
        <div className={`alert ${dryRun.ready ? "alert-success" : "alert-error"}`}>
          {dryRun.vouchers} voucher{dryRun.vouchers === 1 ? "" : "s"} in range.
          {dryRun.ready ? " All accounts are mapped." : ` Unmapped: ${dryRun.unmapped.join(", ")}`}
        </div>
      )}
      <form className="stack" onSubmit={saveMappings}>
        <div className="table-wrap"><table>
          <thead><tr><th>Local account</th><th>External account ID</th><th>External name</th></tr></thead>
          <tbody>{mappings.map((mapping, index) => (
            <tr key={mapping.local_account}>
              <td className="mono">{mapping.local_account}</td>
              <td><input value={mapping.external_account_id} disabled={!canManage}
                onChange={(event) => setMappings(mappings.map((row, i) => i === index ? { ...row, external_account_id: event.target.value } : row))} /></td>
              <td><input value={mapping.external_name} disabled={!canManage}
                onChange={(event) => setMappings(mappings.map((row, i) => i === index ? { ...row, external_name: event.target.value } : row))} /></td>
            </tr>
          ))}</tbody>
        </table></div>
        {canManage && <div className="form-actions"><button className="btn btn-primary btn-sm" type="submit">Save mappings</button></div>}
      </form>

      {canPush && (
        <form className="inline-form" onSubmit={(event) => void runPush(event, false)}>
          <label>From<input type="date" value={period.from} onChange={(event) => setPeriod({ ...period, from: event.target.value })} required /></label>
          <label>To<input type="date" value={period.to} onChange={(event) => setPeriod({ ...period, to: event.target.value })} required /></label>
          <button className="btn btn-ghost btn-sm" type="button" disabled={busy} onClick={(event) => void runPush(event as unknown as FormEvent, true)}>Check mappings</button>
          <button className="btn btn-primary btn-sm" type="submit" disabled={busy}>{busy ? "Pushing…" : "Push journals"}</button>
        </form>
      )}

      {runs.length > 0 && (
        <div className="table-wrap"><table>
          <thead><tr><th>Period</th><th>Status</th><th className="num">Pushed</th><th className="num">Failed</th><th>Finished</th></tr></thead>
          <tbody>{runs.map((run) => (
            <tr key={run.id}>
              <td className="mono small">{run.period_from} → {run.period_to}</td>
              <td><span className={`badge ${run.status === "completed" ? "badge-success" : run.status === "failed" ? "badge-danger" : "badge-neutral"}`}>{run.status}</span></td>
              <td className="num">{run.pushed}</td><td className="num">{run.failed}</td>
              <td className="muted small">{run.finished_at ? formatDate(run.finished_at.slice(0, 10)) : "—"}</td>
            </tr>
          ))}</tbody>
        </table></div>
      )}
    </div>
  );
}
