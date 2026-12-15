export type ShortcutPage =
  | "overview" | "orders" | "quotations" | "calendar" | "production" | "planning"
  | "workforce" | "machines" | "quality" | "customers" | "inventory" | "procurement"
  | "billing" | "reports" | "documents" | "settings" | "notifications";

export type NavigationShortcut = { key: string; page: ShortcutPage; label: string };

export const navigationShortcuts: NavigationShortcut[] = [
  { key: "o", page: "overview", label: "Overview" },
  { key: "r", page: "orders", label: "Orders" },
  { key: "q", page: "quotations", label: "Quotations" },
  { key: "k", page: "calendar", label: "Calendar" },
  { key: "p", page: "production", label: "Production" },
  { key: "l", page: "planning", label: "Planning" },
  { key: "w", page: "workforce", label: "Workforce" },
  { key: "m", page: "machines", label: "Machines" },
  { key: "y", page: "quality", label: "Quality" },
  { key: "c", page: "customers", label: "Customers" },
  { key: "i", page: "inventory", label: "Inventory" },
  { key: "u", page: "procurement", label: "Procurement" },
  { key: "b", page: "billing", label: "Billing" },
  { key: "e", page: "reports", label: "Reports" },
  { key: "d", page: "documents", label: "Documents" },
  { key: "s", page: "settings", label: "Settings" },
  { key: "n", page: "notifications", label: "Notifications" },
];

export function searchShortcutLabel(platform = typeof navigator === "undefined" ? "" : navigator.platform): string {
  return /mac|iphone|ipad|ipod/i.test(platform) ? "⌘K" : "Ctrl+K";
}

export const shortcutHelp = [
  { keys: searchShortcutLabel(), label: "Search the workspace" },
  { keys: "/", label: "Open search" },
  { keys: "g then key", label: "Go to a page (see list below)" },
  { keys: "n", label: "New order" },
  { keys: "[", label: "Collapse or expand the sidebar" },
  { keys: "?", label: "Show keyboard shortcuts" },
  { keys: "Esc", label: "Close dialogs" },
];

const editableTags = new Set(["INPUT", "TEXTAREA", "SELECT"]);

export function isTypingTarget(target: EventTarget | null): boolean {
  const element = target as HTMLElement | null;
  if (!element) return false;
  if (element.isContentEditable) return true;
  return editableTags.has(element.tagName);
}

export function shortcutForPage(key: string): ShortcutPage | null {
  return navigationShortcuts.find((shortcut) => shortcut.key === key.toLowerCase())?.page ?? null;
}
