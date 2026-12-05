import { useEffect, useState } from "react";

type InstallEvent = Event & { prompt: () => Promise<void>; userChoice: Promise<{ outcome: string }> };

export function InstallPrompt() {
  const [promptEvent, setPromptEvent] = useState<InstallEvent | null>(null);
  const [dismissed, setDismissed] = useState(() => localStorage.getItem("sewio.install.dismissed") === "1");
  const [installed, setInstalled] = useState(false);

  useEffect(() => {
    const onPrompt = (event: Event) => {
      event.preventDefault();
      setPromptEvent(event as InstallEvent);
    };
    const onInstalled = () => { setInstalled(true); setPromptEvent(null); };
    window.addEventListener("beforeinstallprompt", onPrompt);
    window.addEventListener("appinstalled", onInstalled);
    if (window.matchMedia("(display-mode: standalone)").matches) setInstalled(true);
    return () => {
      window.removeEventListener("beforeinstallprompt", onPrompt);
      window.removeEventListener("appinstalled", onInstalled);
    };
  }, []);

  if (installed || dismissed || !promptEvent) return null;
  return (
    <div className="install-prompt" role="status">
      <div><strong>Install Sewio</strong><span className="muted small">Use it full-screen on the floor.</span></div>
      <button className="btn btn-primary btn-sm" onClick={async () => {
        await promptEvent.prompt();
        const choice = await promptEvent.userChoice;
        if (choice.outcome !== "accepted") {
          localStorage.setItem("sewio.install.dismissed", "1");
          setDismissed(true);
        }
        setPromptEvent(null);
      }}>Install</button>
      <button className="btn btn-ghost btn-sm" onClick={() => {
        localStorage.setItem("sewio.install.dismissed", "1");
        setDismissed(true);
      }}>Not now</button>
    </div>
  );
}

export function OfflineBanner() {
  const [offline, setOffline] = useState(!navigator.onLine);
  const [reconnected, setReconnected] = useState(false);
  useEffect(() => {
    let timer: number | undefined;
    const update = () => {
      const isOffline = !navigator.onLine;
      setOffline(isOffline);
      if (!isOffline) {
        setReconnected(true);
        window.clearTimeout(timer);
        timer = window.setTimeout(() => setReconnected(false), 4000);
      } else {
        setReconnected(false);
      }
    };
    window.addEventListener("online", update);
    window.addEventListener("offline", update);
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener("online", update);
      window.removeEventListener("offline", update);
    };
  }, []);
  if (offline) {
    return (
      <div className="offline-banner" role="status" aria-live="polite">
        Offline — page data may be stale and floor entries are queued on this device until the connection returns.
      </div>
    );
  }
  if (!reconnected) return null;
  return (
    <div className="offline-banner is-online" role="status" aria-live="polite">
      Back online — queued floor entries will sync automatically.
    </div>
  );
}
