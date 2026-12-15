import { useEffect, useState } from "react";
import { api, ApiError, Me, OnboardingStatus, StorefrontAdmin, storefrontApi } from "./api";

type SettingsSection = "general" | "team" | "operations" | "storefront" | "security";
 type Page = "customers" | "inventory" | "orders" | "production";

type Props = {
  me: Me;
  onOpenSection: (section: SettingsSection) => void;
  onNavigate?: (page: Page) => void;
};

type Action = { label: string; run: () => void };

export function AdoptionChecklist({ me, onOpenSection, onNavigate }: Props) {
  const [status, setStatus] = useState<OnboardingStatus | null>(null);
  const [storefront, setStorefront] = useState<StorefrontAdmin | null>(null);
  const [error, setError] = useState<string | null>(null);
  const hasStorefront = me.features?.["module.storefront"] !== false;

  useEffect(() => {
    let cancelled = false;
    Promise.all([
      api.onboarding().catch(() => null),
      hasStorefront ? storefrontApi.settings().catch(() => null) : Promise.resolve(null),
    ]).then(([onboarding, shop]) => {
      if (cancelled) return;
      setStatus(onboarding?.data ?? null);
      setStorefront(shop?.data ?? null);
    }).catch((err) => {
      if (!cancelled) setError(err instanceof ApiError ? err.message : "Could not load workspace setup.");
    });
    return () => { cancelled = true; };
  }, [hasStorefront]);

  const items: { key: string; label: string; complete: boolean; action?: Action }[] = [
    {
      key: "profile",
      label: "Business profile",
      complete: Boolean(status?.checklist.find((item) => item.key === "business_profile")?.complete),
      action: { label: "Open", run: () => onOpenSection("general") },
    },
    {
      key: "locations",
      label: "Locations and workshops",
      complete: Boolean(status?.checklist.find((item) => item.key === "locations")?.complete),
      action: { label: "Open", run: () => onOpenSection("general") },
    },
    {
      key: "numbering",
      label: "Document numbering",
      complete: Boolean(status?.checklist.find((item) => item.key === "numbering")?.complete),
      action: { label: "Set up", run: () => onOpenSection("operations") },
    },
    {
      key: "catalogue",
      label: "Customers, products and materials",
      complete: Boolean(status?.checklist.find((item) => item.key === "catalogue")?.complete),
      action: onNavigate ? { label: "Add data", run: () => onNavigate("customers") } : undefined,
    },
    {
      key: "team",
      label: "Invite your team",
      complete: Boolean(status?.checklist.find((item) => item.key === "team")?.complete),
      action: { label: "Invite", run: () => onOpenSection("team") },
    },
    ...(hasStorefront ? [{
      key: "storefront",
      label: "Publish your order page",
      complete: Boolean(storefront?.settings.enabled),
      action: { label: "Open", run: () => onOpenSection("storefront") },
    }] : []),
    {
      key: "mfa",
      label: "Protect sign-in with MFA",
      complete: Boolean(me.user.mfa_enabled),
      action: { label: "Secure", run: () => onOpenSection("security") },
    },
  ];

  if (error) return null;
  if (!status) return null;

  const done = items.filter((item) => item.complete).length;
  const percent = Math.round((done / items.length) * 100);

  return (
    <section className="card adoption-card">
      <div className="card-head">
        <div>
          <h3>{done === items.length ? "Workspace setup complete" : "Finish setting up your workspace"}</h3>
          <p className="muted">
            {done === items.length
              ? "Everything essential is in place. Keep the loop moving with a real order."
              : `${done} of ${items.length} steps done. Complete the next one to get more from Sewio.`}
          </p>
        </div>
        <span className={`badge ${done === items.length ? "badge-success" : "badge-warning"}`}>{percent}%</span>
      </div>

      <div className="progress" aria-hidden="true">
        <span style={{ width: `${percent}%` }} />
      </div>

      <ul className="adoption-list">
        {items.map((item) => (
          <li key={item.key} className={item.complete ? "done" : ""}>
            <span className="adoption-check" aria-hidden="true">{item.complete ? "✓" : ""}</span>
            <span className="adoption-label">{item.label}</span>
            {!item.complete && item.action && (
              <button type="button" className="link adoption-action" onClick={item.action.run}>{item.action.label}</button>
            )}
          </li>
        ))}
      </ul>

      {done === items.length && onNavigate && (
        <div className="adoption-next">
          <span className="muted small">Next best action</span>
          <button type="button" className="btn btn-primary btn-sm" onClick={() => onNavigate("orders")}>Create an order</button>
          <button type="button" className="btn btn-ghost btn-sm" onClick={() => onNavigate("production")}>Record production</button>
        </div>
      )}
    </section>
  );
}
