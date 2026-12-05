// Adds column labels to admin table cells so CSS can present each row as a
// card on phones without changing every page's table markup.
export function decorateMobileTables(root: ParentNode = document.body) {
  const tables = root.querySelectorAll("table");
  tables.forEach((table) => {
    if (!(table instanceof HTMLTableElement)) return;
    if (table.closest(".invoice-print, .landing-page, .storefront-shell")) return;
    const headers = Array.from(table.querySelectorAll("thead th")).map((th) => (th.textContent ?? "").trim());
    if (headers.length < 2 || headers.length > 12) return;
    const rows = table.querySelectorAll("tbody tr");
    if (rows.length === 0) return;
    table.classList.add("mobile-cards");
    rows.forEach((row) => {
      Array.from(row.children).forEach((cell, index) => {
        if (cell instanceof HTMLTableCellElement) {
          if (!cell.dataset.label) cell.dataset.label = headers[index] ?? "";
        }
      });
    });
  });
}

export function observeMobileTables(): () => void {
  let frame = 0;
  const schedule = () => {
    cancelAnimationFrame(frame);
    frame = requestAnimationFrame(() => decorateMobileTables(document.body));
  };
  decorateMobileTables(document.body);
  const observer = new MutationObserver(schedule);
  observer.observe(document.body, { childList: true, subtree: true });
  return () => {
    cancelAnimationFrame(frame);
    observer.disconnect();
  };
}
