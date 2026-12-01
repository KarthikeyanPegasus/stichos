import { FormEvent, useState } from "react";
import { api, ApiError, Me } from "./api";
import { sewioMark } from "./assets";
import { siteURL } from "./host";

type Props = {
  onAuthenticated: (me: Me) => void;
};

export function AdminLogin({ onAuthenticated }: Props) {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await api.login(email.trim(), password);
      const current = await api.me();
      if (!current.data.platform_admin) {
        await api.logout().catch(() => undefined);
        setError("This account is not a platform administrator.");
        return;
      }
      onAuthenticated(current.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not sign in.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="admin-login-shell">
      <div className="admin-login-card card">
        <div className="admin-login-brand">
          <img className="brand-logo lg" src={sewioMark} alt="" />
          <div>
            <span className="eyebrow">Super admin</span>
            <h2>Platform sign in</h2>
          </div>
        </div>
        <p className="muted">Restricted access for platform administrators only.</p>
        {error && <div className="alert alert-error" role="alert">{error}</div>}
        <form className="stack" onSubmit={submit}>
          <label>Email<input type="email" value={email} onChange={(event) => setEmail(event.target.value)} autoComplete="username" required /></label>
          <label>Password<input type="password" value={password} onChange={(event) => setPassword(event.target.value)} autoComplete="current-password" required /></label>
          <button className="btn btn-primary" type="submit" disabled={busy}>{busy ? "Signing in…" : "Sign in to console"}</button>
        </form>
        <a className="link small" href={siteURL("auth")}>Back to company sign in</a>
      </div>
    </div>
  );
}
