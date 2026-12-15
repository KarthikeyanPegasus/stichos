import { readFile } from "node:fs/promises";
import { join } from "node:path";

const src = join(process.cwd(), "src");
const storefront = await readFile(join(src, "Storefront.tsx"), "utf8");
const portal = await readFile(join(src, "Portal.tsx"), "utf8");
const css = await readFile(join(src, "styles.css"), "utf8");

const checks = [
  [storefront, 'href="#sf-main"', "storefront skip link"],
  [storefront, 'id="sf-main"', "storefront main landmark"],
  [storefront, 'aria-live="assertive"', "storefront assertive error announcement"],
  [storefront, 'aria-pressed={catalogueCategory === category}', "storefront category pressed state"],
  [storefront, 'role="status" aria-live="polite"', "storefront live product count"],
  [storefront, "Clear filters", "storefront filter reset"],
  [storefront, "Array.isArray(data.currencies)", "nullable storefront currency normalization"],
  [storefront, "Array.isArray(data.products)", "nullable storefront product normalization"],
  [storefront, "Array.isArray(data.settings?.sections)", "nullable storefront section normalization"],
  [portal, 'href="#portal-main"', "portal skip link"],
  [portal, 'id="portal-main"', "portal main landmark"],
  [portal, 'aria-label="Portal"', "portal navigation label"],
  [portal, 'role="alert"', "portal error alert"],
  [css, ".sf-shell .skip-link", "storefront skip-link style"],
  [css, ".op-shell .skip-link", "portal skip-link style"],
  [css, ".sf-shell a:focus-visible", "storefront focus styles"],
  [css, ".op-shell a:focus-visible", "portal focus styles"],
  [css, ".sf-shell *, .op-shell *", "storefront and portal reduced motion"],
];
for (const [text, needle, label] of checks) {
  if (!text.includes(needle)) throw new Error(`missing ${label}`);
}
console.log("Storefront/portal accessibility checks OK: skip links, main landmarks, nav labels, alerts, focus-visible and reduced-motion rules are present.");
