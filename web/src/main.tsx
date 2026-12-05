import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import { InstallPrompt, OfflineBanner } from "./PWA";
import { ThemeToggle } from "./ThemeToggle";
import { ErrorBoundary } from "./ErrorBoundary";
import { LanguageProvider } from "./i18n";
import { applyTheme, getThemeMode } from "./theme";
import "./styles.css";

applyTheme(getThemeMode());

if ("serviceWorker" in navigator && import.meta.env.PROD) {
  window.addEventListener("load", () => {
    navigator.serviceWorker.register("/sw.js").catch(() => undefined);
  });
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <LanguageProvider>
      <ErrorBoundary>
        <App />
      </ErrorBoundary>
    </LanguageProvider>
    <ThemeToggle />
    <OfflineBanner />
    <InstallPrompt />
  </StrictMode>,
);
