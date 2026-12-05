import { ReactNode } from "react";
import { useI18n } from "./i18n";

export function PageLoading({ label, rows = 3 }: { label?: string; rows?: number }) {
  const { t } = useI18n();
  const text = label ?? t("common.loading");
  return (
    <div className="page-loading" role="status" aria-live="polite" aria-busy="true">
      <span className="sr-only">{text}</span>
      <div className="skeleton skeleton-line wide" />
      {Array.from({ length: rows }, (_, index) => (
        <div className="skeleton-row" key={index}>
          <div className="skeleton skeleton-line" />
          <div className="skeleton skeleton-block" />
        </div>
      ))}
    </div>
  );
}

export function PageError({ message, onRetry }: { message: string; onRetry?: () => void }) {
  const { t } = useI18n();
  return (
    <div className="page-error" role="alert">
      <div>
        <strong>{t("common.errorTitle")}</strong>
        <p className="muted small">{message}</p>
      </div>
      {onRetry && <button className="btn btn-ghost btn-sm" type="button" onClick={onRetry}>{t("common.tryAgain")}</button>}
    </div>
  );
}

export function PageEmpty({ title, description, action }: { title: string; description?: string; action?: ReactNode }) {
  return (
    <div className="page-empty">
      <div className="page-empty-mark" aria-hidden="true">◇</div>
      <strong>{title}</strong>
      {description && <p className="muted small">{description}</p>}
      {action}
    </div>
  );
}
