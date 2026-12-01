export function formatMoney(value?: string | number | null, currency = "INR") {
  if (value === undefined || value === null || value === "") return "—";
  const n = Number(value);
  if (!Number.isFinite(n)) return String(value);
  return n.toLocaleString("en-IN", { style: "currency", currency, maximumFractionDigits: 2 });
}

export function formatDate(value?: string | null) {
  if (!value) return "—";
  const d = new Date(value + (value.length === 10 ? "T00:00:00" : ""));
  if (Number.isNaN(d.getTime())) return value;
  return d.toLocaleDateString("en-IN", { day: "2-digit", month: "short", year: "numeric" });
}

export function todayISO() {
  const d = new Date();
  return d.toISOString().slice(0, 10);
}

export function addDaysISO(days: number, from = new Date()) {
  const d = new Date(from);
  d.setDate(d.getDate() + days);
  return d.toISOString().slice(0, 10);
}

export function monthBounds(year: number, month: number) {
  const first = new Date(year, month, 1);
  const last = new Date(year, month + 1, 0);
  return { from: iso(first), to: iso(last), first, last };
}

export function iso(d: Date) {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

export function statusTone(status: string) {
  switch (status) {
    case "paid":
    case "delivered":
    case "active":
      return "badge-success";
    case "overdue":
    case "cancelled":
    case "void":
      return "badge-danger";
    case "partially_paid":
    case "partially_delivered":
    case "dispatched":
    case "pending":
      return "badge-warning";
    default:
      return "badge-info";
  }
}

export function humanize(value?: string) {
  return value?.replace(/_/g, " ") ?? "";
}
