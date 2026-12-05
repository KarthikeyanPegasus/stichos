import { useEffect, useState } from "react";
import { ApiError, InboundChannel, Me, inboundChannelApi } from "./api";

type Props = { me: Me };

export function InboundChannelSettings({ me }: Props) {
  const [channels, setChannels] = useState<InboundChannel[]>([]);
  const [form, setForm] = useState({ name: "", channel: "email" });
  const [token, setToken] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canManage = me.permissions.includes("settings.manage");

  const load = () => inboundChannelApi.list().then((result) => setChannels(result.data)).catch(() => undefined);
  useEffect(() => { void load(); }, []);

  async function create(event: React.FormEvent) {
    event.preventDefault(); setError(null); setNotice(null); setToken(null);
    try {
      const result = await inboundChannelApi.create(form);
      setToken(result.data.token);
      setForm({ ...form, name: "" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the channel.");
    }
  }

  return (
    <div className="subsection">
      <div className="card-head"><div><h4>Inbound order channels</h4><p className="muted">Give each email, WhatsApp or webhook source a token. Messages create an order (or append to one when the order number is quoted) and record the customer communication.</p></div><span className="badge badge-info">{channels.length}</span></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {token && (
        <div className="alert alert-success">
          <div><strong>Channel token</strong> — copy it now; it is not shown again.</div>
          <code className="mono">{token}</code>
        </div>
      )}
      {channels.length === 0 ? <p className="muted">No inbound channels yet.</p> : (
        <ul className="compact-list">
          {channels.map((channel) => (
            <li key={channel.id}>
              <div>
                <strong>{channel.name}</strong>
                <span className="badge badge-info">{channel.channel}</span>
                <span className="muted small"> · {channel.enabled ? "enabled" : "disabled"} · token {channel.token_prefix}…</span>
                <div className="muted small mono">{channel.endpoint}</div>
                <div className="muted small">{channel.last_received_at ? `Last message ${new Date(channel.last_received_at).toLocaleString()}` : "No messages yet"}</div>
              </div>
              {canManage && (
                <div className="row-actions">
                  <button className="link small" onClick={async () => {
                    try { await inboundChannelApi.update(channel.id, { enabled: !channel.enabled }); await load(); }
                    catch (err) { setError(err instanceof ApiError ? err.message : "Could not update the channel."); }
                  }}>{channel.enabled ? "Disable" : "Enable"}</button>
                  <button className="link small" onClick={async () => {
                    try { await inboundChannelApi.remove(channel.id); await load(); setNotice("Channel deleted."); }
                    catch (err) { setError(err instanceof ApiError ? err.message : "Could not delete the channel."); }
                  }}>Delete</button>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {canManage && (
        <form className="inline-form" onSubmit={create}>
          <label>Name<input value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} placeholder="Sales inbox" required /></label>
          <label>Channel<select value={form.channel} onChange={(event) => setForm({ ...form, channel: event.target.value })}>
            <option value="email">Email</option><option value="whatsapp">WhatsApp</option><option value="webhook">Webhook</option>
          </select></label>
          <button className="btn btn-ghost btn-sm" type="submit">Create channel</button>
        </form>
      )}
    </div>
  );
}
