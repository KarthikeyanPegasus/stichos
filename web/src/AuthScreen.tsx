import { FormEvent, useState } from "react";
import { api, ApiError, AuthResponse, authApi, PublicConfig } from "./api";
import { sewioLogo } from "./assets";
import { siteURL } from "./host";

type Props = {
  config: PublicConfig | null;
  onAuthenticated: (auth: AuthResponse) => void;
  tenantName?: string;
  loginOnly?: boolean;
};

function attributionParams() {
  const params = new URLSearchParams(window.location.search);
  const storedSatt = window.sessionStorage.getItem("sewio_satt") ?? "";
  const storedCoupon = window.sessionStorage.getItem("sewio_coupon") ?? "";
  const satt = params.get("satt") ?? storedSatt;
  const coupon = params.get("coupon") ?? params.get("coupon_code") ?? storedCoupon;
  if (params.get("satt")) window.sessionStorage.setItem("sewio_satt", params.get("satt") ?? "");
  if (params.get("coupon") || params.get("coupon_code")) {
    window.sessionStorage.setItem("sewio_coupon", params.get("coupon") ?? params.get("coupon_code") ?? "");
  }
  return { satt, coupon };
}

export function AuthScreen({ config, onAuthenticated, tenantName, loginOnly = false }: Props) {
  const initialParams = new URLSearchParams(window.location.search);
  const [mode, setMode] = useState<"login" | "register">(initialParams.get("signup") === "1" ? "register" : "login");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [businessName, setBusinessName] = useState("");
  const [referralCode, setReferralCode] = useState(() => initialParams.get("ref") ?? "");
  const [couponCode, setCouponCode] = useState(() => attributionParams().coupon);
  const [attributionToken] = useState(() => attributionParams().satt);
  const [error, setError] = useState<string | null>(
    new URLSearchParams(window.location.search).get("error") === "sso_failed"
      ? "Google sign-in could not be completed. Please try again."
      : null,
  );
  const [busy, setBusy] = useState(false);
  const [resetURL, setResetURL] = useState("");

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const result =
        mode === "login"
          ? await api.login(email, password)
          : await api.register({
              email, password, display_name: displayName, business_name: businessName,
              referral_code: referralCode || undefined,
              attribution_token: attributionToken || undefined,
              coupon_code: couponCode || undefined,
            });
      if (mode === "register") {
        window.sessionStorage.removeItem("sewio_satt");
        window.sessionStorage.removeItem("sewio_coupon");
      }
      onAuthenticated(result.data);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.details?.[0]?.message ?? err.message);
      } else {
        setError("Could not reach the server. Check that the API is running.");
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="auth-layout">
      <aside className="auth-brand">
        <div className="auth-logo-tile"><img src={sewioLogo} alt="Sewio" /></div>
        <p>Run your garment unit on one timeline — orders, sampling, production, stock and payments in a single system.</p>
        <ul>
          <li>Follow every work order through cutting, stitching, finishing and dispatch</li>
          <li>Log daily output by worker and machine, including rework and rejects</li>
          <li>Reserve fabric and trims against orders before the line runs short</li>
          <li>Raise GST invoices, record receipts and see who still owes you</li>
        </ul>
        <span className="auth-brand-foot">Built for knitting, winding, stitching, dyeing and job-work units.</span>
      </aside>

      <main className="auth-panel">
        <div className="auth-card">
          <h2>{loginOnly ? `Sign in to ${tenantName ?? "your company"}` : mode === "login" ? "Sign in" : "Create your workspace"}</h2>
          <p className="muted">
            {loginOnly
              ? "Use your company account to open this workspace."
              : mode === "login" ? "Welcome back. Continue where you left off." : "Start a trial workspace in a few seconds."}
          </p>

          {error && <div className="alert alert-error" role="alert">{error}</div>}

          {config?.google_sso_enabled && (
            <>
              <a className="btn btn-google" href={`/api/v1/auth/google/start?redirect=${encodeURIComponent(window.location.pathname)}${attributionToken ? `&satt=${encodeURIComponent(attributionToken)}` : ""}${couponCode ? `&coupon=${encodeURIComponent(couponCode)}` : ""}`}>
                <GoogleIcon />
                Continue with Google
              </a>
              <div className="divider"><span>or use email</span></div>
            </>
          )}

          <form onSubmit={submit} className="stack">
            {mode === "register" && (
              <>
                <label>
                  Business name
                  <input
                    value={businessName}
                    onChange={(e) => setBusinessName(e.target.value)}
                    placeholder="AVM Knits"
                    autoComplete="organization"
                    required
                  />
                </label>
                <label>
                  Your name
                  <input
                    value={displayName}
                    onChange={(e) => setDisplayName(e.target.value)}
                    placeholder="Owner name"
                    autoComplete="name"
                    required
                  />
                </label>
                <label>
                  Referral code (optional)
                  <input
                    value={referralCode}
                    onChange={(e) => setReferralCode(e.target.value.toUpperCase())}
                    placeholder="PARTNER10"
                  />
                </label>
                <label>
                  Coupon code (optional)
                  <input
                    value={couponCode}
                    onChange={(e) => setCouponCode(e.target.value.toUpperCase())}
                    placeholder="SEWIO20"
                  />
                </label>
              </>
            )}
            <label>
              Email
              <input
                type="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder="you@business.com"
                autoComplete="email"
                required
              />
            </label>
            <label>
              Password
              <input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder={mode === "register" ? "At least 8 characters" : "Your password"}
                autoComplete={mode === "login" ? "current-password" : "new-password"}
                minLength={8}
                required
              />
            </label>

            <button className="btn btn-primary" type="submit" disabled={busy}>
              {busy ? "Please wait…" : mode === "login" ? "Sign in" : "Create workspace"}
            </button>
            {mode === "login" && (
              <button
                type="button"
                className="link small"
                onClick={async () => {
                  setError(null);
                  try {
                    const result = await authApi.forgotPassword(email);
                    setResetURL(result.data.reset_url ?? "");
                    setError(result.data.reset_url ? "Development reset link created below." : "If an account exists, a reset link has been sent.");
                  } catch (err) {
                    setError(err instanceof ApiError ? err.message : "Could not request a password reset.");
                  }
                }}
              >
                Forgot password?
              </button>
            )}
            {resetURL && <div className="alert alert-success"><a href={resetURL}>Open password reset link</a></div>}
          </form>

          {!loginOnly && config?.allow_signup !== false && (
            <p className="auth-switch">
              {mode === "login" ? "New to Sewio?" : "Already have an account?"}{" "}
              <button
                type="button"
                className="link"
                onClick={() => {
                  setMode(mode === "login" ? "register" : "login");
                  setError(null);
                }}
              >
                {mode === "login" ? "Create a workspace" : "Sign in"}
              </button>
            </p>
          )}
        </div>
        <p className="auth-legal">
          By continuing you agree to the{" "}
          <a href={siteURL("www") + "/terms"}>terms of service</a> and{" "}
          <a href={siteURL("www") + "/privacy"}>privacy policy</a>.
        </p>
        {!loginOnly && <p className="auth-legal"><a href={siteURL("superadmin")}>Super admin sign in</a></p>}
      </main>
    </div>
  );
}

function GoogleIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 48 48" aria-hidden="true">
      <path fill="#FFC107" d="M43.6 20.5H42V20H24v8h11.3C33.7 32.7 29.3 36 24 36c-6.6 0-12-5.4-12-12s5.4-12 12-12c3.1 0 5.9 1.2 8 3.1l5.7-5.7C34.5 6.1 29.5 4 24 4 12.9 4 4 12.9 4 24s8.9 20 20 20 20-8.9 20-20c0-1.2-.1-2.4-.4-3.5z" />
      <path fill="#FF3D00" d="M6.3 14.7l6.6 4.8C14.7 15.1 19 12 24 12c3.1 0 5.9 1.2 8 3.1l5.7-5.7C34.5 6.1 29.5 4 24 4 16.3 4 9.7 8.3 6.3 14.7z" />
      <path fill="#4CAF50" d="M24 44c5.2 0 10-2 13.6-5.2l-6.3-5.3C29.2 35.1 26.7 36 24 36c-5.2 0-9.6-3.3-11.3-7.9l-6.5 5C9.5 39.6 16.2 44 24 44z" />
      <path fill="#1976D2" d="M43.6 20.5H42V20H24v8h11.3c-.8 2.2-2.2 4.1-4 5.5l6.3 5.3C37.2 39.2 44 34 44 24c0-1.2-.1-2.4-.4-3.5z" />
    </svg>
  );
}
