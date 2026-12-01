import { Me } from "./api";
import { sewioMark } from "./assets";
import { Platform } from "./Platform";

type Props = {
  me: Me;
  onLogout: () => void | Promise<void>;
};

export function AdminConsole({ me, onLogout }: Props) {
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
        <div className="admin-topbar-actions">
          <span className="muted small">{me.user.email}</span>
          <button className="btn btn-ghost btn-sm" onClick={() => void onLogout()}>Sign out</button>
        </div>
      </header>
      <main className="content admin-content">
        <Platform me={me} />
      </main>
    </div>
  );
}
