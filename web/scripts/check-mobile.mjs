import { readFile } from "node:fs/promises";
import { join } from "node:path";

const src = join(process.cwd(), "src");
const css = await readFile(join(src, "styles.css"), "utf8");
for (const needle of ["table.mobile-cards", "td::before", "min-height: 44px", "font-size: 16px", "position: fixed; bottom: 0", "100dvh", "env(safe-area-inset-bottom)", ".landing-nav-links"]) {
  if (!css.includes(needle)) throw new Error(`missing mobile rule: ${needle}`);
}
const helper = await readFile(join(src, "mobileTables.ts"), "utf8");
for (const needle of ["decorateMobileTables", "MutationObserver", "dataset.label"]) {
  if (!helper.includes(needle)) throw new Error(`mobile table helper missing ${needle}`);
}
const workspace = await readFile(join(src, "Workspace.tsx"), "utf8");
if (!workspace.includes("observeMobileTables")) throw new Error("mobile table observer not mounted");
console.log("Mobile checks OK: card tables, labelled cells, full-width touch forms, bottom-sheet dialogs and 16px inputs are configured.");
