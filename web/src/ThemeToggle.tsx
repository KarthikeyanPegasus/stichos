import { useEffect, useState } from "react";
import { applyTheme, getThemeMode, resolveTheme, setThemeMode, ThemeMode } from "./theme";

const order: ThemeMode[] = ["system", "light", "dark"];
const labels: Record<ThemeMode, string> = { system: "System theme", light: "Light theme", dark: "Dark theme" };

export function ThemeToggle() {
  const [mode, setMode] = useState<ThemeMode>(() => getThemeMode());
  const [resolved, setResolved] = useState<"light" | "dark">(() => resolveTheme(getThemeMode()));

  useEffect(() => {
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    const onChange = () => {
      const current = getThemeMode();
      if (current === "system") {
        applyTheme("system");
        setResolved(resolveTheme("system"));
      }
    };
    const onTheme = () => { setMode(getThemeMode()); setResolved(resolveTheme(getThemeMode())); };
    media.addEventListener("change", onChange);
    window.addEventListener("sewio:theme", onTheme);
    return () => { media.removeEventListener("change", onChange); window.removeEventListener("sewio:theme", onTheme); };
  }, []);

  function cycle() {
    const next = order[(order.indexOf(mode) + 1) % order.length];
    setThemeMode(next);
    setMode(next);
    setResolved(resolveTheme(next));
  }

  return (
    <button type="button" className="theme-toggle" onClick={cycle}
      aria-label={`${labels[mode]} — switch theme`} title={`${labels[mode]} (${resolved})`}>
      <span aria-hidden="true">{resolved === "dark" ? "☾" : "☀"}</span>
      <span className="theme-toggle-label">{mode}</span>
    </button>
  );
}
