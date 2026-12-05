import { useEffect } from "react";
import { createPortal } from "react-dom";
import { navigationShortcuts, shortcutHelp } from "./shortcuts";
import { useI18n } from "./i18n";

export function ShortcutHelp({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useI18n();
  useEffect(() => {
    if (!open) return;
    const onKey = (event: KeyboardEvent) => { if (event.key === "Escape") onClose(); };
    document.addEventListener("keydown", onKey);
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = "";
    };
  }, [open, onClose]);

  if (!open) return null;
  return createPortal((
    <>
      <div className="drawer-overlay" onClick={onClose} />
      <aside className="side-sheet shortcut-sheet" role="dialog" aria-modal="true" aria-label="Keyboard shortcuts">
        <div className="sheet-head">
          <div><span className="eyebrow">{t("shortcut.powerUser")}</span><h3>{t("shortcut.title")}</h3><p className="muted small">{t("shortcut.subtitle")}</p></div>
          <button className="icon-btn" onClick={onClose} aria-label="Close">×</button>
        </div>
        <div className="sheet-body">
          <ul className="shortcut-list">
            {shortcutHelp.map((item) => (
              <li key={item.keys}><kbd>{item.keys}</kbd><span>{item.label}</span></li>
            ))}
          </ul>
          <div className="subsection">
            <h4>{t("shortcut.goToPage")}</h4>
            <p className="muted small">{t("shortcut.pressG")}</p>
            <ul className="shortcut-grid">
              {navigationShortcuts.map((shortcut) => (
                <li key={shortcut.page}><kbd>{shortcut.key}</kbd><span>{t(`nav.${shortcut.page}`)}</span></li>
              ))}
            </ul>
          </div>
        </div>
      </aside>
    </>
  ), document.body);
}
