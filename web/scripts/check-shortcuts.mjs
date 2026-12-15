import { readFile } from "node:fs/promises";
import { join } from "node:path";

const src = join(process.cwd(), "src");
const shortcuts = await readFile(join(src, "shortcuts.ts"), "utf8");
for (const key of ["overview", "orders", "customers", "inventory", "billing", "reports", "settings"]) {
  if (!shortcuts.includes(`page: "${key}"`)) throw new Error(`missing navigation shortcut for ${key}`);
}
for (const exported of ["isTypingTarget", "shortcutForPage", "navigationShortcuts", "searchShortcutLabel"]) {
  if (!shortcuts.includes(`export`) || !shortcuts.includes(exported)) throw new Error(`missing ${exported}`);
}
for (const platform of ["/mac|iphone|ipad|ipod/i", '"Ctrl+K"']) {
  if (!shortcuts.includes(platform)) throw new Error(`platform-specific shortcut label missing ${platform}`);
}
const workspace = await readFile(join(src, "Workspace.tsx"), "utf8");
for (const needle of ["ShortcutHelp", "newOrderSignal", "shortcutForPage", "isTypingTarget", "searchShortcutLabel()", 'event.key === "?"', 'event.key === "/"', 'event.key === "["']) {
  if (!workspace.includes(needle)) throw new Error(`workspace missing ${needle}`);
}
const orders = await readFile(join(src, "Orders.tsx"), "utf8");
if (!orders.includes("newOrderSignal") || !orders.includes("setShowForm(true)")) throw new Error("new-order shortcut not wired to Orders");
const help = await readFile(join(src, "ShortcutHelp.tsx"), "utf8");
if (!help.includes('aria-modal="true"') || !help.includes("Escape")) throw new Error("shortcut help dialog missing accessibility");
const search = await readFile(join(src, "GlobalSearch.tsx"), "utf8");
if (!search.includes("searchShortcutLabel()")) throw new Error("search dialog shortcut label is not platform-aware");
console.log("Shortcut checks OK: page navigation, search, new-order, sidebar toggle, help dialog and editable-target guard are wired.");
