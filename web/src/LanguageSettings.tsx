import { useState } from "react";
import { ApiError, configApi, Me } from "./api";
import { languages, Language, useI18n } from "./i18n";

export function LanguageSettings({ me }: { me: Me }) {
  const { language, setLanguage, t } = useI18n();
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const canManage = me.permissions.includes("settings.manage");

  async function change(next: Language) {
    setLanguage(next);
    setNotice(null); setError(null);
    if (!canManage) return;
    try {
      await configApi.savePreferences({ "ui.locale": next });
      setNotice(t("language.saved"));
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : t("language.failed"));
    }
  }

  return (
    <section className="card">
      <div className="card-head"><div><h3>{t("language.title")}</h3><p className="muted">{t("language.description")}</p></div></div>
      {notice && <div className="alert alert-success">{notice}</div>}
      {error && <div className="alert alert-error">{error}</div>}
      <div className="language-grid" role="radiogroup" aria-label={t("language.title")}>
        {languages.map((option) => (
          <button key={option.code} type="button" role="radio" aria-checked={language === option.code}
            className={`language-option${language === option.code ? " active" : ""}`} onClick={() => void change(option.code)}>
            <strong>{option.label}</strong>
            <span className="muted small">{option.english}</span>
          </button>
        ))}
      </div>
    </section>
  );
}
