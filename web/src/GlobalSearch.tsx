import { useEffect, useRef, useState } from "react";
import { ApiError, SearchHit, searchApi } from "./api";
import { searchShortcutLabel, type ShortcutPage } from "./shortcuts";

export type SearchPage = ShortcutPage | "platform";

export type SearchCommand = {
  page: SearchPage;
  label: string;
  sublabel: string;
  keywords?: string;
  icon?: string;
  settingsSection?: string;
};

type Props = {
  open: boolean;
  onClose: () => void;
  onNavigate: (page: SearchPage, hit?: SearchHit, command?: SearchCommand) => void;
  commands: SearchCommand[];
};

const recordMeta: Record<string, { label: string; page: SearchPage; icon: string }> = {
  customer: { label: "Customer", page: "customers", icon: "◉" },
  order: { label: "Order", page: "orders", icon: "▤" },
  invoice: { label: "Invoice", page: "billing", icon: "₹" },
  product: { label: "Product", page: "inventory", icon: "▦" },
  material: { label: "Material", page: "inventory", icon: "◫" },
  supplier: { label: "Supplier", page: "procurement", icon: "⬡" },
};

type Item = {
  key: string;
  page: SearchPage;
  label: string;
  sublabel: string;
  icon: string;
  typeLabel: string;
  meta?: string;
  hit?: SearchHit;
  command?: SearchCommand;
};

export function GlobalSearch({ open, onClose, onNavigate, commands }: Props) {
  const [query, setQuery] = useState("");
  const [hits, setHits] = useState<SearchHit[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [active, setActive] = useState(0);
  const inputRef = useRef<HTMLInputElement | null>(null);

  const term = query.trim();
  const lowered = term.toLowerCase();

  const commandItems: Item[] = term.length < 2 ? [] : commands
    .filter((command) => `${command.label} ${command.sublabel} ${command.keywords ?? ""}`.toLowerCase().includes(lowered))
    .slice(0, 6)
    .map((command) => ({
      key: `page-${command.page}-${command.settingsSection ?? ""}`,
      page: command.page,
      label: command.label,
      sublabel: command.sublabel,
      icon: command.icon ?? "›",
      typeLabel: "Page",
      command,
    }));

  const recordItems: Item[] = hits.map((hit) => {
    const meta = recordMeta[hit.type] ?? { label: hit.type, page: "orders" as SearchPage, icon: "•" };
    return {
      key: hit.type + hit.id,
      page: meta.page,
      label: hit.label,
      sublabel: hit.sublabel || meta.label,
      icon: meta.icon,
      typeLabel: meta.label,
      meta: hit.meta,
      hit,
    };
  });

  const items = [...commandItems, ...recordItems];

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
    if (term.length < 2) {
      setHits([]);
      setLoading(false);
      setError(null);
      setActive(0);
      return;
    }
    let cancelled = false;
    setHits([]);
    setActive(0);
    setLoading(true);
    setError(null);
    const timer = window.setTimeout(() => {
      searchApi.query(term)
        .then((result) => {
          if (cancelled) return;
          setHits(result.data);
          setActive(0);
        })
        .catch((err) => {
          if (!cancelled) setError(err instanceof ApiError ? err.message : "Search failed.");
        })
        .finally(() => {
          if (!cancelled) setLoading(false);
        });
    }, 220);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [term, open]);

  useEffect(() => {
    if (!open) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
      if (event.key === "ArrowDown") {
        event.preventDefault();
        setActive((current) => Math.min(current + 1, Math.max(items.length - 1, 0)));
      }
      if (event.key === "ArrowUp") {
        event.preventDefault();
        setActive((current) => Math.max(current - 1, 0));
      }
      if (event.key === "Enter" && items[active]) {
        const item = items[active];
        onNavigate(item.page, item.hit, item.command);
        onClose();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, items, active, onNavigate, onClose]);

  useEffect(() => {
    if (!open) return;
    document.getElementById(`search-hit-${active}`)?.scrollIntoView({ block: "nearest" });
  }, [open, active, items]);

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
            placeholder="Search pages, customers, orders, invoices…"
            aria-label="Search workspace"
          />
          <kbd>Esc</kbd>
        </div>
        {error && <div className="search-error">{error}</div>}
        <div className="search-results">
          {term.length < 2 ? (
            <p className="search-hint">Type at least two characters to find a page or record. Use ↑ ↓ and Enter to open.</p>
          ) : items.length === 0 ? (
            loading ? (
              <p className="search-hint">Searching…</p>
            ) : (
              <p className="search-hint">No pages or records match “{term}”.</p>
            )
          ) : (
            <>
              {items.map((item, index) => (
                <button
                  key={item.key}
                  id={`search-hit-${index}`}
                  type="button"
                  className={`search-hit${index === active ? " active" : ""}`}
                  onMouseEnter={() => setActive(index)}
                  onClick={() => { onNavigate(item.page, item.hit, item.command); onClose(); }}
                >
                  <span className="search-hit-icon">{item.icon}</span>
                  <span className="search-hit-main">
                    <strong>{item.label}</strong>
                    <small>{item.sublabel || item.typeLabel}</small>
                  </span>
                  <span className="search-hit-type">{item.typeLabel}</span>
                  {item.meta && <span className="search-hit-meta">{item.meta.replace(/_/g, " ")}</span>}
                </button>
              ))}
              {loading && <p className="search-hint">Searching records…</p>}
            </>
          )}
        </div>
        <div className="search-foot">
          <span><kbd>↑</kbd><kbd>↓</kbd> navigate</span>
          <span><kbd>Enter</kbd> open</span>
          <span><kbd>{searchShortcutLabel()}</kbd> anywhere</span>
        </div>
      </div>
    </div>
  );
}
