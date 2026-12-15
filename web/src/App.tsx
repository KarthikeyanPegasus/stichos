import { Suspense, lazy, useEffect, useState } from "react";
import { api, ApiError, AuthResponse, Me, PublicConfig, PublicTenant } from "./api";
import { sewioMark } from "./assets";
import { Landing } from "./Landing";
import { AdminLogin } from "./AdminLogin";
import type { LegalKind } from "./Legal";
import { currentSite, isLocalHost, siteKind, siteURL } from "./host";

const AuthScreen = lazy(() => import("./AuthScreen").then((m) => ({ default: m.AuthScreen })));
const Workspace = lazy(() => import("./Workspace").then((m) => ({ default: m.Workspace })));
const OnboardingWizard = lazy(() => import("./OnboardingWizard").then((m) => ({ default: m.OnboardingWizard })));
const AdminConsole = lazy(() => import("./AdminConsole").then((m) => ({ default: m.AdminConsole })));
const AcceptInvitationFlow = lazy(() => import("./AuthFlows").then((m) => ({ default: m.AcceptInvitationFlow })));
const ResetPasswordFlow = lazy(() => import("./AuthFlows").then((m) => ({ default: m.ResetPasswordFlow })));
const VerifyEmailFlow = lazy(() => import("./AuthFlows").then((m) => ({ default: m.VerifyEmailFlow })));
const LegalPage = lazy(() => import("./Legal").then((m) => ({ default: m.LegalPage })));
const CompanyPicker = lazy(() => import("./CompanyPicker").then((m) => ({ default: m.CompanyPicker })));
const Storefront = lazy(() => import("./Storefront").then((m) => ({ default: m.Storefront })));
const Portal = lazy(() => import("./Portal").then((m) => ({ default: m.Portal })));
const WorkerPortal = lazy(() => import("./WorkerPortal").then((m) => ({ default: m.WorkerPortal })));
const StatusPage = lazy(() => import("./StatusPage").then((m) => ({ default: m.StatusPage })));

type Route =
  | { mode: "root" }
  | { mode: "landing" }
  | { mode: "legal"; kind: LegalKind }
  | { mode: "auth"; slug?: string }
  | { mode: "admin-home" }
  | { mode: "superadmin" }
  | { mode: "portal" }
  | { mode: "worker" }
  | { mode: "status" }
  | { mode: "storefront"; slug: string }
  | { mode: "company"; slug: string }
  | { mode: "reset" }
  | { mode: "invite" }
  | { mode: "verify" }
  | { mode: "unknown" };

function currentRoute(): Route {
  const path = window.location.pathname.replace(/\/+$/, "") || "/";
  const site = currentSite();
  const first = path.slice(1);

  if (path === "/worker") return { mode: "worker" };
  if (path === "/status") return { mode: "status" };

  // Account flows stay available on every host.
  if (path === "/reset-password") return { mode: "reset" };
  if (path === "/accept-invitation") return { mode: "invite" };
  if (path === "/verify-email") return { mode: "verify" };

  // Public legal pages are hosted on the marketing site and on the plain host.
  if (path === "/privacy") return { mode: "legal", kind: "privacy" };
  if (path === "/terms") return { mode: "legal", kind: "terms" };

  // Legacy paths keep working on the plain host.
  if (site === "plain") {
    if (path === "/admin") return { mode: "superadmin" };
    if (path === "/") return { mode: "root" };
    if (first && !first.includes("/")) return { mode: "company", slug: first };
    return { mode: "unknown" };
  }

  if (site === "www") return path === "/" ? { mode: "landing" } : { mode: "unknown" };
  if (site === "order") {
    if (path === "/") return { mode: "portal" };
    if (first && !first.includes("/")) return { mode: "storefront", slug: first };
    return { mode: "unknown" };
  }
  if (site === "superadmin") return path === "/" ? { mode: "superadmin" } : { mode: "unknown" };
  if (site === "auth") {
    if (path === "/") return { mode: "auth" };
    if (first && !first.includes("/")) return { mode: "auth", slug: first };
    return { mode: "unknown" };
  }

  // admin-sewio.<domain>
  if (path === "/") return { mode: "admin-home" };
  if (first && !first.includes("/")) return { mode: "company", slug: first };
  return { mode: "unknown" };
}

const REDIRECT_KEY = "sewio.authRedirectAt";

/** Send a signed-out visitor to auth-sewio.<domain>, falling back to an inline form. */
function redirectToAuth(returnPath = "/") {
  const last = Number(sessionStorage.getItem(REDIRECT_KEY) ?? 0);
  if (Date.now() - last < 8000) return false;
  sessionStorage.setItem(REDIRECT_KEY, String(Date.now()));
  const target = siteURL("auth") + (returnPath === "/" ? "" : returnPath);
  window.location.replace(target);
  return true;
}

export default function App() {
  return (
    <Suspense fallback={
      <div className="splash">
        <img className="brand-logo lg" src={sewioMark} alt="" />
        <p>Loading…</p>
      </div>
    }>
      <AppContent />
    </Suspense>
  );
}

function AppContent() {
  const [route, setRoute] = useState<Route>(() => currentRoute());
  const [config, setConfig] = useState<PublicConfig | null>(null);
  const [me, setMe] = useState<Me | null>(null);
  const [tenant, setTenant] = useState<PublicTenant | null>(null);
  const [tenantError, setTenantError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [offline, setOffline] = useState(false);
  const [switching, setSwitching] = useState(false);

  const site = siteKind();
  const publicOnly = site === "www" || site === "order";

  useEffect(() => {
    const onPop = () => setRoute(currentRoute());
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  useEffect(() => {
    if (publicOnly) {
      setLoading(false);
      return;
    }
    void load();
  }, [publicOnly]);

  async function load() {
    try {
      const [publicConfig, current] = await Promise.all([
        api.config().catch(() => null),
        api.me().catch((err) => {
          if (err instanceof ApiError && (err.status === 401 || err.status === 403)) return null;
          throw err;
        }),
      ]);
      setConfig(publicConfig?.data ?? null);
      setMe(current?.data ?? null);
      if (current?.data && window.location.pathname.startsWith("/auth/callback")) {
        window.history.replaceState(null, "", "/");
        setRoute(currentRoute());
      }
    } catch {
      setOffline(true);
    } finally {
      setLoading(false);
    }
  }

  // Resolve a company slug for admin-sewio.<domain>/<slug> and auth-sewio.<domain>/<slug>.
  const slugRoute = route.mode === "company" ? route.slug : route.mode === "auth" ? route.slug : undefined;
  useEffect(() => {
    if (!slugRoute) return;
    if (tenant?.slug === slugRoute) return;
    let cancelled = false;
    setTenant(null);
    setTenantError(null);
    api.publicTenant(slugRoute)
      .then((result) => { if (!cancelled) setTenant(result.data); })
      .catch(() => { if (!cancelled) setTenantError(`No company found at /${slugRoute}.`); });
    return () => { cancelled = true; };
  }, [slugRoute]);

  // A signed-in visitor on the auth host belongs in the admin app.
  useEffect(() => {
    if (site !== "auth" || !me || loading) return;
    const slug = route.mode === "auth" ? route.slug : undefined;
    const target = siteURL("admin") + (slug ? `/${slug}` : me.active_tenant?.slug ? `/${me.active_tenant.slug}` : "");
    window.location.replace(target);
  }, [site, me, loading, route.mode, route.mode === "auth" ? route.slug : ""]);

  // Admin host: signed-out visitors are sent to the auth host once. If the
  // cookie cannot be shared (e.g. IP-only dev host), the inline form is shown.
  useEffect(() => {
    if (site !== "admin" || me || loading) return;
    if (route.mode !== "admin-home" && route.mode !== "company") return;
    // *.localhost is a separate cookie jar in browsers, so keep the sign-in
    // form inline in local development instead of bouncing to auth-sewio.localhost.
    if (isLocalHost()) return;
    const returnPath = route.mode === "company" ? `/${route.slug}` : "/";
    redirectToAuth(returnPath);
  }, [site, me, loading, route.mode, route.mode === "company" ? route.slug : ""]);

  // If the URL names a company the user belongs to, make it the active tenant.
  const membership = (route.mode === "company" || route.mode === "auth") && tenant
    ? me?.memberships.find((item) => item.tenant_slug === tenant.slug)
    : undefined;
  useEffect(() => {
    if (route.mode !== "company" || !membership || switching) return;
    if (me?.active_tenant?.slug === tenant?.slug) return;
    setSwitching(true);
    api.selectTenant(membership.tenant_id)
      .then((result) => {
        setMe((current) => current ? {
          ...current,
          active_tenant: result.data.active_tenant,
          membership: result.data.membership,
          permissions: result.data.permissions,
        } : current);
      })
      .catch(() => { /* the access check below shows the denial state */ })
      .finally(() => setSwitching(false));
  }, [route.mode, membership?.tenant_id, me?.active_tenant?.slug, tenant?.slug]);

  function handleAuthenticated(auth: AuthResponse) {
    const next: Me = {
      user: auth.user,
      active_tenant: auth.active_tenant,
      membership: auth.membership,
      memberships: auth.memberships,
      permissions: auth.permissions,
      expires_at: auth.expires_at,
    };
    setMe(next);
    if (site === "auth") {
      const slug = route.mode === "auth" ? route.slug : undefined;
      const target = siteURL("admin") + (slug ? `/${slug}` : auth.active_tenant?.slug ? `/${auth.active_tenant.slug}` : "");
      window.location.replace(target);
    }
  }

  async function handleLogout() {
    await api.logout().catch(() => undefined);
    setMe(null);
    setSwitching(false);
    if (site !== "plain") {
      window.location.replace(siteURL("auth"));
    }
  }

  function wizard(onDone: () => Promise<void>) {
    return (
      <OnboardingWizard
        me={me!}
        onComplete={async () => {
          await onDone();
        }}
      />
    );
  }

  if (loading) {
    return (
      <div className="splash">
        <img className="brand-logo lg" src={sewioMark} alt="" />
        <p>Loading…</p>
      </div>
    );
  }

  if (route.mode === "legal") {
    return <LegalPage kind={route.kind} />;
  }

  if (route.mode === "landing" || (site === "plain" && route.mode === "root" && !me && !offline)) {
    return <Landing />;
  }

  if (route.mode === "portal") {
    return <Portal />;
  }

  if (route.mode === "worker") {
    return <WorkerPortal />;
  }

  if (route.mode === "status") {
    return <StatusPage />;
  }

  if (route.mode === "storefront") {
    return <Storefront slug={route.slug} />;
  }

  if (offline) {
    return (
      <div className="splash">
        <div className="alert alert-error">The API is not reachable. Start the server and refresh.</div>
      </div>
    );
  }

  if (route.mode === "reset") return <ResetPasswordFlow />;
  if (route.mode === "invite") {
    return <AcceptInvitationFlow onAuthenticated={handleAuthenticated} />;
  }
  if (route.mode === "verify") {
    return <VerifyEmailFlow onDone={() => { window.location.href = site === "plain" ? "/" : siteURL("auth"); }} />;
  }

  // auth-sewio.<domain>
  if (route.mode === "auth") {
    if (me) {
      return (
        <div className="splash">
          <img className="brand-logo lg" src={sewioMark} alt="" />
          <p>Opening workspace…</p>
        </div>
      );
    }
    if (tenantError) {
      return (
        <div className="splash">
          <div className="card centered-card">
            <span className="eyebrow">Company</span>
            <h2>Company not found</h2>
            <p className="muted">{tenantError}</p>
            <a className="btn btn-primary" href={siteURL("auth")}>Go to sign in</a>
          </div>
        </div>
      );
    }
    if (route.slug && !tenant) {
      return (
        <div className="splash">
          <img className="brand-logo lg" src={sewioMark} alt="" />
          <p>Opening sign in…</p>
        </div>
      );
    }
    return <AuthScreen config={config} onAuthenticated={handleAuthenticated} tenantName={tenant?.name} loginOnly={Boolean(route.slug)} />;
  }

  // superadmin-sewio.<domain>
  if (route.mode === "superadmin") {
    if (!me) return <AdminLogin onAuthenticated={setMe} />;
    if (!me.platform_admin) {
      return (
        <div className="admin-login-shell">
          <div className="admin-login-card card">
            <span className="eyebrow">Super admin</span>
            <h2>Access denied</h2>
            <p className="muted">{me.user.email} is not a platform administrator.</p>
            <div className="form-actions">
              <button className="btn btn-primary" onClick={() => void handleLogout()}>Sign out</button>
              <a className="btn btn-ghost" href={siteURL("auth")}>Company sign in</a>
            </div>
          </div>
        </div>
      );
    }
    return <AdminConsole me={me} onLogout={handleLogout} />;
  }

  if (route.mode === "unknown") {
    return (
      <div className="splash">
        <div className="card centered-card">
          <h2>Page not found</h2>
          <p className="muted">Check the address or return to the home page.</p>
          <a className="btn btn-primary" href={site === "plain" ? "/" : siteURL("www")}>Go home</a>
        </div>
      </div>
    );
  }

  if (route.mode === "company") {
    if (tenantError) {
      return (
        <div className="splash">
          <div className="card centered-card">
            <span className="eyebrow">Company</span>
            <h2>Company not found</h2>
            <p className="muted">{tenantError}</p>
            <a className="btn btn-primary" href={site === "plain" ? "/" : siteURL("www")}>Go home</a>
          </div>
        </div>
      );
    }
    if (!tenant) {
      return (
        <div className="splash">
          <img className="brand-logo lg" src={sewioMark} alt="" />
          <p>Opening workspace…</p>
        </div>
      );
    }
    if (!me) {
      return <AuthScreen config={config} onAuthenticated={handleAuthenticated} tenantName={tenant.name} loginOnly />;
    }
    if (!membership) {
      return (
        <CompanyPicker
          memberships={me.memberships ?? []}
          email={me.user.email}
          attemptedCompany={tenant.name}
          onSignOut={() => void handleLogout()}
        />
      );
    }
    if (switching || me.active_tenant?.slug !== tenant.slug) {
      return (
        <div className="splash">
          <img className="brand-logo lg" src={sewioMark} alt="" />
          <p>Opening {tenant.name}…</p>
        </div>
      );
    }
    return workspaceFor(me);
  }

  // admin-sewio.<domain> root or legacy plain root.
  if (!me) {
    return site === "plain"
      ? <Landing />
      : <AuthScreen config={config} onAuthenticated={handleAuthenticated} />;
  }

  return workspaceFor(me);

  function workspaceFor(current: Me) {
    const needsSetup = Boolean(current.active_tenant && !current.active_tenant.onboarded) &&
      (current.permissions.includes("onboarding.manage") || current.permissions.includes("settings.manage"));
    if (needsSetup) {
      return wizard(async () => {
        const fresh = await api.me().catch(() => null);
        if (fresh?.data) setMe(fresh.data);
        else window.location.reload();
      });
    }
    return <Workspace me={current} onLogout={handleLogout} />;
  }
}
