import { useEffect, useState } from "react";
import { adminApi, ApiError, AuditLog, Me, SalesReport, StockValuation } from "./api";
import { addDaysISO, formatDate, formatMoney, humanize, todayISO } from "./format";

type Props = { me: Me };

export function Reports({ me }: Props) {
  const [tab, setTab] = useState<"sales" | "stock" | "audit" | "operations">("sales");
  const [from, setFrom] = useState(addDaysISO(-30));
  const [to, setTo] = useState(todayISO());
  const [sales, setSales] = useState<SalesReport | null>(null);
  const [stock, setStock] = useState<StockValuation | null>(null);
  const [audit, setAudit] = useState<AuditLog[]>([]);
  const [opsReport, setOpsReport] = useState("production");
  const [opsGroup, setOpsGroup] = useState("worker");
  const [opsData, setOpsData] = useState<unknown>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const canAudit = me.permissions.includes("audit.view");

  useEffect(() => { void load(); }, [tab]);

  async function load() {
    setLoading(true); setError(null);
    try {
      if (tab === "sales") setSales((await adminApi.salesReport(from, to)).data);
      if (tab === "stock") setStock((await adminApi.stockValuation()).data);
      if (tab === "audit") setAudit((await adminApi.auditLogs()).data);
      if (tab === "operations") {
        const query = opsReport === "production" ? `?group_by=${opsGroup}&from=${from}&to=${to}` : `?from=${from}&to=${to}`;
        setOpsData((await adminApi.report(opsReport, query)).data);
      }
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load report."); }
    finally { setLoading(false); }
  }

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="segmented">
          <button className={tab === "sales" ? "active" : ""} onClick={() => setTab("sales")}>Sales</button>
          <button className={tab === "stock" ? "active" : ""} onClick={() => setTab("stock")}>Stock valuation</button>
          <button className={tab === "operations" ? "active" : ""} onClick={() => setTab("operations")}>Operations</button>
          {canAudit && <button className={tab === "audit" ? "active" : ""} onClick={() => setTab("audit")}>Audit log</button>}
        </div>
        {(tab === "sales" || tab === "operations") && (
          <div className="toolbar-filters">
            <label className="inline-label">From<input type="date" value={from} onChange={(e) => setFrom(e.target.value)} /></label>
            <label className="inline-label">To<input type="date" value={to} onChange={(e) => setTo(e.target.value)} /></label>
            <button className="btn btn-primary" onClick={load}>Run report</button>
          </div>
        )}
      </section>

      {error && <div className="alert alert-error" role="alert">{error}</div>}

      {tab === "sales" && (
        <>
          <div className="kpi-grid">
            <Kpi label="Orders" value={sales ? String(sales.orders.count) : "—"} hint={sales ? formatMoney(sales.orders.value) : ""} />
            <Kpi label="Invoiced" value={sales ? String(sales.invoices.count) : "—"} hint={sales ? formatMoney(sales.invoices.value) : ""} />
            <Kpi label="Received" value={sales ? String(sales.receipts.count) : "—"} hint={sales ? formatMoney(sales.receipts.value) : ""} />
            <Kpi label="Expenses" value={sales ? String(sales.expenses.count) : "—"} hint={sales ? formatMoney(sales.expenses.value) : ""} />
          </div>
          <section className="card">
            <div className="card-head"><div><h3>Sales summary</h3><p className="muted">{formatDate(from)} → {formatDate(to)}</p></div></div>
            {loading ? <p className="muted">Running report…</p> : !sales ? <p className="muted">No data.</p> : (
              <div className="table-wrap"><table><thead><tr><th>Metric</th><th className="num">Count</th><th className="num">Value</th></tr></thead>
                <tbody>
                  <tr><td>Orders received</td><td className="num">{sales.orders.count}</td><td className="num">{formatMoney(sales.orders.value)}</td></tr>
                  <tr><td>Invoices issued</td><td className="num">{sales.invoices.count}</td><td className="num">{formatMoney(sales.invoices.value)}</td></tr>
                  <tr><td>Receipts posted</td><td className="num">{sales.receipts.count}</td><td className="num">{formatMoney(sales.receipts.value)}</td></tr>
                  <tr><td>Expenses recorded</td><td className="num">{sales.expenses.count}</td><td className="num">{formatMoney(sales.expenses.value)}</td></tr>
                </tbody>
              </table></div>
            )}
          </section>
        </>
      )}

      {tab === "stock" && (
        <section className="card">
          <div className="card-head"><div><h3>Stock valuation</h3><p className="muted">On-hand quantity × standard cost · total {stock ? formatMoney(stock.total_value) : "—"}</p></div></div>
          {loading ? <p className="muted">Loading valuation…</p> : !stock || stock.materials.length === 0 ? <p className="muted">No materials.</p> : (
            <div className="table-wrap"><table><thead><tr><th>Material</th><th>Unit</th><th className="num">On hand</th><th className="num">Reserved</th><th className="num">Standard cost</th><th className="num">Value</th></tr></thead>
              <tbody>{stock.materials.map((m) => <tr key={m.material_id}><td><strong>{m.name}</strong><span className="muted small"> · {m.code}</span></td><td>{m.unit}</td><td className="num">{Number(m.on_hand).toLocaleString("en-IN")}</td><td className="num">{Number(m.reserved).toLocaleString("en-IN")}</td><td className="num">{formatMoney(m.standard_cost)}</td><td className="num">{formatMoney(m.value)}</td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "operations" && (
        <>
          <section className="card">
            <div className="toolbar-filters">
              <label className="inline-label">Report
                <select value={opsReport} onChange={(e) => setOpsReport(e.target.value)}>
                  <option value="production">Production by worker/machine/stage</option>
                  <option value="material-consumption">Material consumption</option>
                  <option value="procurement">Procurement</option>
                  <option value="quality">Quality</option>
                  <option value="dispatch">Dispatch</option>
                  <option value="profitability">Profitability</option>
                  <option value="labour">Labour</option>
                  <option value="order-register">Order register</option>
                  <option value="stock-ledger">Stock ledger</option>
                  <option value="shortage">Material shortage</option>
                  <option value="machine-utilisation">Machine utilisation</option>
                  <option value="expenses">Expenses</option>
                  <option value="tax-summary">Tax summary</option>
                </select>
              </label>
              {opsReport === "production" && (
                <label className="inline-label">Group by
                  <select value={opsGroup} onChange={(e) => setOpsGroup(e.target.value)}>
                    <option value="worker">Worker</option><option value="machine">Machine</option><option value="stage">Stage</option>
                  </select>
                </label>
              )}
              <button className="btn btn-primary" onClick={load}>Run report</button>
            </div>
          </section>
          <section className="card">
            <div className="card-head"><div><h3>{humanize(opsReport)}</h3><p className="muted">{formatDate(from)} → {formatDate(to)}</p></div></div>
            {loading ? <p className="muted">Running report…</p> : <ReportResult data={opsData} />}
          </section>
        </>
      )}

      {tab === "audit" && (
        <section className="card">
          <div className="card-head"><div><h3>Audit log</h3><p className="muted">{audit.length} recent events</p></div></div>
          {loading ? <p className="muted">Loading audit log…</p> : audit.length === 0 ? <p className="muted">No audit events yet.</p> : (
            <div className="table-wrap"><table><thead><tr><th>When</th><th>Action</th><th>Entity</th><th>Entity ID</th><th>Correlation</th></tr></thead>
              <tbody>{audit.map((a) => <tr key={a.id}><td>{formatDate(a.created_at.slice(0, 10))}</td><td>{humanize(a.action)}</td><td>{a.entity_type}</td><td className="mono">{a.entity_id ?? "—"}</td><td className="mono small">{a.correlation_id ?? "—"}</td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}
    </div>
  );
}

function Kpi({ label, value, hint }: { label: string; value: string; hint: string }) {
  return <div className="kpi"><span className="kpi-label">{label}</span><strong className="kpi-value">{value}</strong><span className="kpi-hint">{hint}</span></div>;
}

function ReportResult({ data }: { data: unknown }) {
  if (data === null || data === undefined) return <p className="muted">No data.</p>;
  if (Array.isArray(data)) return <DynamicTable rows={data as Record<string, unknown>[]} />;
  if (typeof data === "object") {
    const obj = data as Record<string, unknown>;
    const primitive = Object.entries(obj).filter(([, value]) => value === null || typeof value !== "object");
    const nested = Object.entries(obj).filter(([, value]) => value !== null && typeof value === "object");
    return (
      <div className="stack">
        {primitive.length > 0 && <dl className="detail-grid">{primitive.map(([key, value]) => <><dt key={key + "-k"}>{humanize(key)}</dt><dd key={key + "-v"}>{String(value ?? "—")}</dd></>)}</dl>}
        {nested.map(([key, value]) => (
          <div key={key} className="subsection">
            <h4>{humanize(key)}</h4>
            {Array.isArray(value) ? <DynamicTable rows={value as Record<string, unknown>[]} /> : <ReportResult data={value} />}
          </div>
        ))}
      </div>
    );
  }
  return <p>{String(data)}</p>;
}

function DynamicTable({ rows }: { rows: Record<string, unknown>[] }) {
  if (rows.length === 0) return <p className="muted">No rows.</p>;
  const columns = Array.from(new Set(rows.flatMap((row) => Object.keys(row))));
  return (
    <div className="table-wrap"><table><thead><tr>{columns.map((column) => <th key={column}>{humanize(column)}</th>)}</tr></thead>
      <tbody>{rows.map((row, index) => <tr key={index}>{columns.map((column) => <td key={column}>{row[column] === null || row[column] === undefined ? "—" : String(row[column])}</td>)}</tr>)}</tbody>
    </table></div>
  );
}
