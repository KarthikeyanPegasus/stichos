import { useState } from "react";
import { Me } from "./api";
import { sewioMark } from "./assets";
import { Platform } from "./Platform";
import { Crm } from "./Crm";
import { NotificationManagement } from "./NotificationManagement";

type Props = {
  me: Me;
  onLogout: () => void | Promise<void>;
};

export function AdminConsole({ me, onLogout }: Props) {
  const [view, setView] = useState<"platform" | "crm" | "notifications">("platform");
  return (
    <div className="admin-shell">
      <header className="admin-topbar">
        <a className="admin-brand" href="/admin">
          <img className="brand-logo lg" src={sewioMark} alt="" />
          <span>
            <strong>Sewio</strong>
            <small>Super admin console</small>
          </span>
        </a>
        <nav className="crm-topnav" aria-label="Super admin sections">
          <button className={view === "platform" ? "active" : ""} onClick={() => setView("platform")}>Platform</button>
          <button className={view === "crm" ? "active" : ""} onClick={() => setView("crm")}>Sales &amp; CRM</button>
          <button className={view === "notifications" ? "active" : ""} onClick={() => setView("notifications")}>Notification Management</button>
        </nav>
        <div className="admin-topbar-actions">
          <span className="muted small">{me.user.email}</span>
          <button className="btn btn-ghost btn-sm" onClick={() => void onLogout()}>Sign out</button>
        </div>
      </header>
      <main className="content admin-content">
        {view === "platform" ? <Platform me={me} /> : view === "crm" ? <Crm /> : <NotificationManagement />}
      </main>
    </div>
  );
}
