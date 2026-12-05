import { readFile } from "node:fs/promises";
import { join } from "node:path";

const dist = join(process.cwd(), "dist");
const index = await readFile(join(dist, "index.html"), "utf8");
if (!index.includes("data-theme") || !index.includes("prefers-color-scheme")) {
  throw new Error("theme bootstrap missing from index.html");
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
