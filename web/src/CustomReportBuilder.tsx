import { FormEvent, useEffect, useState } from "react";
import { ApiError, CustomReport, CustomReportResult, Me, adminApi } from "./api";
import { addDaysISO, todayISO } from "./format";

type Props = { me: Me };

const sources: Record<string, { label: string; columns: { key: string; label: string; numeric?: boolean }[] }> = {
  orders: { label: "Orders", columns: [
    { key: "order_number", label: "Order" }, { key: "customer", label: "Customer" },
    { key: "received", label: "Received" }, { key: "status", label: "Status" },
    { key: "priority", label: "Priority" }, { key: "amount", label: "Amount", numeric: true },
  ] },
  invoices: { label: "Invoices", columns: [
    { key: "invoice_number", label: "Invoice" }, { key: "customer", label: "Customer" },
    { key: "invoice_date", label: "Invoice date" }, { key: "status", label: "Status" },
    { key: "amount", label: "Total", numeric: true }, { key: "paid", label: "Paid", numeric: true },
    { key: "outstanding", label: "Outstanding", numeric: true },
  ] },
  customers: { label: "Customers", columns: [
    { key: "code", label: "Code" }, { key: "name", label: "Name" }, { key: "status", label: "Status" },
    { key: "gstin", label: "GSTIN" }, { key: "payment_terms_days", label: "Payment terms", numeric: true },
    { key: "credit_limit", label: "Credit limit", numeric: true },
  ] },
  production: { label: "Production entries", columns: [
    { key: "entry_number", label: "Entry" }, { key: "production_date", label: "Date" },
    { key: "good", label: "Good", numeric: true }, { key: "reject", label: "Reject", numeric: true },
    { key: "rework", label: "Rework", numeric: true }, { key: "hours", label: "Hours", numeric: true },
  ] },
  receipts: { label: "Receipts", columns: [
    { key: "receipt_number", label: "Receipt" }, { key: "customer", label: "Customer" },
    { key: "receipt_date", label: "Date" }, { key: "amount", label: "Amount", numeric: true },
    { key: "method", label: "Method" },
  ] },
};

export function CustomReportBuilder({ me }: Props) {
  const [saved, setSaved] = useState<CustomReport[]>([]);
  const [source, setSource] = useState("orders");
  const [columns, setColumns] = useState<string[]>(["order_number", "customer", "amount"]);
  const [aggregate, setAggregate] = useState("rows");
  const [metric, setMetric] = useState("amount");
  const [groupBy, setGroupBy] = useState("");
  const [from, setFrom] = useState(addDaysISO(-30));
  const [to, setTo] = useState(todayISO());
  const [result, setResult] = useState<CustomReportResult | null>(null);
  const [name, setName] = useState("");
  const [shared, setShared] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const canSave = me.permissions.includes("reports.export");

  useEffect(() => {
    adminApi.customReports().then((response) => setSaved(response.data)).catch(() => undefined);
  }, []);

  function toggleColumn(key: string) {
    setColumns((current) => current.includes(key) ? current.filter((value) => value !== key) : [...current, key]);
  }

  function definition() {
    return {
      source, columns, aggregate,
      metric: aggregate === "sum" || aggregate === "avg" ? metric : null,
      group_by: groupBy || null,
    };
  }

  async function preview() {
    setError(null); setNotice(null);
    try {
      setResult((await adminApi.previewCustomReport(from, to, definition())).data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not run the report.");
    }
  }

  async function save(event: FormEvent) {
    event.preventDefault();
    setError(null); setNotice(null);
    try {
      await adminApi.createCustomReport({ ...definition(), name, description: "", is_shared: shared });
      setSaved((await adminApi.customReports()).data);
      setName(""); setNotice("Report saved.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the report.");
    }
  }

  function loadSaved(report: CustomReport) {
    setSource(report.source); setColumns(report.columns);
    setAggregate(report.aggregate); setMetric(report.metric ?? "amount");
    setGroupBy(report.group_by ?? "");
    setResult(null);
  }

  const numericColumns = sources[source].columns.filter((column) => column.numeric);

  return (
    <section className="card">
      <div className="card-head"><div><h3>Custom report builder</h3><p className="muted">Choose a source, columns, grouping and aggregate. Only approved columns are queried.</p></div></div>
      {error && <div className="alert alert-error">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}
      <div className="form-grid">
        <label>Source<select value={source} onChange={(event) => { setSource(event.target.value); setColumns([]); setResult(null); }}>{Object.entries(sources).map(([key, source]) => <option key={key} value={key}>{source.label}</option>)}</select></label>
        <label>From<input type="date" value={from} onChange={(event) => setFrom(event.target.value)} /></label>
        <label>To<input type="date" value={to} onChange={(event) => setTo(event.target.value)} /></label>
        <label>Aggregate<select value={aggregate} onChange={(event) => setAggregate(event.target.value)}><option value="rows">Rows</option><option value="count">Count</option><option value="sum">Sum</option><option value="avg">Average</option></select></label>
        {(aggregate === "sum" || aggregate === "avg") && <label>Metric<select value={metric} onChange={(event) => setMetric(event.target.value)}>{numericColumns.map((column) => <option key={column.key} value={column.key}>{column.label}</option>)}</select></label>}
        <label>Group by<select value={groupBy} onChange={(event) => setGroupBy(event.target.value)}><option value="">No grouping</option>{sources[source].columns.map((column) => <option key={column.key} value={column.key}>{column.label}</option>)}</select></label>
      </div>
      <div className="chip-row">{sources[source].columns.map((column) => (
        <button key={column.key} type="button" className={`chip${columns.includes(column.key) ? " active" : ""}`} onClick={() => toggleColumn(column.key)}>{column.label}</button>
      ))}</div>
      <div className="form-actions"><button className="btn btn-primary btn-sm" onClick={() => void preview()} disabled={columns.length === 0}>Run preview</button></div>

      {result && (
        <div className="table-wrap"><table>
          <thead><tr>{result.columns.map((column, index) => <th key={index} className={index > 0 ? "num" : ""}>{column}</th>)}</tr></thead>
          <tbody>{result.rows.map((row, index) => (
            <tr key={index}>{result.keys.map((key, cell) => <td key={cell} className={cell > 0 ? "num" : ""}>{String(row[key] ?? "—")}</td>)}</tr>
          ))}</tbody>
        </table></div>
      )}

      {canSave && (
        <form className="inline-form" onSubmit={save}>
          <label className="grow">Save as<input value={name} onChange={(event) => setName(event.target.value)} placeholder="Report name" required /></label>
          <label className="checkbox"><input type="checkbox" checked={shared} onChange={(event) => setShared(event.target.checked)} /> Shared</label>
          <button className="btn btn-ghost btn-sm" type="submit">Save report</button>
        </form>
      )}
      {saved.length > 0 && (
        <ul className="compact-list">{saved.map((report) => (
          <li key={report.id}>
            <div><strong>{report.name}</strong><span className="muted small"> · {sources[report.source]?.label ?? report.source} · {report.aggregate}{report.is_shared ? " · shared" : ""}</span></div>
            <div className="row-actions">
              <button className="link small" onClick={() => loadSaved(report)}>Load</button>
              <button className="link small" onClick={async () => { setResult((await adminApi.runCustomReport(report.id, from, to)).data); }}>Run</button>
              {canSave && <button className="link small" onClick={async () => { await adminApi.deleteCustomReport(report.id); setSaved((await adminApi.customReports()).data); }}>Delete</button>}
            </div>
          </li>
        ))}</ul>
      )}
      <p className="muted small">Rows are capped at 1,000 and grouped results at 200. Date filters apply to sources that have dates.</p>
    </section>
  );
}
