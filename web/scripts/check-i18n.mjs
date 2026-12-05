import { readFile } from "node:fs/promises";
import { join } from "node:path";

const src = join(process.cwd(), "src");
const i18n = await readFile(join(src, "i18n.tsx"), "utf8");
for (const code of ['"en"', '"hi"', '"ta"', '"gu"']) {
  if (!i18n.includes(code)) throw new Error(`missing language ${code}`);
}
for (const page of ["overview", "orders", "production", "customers", "inventory", "billing", "reports", "settings"]) {
  const occurrences = (i18n.match(new RegExp(`"nav\\.${page}"`, "g")) ?? []).length;
  if (occurrences < 4) throw new Error(`nav.${page} missing from one or more dictionaries`);
}
const main = await readFile(join(src, "main.tsx"), "utf8");
if (!main.includes("LanguageProvider")) throw new Error("language provider not mounted");
const workspace = await readFile(join(src, "Workspace.tsx"), "utf8");
for (const needle of ['useI18n', 't(`nav.${item.key}`)', 't("common.search")', 't("common.shortcuts")']) {
  if (!workspace.includes(needle)) throw new Error(`workspace missing ${needle}`);
}
const settings = await readFile(join(src, "Settings.tsx"), "utf8");
if (!settings.includes("LanguageSettings")) throw new Error("language settings not rendered");
const language = await readFile(join(src, "LanguageSettings.tsx"), "utf8");
if (!language.includes('"ui.locale"') || !language.includes("radiogroup")) throw new Error("language picker not wired");
console.log("i18n checks OK: en/hi/ta/gu dictionaries, provider, navigation, search, shortcuts and language picker are wired.");
