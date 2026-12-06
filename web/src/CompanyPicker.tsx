import type { Membership } from "./api";

type Props = {
  memberships: Membership[];
  email: string;
  attemptedCompany?: string;
  onSignOut: () => void;
};

/**
 * Shown when a signed-in user opens a company they are not a member of (for
 * example after Google sign-in from a tenant-specific URL). Lists every company
 * they can actually open instead of dead-ending on an access error.
 */
export function CompanyPicker({ memberships, email, attemptedCompany, onSignOut }: Props) {
  const companies = memberships.filter((item) => item.status === "active" || item.status === "");
  return (
    <div className="admin-login-shell">
      <div className="admin-login-card card company-picker">
        <span className="eyebrow">Choose a workspace</span>
        <h2>{companies.length > 0 ? "Your companies" : "No companies yet"}</h2>
        <p className="muted">
          Signed in as <strong>{email}</strong>.
          {attemptedCompany ? ` You don't have access to ${attemptedCompany}.` : ""}
          {companies.length > 0
            ? " Open a company you belong to below."
            : " Ask an owner for an invitation to get started."}
        </p>

        {companies.length > 0 && (
          <ul className="company-picker-list">
            {companies.map((company) => (
              <li key={company.tenant_id}>
                <a className="company-picker-item" href={`/${company.tenant_slug}`}>
                  <span className="company-picker-avatar" aria-hidden="true">
                    {company.tenant_name.slice(0, 1).toUpperCase()}
                  </span>
                  <span className="company-picker-text">
                    <strong>{company.tenant_name}</strong>
                    <small>{company.roles.length > 0 ? company.roles.join(" · ") : "Member"}</small>
                  </span>
                  <span className="company-picker-arrow" aria-hidden="true">→</span>
                </a>
              </li>
            ))}
          </ul>
        )}

        <div className="form-actions">
          <button type="button" className="btn btn-ghost" onClick={onSignOut}>
            Sign in with another account
          </button>
        </div>
      </div>
    </div>
  );
}
