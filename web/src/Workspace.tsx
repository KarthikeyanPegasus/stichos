import { Suspense, lazy, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Me, Notification, SearchHit, Subscription, adminApi, notificationsApi, platformApi, setImpersonationToken } from "./api";
import { sewioMark } from "./assets";
import { Overview } from "./Overview";
import type { SettingsSection } from "./Settings";
import { GlobalSearch, type SearchCommand } from "./GlobalSearch";
import { HelpPanel } from "./HelpPanel";
import { ShortcutHelp } from "./ShortcutHelp";

const Orders = lazy(() => import("./Orders").then((m) => ({ default: m.Orders })));
const Quotations = lazy(() => import("./Quotations").then((m) => ({ default: m.Quotations })));
const Calendar = lazy(() => import("./Calendar").then((m) => ({ default: m.Calendar })));
const Production = lazy(() => import("./Production").then((m) => ({ default: m.Production })));
const Planning = lazy(() => import("./Planning").then((m) => ({ default: m.Planning })));
const Workforce = lazy(() => import("./Workforce").then((m) => ({ default: m.Workforce })));
const Machines = lazy(() => import("./Machines").then((m) => ({ default: m.Machines })));
const Quality = lazy(() => import("./Quality").then((m) => ({ default: m.Quality })));
const Notifications = lazy(() => import("./Notifications").then((m) => ({ default: m.Notifications })));
const Reports = lazy(() => import("./Reports").then((m) => ({ default: m.Reports })));
const Documents = lazy(() => import("./Documents").then((m) => ({ default: m.Documents })));
const Customers = lazy(() => import("./Customers").then((m) => ({ default: m.Customers })));
const Inventory = lazy(() => import("./Inventory").then((m) => ({ default: m.Inventory })));
const Procurement = lazy(() => import("./Procurement").then((m) => ({ default: m.Procurement })));
const Billing = lazy(() => import("./Billing").then((m) => ({ default: m.Billing })));
const Settings = lazy(() => import("./Settings").then((m) => ({ default: m.Settings })));
import { isTypingTarget, searchShortcutLabel, shortcutForPage } from "./shortcuts";
import { useI18n } from "./i18n";
import { observeMobileTables } from "./mobileTables";

type Page = "overview" | "orders" | "quotations" | "calendar" | "production" | "planning" | "customers" | "inventory" | "procurement" | "workforce" | "machines" | "quality" | "billing" | "notifications" | "reports" | "documents" | "settings" | "platform";

type Props = {
  me: Me;
  onLogout: () => void;
};

type NavItem = { key: Page; label: string };

const nav: NavItem[] = [
  { key: "overview", label: "Overview" },
  { key: "orders", label: "Orders" },
  { key: "quotations", label: "Quotations" },
  { key: "calendar", label: "Calendar" },
  { key: "production", label: "Production" },
  { key: "planning", label: "Planning" },
  { key: "workforce", label: "Workforce" },
  { key: "machines", label: "Machines" },
  { key: "quality", label: "Quality" },
  { key: "customers", label: "Customers" },
  { key: "inventory", label: "Inventory" },
  { key: "procurement", label: "Procurement" },
  { key: "billing", label: "Billing" },
  { key: "reports", label: "Reports" },
  { key: "documents", label: "Documents" },
  { key: "settings", label: "Settings" },
];

const navGroups: { label: string; keys: Page[] }[] = [
  { label: "Workspace", keys: ["overview", "orders", "quotations", "calendar"] },
  { label: "Operations", keys: ["production", "planning", "workforce", "machines", "quality"] },
  { label: "Business", keys: ["customers", "inventory", "procurement", "billing"] },
  { label: "Insights", keys: ["reports", "documents"] },
  { label: "System", keys: ["settings"] },
];

function workspacePageKey(userID: string): string {
  return `sewio.workspace.page.${userID}`;
}

function savedWorkspacePage(userID: string): Page {
  try {
    const saved = localStorage.getItem(workspacePageKey(userID));
    if (saved === "notifications" || nav.some((item) => item.key === saved)) return saved as Page;
  } catch {
    // Keep the workspace usable if browser storage is disabled.
  }
  return "overview";
}

const searchCommandDetails: Record<Page, { sublabel: string; keywords: string; icon: string }> = {
  overview: { sublabel: "Dashboard, KPIs and alerts", keywords: "dashboard home stats", icon: "▦" },
  orders: { sublabel: "Sales orders, delivery dates and dispatch", keywords: "sales order delivery dispatch", icon: "▤" },
  quotations: { sublabel: "Quotations and order conversion", keywords: "quote estimate", icon: "▧" },
  calendar: { sublabel: "Received, promised and delivery dates", keywords: "schedule dates", icon: "▥" },
  production: { sublabel: "Work orders, routes, stage hand-offs and WIP", keywords: "manufacturing floor work order wip", icon: "⚙" },
  planning: { sublabel: "Capacity, scheduling and material planning", keywords: "capacity schedule mrp", icon: "▦" },
  workforce: { sublabel: "Workers, attendance, shifts and payroll", keywords: "staff labour payroll attendance", icon: "◍" },
  machines: { sublabel: "Machine registry, downtime and maintenance", keywords: "maintenance breakdown telemetry", icon: "◫" },
  quality: { sublabel: "Inspections, defects, rework and returns", keywords: "qc defect rework returns", icon: "✓" },
  customers: { sublabel: "Buyer records, contacts and statements", keywords: "buyer crm contacts", icon: "◉" },
  inventory: { sublabel: "Products, materials, stock and movements", keywords: "stock materials products warehouse", icon: "▣" },
  procurement: { sublabel: "Suppliers, purchase orders and bills", keywords: "purchase supplier po bills", icon: "⇄" },
  billing: { sublabel: "Invoices, receipts, expenses and ageing", keywords: "invoice gst payment receipt", icon: "₹" },
  notifications: { sublabel: "Inbox and activity", keywords: "alerts activity", icon: "◔" },
  reports: { sublabel: "Operations, sales, tax and profitability", keywords: "analytics report", icon: "▥" },
  documents: { sublabel: "Files, attachments and evidence", keywords: "files attachments", icon: "▧" },
  platform: { sublabel: "Platform administration", keywords: "admin superadmin", icon: "☁" },
  settings: { sublabel: "Workspace, users and configuration", keywords: "config preferences", icon: "⚙" },
};

function NavIcon({ name }: { name: Page }) {
  const common = {
    width: 18, height: 18, viewBox: "0 0 24 24", fill: "none",
    stroke: "currentColor", strokeWidth: 1.8, strokeLinecap: "round" as const,
    strokeLinejoin: "round" as const, "aria-hidden": true,
  };
  switch (name) {
    case "overview": return <svg {...common}><rect x="3" y="3" width="7" height="7" rx="2"/><rect x="14" y="3" width="7" height="7" rx="2"/><rect x="3" y="14" width="7" height="7" rx="2"/><rect x="14" y="14" width="7" height="7" rx="2"/></svg>;
    case "orders": return <svg {...common}><path d="M7 3h10a2 2 0 0 1 2 2v16l-3-2-2 2-2-2-2 2-3-2V5a2 2 0 0 1 2-2Z"/><path d="M9 8h6M9 12h6M9 16h3"/></svg>;
    case "quotations": return <svg {...common}><path d="M6 3h8l4 4v14H6z"/><path d="M14 3v5h5"/><path d="M9 13h6M9 17h4"/></svg>;
    case "calendar": return <svg {...common}><rect x="3" y="5" width="18" height="16" rx="3"/><path d="M8 3v4M16 3v4M3 10h18"/><path d="M8 14h.01M12 14h.01M16 14h.01M8 18h.01M12 18h.01"/></svg>;
    case "production": return <svg {...common}><path d="M4 7h10M18 7h2M4 12h2M10 12h10M4 17h7M15 17h5"/><circle cx="16" cy="7" r="2"/><circle cx="8" cy="12" r="2"/><circle cx="13" cy="17" r="2"/></svg>;
    case "planning": return <svg {...common}><rect x="3" y="4" width="18" height="16" rx="3"/><path d="M9 4v16M15 4v16M3 10h18"/></svg>;
    case "workforce": return <svg {...common}><circle cx="9" cy="8" r="3"/><path d="M3.5 19a5.5 5.5 0 0 1 11 0"/><path d="M16 5.5a3 3 0 0 1 0 5.8M17 19a5.3 5.3 0 0 0-1.6-3.8"/></svg>;
    case "machines": return <svg {...common}><rect x="6" y="6" width="12" height="12" rx="3"/><path d="M9 2v4M15 2v4M9 18v4M15 18v4M2 9h4M2 15h4M18 9h4M18 15h4"/><rect x="10" y="10" width="4" height="4" rx="1"/></svg>;
    case "quality": return <svg {...common}><circle cx="12" cy="12" r="9"/><path d="m8.5 12 2.4 2.4 4.6-5"/></svg>;
    case "customers": return <svg {...common}><circle cx="12" cy="8" r="3.5"/><path d="M5 20a7 7 0 0 1 14 0"/></svg>;
    case "inventory": return <svg {...common}><path d="m12 3 8 4.5v9L12 21l-8-4.5v-9z"/><path d="m4 7.5 8 4.5 8-4.5M12 12v9"/></svg>;
    case "procurement": return <svg {...common}><path d="M4 7h13l-3-3M20 17H7l3 3"/><path d="M17 4v3M7 20v-3"/></svg>;
    case "billing": return <svg {...common}><rect x="3" y="5" width="18" height="14" rx="3"/><path d="M3 10h18M7 15h3"/></svg>;
    case "notifications": return <svg {...common}><path d="M18 8a6 6 0 1 0-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9"/><path d="M10 21a2 2 0 0 0 4 0"/></svg>;
    case "reports": return <svg {...common}><path d="M4 20V10M10 20V4M16 20v-7M22 20H2"/></svg>;
    case "documents": return <svg {...common}><path d="M3 7a2 2 0 0 1 2-2h5l2 2h7a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/></svg>;
    case "platform": return <svg {...common}><path d="M7 18a4 4 0 0 1-.6-8A5.5 5.5 0 0 1 17 9.4 3.5 3.5 0 0 1 17 18z"/></svg>;
    case "settings": return <svg {...common}><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.6V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1-1.6 1.7 1.7 0 0 0-1.9.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.9 1.7 1.7 0 0 0-1.6-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.6-1 1.7 1.7 0 0 0-.3-1.9l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.9.3H9a1.7 1.7 0 0 0 1-1.6V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.6 1.7 1.7 0 0 0 1.9-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.9V9a1.7 1.7 0 0 0 1.6 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.6 1Z"/></svg>;
    default: return null;
  }
}

export function Workspace({ me, onLogout }: Props) {
  const [page, setPage] = useState<Page>(() => savedWorkspacePage(me.user.id));
  const [searchOpen, setSearchOpen] = useState(false);
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [searchFocus, setSearchFocus] = useState<SearchHit | null>(null);
  const [settingsSectionFocus, setSettingsSectionFocus] = useState<SettingsSection | null>(null);
  const [helpOpen, setHelpOpen] = useState(false);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const [newOrderSignal, setNewOrderSignal] = useState(0);
  const [collapsed, setCollapsed] = useState(() => localStorage.getItem("sewio.sidebar.collapsed") === "1");
  const [trialSubscription, setTrialSubscription] = useState<Subscription | null>(null);
  const [notifOpen, setNotifOpen] = useState(false);
  const [notifications, setNotifications] = useState<Notification[]>([]);
  const [unread, setUnread] = useState(0);
  const [notifLoading, setNotifLoading] = useState(false);
  const [notifFilter, setNotifFilter] = useState<"all" | "unread">("all");
  const [notifError, setNotifError] = useState<string | null>(null);
  const [notifPos, setNotifPos] = useState<{ left: number; bottom: number; width: number } | null>(null);
  const profileRef = useRef<HTMLButtonElement | null>(null);
  const popoverRef = useRef<HTMLDivElement | null>(null);
  const tenant = me.active_tenant;
  const storedPageKey = workspacePageKey(me.user.id);
  const roles = me.membership?.roles.join(", ") ?? "";
  const { t } = useI18n();
  const clearSearchFocus = () => setSearchFocus(null);

  useEffect(() => observeMobileTables(), []);

  useEffect(() => {
    if (!tenant || !me.permissions.includes("settings.view")) return;
    adminApi.subscription()
      .then((result) => setTrialSubscription(result.data))
      .catch(() => setTrialSubscription(null));
  }, [tenant?.id]);

  useEffect(() => {
    localStorage.setItem("sewio.sidebar.collapsed", collapsed ? "1" : "0");
  }, [collapsed]);

  useEffect(() => {
    try {
      localStorage.setItem(storedPageKey, page);
    } catch {
      // Navigation continues to work if browser storage is disabled.
    }
  }, [page, storedPageKey]);

  useEffect(() => {
    if (!mobileNavOpen) return;
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") setMobileNavOpen(false);
    };
    const onResize = () => {
      if (window.innerWidth > 900) setMobileNavOpen(false);
    };
    document.addEventListener("keydown", onKey);
    window.addEventListener("resize", onResize);
    return () => {
      document.body.style.overflow = previousOverflow;
      document.removeEventListener("keydown", onKey);
      window.removeEventListener("resize", onResize);
    };
  }, [mobileNavOpen]);

  useEffect(() => {
    setMobileNavOpen(false);
  }, [page]);

  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const requested = params.get("page") as Page | null;
    const valid: Page[] = ["overview", "orders", "quotations", "calendar", "production", "planning", "customers", "inventory", "procurement", "workforce", "machines", "quality", "billing", "notifications", "reports", "documents", "settings"];
    if (requested && valid.includes(requested)) setPage(requested);
    if (params.has("page")) window.history.replaceState(null, "", window.location.pathname);
  }, []);

  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const billing = params.get("billing");
    if (!billing) return;
    if (billing === "success") {
      setPage("settings");
      setSettingsSectionFocus("billing");
    }
    window.history.replaceState(null, "", window.location.pathname);
  }, []);

  useEffect(() => {
    let prefixTimer: number | undefined;
    let goToPage = false;
    const onKey = (event: KeyboardEvent) => {
      const command = event.metaKey || event.ctrlKey;
      if (command && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setSearchOpen(true);
        return;
      }
      if (event.altKey || command) return;
      if (isTypingTarget(event.target)) return;
      if (event.key === "Escape") {
        setShortcutsOpen(false);
        return;
      }
      if (event.key === "?") {
        event.preventDefault();
        setShortcutsOpen(true);
        return;
      }
      if (event.key === "/") {
        event.preventDefault();
        setSearchOpen(true);
        return;
      }
      if (event.key === "[") {
        event.preventDefault();
        setCollapsed((value) => !value);
        return;
      }
      if (event.key.toLowerCase() === "n" && me.permissions.includes("orders.create")) {
        event.preventDefault();
        setPage("orders");
        setNewOrderSignal((value) => value + 1);
        return;
      }
      if (event.key.toLowerCase() === "g") {
        goToPage = true;
        window.clearTimeout(prefixTimer);
        prefixTimer = window.setTimeout(() => { goToPage = false; }, 900);
        return;
      }
      if (goToPage) {
        const target = shortcutForPage(event.key);
        goToPage = false;
        window.clearTimeout(prefixTimer);
        if (target) {
          event.preventDefault();
          setPage(target as Page);
        }
      }
    };
    window.addEventListener("keydown", onKey);
    return () => {
      window.clearTimeout(prefixTimer);
      window.removeEventListener("keydown", onKey);
    };
  }, [me.permissions]);

  const canNotify = me.permissions.includes("notifications.view");
  const canMarkRead = me.permissions.includes("notifications.edit");

  useEffect(() => {
    if (!canNotify) return;
    void loadNotifications();
    const timer = window.setInterval(() => { void loadNotifications(); }, 60000);
    return () => window.clearInterval(timer);
  }, [canNotify]);

  useEffect(() => {
    if (!notifOpen) return;
    const close = (event: MouseEvent) => {
      const target = event.target as Node;
      if (popoverRef.current?.contains(target) || profileRef.current?.contains(target)) return;
      setNotifOpen(false);
    };
    const onKey = (event: KeyboardEvent) => { if (event.key === "Escape") setNotifOpen(false); };
    document.addEventListener("mousedown", close);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", close);
      document.removeEventListener("keydown", onKey);
    };
  }, [notifOpen]);

  async function loadNotifications() {
    setNotifLoading(true);
    try {
      const result = await notificationsApi.list();
      setNotifications(result.data ?? []);
      setUnread(Number((result.meta as Record<string, unknown> | undefined)?.unread_count ?? 0));
      setNotifError(null);
    } catch (err) {
      setNotifError("Could not load notifications.");
    } finally {
      setNotifLoading(false);
    }
  }

  function toggleNotifications() {
    if (!notifOpen && profileRef.current) {
      const rect = profileRef.current.getBoundingClientRect();
      const width = Math.min(380, window.innerWidth - 24);
      const left = Math.min(Math.max(12, rect.left), window.innerWidth - width - 12);
      setNotifPos({ left, bottom: window.innerHeight - rect.top + 8, width });
      void loadNotifications();
    }
    setNotifOpen((current) => !current);
  }

  async function markNotificationRead(notification: Notification) {
    if (notification.read_at) return;
    try {
      await notificationsApi.read(notification.id);
      setNotifications((current) => current.map((item) => item.id === notification.id ? { ...item, read_at: new Date().toISOString() } : item));
      setUnread((current) => Math.max(current - 1, 0));
    } catch {
      setNotifError("Could not mark the notification read.");
    }
  }

  async function markAllNotifications() {
    try {
      await notificationsApi.readAll();
      const now = new Date().toISOString();
      setNotifications((current) => current.map((item) => ({ ...item, read_at: item.read_at ?? now })));
      setUnread(0);
    } catch {
      setNotifError("Could not mark notifications read.");
    }
  }

  const featureEnabled = (key: string) => me.features?.[key] !== false;
  const visibleNav = nav.filter((item) => {
    if (item.key === "overview") return me.permissions.includes("dashboard.view");
    if (item.key === "orders") return me.permissions.includes("orders.view");
    if (item.key === "quotations") return me.permissions.includes("quotations.view");
    if (item.key === "calendar") return me.permissions.includes("calendar.view");
    if (item.key === "production") return me.permissions.includes("production.view");
    if (item.key === "planning") return featureEnabled("module.planning") && me.permissions.includes("products.view");
    if (item.key === "workforce") return featureEnabled("module.workforce") && me.permissions.includes("workforce.view");
    if (item.key === "machines") return featureEnabled("module.machines") && me.permissions.includes("machines.view");
    if (item.key === "quality") return featureEnabled("module.quality") && (me.permissions.includes("quality.view") || me.permissions.includes("dispatch.view"));
    if (item.key === "customers") return me.permissions.includes("customers.view");
    if (item.key === "inventory") return me.permissions.includes("inventory.view") || me.permissions.includes("materials.view");
    if (item.key === "procurement") return featureEnabled("module.procurement") && (me.permissions.includes("procurement.view") || me.permissions.includes("suppliers.view"));
    if (item.key === "billing") return me.permissions.includes("billing.view");
    if (item.key === "reports") return me.permissions.includes("reports.view");
    if (item.key === "documents") return me.permissions.includes("documents.view");
    return me.permissions.includes("settings.view") || me.permissions.includes("onboarding.view");
  });

  const searchCommands: SearchCommand[] = visibleNav.map((item) => ({
    page: item.key,
    label: item.label,
    ...searchCommandDetails[item.key],
  }));
  if (me.permissions.includes("support.view")) {
    searchCommands.push({
      page: "settings",
      label: "Support",
      sublabel: "Tickets, replies and SLA",
      keywords: "support help ticket",
      icon: "?",
      settingsSection: "support",
    });
  }

  useEffect(() => {
    if (page === "notifications") return;
    if (visibleNav.length > 0 && !visibleNav.some((item) => item.key === page)) {
      setPage(visibleNav[0].key);
    }
  }, [page, visibleNav.map((item) => item.key).join(",")]);

  return (
    <div className={`app-shell${collapsed ? " is-collapsed" : ""}${mobileNavOpen ? " mobile-nav-open" : ""}`}>
      <a className="skip-link" href="#main-content">Skip to content</a>
      <header className="mobile-app-bar">
        <button
          type="button"
          className="mobile-menu-btn"
          onClick={() => setMobileNavOpen(true)}
          aria-label="Open navigation"
          aria-expanded={mobileNavOpen}
          aria-controls="app-sidebar"
        >
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" aria-hidden="true">
            <path d="M4 7h16M4 12h16M4 17h16" />
          </svg>
        </button>
        <div className="mobile-app-title">
          <img src={sewioMark} alt="" />
          <strong>{t(`nav.${page}`)}</strong>
        </div>
        <button
          type="button"
          className="mobile-search-btn"
          onClick={() => setSearchOpen(true)}
          aria-label="Search workspace"
        >
          <svg width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" aria-hidden="true">
            <circle cx="11" cy="11" r="7" />
            <path d="m20 20-3.5-3.5" />
          </svg>
        </button>
      </header>
      <aside className="sidebar" id="app-sidebar" aria-label="Primary navigation">
        <div className="sidebar-head">
          <button
            type="button"
            className="sidebar-brand sidebar-brand-button"
            onClick={() => setCollapsed((current) => !current)}
            aria-expanded={!collapsed}
            aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
            title={collapsed ? "Expand sidebar" : "Collapse sidebar"}
          >
            <img className="brand-logo" src={sewioMark} alt="" />
            <span className="sidebar-brand-text">
              <strong>Sewio</strong>
              <span title={tenant?.display_name}>{tenant?.display_name ?? "Workspace"}</span>
            </span>
          </button>
          <button
            type="button"
            className="sidebar-close"
            onClick={() => setMobileNavOpen(false)}
            aria-label="Close navigation"
          >
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true">
              <path d="m6 6 12 12M18 6 6 18" />
            </svg>
          </button>
        </div>

        <button type="button" className="global-search-trigger" onClick={() => { setSearchOpen(true); setMobileNavOpen(false); }}>
          <span aria-hidden="true">⌕</span>
          {!collapsed && <><span>{t("common.search")}</span><kbd>{searchShortcutLabel()}</kbd></>}
        </button>

        <nav aria-label="Primary">
          {navGroups.map((group) => {
            const items = visibleNav.filter((item) => group.keys.includes(item.key));
            if (items.length === 0) return null;
            return (
              <div className="nav-group" key={group.label}>
                <span className="nav-group-label">{t(`group.${group.label.toLowerCase()}`)}</span>
                {items.map((item) => (
                  <button
                    key={item.key}
                    className={`nav-item${page === item.key ? " active" : ""}`}
                    onClick={() => { setPage(item.key); setMobileNavOpen(false); }}
                    aria-current={page === item.key ? "page" : undefined}
                    title={collapsed ? item.label : undefined}
                  >
                    <span className="nav-icon"><NavIcon name={item.key} /></span>
                    <span className="nav-label">{t(`nav.${item.key}`)}</span>
                  </button>
                ))}
              </div>
            );
          })}
        </nav>

        <div className="sidebar-foot">
          <button
            type="button"
            ref={profileRef}
            className={`foot-user foot-profile${notifOpen ? " open" : ""}`}
            onClick={toggleNotifications}
            aria-expanded={notifOpen}
            aria-label={unread > 0 ? `Profile and notifications, ${unread} unread` : "Profile and notifications"}
          >
            <span className="avatar">
              {initials(me.user.display_name)}
              {canNotify && unread > 0 && <span className="notif-count">{unread > 9 ? "9+" : unread}</span>}
            </span>
            <span className="foot-meta">
              <strong>{me.user.display_name}</strong>
              <span className="muted small">{roles || "Signed in"}</span>
            </span>
          </button>
          <button className="foot-signout" onClick={() => { setShortcutsOpen(true); setMobileNavOpen(false); }} title="Keyboard shortcuts" aria-label="Keyboard shortcuts">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <rect x="3" y="6" width="18" height="12" rx="2" />
              <path d="M7 10h.01M11 10h.01M15 10h.01M18 10h.01M7 14h.01M11 14h6" />
            </svg>
            <span className="nav-label">{t("common.shortcuts")}</span>
          </button>
          <button className="foot-signout" onClick={() => { setHelpOpen(true); setMobileNavOpen(false); }} title="Help and onboarding" aria-label="Help and onboarding">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <circle cx="12" cy="12" r="9" />
              <path d="M9.2 9a2.8 2.8 0 1 1 4 2.6c-.8.4-1.2 1-1.2 1.9" />
              <path d="M12 17h.01" />
            </svg>
            <span className="nav-label">{t("common.help")}</span>
          </button>
          <button className="foot-signout" onClick={onLogout} title="Sign out" aria-label="Sign out">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
              <path d="m16 17 5-5-5-5M21 12H9" />
            </svg>
            <span className="nav-label">{t("common.signOut")}</span>
          </button>
        </div>
      </aside>
      <button
        type="button"
        className={`mobile-nav-backdrop${mobileNavOpen ? " is-open" : ""}`}
        onClick={() => setMobileNavOpen(false)}
        aria-label="Close navigation"
        aria-hidden={!mobileNavOpen}
        tabIndex={mobileNavOpen ? 0 : -1}
      />

      <div className="app-main">
        <main className="content" id="main-content" tabIndex={-1}>
          <h1 className="sr-only">{t(`nav.${page}`)}</h1>
          <Suspense fallback={<div className="page-stack"><p className="muted">Loading…</p></div>}>
          {me.impersonating && (
            <div className="alert alert-warning impersonation-banner" role="status">
              <span>
                <strong>Impersonating {me.active_tenant?.display_name}.</strong>{" "}
                {me.impersonation_reason ? `Reason: ${me.impersonation_reason}. ` : ""}
                {me.impersonation_expires_at ? `Session ends ${new Date(me.impersonation_expires_at).toLocaleTimeString()}.` : ""}
              </span>
              <button className="btn btn-ghost btn-sm" onClick={async () => {
                await platformApi.endImpersonation().catch(() => undefined);
                setImpersonationToken(null);
                window.location.reload();
              }}>Exit impersonation</button>
            </div>
          )}
          {page === "overview" && <Overview me={me} onNavigate={setPage} />}
          {page === "orders" && (
            <Orders
              me={me}
              onNavigate={setPage}
              newOrderSignal={newOrderSignal}
              focusOrderID={searchFocus?.type === "order" ? searchFocus.id : undefined}
              onFocusHandled={clearSearchFocus}
            />
          )}
          {page === "quotations" && <Quotations me={me} onNavigate={setPage} />}
          {page === "calendar" && <Calendar me={me} onNavigate={setPage} />}
          {page === "production" && <Production me={me} />}
          {page === "planning" && <Planning me={me} />}
          {page === "workforce" && <Workforce me={me} />}
          {page === "machines" && <Machines me={me} />}
          {page === "quality" && <Quality me={me} />}
          {page === "customers" && (
            <Customers
              me={me}
              focusCustomerID={searchFocus?.type === "customer" ? searchFocus.id : undefined}
              onFocusHandled={clearSearchFocus}
            />
          )}
          {page === "inventory" && (
            <Inventory
              me={me}
              focusItem={searchFocus?.type === "product" || searchFocus?.type === "material"
                ? { type: searchFocus.type, id: searchFocus.id }
                : undefined}
              onFocusHandled={clearSearchFocus}
            />
          )}
          {page === "procurement" && (
            <Procurement
              me={me}
              focusSupplierID={searchFocus?.type === "supplier" ? searchFocus.id : undefined}
              onFocusHandled={clearSearchFocus}
            />
          )}
          {page === "billing" && (
            <Billing
              me={me}
              onNavigate={setPage}
              focusInvoiceID={searchFocus?.type === "invoice" ? searchFocus.id : undefined}
              onFocusHandled={clearSearchFocus}
            />
          )}
          {page === "notifications" && <Notifications me={me} />}
          {page === "reports" && <Reports me={me} />}
          {page === "documents" && <Documents me={me} />}
          {page === "settings" && (
            <Settings
              me={me}
              onNavigate={setPage}
              initialSection={settingsSectionFocus ?? undefined}
              onSectionHandled={() => setSettingsSectionFocus(null)}
            />
          )}
          </Suspense>
        </main>
      </div>

      <ShortcutHelp open={shortcutsOpen} onClose={() => setShortcutsOpen(false)} />
      {helpOpen && (
        <HelpPanel me={me} page={page} onClose={() => setHelpOpen(false)}
          onNavigate={(target) => setPage(target as Page)} />
      )}

      {notifOpen && notifPos && createPortal((
        <div className="notif-popover" ref={popoverRef} style={{ left: notifPos.left, bottom: notifPos.bottom, width: notifPos.width }} role="dialog" aria-label="Notifications">
          <div className="notif-popover-head">
            <div><strong>Notifications</strong><span className="muted small">{unread} unread</span></div>
            {canMarkRead && <button className="link small" onClick={() => void markAllNotifications()} disabled={unread === 0}>Mark all read</button>}
          </div>
          <div className="notif-filter">
            <button className={notifFilter === "all" ? "active" : ""} onClick={() => setNotifFilter("all")}>All</button>
            <button className={notifFilter === "unread" ? "active" : ""} onClick={() => setNotifFilter("unread")}>Unread{unread > 0 ? ` · ${unread}` : ""}</button>
          </div>
          <div className="notif-popover-body">
            {notifLoading && notifications.length === 0 ? <p className="muted small" style={{ padding: "1rem" }}>Loading…</p>
              : notifications.filter((notification) => notifFilter === "all" || !notification.read_at).length === 0 ? <div className="notif-empty">{notifFilter === "unread" ? "No unread notifications." : "You're all caught up."}</div>
              : notifications.filter((notification) => notifFilter === "all" || !notification.read_at).slice(0, 14).map((notification) => (
                <button
                  key={notification.id}
                  type="button"
                  className={`notif-item${notification.read_at ? " read" : " unread"}`}
                  onClick={() => void markNotificationRead(notification)}
                >
                  <span className="notif-item-dot" />
                  <span className="notif-item-main">
                    <span className="notif-item-title">{notification.title}</span>
                    <span className="notif-item-body">{notification.body}</span>
                    <span className="notif-item-time">{humanize(notification.event_key)} · {new Date(notification.created_at).toLocaleString("en-IN", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" })}</span>
                  </span>
                </button>
              ))}
            {notifError && <p className="notif-error">{notifError}</p>}
          </div>
          <div className="notif-popover-foot">
            <button className="link small" onClick={() => { setNotifOpen(false); setPage("notifications"); }}>Open full inbox</button>
          </div>
        </div>
      ), document.body)}
      {trialSubscription?.status === "trial" && trialSubscription.trial_end && (() => {
        const daysLeft = Math.ceil((new Date(trialSubscription.trial_end).getTime() - Date.now()) / 86_400_000);
        const expired = daysLeft < 0;
        const urgent = daysLeft <= 3;
        return (
          <button
            type="button"
            className={`trial-marker${urgent ? " is-urgent" : ""}${expired ? " is-expired" : ""}`}
            onClick={() => { setSettingsSectionFocus("billing"); setPage("settings"); setMobileNavOpen(false); }}
            title="View plan and billing"
            aria-label={expired ? "Trial expired. View plans." : `Trial, ${daysLeft} day${daysLeft === 1 ? "" : "s"} left. View plans.`}
          >
            <span className="trial-marker-dot" aria-hidden="true" />
            <span>{expired ? "Trial expired" : `Trial · ${daysLeft} day${daysLeft === 1 ? "" : "s"} left`}</span>
          </button>
        );
      })()}
      <GlobalSearch
        open={searchOpen}
        onClose={() => setSearchOpen(false)}
        commands={searchCommands}
        onNavigate={(target, hit, command) => {
          setSettingsSectionFocus((command?.settingsSection as SettingsSection | undefined) ?? null);
          setSearchFocus(hit ?? null);
          setPage(target);
          setSearchOpen(false);
        }}
      />
    </div>
  );
}

function humanize(value?: string) {
  return value?.replace(/_/g, " ");
}

function initials(name: string) {
  return name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((part) => part[0]?.toUpperCase())
    .join("");
}
