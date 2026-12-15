import { readFile, readdir } from "node:fs/promises";
import { join } from "node:path";

const src = join(process.cwd(), "src");
const state = await readFile(join(src, "PageState.tsx"), "utf8");
for (const name of ["PageLoading", "PageError", "PageEmpty"]) {
  if (!state.includes(`export function ${name}`)) throw new Error(`missing ${name}`);
}
const boundary = await readFile(join(src, "ErrorBoundary.tsx"), "utf8");
if (!boundary.includes("getDerivedStateFromError")) throw new Error("error boundary missing");
const main = await readFile(join(src, "main.tsx"), "utf8");
if (!main.includes("<ErrorBoundary>")) throw new Error("error boundary not mounted");
const pwa = await readFile(join(src, "PWA.tsx"), "utf8");
for (const needle of ["Back online", "aria-live", "queued"]) {
  if (!pwa.includes(needle)) throw new Error(`offline banner missing ${needle}`);
}
const workspace = await readFile(join(src, "Workspace.tsx"), "utf8");
for (const needle of ["savedWorkspacePage", "workspacePageKey", "localStorage.setItem(storedPageKey, page)"]) {
  if (!workspace.includes(needle)) throw new Error(`workspace page persistence missing ${needle}`);
}
const settings = await readFile(join(src, "Settings.tsx"), "utf8");
if (!settings.includes('current ? " current"')) throw new Error("current subscription plan is not highlighted");
const pages = ["Orders.tsx", "Customers.tsx", "Inventory.tsx", "Production.tsx", "Reports.tsx", "Calendar.tsx", "Billing.tsx"];
let adopted = 0;
for (const page of pages) {
  const text = await readFile(join(src, page), "utf8");
  if (text.includes("PageLoading")) adopted++;
}
if (adopted < 5) throw new Error(`only ${adopted} pages adopt PageLoading`);
const files = await readdir(src);
console.log(`Page-state checks OK: shared loading/error/empty components, error boundary and offline banner; ${adopted} pages adopt shared states.`);
