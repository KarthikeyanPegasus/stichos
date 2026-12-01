import { FormEvent, ReactNode, useEffect, useState } from "react";
import { AuthResponse, authApi, ApiError } from "./api";
import { sewioMark } from "./assets";

export function ResetPasswordFlow() {
  const [token, setToken] = useState(new URLSearchParams(window.location.search).get("token") ?? "");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState(false);
  const [busy, setBusy] = useState(false);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (password !== confirm) { setError("Passwords do not match."); return; }
    setBusy(true); setError(null);
    try { await authApi.resetPassword(token, password); setDone(true); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not reset password."); }
    finally { setBusy(false); }
  }

  return (
    <AuthCard title="Reset password" subtitle="Choose a new password for your account.">
      {done ? (
        <div className="stack">
          <div className="alert alert-success">Password updated. All previous sessions were signed out.</div>
          <a className="btn btn-primary" href="/">Sign in</a>
        </div>
      ) : (
        <form className="stack" onSubmit={submit}>
          {error && <div className="alert alert-error">{error}</div>}
          <label>Reset token<input value={token} onChange={(e) => setToken(e.target.value)} required /></label>
          <label>New password<input type="password" value={password} onChange={(e) => setPassword(e.target.value)} minLength={8} required /></label>
          <label>Confirm password<input type="password" value={confirm} onChange={(e) => setConfirm(e.target.value)} minLength={8} required /></label>
          <button className="btn btn-primary" type="submit" disabled={busy}>{busy ? "Saving…" : "Reset password"}</button>
        </form>
      )}
    </AuthCard>
  );
}

export function AcceptInvitationFlow({ onAuthenticated }: { onAuthenticated: (auth: AuthResponse) => void }) {
  const [token, setToken] = useState(new URLSearchParams(window.location.search).get("token") ?? "");
  const [password, setPassword] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true); setError(null);
    try {
      const result = await authApi.acceptInvitation(token, password, displayName);
      onAuthenticated(result.data);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not accept invitation."); }
    finally { setBusy(false); }
  }

  return (
    <AuthCard title="Join your team" subtitle="Accept your Sewio invitation.">
      <form className="stack" onSubmit={submit}>
        {error && <div className="alert alert-error" role="alert">{error}</div>}
        <label>Invitation token<input value={token} onChange={(e) => setToken(e.target.value)} required /></label>
        <label>Your name<input value={displayName} onChange={(e) => setDisplayName(e.target.value)} /></label>
        <label>Password<input type="password" value={password} onChange={(e) => setPassword(e.target.value)} minLength={8} required /></label>
        <button className="btn btn-primary" type="submit" disabled={busy}>{busy ? "Joining…" : "Accept invitation"}</button>
      </form>
    </AuthCard>
  );
}

export function VerifyEmailFlow({ onDone }: { onDone: () => void }) {
  const [state, setState] = useState<"working" | "done" | "error">("working");
  const [message, setMessage] = useState("Verifying your email…");
  useEffect(() => {
    const token = new URLSearchParams(window.location.search).get("token");
    if (!token) { setState("error"); setMessage("Verification token is missing."); return; }
    authApi.verifyEmail(token)
      .then(() => { setState("done"); setMessage("Your email is verified."); onDone(); })
      .catch((err) => { setState("error"); setMessage(err instanceof ApiError ? err.message : "Verification failed."); });
  }, []);
  return (
    <AuthCard title="Email verification" subtitle="Confirm your account email.">
      <div className={`alert ${state === "error" ? "alert-error" : "alert-success"}`}>{message}</div>
      <a className="btn btn-primary" href="/">Continue</a>
    </AuthCard>
  );
}

function AuthCard({ title, subtitle, children }: { title: string; subtitle: string; children: ReactNode }) {
  return (
    <div className="auth-layout">
      <aside className="auth-brand">
        <img className="brand-logo lg" src={sewioMark} alt="" />
        <h1>Sewio</h1>
        <p>Production, stock and billing for garment and textile units.</p>
      </aside>
      <main className="auth-panel">
        <div className="auth-card">
          <h2>{title}</h2>
          <p className="muted">{subtitle}</p>
          <div style={{ marginTop: 16 }}>{children}</div>
        </div>
      </main>
    </div>
  );
}
