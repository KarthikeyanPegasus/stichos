import { FormEvent, useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { ApiError, APIKey, configApi, Me } from "./api";

type Props = { me: Me };

const allScopes = [
  { value: "customers.read", label: "Customers" },
  { value: "orders.read", label: "Orders" },
  { value: "dashboard.read", label: "Dashboard" },
  { value: "catalog.read", label: "Catalog" },
];

export function MCPSettings({ me }: Props) {
  const canManage = me.permissions.includes("settings.manage");
  const [apiKeys, setApiKeys] = useState<APIKey[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const [creatingKey, setCreatingKey] = useState(false);
  const [keyForm, setKeyForm] = useState({ name: "", scopes: allScopes.map((scope) => scope.value), expires_at: "" });
  const [issuedKey, setIssuedKey] = useState<{ name: string; key: string; prefix: string } | null>(null);

  const mcpURL = `${window.location.origin}/api/v1/mcp`;

  useEffect(() => { void load(); }, []);

  useEffect(() => {
    if (!creatingKey && !issuedKey) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") { setCreatingKey(false); setIssuedKey(null); }
    };
    document.addEventListener("keydown", onKey);
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = "";
    };
  }, [creatingKey, issuedKey]);

  async function load() {
    setLoading(true); setError(null);
    try {
      setApiKeys((await configApi.apiKeys()).data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load API keys.");
    } finally { setLoading(false); }
  }

  function toggleScope(scope: string) {
    setKeyForm((form) => ({
      ...form,
      scopes: form.scopes.includes(scope) ? form.scopes.filter((item) => item !== scope) : [...form.scopes, scope],
    }));
  }

  async function createKey(event: FormEvent) {
    event.preventDefault();
    setError(null);
    try {
      const result = await configApi.createAPIKey({ ...keyForm, expires_at: keyForm.expires_at || undefined });
      setApiKeys((await configApi.apiKeys()).data);
      setCreatingKey(false);
      setIssuedKey({ name: result.data.name, key: result.data.key, prefix: result.data.prefix });
      setKeyForm({ name: "", scopes: allScopes.map((scope) => scope.value), expires_at: "" });
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the API key.");
    }
  }

  async function revokeKey(key: APIKey) {
    if (!window.confirm(`Revoke API key ${key.name}? Agents using it will lose access.`)) return;
    try {
      await configApi.revokeAPIKey(key.id);
      setApiKeys((await configApi.apiKeys()).data);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not revoke the API key."); }
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      setNotice("Copied to clipboard.");
    } catch {
      setError("Clipboard is not available in this browser.");
    }
  }

  if (loading) return <p className="muted">Loading MCP settings…</p>;

  return (
    <div className="settings-stack">
      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      <section className="card">
        <div className="card-head">
          <div><h3>Sewio MCP</h3><p className="muted">Expose Sewio data to AI agents over the Model Context Protocol. Agents authenticate with an API key.</p></div>
        </div>
        <div className="mcp-endpoint">
          <div><span className="eyebrow">MCP endpoint</span><code className="mono">{mcpURL}</code></div>
          <button className="link" type="button" onClick={() => void copy(mcpURL)}>Copy</button>
        </div>
        <div className="card-head nested">
          <div><strong>API keys</strong><p className="muted small">Keys are shown once at creation. Revoke a key to cut off an agent immediately.</p></div>
          {canManage && <button className="btn btn-primary btn-sm" onClick={() => setCreatingKey(true)}>Create API key</button>}
        </div>
        {apiKeys.length === 0 ? <p className="muted">No API keys yet. Create one to connect an agent.</p> : (
          <div className="table-wrap"><table><thead><tr><th>Name</th><th>Key</th><th>Scopes</th><th>Last used</th><th>Status</th><th /></tr></thead>
            <tbody>{apiKeys.map((key) => {
              const expired = key.expires_at ? new Date(key.expires_at) < new Date() : false;
              const active = !key.revoked_at && !expired;
              return (
                <tr key={key.id}>
                  <td><strong>{key.name}</strong></td>
                  <td className="mono small">{key.prefix}…</td>
                  <td className="small">{key.scopes.map((scope) => scope.replace(".read", "")).join(", ")}</td>
                  <td className="small">{key.last_used_at ? new Date(key.last_used_at).toLocaleDateString() : "Never"}</td>
                  <td><span className={`badge ${active ? "badge-success" : "badge-neutral"}`}>{key.revoked_at ? "Revoked" : expired ? "Expired" : "Active"}</span></td>
                  <td className="row-actions">{canManage && active && <button className="link" onClick={() => void revokeKey(key)}>Revoke</button>}</td>
                </tr>
              );
            })}</tbody>
          </table></div>
        )}
      </section>

      <section className="card">
        <div className="card-head"><div><h3>Available tools</h3><p className="muted">Read-only tools exposed through this MCP server.</p></div></div>
        <div className="table-wrap"><table><thead><tr><th>Tool</th><th>Scope</th><th>Description</th></tr></thead>
          <tbody>
            <tr><td className="mono">list_customers</td><td className="mono small">customers.read</td><td>List customers with code, phone and GSTIN.</td></tr>
            <tr><td className="mono">list_orders</td><td className="mono small">orders.read</td><td>Recent sales orders with status and totals.</td></tr>
            <tr><td className="mono">get_dashboard_summary</td><td className="mono small">dashboard.read</td><td>Open orders, receivables and this month's invoiced total.</td></tr>
            <tr><td className="mono">list_products</td><td className="mono small">catalog.read</td><td>Products with SKU, type and sale rate.</td></tr>
          </tbody>
        </table></div>
      </section>

      {creatingKey && createPortal((
        <>
          <div className="drawer-overlay" onClick={() => setCreatingKey(false)} />
          <aside className="side-sheet" role="dialog" aria-modal="true" aria-label="Create API key">
            <div className="sheet-head">
              <div><span className="eyebrow">MCP</span><h3>Create API key</h3><p className="muted small">The key is shown once. Store it in your agent configuration.</p></div>
              <button className="icon-btn" onClick={() => setCreatingKey(false)} aria-label="Close">×</button>
            </div>
            <form className="sheet-body" onSubmit={createKey}>
              <label>Name<input value={keyForm.name} placeholder="Production agent" onChange={(e) => setKeyForm({ ...keyForm, name: e.target.value })} required /></label>
              <fieldset className="scope-fieldset">
                <legend>Scopes</legend>
                {allScopes.map((scope) => (
                  <label className="checkbox" key={scope.value}>
                    <input type="checkbox" checked={keyForm.scopes.includes(scope.value)} onChange={() => toggleScope(scope.value)} />
                    {scope.label} <span className="muted mono small">{scope.value}</span>
                  </label>
                ))}
              </fieldset>
              <label>Expires on<input type="date" value={keyForm.expires_at} onChange={(e) => setKeyForm({ ...keyForm, expires_at: e.target.value })} /></label>
              <div className="form-actions"><button className="btn btn-primary" type="submit">Create key</button><button className="btn btn-ghost" type="button" onClick={() => setCreatingKey(false)}>Cancel</button></div>
            </form>
          </aside>
        </>
      ), document.body)}

      {issuedKey && createPortal((
        <div className="modal-overlay" onClick={() => setIssuedKey(null)}>
          <div className="modal-card" role="dialog" aria-modal="true" aria-label="API key created" onClick={(e) => e.stopPropagation()}>
            <div className="sheet-head">
              <div><span className="eyebrow">MCP</span><h3>API key created</h3></div>
              <button className="icon-btn" onClick={() => setIssuedKey(null)} aria-label="Close">×</button>
            </div>
            <div className="sheet-body">
              <p className="muted small">Copy this key now. You will not be able to see it again.</p>
              <div className="secret-box"><code className="mono">{issuedKey.key}</code></div>
              <div className="form-actions">
                <button className="btn btn-primary" type="button" onClick={() => void copy(issuedKey.key)}>Copy key</button>
                <button className="btn btn-ghost" type="button" onClick={() => void copy(`claude mcp add --transport http sewio ${mcpURL} --header "Authorization: Bearer ${issuedKey.key}"`)}>Copy agent command</button>
              </div>
            </div>
          </div>
        </div>
      ), document.body)}
    </div>
  );
}
