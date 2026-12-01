export type SiteKind = "admin" | "auth" | "superadmin" | "www" | "order" | "plain";

const sitePrefixes: SiteKind[] = ["superadmin", "admin", "auth", "www", "order"];

/** Which of the public sites the current hostname belongs to. */
export function siteKind(): SiteKind {
  const host = window.location.hostname.toLowerCase();
  for (const prefix of sitePrefixes) {
    if (host.startsWith(prefix + ".")) return prefix;
  }
  return "plain";
}

/** The shared domain behind the current subdomain, e.g. admin.acme.com → acme.com. */
export function baseDomain(): string {
  const host = window.location.hostname.toLowerCase();
  for (const prefix of sitePrefixes) {
    if (host.startsWith(prefix + ".")) return host.slice(prefix.length + 1);
  }
  return host;
}

/** Absolute URL for one of the subdomains, preserving protocol and port. */
export function siteURL(kind: Exclude<SiteKind, "plain">): string {
  const { protocol, port } = window.location;
  const suffix = port ? `:${port}` : "";
  return `${protocol}//${kind}.${baseDomain()}${suffix}`;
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
