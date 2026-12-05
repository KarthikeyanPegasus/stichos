export type ThemeMode = "system" | "light" | "dark";
const KEY = "sewio.theme";

export function getThemeMode(): ThemeMode {
  try {
    const value = localStorage.getItem(KEY);
    if (value === "light" || value === "dark" || value === "system") return value;
  } catch { /* storage unavailable */ }
  return "system";
}

export function resolveTheme(mode: ThemeMode): "light" | "dark" {
  if (mode !== "system") return mode;
  return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

export function applyTheme(mode: ThemeMode) {
  document.documentElement.dataset.theme = resolveTheme(mode);
  document.documentElement.dataset.themeMode = mode;
}

export function setThemeMode(mode: ThemeMode) {
  try { localStorage.setItem(KEY, mode); } catch { /* storage unavailable */ }
  applyTheme(mode);
  window.dispatchEvent(new CustomEvent("sewio:theme", { detail: mode }));
}
