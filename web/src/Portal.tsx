import { FormEvent, useEffect, useMemo, useState } from "react";
import { ApiError, PortalOrder, PortalSummary, portalApi } from "./api";
import { sewioLogo, sewioMark } from "./assets";
import { formatMoney } from "./format";

const statusMeta: Record<string, { label: string; tone: string }> = {
  draft: { label: "Awaiting confirmation", tone: "pending" },
  confirmed: { label: "Confirmed", tone: "open" },
  in_production: { label: "In production", tone: "progress" },
  ready_to_dispatch: { label: "Ready to dispatch", tone: "progress" },
  partially_delivered: { label: "Partially delivered", tone: "progress" },
  delivered: { label: "Delivered", tone: "done" },
  cancelled: { label: "Cancelled", tone: "muted" },
  closed: { label: "Closed", tone: "muted" },
};

const statusColors: Record<string, string> = {
  pending: "#ff9f0a",
  open: "#0a84ff",
  progress: "#5e5ce6",
  done: "#34c759",
  muted: "#8e8e93",
};

type Tab = "overview" | "orders" | "suppliers";
type OrderFilter = "all" | "open" | "delivered";

export function Portal() {
  const [summary, setSummary] = useState<PortalSummary | null>(null);
  const [orders, setOrders] = useState<PortalOrder[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [tab, setTab] = useState<Tab>("overview");
  const [filter, setFilter] = useState<OrderFilter>("all");
  const [query, setQuery] = useState("");

  useEffect(() => {
    void load();
  }, []);

  async function load() {
    setLoading(true);
    try {
      const account = await portalApi.summary();
      setSummary(account.data);
      const list = await portalApi.orders();
      setOrders(list.data);
    } catch (err) {
      if (!(err instanceof ApiError && err.status === 401)) {
        setError(err instanceof ApiError ? err.message : "Could not open the order portal.");
      }
    } finally {
      setLoading(false);
    }
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await portalApi.login(email.trim(), password);
      setEmail("");
      setPassword("");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not sign in.");
    } finally {
      setBusy(false);
    }
  }

  async function signOut() {
    await portalApi.logout().catch(() => undefined);
    setSummary(null);
    setOrders([]);
    setTab("overview");
  }

  const status = (value: string) => statusMeta[value] ?? { label: value.replace(/_/g, " "), tone: "open" };
  const isOpen = (value: string) => !["delivered", "cancelled", "closed"].includes(value);
  const openOrders = orders.filter((order) => isOpen(order.status)).length;
  const deliveredOrders = orders.filter((order) => order.status === "delivered").length;
  const currency = orders[0]?.currency ?? summary?.suppliers[0]?.currency ?? "INR";
  const totalValue = orders.reduce((sum, order) => sum + Number(order.grand_total), 0);

  const filteredOrders = useMemo(() => {
    const term = query.trim().toLowerCase();
    return orders.filter((order) => {
      if (filter === "open" && !isOpen(order.status)) return false;
      if (filter === "delivered" && order.status !== "delivered") return false;
      if (!term) return true;
      return order.order_number.toLowerCase().includes(term) || order.supplier_name.toLowerCase().includes(term);
    });
  }, [orders, filter, query]);

  const statusBreakdown = useMemo(() => {
    const counts = new Map<string, { label: string; tone: string; count: number }>();
    for (const order of orders) {
      const meta = status(order.status);
      const existing = counts.get(order.status);
      if (existing) existing.count += 1;
      else counts.set(order.status, { label: meta.label, tone: meta.tone, count: 1 });
    }
    return [...counts.values()].sort((a, b) => b.count - a.count);
  }, [orders]);

  if (loading) {
    return (
      <div className="op-shell op-loading-shell">
        <img src={sewioMark} alt="" />
        <p>Opening your order portal…</p>
      </div>
    );
  }

  if (!summary) {
    return <PortalAuth
      email={email}
      password={password}
      busy={busy}
      error={error}
      onEmail={setEmail}
      onPassword={setPassword}
      onSubmit={submit}
    />;
  }

  const navItems: { key: Tab; label: string; count?: number }[] = [
    { key: "overview", label: "Overview" },
    { key: "orders", label: "Orders", count: orders.length },
    { key: "suppliers", label: "Suppliers", count: summary.suppliers.length },
  ];

  return (
    <div className="op-shell">
      <aside className="op-rail">
        <a className="op-brand" href="/">
          <img src={sewioLogo} alt="Sewio" />
          <span>Order portal</span>
        </a>
        <div className="op-rail-user">
          <span className="op-avatar">{summary.email.slice(0, 1).toUpperCase()}</span>
          <div><strong>{summary.email.split("@")[0]}</strong><small>{summary.email}</small></div>
        </div>
        <nav className="op-nav" aria-label="Portal">
          {navItems.map((item) => (
            <button
              type="button"
              key={item.key}
              className={tab === item.key ? "active" : ""}
              onClick={() => setTab(item.key)}
            >
              <OpIcon name={item.key} />
              <span>{item.label}</span>
              {item.count !== undefined && item.count > 0 && <em>{item.count}</em>}
            </button>
          ))}
        </nav>
        <div className="op-rail-foot">
          <a href="/">
            <OpIcon name="store" />
            <span>Storefronts</span>
          </a>
          <button type="button" onClick={() => void signOut()}>Sign out</button>
          <small><img src={sewioMark} alt="" /> Powered by Sewio</small>
        </div>
      </aside>

      <div className="op-main">
        <header className="op-topbar">
          <div>
            <span className="op-crumb">Buyer portal / {tab}</span>
            <h1>{tab === "overview" ? "Overview" : tab === "orders" ? "All orders" : "Suppliers"}</h1>
          </div>
          <div className="op-topbar-actions">
            <span className="op-live"><i /> Live</span>
            <button type="button" className="op-topbar-signout" onClick={() => void signOut()}>Sign out</button>
          </div>
        </header>

        {error && <div className="op-alert" role="alert">{error}</div>}

        {tab === "overview" && (
          <>
            <section className="op-greeting">
              <div>
                <span className="op-eyebrow">Your order book</span>
                <h2>Welcome back.</h2>
                <p>
                  {summary.suppliers.length === 0
                    ? "No supplier account is linked to this email yet."
                    : `${summary.suppliers.length} supplier${summary.suppliers.length === 1 ? "" : "s"} connected · ${openOrders} open order${openOrders === 1 ? "" : "s"}`}
                </p>
              </div>
              <button type="button" className="op-button" onClick={() => setTab("suppliers")}>Open a supplier</button>
            </section>

            <section className="op-kpis" aria-label="Key metrics">
              <OpKpi label="Total orders" value={String(orders.length)} hint="Across every supplier" />
              <OpKpi label="Open orders" value={String(openOrders)} hint="In confirmation or production" />
              <OpKpi label="Delivered" value={String(deliveredOrders)} hint="Completed orders" />
              <OpKpi label="Order value" value={formatMoney(totalValue, currency)} hint={`${summary.suppliers.length} supplier${summary.suppliers.length === 1 ? "" : "s"}`} />
            </section>

            <div className="op-overview-grid">
              <section className="op-card">
                <div className="op-card-head">
                  <div><h3>Order status</h3><p>Where your current order book sits.</p></div>
                  <span>{orders.length} total</span>
                </div>
                {statusBreakdown.length === 0 ? (
                  <div className="op-mini-empty">No orders yet.</div>
                ) : (
                  <>
                    <div className="op-status-bar" role="img" aria-label="Orders by status">
                      {statusBreakdown.map((item) => (
                        <span
                          key={item.label}
                          style={{ flexGrow: item.count, background: statusColors[item.tone] ?? "#8e8e93" }}
                          title={`${item.label}: ${item.count}`}
                        />
                      ))}
                    </div>
                    <ul className="op-status-legend">
                      {statusBreakdown.map((item) => (
                        <li key={item.label}>
                          <span className="op-dot" style={{ background: statusColors[item.tone] ?? "#8e8e93" }} />
                          <span>{item.label}</span>
                          <strong>{item.count}</strong>
                        </li>
                      ))}
                    </ul>
                  </>
                )}
              </section>

              <section className="op-card">
                <div className="op-card-head">
                  <div><h3>Suppliers</h3><p>Accounts linked to this email.</p></div>
                  <button type="button" className="op-link" onClick={() => setTab("suppliers")}>View all</button>
                </div>
                {summary.suppliers.length === 0 ? (
                  <div className="op-mini-empty">No suppliers linked yet.</div>
                ) : (
                  <ul className="op-supplier-mini">
                    {summary.suppliers.slice(0, 4).map((supplier) => (
                      <li key={supplier.account_id}>
                        <a href={`/${supplier.tenant_slug}`}>
                          <span className={`op-avatar op-avatar-${monoIndex(supplier.business_name)}`}>{supplier.business_name.slice(0, 1)}</span>
                          <div><strong>{supplier.business_name}</strong><small>{supplier.order_count} orders · {supplier.open_orders} open</small></div>
                          <span className="op-mini-value">{formatMoney(supplier.total_value, supplier.currency)}</span>
                        </a>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
            </div>

            <section className="op-card op-orders-card">
              <div className="op-card-head">
                <div><h3>Recent orders</h3><p>The latest across all suppliers.</p></div>
                <button type="button" className="op-link" onClick={() => setTab("orders")}>View all orders</button>
              </div>
              {orders.length === 0 ? (
                <div className="op-empty"><h3>No orders yet</h3><p>Open a supplier from the sidebar and send your first order.</p></div>
              ) : (
                <OrderTable orders={orders.slice(0, 5)} status={status} />
              )}
            </section>
          </>
        )}

        {tab === "orders" && (
          <section className="op-card op-orders-card">
            <div className="op-toolbar">
              <div className="op-filters" role="group" aria-label="Filter orders">
                {([["all", "All"], ["open", "Open"], ["delivered", "Delivered"]] as const).map(([value, label]) => (
                  <button type="button" key={value} className={filter === value ? "active" : ""} onClick={() => setFilter(value)}>
                    {label}
                  </button>
                ))}
              </div>
              <label className="op-search">
                <OpIcon name="search" />
                <input
                  value={query}
                  onChange={(event) => setQuery(event.target.value)}
                  placeholder="Search order or supplier"
                  aria-label="Search orders"
                />
              </label>
            </div>
            {filteredOrders.length === 0 ? (
              <div className="op-empty">
                <h3>{orders.length === 0 ? "No orders yet" : "No matching orders"}</h3>
                <p>{orders.length === 0 ? "Open a supplier and send your first order." : "Try a different filter or search term."}</p>
              </div>
            ) : (
              <>
                <div className="op-orders-summary">
                  <span>{filteredOrders.length} order{filteredOrders.length === 1 ? "" : "s"}</span>
                  <span>
                    Total {formatMoney(filteredOrders.reduce((sum, order) => sum + Number(order.grand_total), 0), currency)}
                  </span>
                </div>
                <OrderTable orders={filteredOrders} status={status} />
              </>
            )}
          </section>
        )}

        {tab === "suppliers" && (
          <>
            <p className="op-tab-note">Each supplier keeps its own catalogue, prices and delivery terms.</p>
            {summary.suppliers.length === 0 ? (
              <div className="op-card op-empty">
                <h3>No suppliers connected</h3>
                <p>Sign in with the same email on a supplier's order page to link it here.</p>
              </div>
            ) : (
              <div className="op-supplier-grid">
                {summary.suppliers.map((supplier) => (
                  <article className="op-supplier-card" key={supplier.account_id}>
                    <div className="op-supplier-head">
                      <span className={`op-avatar op-avatar-${monoIndex(supplier.business_name)}`}>{supplier.business_name.slice(0, 1)}</span>
                      <div><strong>{supplier.business_name}</strong><small>{supplier.customer_code} · {supplier.display_name}</small></div>
                    </div>
                    <dl>
                      <div><dt>Orders</dt><dd>{supplier.order_count}</dd></div>
                      <div><dt>Open</dt><dd>{supplier.open_orders}</dd></div>
                      <div><dt>Value</dt><dd>{formatMoney(supplier.total_value, supplier.currency)}</dd></div>
                    </dl>
                    <a className="op-button op-button-ghost" href={`/${supplier.tenant_slug}`}>Open catalogue</a>
                  </article>
                ))}
                <div className="op-supplier-add">
                  <span>+</span>
                  <strong>Buying from another Sewio supplier?</strong>
                  <p>Open their order page and create an account with the same email. It will appear here automatically.</p>
                </div>
              </div>
            )}
          </>
        )}
      </div>
    </div>
  );
}

function OrderTable({ orders, status }: {
  orders: PortalOrder[];
  status: (value: string) => { label: string; tone: string };
}) {
  return (
    <div className="op-order-table" role="table">
      <div className="op-order-head" role="row">
        <span role="columnheader">Order</span>
        <span role="columnheader">Supplier</span>
        <span role="columnheader">Status</span>
        <span role="columnheader">Due</span>
        <span role="columnheader">Value</span>
        <span role="columnheader" aria-label="Open" />
      </div>
      {orders.map((order) => {
        const meta = status(order.status);
        return (
          <a className="op-order-line" href={`/${order.supplier_slug}`} key={order.id} role="row">
            <span className="op-order-number" role="cell">
              <strong>{order.order_number}</strong>
              <small>{formatDate(order.created_at.slice(0, 10))} · {order.line_count} line{order.line_count === 1 ? "" : "s"}</small>
            </span>
            <span className="op-order-supplier" role="cell">
              <span className={`op-avatar op-avatar-${monoIndex(order.supplier_name)}`}>{order.supplier_name.slice(0, 1)}</span>
              {order.supplier_name}
            </span>
            <span role="cell"><span className={`op-status op-status-${meta.tone}`}>{meta.label}</span></span>
            <span className="op-order-due" role="cell">{formatDate(order.promised_delivery_date)}</span>
            <span className="op-order-value" role="cell">{formatMoney(order.grand_total, order.currency)}</span>
            <span className="op-order-open" role="cell" aria-hidden="true">→</span>
          </a>
        );
      })}
    </div>
  );
}

function OpKpi({ label, value, hint }: { label: string; value: string; hint: string }) {
  return (
    <div className="op-kpi">
      <span className="op-kpi-label">{label}</span>
      <strong>{value}</strong>
      <span className="op-kpi-hint">{hint}</span>
    </div>
  );
}

function PortalAuth({ email, password, busy, error, onEmail, onPassword, onSubmit }: {
  email: string;
  password: string;
  busy: boolean;
  error: string | null;
  onEmail: (value: string) => void;
  onPassword: (value: string) => void;
  onSubmit: (event: FormEvent) => void;
}) {
  return (
    <div className="op-auth-shell">
      <header className="op-auth-nav">
        <a className="op-brand" href="/">
          <img src={sewioLogo} alt="Sewio" />
          <span>Order portal</span>
        </a>
        <span className="op-auth-nav-note">For buyers ordering from Sewio suppliers</span>
      </header>

      <main className="op-auth-main">
        <section className="op-auth-hero">
          <div className="op-auth-copy">
            <span className="op-eyebrow">Central order portal</span>
            <h1>Every supplier order, in one place.</h1>
            <p>
              Sign in once to see the orders you have placed with every business that uses Sewio.
              Follow production status, delivery dates and order values without hunting through
              email threads.
            </p>
            <ul>
              <li>One sign-in across every supplier you buy from</li>
              <li>Combined order history with live status</li>
              <li>Jump straight into a supplier's catalogue</li>
              <li>Your account stays scoped to you, not the open web</li>
            </ul>
          </div>
          <div className="op-auth-card">
            <span className="op-auth-badge">Secure sign in</span>
            <h2>Sign in</h2>
            <p>Use the email and password you created on your supplier's order page.</p>
            {error && <div className="op-alert" role="alert">{error}</div>}
            <form onSubmit={onSubmit}>
              <label>Email<input type="email" value={email} onChange={(event) => onEmail(event.target.value)} required autoComplete="email" /></label>
              <label>Password<input type="password" value={password} onChange={(event) => onPassword(event.target.value)} required autoComplete="current-password" /></label>
              <button type="submit" className="op-button" disabled={busy}>{busy ? "Signing in…" : "Sign in to portal"}</button>
            </form>
            <p className="op-auth-hint">
              No account yet? Open your supplier's order page and choose <strong>My account → Create account</strong>.
              You will also use that password here.
            </p>
          </div>
        </section>

        <section className="op-auth-preview" aria-hidden="true">
          <div className="op-preview-rail">
            <span className="op-preview-brand"><img src={sewioMark} alt="" /> Sewio</span>
            <span className="active">Overview</span><span>Orders</span><span>Suppliers</span>
          </div>
          <div className="op-preview-main">
            <div className="op-preview-top"><span>Welcome back.</span><i>Live</i></div>
            <div className="op-preview-kpis">
              <div><small>Total orders</small><strong>24</strong></div>
              <div><small>Open</small><strong>6</strong></div>
              <div><small>Delivered</small><strong>18</strong></div>
            </div>
            <div className="op-preview-chart"><span /><span /><span /><span /><span /><span /></div>
            <div className="op-preview-rows"><span /><span /><span /></div>
          </div>
        </section>

        <section className="op-steps">
          <div><span>01</span><strong>Create an account</strong><p>Use My account on any supplier's order page.</p></div>
          <div><span>02</span><strong>Sign in once</strong><p>Enter that email and password here to link every supplier.</p></div>
          <div><span>03</span><strong>Follow the work</strong><p>See production status, due dates and values in one list.</p></div>
        </section>
      </main>

      <footer className="op-auth-foot">
        <span><img src={sewioMark} alt="" /> Powered by <strong>Sewio</strong></span>
        <small>Central order portal for buyers using Sewio suppliers.</small>
      </footer>
    </div>
  );
}

function OpIcon({ name }: { name: Tab | "search" | "store" }) {
  const common = {
    width: 17, height: 17, viewBox: "0 0 24 24", fill: "none",
    stroke: "currentColor", strokeWidth: 1.8, strokeLinecap: "round" as const,
    strokeLinejoin: "round" as const, "aria-hidden": true,
  };
  switch (name) {
    case "overview":
      return <svg {...common}><rect x="3" y="3" width="7" height="7" rx="2" /><rect x="14" y="3" width="7" height="7" rx="2" /><rect x="3" y="14" width="7" height="7" rx="2" /><rect x="14" y="14" width="7" height="7" rx="2" /></svg>;
    case "orders":
      return <svg {...common}><path d="M7 3h10a2 2 0 0 1 2 2v16l-3-2-2 2-2-2-2 2-3-2V5a2 2 0 0 1 2-2Z" /><path d="M9 8h6M9 12h6M9 16h3" /></svg>;
    case "suppliers":
      return <svg {...common}><path d="M3 9l9-6 9 6" /><path d="M5 9v11h14V9" /><path d="M9 20v-6h6v6" /></svg>;
    case "store":
      return <svg {...common}><path d="M4 9h16l-1-5H5L4 9Z" /><path d="M5 9v11h14V9" /><path d="M9 20v-6h6v6" /></svg>;
    case "search":
      return <svg {...common}><circle cx="11" cy="11" r="7" /><path d="m20 20-3.5-3.5" /></svg>;
    default:
      return null;
  }
}

function monoIndex(value: string) {
  let sum = 0;
  for (let i = 0; i < value.length; i++) sum = (sum + value.charCodeAt(i)) % 5;
  return sum + 1;
}

function formatDate(value?: string) {
  if (!value) return "—";
  const parsed = new Date(value.includes("T") ? value : `${value}T00:00:00`);
  if (Number.isNaN(parsed.getTime())) return value;
  return parsed.toLocaleDateString("en-IN", { day: "numeric", month: "short", year: "numeric" });
}
