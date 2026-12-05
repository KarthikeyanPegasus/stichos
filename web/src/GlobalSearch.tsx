import { useEffect, useRef, useState } from "react";
import { ApiError, SearchHit, searchApi } from "./api";

type Page = "customers" | "orders" | "billing" | "inventory" | "procurement";
type Props = {
  open: boolean;
  onClose: () => void;
  onNavigate: (page: Page) => void;
};

const typeMeta: Record<string, { label: string; page: Page; icon: string }> = {
  customer: { label: "Customer", page: "customers", icon: "◉" },
  order: { label: "Order", page: "orders", icon: "▤" },
  invoice: { label: "Invoice", page: "billing", icon: "₹" },
  product: { label: "Product", page: "inventory", icon: "▦" },
  material: { label: "Material", page: "inventory", icon: "◫" },
  supplier: { label: "Supplier", page: "procurement", icon: "⬡" },
};

export function GlobalSearch({ open, onClose, onNavigate }: Props) {
  const [query, setQuery] = useState("");
  const [hits, setHits] = useState<SearchHit[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [active, setActive] = useState(0);
  const inputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (!open) return;
    setQuery("");
    setHits([]);
    setError(null);
    setActive(0);
    window.setTimeout(() => inputRef.current?.focus(), 30);
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const term = query.trim();
    if (term.length < 2) {
      setHits([]);
      setLoading(false);
      return;
    }
    setLoading(true);
    const timer = window.setTimeout(() => {
      searchApi.query(term)
        .then((result) => { setHits(result.data); setActive(0); })
        .catch((err) => setError(err instanceof ApiError ? err.message : "Search failed."))
        .finally(() => setLoading(false));
    }, 220);
    return () => window.clearTimeout(timer);
  }, [query, open]);

  useEffect(() => {
    if (!open) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
      if (event.key === "ArrowDown") {
        event.preventDefault();
        setActive((current) => Math.min(current + 1, Math.max(hits.length - 1, 0)));
      }
      if (event.key === "ArrowUp") {
        event.preventDefault();
        setActive((current) => Math.max(current - 1, 0));
      }
      if (event.key === "Enter" && hits[active]) {
        const meta = typeMeta[hits[active].type];
        if (meta) {
          onNavigate(meta.page);
          onClose();
        }
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, hits, active, onNavigate, onClose]);

  if (!open) return null;

  return (
    <div className="search-overlay" role="dialog" aria-modal="true" aria-label="Search workspace" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <div className="search-panel">
        <div className="search-field">
          <span aria-hidden="true">⌕</span>
          <input
            ref={inputRef}
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="Search customers, orders, invoices, products…"
            aria-label="Search workspace"
          />
          <kbd>Esc</kbd>
        </div>
        {error && <div className="search-error">{error}</div>}
        <div className="search-results">
          {query.trim().length < 2 ? (
            <p className="search-hint">Type at least two characters. Use ↑ ↓ and Enter to jump.</p>
          ) : loading ? (
            <p className="search-hint">Searching…</p>
          ) : hits.length === 0 ? (
            <p className="search-hint">No records match “{query.trim()}”.</p>
          ) : (
            hits.map((hit, index) => {
              const meta = typeMeta[hit.type] ?? { label: hit.type, page: "orders" as Page, icon: "•" };
              return (
                <button
                  key={hit.type + hit.id}
                  type="button"
                  className={`search-hit${index === active ? " active" : ""}`}
                  onMouseEnter={() => setActive(index)}
                  onClick={() => { onNavigate(meta.page); onClose(); }}
                >
                  <span className="search-hit-icon">{meta.icon}</span>
                  <span className="search-hit-main">
                    <strong>{hit.label}</strong>
                    <small>{hit.sublabel || meta.label}</small>
                  </span>
                  <span className="search-hit-type">{meta.label}</span>
                  {hit.meta && <span className="search-hit-meta">{hit.meta.replace(/_/g, " ")}</span>}
                </button>
              );
            })
          )}
        </div>
        <div className="search-foot">
          <span><kbd>↑</kbd><kbd>↓</kbd> navigate</span>
          <span><kbd>Enter</kbd> open</span>
          <span><kbd>⌘K</kbd> anywhere</span>
        </div>
      </div>
    </div>
  );
}
