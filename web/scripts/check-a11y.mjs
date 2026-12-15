import { readFile } from "node:fs/promises";
import { join } from "node:path";

const dist = join(process.cwd(), "dist");
const index = await readFile(join(dist, "index.html"), "utf8");
if (!index.includes('src="/theme-init.js"') || index.includes("<script>\n")) {
  throw new Error("theme bootstrap must be the external /theme-init.js script (CSP forbids inline scripts)");
}
const themeInit = await readFile(join(dist, "theme-init.js"), "utf8");
if (!themeInit.includes("data-theme") || !themeInit.includes("prefers-color-scheme")) {
  throw new Error("theme bootstrap missing from /theme-init.js");
}
const headers = await readFile(join(dist, "_headers"), "utf8");
for (const header of ["Content-Security-Policy", "Strict-Transport-Security", "X-Frame-Options", "frame-ancestors 'none'", "https://static.cloudflareinsights.com", "https://cloudflareinsights.com"]) {
  if (!headers.includes(header)) throw new Error(`static host security header missing: ${header}`);
}
const cssFiles = (await import("node:fs/promises")).readdir(join(dist, "assets"));
let css = "";
for (const file of await cssFiles) {
  if (file.endsWith(".css")) css += await readFile(join(dist, "assets", file), "utf8");
}
for (const needle of ["data-theme=dark", "prefers-reduced-motion", ":focus-visible", ".skip-link"]) {
  if (!css.includes(needle)) throw new Error(`missing accessibility rule: ${needle}`);
}
const jsFiles = await (await import("node:fs/promises")).readdir(join(dist, "assets"));
let js = "";
for (const file of await jsFiles) {
  if (file.endsWith(".js")) js += await readFile(join(dist, "assets", file), "utf8");
}
if (!js.includes("switch theme")) throw new Error("theme toggle not bundled");
console.log("Accessibility checks OK: theme bootstrap, dark theme, focus styles, reduced motion, skip link and theme toggle are present.");
