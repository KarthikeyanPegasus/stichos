export type SiteKind = "admin" | "auth" | "superadmin" | "www" | "order" | "plain";

/** Product-specific subdomain suffix, e.g. auth-sewio.example.com. */
const configuredSuffix = typeof import.meta.env.VITE_SITE_SUFFIX === "string"
  ? import.meta.env.VITE_SITE_SUFFIX.trim().replace(/^-+|-+$/g, "")
  : "";
const SITE_SUFFIX = configuredSuffix || "sewio";

const siteKinds: Array<Exclude<SiteKind, "plain">> = ["superadmin", "admin", "auth", "www", "order"];

function subdomainPrefix(kind: Exclude<SiteKind, "plain">): string {
  // The marketing site is the product name itself: sewio.example.com.
  if (kind === "www") return SITE_SUFFIX || "www";
  return SITE_SUFFIX ? `${kind}-${SITE_SUFFIX}` : kind;
}

function matchHost(host: string): { kind: Exclude<SiteKind, "plain">; base: string } | null {
  // Current URL plan: auth-sewio.example.com.
  for (const kind of siteKinds) {
    const prefix = subdomainPrefix(kind) + ".";
    if (host.startsWith(prefix)) return { kind, base: host.slice(prefix.length) };
  }
	  // The first version of the prefixed URL plan used www-sewio for landing.
	  if (SITE_SUFFIX) {
	    const legacyWWW = `www-${SITE_SUFFIX}.`;
	    if (host.startsWith(legacyWWW)) return { kind: "www", base: host.slice(legacyWWW.length) };
	  }
	  // Legacy first-level prefixes keep old links working during migration.
	  for (const kind of siteKinds) {
	    const prefix = kind + ".";
	    if (host.startsWith(prefix)) return { kind, base: host.slice(prefix.length) };
	  }
	  return null;
}

/** Which of the public sites the current hostname belongs to. */
export function siteKind(): SiteKind {
  return matchHost(window.location.hostname.toLowerCase())?.kind ?? "plain";
}

/** The shared domain behind the current subdomain, e.g. admin-sewio.acme.com → acme.com. */
export function baseDomain(): string {
  const host = window.location.hostname.toLowerCase();
  return matchHost(host)?.base ?? host;
}

/** Absolute URL for one of the subdomains, preserving protocol and port. */
export function siteURL(kind: Exclude<SiteKind, "plain">): string {
  const { protocol, port } = window.location;
  const suffix = port ? `:${port}` : "";
  return `${protocol}//${subdomainPrefix(kind)}.${baseDomain()}${suffix}`;
}

/** Public order page for a company slug. */
export function storefrontURL(slug: string): string {
  return `${siteURL("order")}/${encodeURIComponent(slug)}`;
}

/** Local development hosts (localhost and *.localhost) behave a little differently. */
export function isLocalHost(): boolean {
  const host = window.location.hostname.toLowerCase();
  return host === "localhost" || host.endsWith(".localhost") || /^\d+(\.\d+){3}$/.test(host);
}

/** Which top-level site should handle this hostname right now. */
export function currentSite(): SiteKind {
  return siteKind();
}
