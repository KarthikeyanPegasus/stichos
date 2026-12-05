import { useEffect, useState } from "react";
import { ApiError, CourierWebhook, courierApi, Me } from "./api";

type Props = { me: Me };

export function CourierSettings({ me }: Props) {
  const [webhook, setWebhook] = useState<CourierWebhook | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canManage = me.permissions.includes("settings.manage");

  useEffect(() => {
    courierApi.webhook().then((result) => setWebhook(result.data)).catch(() => undefined);
  }, []);

  async function rotate() {
    setError(null); setNotice(null);
    try {
      setWebhook((await courierApi.rotateWebhook()).data);
      setNotice("Webhook token rotated. Update the courier provider configuration.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not rotate the token.");
    }
  }

  const url = webhook ? `${window.location.origin}${webhook.path}` : "";

  return (
    <div className="subsection">
      <div className="card-head"><div><h4>Courier tracking webhook</h4><p className="muted">Point courier webhooks at this URL. Events are matched by tracking number, deduplicated by event ID, and appended to the delivery timeline.</p></div></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      {webhook && (
        <div className="feed-row">
          <span className="muted small">Webhook URL</span>
          <code className="mono small feed-url">{url}</code>
          <button className="link" type="button" onClick={async () => { try { await navigator.clipboard.writeText(url); setNotice("Copied to clipboard."); } catch { setError("Clipboard is not available."); } }}>Copy</button>
          {canManage && <button className="link" type="button" onClick={() => void rotate()}>Rotate</button>}
        </div>
      )}
      <p className="muted small">Payload: <code className="mono">{`{"event_id":"...","tracking_number":"...","status":"in_transit|out_for_delivery|delivered|exception","location":"...","occurred_at":"RFC3339"}`}</code></p>
    </div>
  );
}
