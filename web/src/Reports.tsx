import { useEffect, useState } from "react";
import { PageLoading, PageError, PageEmpty } from "./PageState";
import { adminApi, AnomalyReport, ApiError, AuditLog, BuyerCohortReport, CashFlowReport, DataQualityCheck, FXReport, GSTR1Report, GSTR3BReport, GSTCompliance, Me, SalesBudget, SalesPerformanceRow, SalesReport, SalesTarget, StockValuation, SupplierScorecard, TenantMember } from "./api";
import { CustomReportBuilder } from "./CustomReportBuilder";
import { addDaysISO, formatDate, formatMoney, humanize, todayISO } from "./format";

type Props = { me: Me };

export function Reports({ me }: Props) {
  const [tab, setTab] = useState<"sales" | "stock" | "gst" | "targets" | "performance" | "quality" | "cashflow" | "cohorts" | "fx" | "anomalies" | "builder" | "accounting" | "suppliers" | "audit" | "operations">("sales");
  const [from, setFrom] = useState(addDaysISO(-30));
  const [to, setTo] = useState(todayISO());
  const [sales, setSales] = useState<SalesReport | null>(null);
  const [stock, setStock] = useState<StockValuation | null>(null);
  const [audit, setAudit] = useState<AuditLog[]>([]);
  const [gst, setGst] = useState<GSTR1Report | null>(null);
  const [targets, setTargets] = useState<SalesTarget[]>([]);
  const [budgets, setBudgets] = useState<SalesBudget[]>([]);
  const [performance, setPerformance] = useState<SalesPerformanceRow[]>([]);
  const [supplierCards, setSupplierCards] = useState<SupplierScorecard[]>([]);
  const [budgetForm, setBudgetForm] = useState({ month: todayISO().slice(0, 7), amount: "", notes: "" });
  const [qualityChecks, setQualityChecks] = useState<DataQualityCheck[]>([]);
  const [cashFlow, setCashFlow] = useState<CashFlowReport | null>(null);
  const [cohorts, setCohorts] = useState<BuyerCohortReport | null>(null);
  const [fxReport, setFxReport] = useState<FXReport | null>(null);
  const [anomalies, setAnomalies] = useState<AnomalyReport | null>(null);
  const [qualityTotal, setQualityTotal] = useState(0);
  const [targetNotice, setTargetNotice] = useState<string | null>(null);
  const [members, setMembers] = useState<TenantMember[]>([]);
  const [targetForm, setTargetForm] = useState({
    user_id: "", territory: "", period_start: todayISO().slice(0, 8) + "01",
    period_end: todayISO(), target_amount: "", commission_percent: "5",
  });
  const [gstStatus, setGstStatus] = useState<GSTCompliance | null>(null);
  const [gstr3b, setGstr3b] = useState<GSTR3BReport | null>(null);
  const [periodNotice, setPeriodNotice] = useState<string | null>(null);
  const [opsReport, setOpsReport] = useState("production");
  const [opsGroup, setOpsGroup] = useState("worker");
  const [opsData, setOpsData] = useState<unknown>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const canAudit = me.permissions.includes("audit.view");
  const advancedReports = me.features?.["module.advanced_reports"] !== false;

  useEffect(() => { void load(); }, [tab]);

  async function load() {
    setLoading(true); setError(null);
    try {
      if (tab === "sales") setSales((await adminApi.salesReport(from, to)).data);
      if (tab === "stock") setStock((await adminApi.stockValuation()).data);
      if (tab === "cashflow") setCashFlow((await adminApi.cashFlow(from, to)).data);
      if (tab === "cohorts") setCohorts((await adminApi.buyerCohorts()).data);
      if (tab === "fx") setFxReport((await adminApi.fxReport(from, to)).data);
      if (tab === "anomalies") setAnomalies((await adminApi.anomalies(from, to)).data);
      if (tab === "quality") {
        const result = await adminApi.dataQuality();
        setQualityChecks(result.data.checks); setQualityTotal(result.data.total_issues);
      }
      if (tab === "performance") {
        const [perfRes, budgetRes] = await Promise.all([adminApi.salesPerformance(from, to), adminApi.salesBudgets()]);
        setPerformance(perfRes.data.rows); setBudgets(budgetRes.data);
      }
      if (tab === "suppliers") setSupplierCards((await adminApi.supplierScorecards(from, to)).data.suppliers);
      if (tab === "targets") {
        const [targetRes, memberRes] = await Promise.all([adminApi.salesTargets(from, to), adminApi.members().catch(() => null)]);
        setTargets(targetRes.data); setMembers(memberRes?.data ?? []);
      }
      if (tab === "gst") {
        const [report, status, summary] = await Promise.all([
          adminApi.gstr1(from, to), adminApi.gstCompliance(), adminApi.gstr3b(from, to),
        ]);
        setGst(report.data); setGstStatus(status.data); setGstr3b(summary.data);
      }
      if (tab === "audit") setAudit((await adminApi.auditLogs()).data);
      if (tab === "operations") {
        const query = (opsReport === "production" || opsReport === "plan-actual")
          ? `?group_by=${opsGroup}&from=${from}&to=${to}` : `?from=${from}&to=${to}`;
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
          <button className={tab === "gst" ? "active" : ""} onClick={() => setTab("gst")}>GST / GSTR-1</button>
          <button className={tab === "targets" ? "active" : ""} onClick={() => setTab("targets")}>Sales targets</button>
          {advancedReports && <>
            <button className={tab === "performance" ? "active" : ""} onClick={() => setTab("performance")}>Sales performance</button>
            <button className={tab === "suppliers" ? "active" : ""} onClick={() => setTab("suppliers")}>Supplier scorecards</button>
            <button className={tab === "quality" ? "active" : ""} onClick={() => setTab("quality")}>Data quality</button>
            <button className={tab === "cashflow" ? "active" : ""} onClick={() => setTab("cashflow")}>Cash flow</button>
            <button className={tab === "cohorts" ? "active" : ""} onClick={() => setTab("cohorts")}>Buyer cohorts</button>
            <button className={tab === "fx" ? "active" : ""} onClick={() => setTab("fx")}>FX gain / loss</button>
            <button className={tab === "anomalies" ? "active" : ""} onClick={() => setTab("anomalies")}>Anomalies</button>
            <button className={tab === "builder" ? "active" : ""} onClick={() => setTab("builder")}>Report builder</button>
            <button className={tab === "operations" ? "active" : ""} onClick={() => setTab("operations")}>Operations</button>
          </>}
          <button className={tab === "accounting" ? "active" : ""} onClick={() => setTab("accounting")}>Accounting export</button>
          {canAudit && <button className={tab === "audit" ? "active" : ""} onClick={() => setTab("audit")}>Audit log</button>}
        </div>
        {(tab === "sales" || tab === "operations" || tab === "gst" || tab === "targets" || tab === "performance" || tab === "accounting" || tab === "suppliers" || tab === "cashflow" || tab === "fx" || tab === "anomalies") && (
          <div className="toolbar-filters">
            <label className="inline-label">From<input type="date" value={from} onChange={(e) => setFrom(e.target.value)} /></label>
            <label className="inline-label">To<input type="date" value={to} onChange={(e) => setTo(e.target.value)} /></label>
            <button className="btn btn-primary" onClick={load}>Run report</button>
          </div>
        )}
      </section>

      {error && <PageError message={error} />}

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
            {loading ? <PageLoading label="Running report…" /> : !sales ? <PageEmpty title="No sales data" description="Record orders and invoices in this period to see the sales report." /> : (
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
          {loading ? <PageLoading label="Loading valuation…" /> : !stock || stock.materials.length === 0 ? <p className="muted">No materials.</p> : (
            <div className="table-wrap"><table><thead><tr><th>Material</th><th>Unit</th><th className="num">On hand</th><th className="num">Reserved</th><th className="num">Standard cost</th><th className="num">Value</th></tr></thead>
              <tbody>{stock.materials.map((m) => <tr key={m.material_id}><td><strong>{m.name}</strong><span className="muted small"> · {m.code}</span></td><td>{m.unit}</td><td className="num">{Number(m.on_hand).toLocaleString("en-IN")}</td><td className="num">{Number(m.reserved).toLocaleString("en-IN")}</td><td className="num">{formatMoney(m.standard_cost)}</td><td className="num">{formatMoney(m.value)}</td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "suppliers" && (
        <section className="card">
          <div className="card-head"><div><h3>Supplier scorecards</h3><p className="muted">On-time-in-full, rejection rate, lead time and price trend for {formatDate(from)} → {formatDate(to)}.</p></div></div>
          {loading ? <PageLoading label="Scoring suppliers…" /> : supplierCards.length === 0 ? (
            <PageEmpty title="No supplier activity" description="Record purchase orders and goods receipts to build scorecards." />
          ) : (
            <div className="table-wrap"><table>
              <thead><tr><th>Supplier</th><th>Grade</th><th className="num">Score</th><th className="num">OTIF</th><th className="num">Rejection</th><th className="num">Lead days</th><th className="num">Price trend</th><th className="num">Open exposure</th></tr></thead>
              <tbody>{supplierCards.map((card) => (
                <tr key={card.supplier_id}>
                  <td><strong>{card.name}</strong><div className="muted small mono">{card.code}</div></td>
                  <td><span className={`badge ${card.grade === "A" ? "badge-success" : card.grade === "D" ? "badge-danger" : "badge-warning"}`}>{card.grade}</span></td>
                  <td className="num">{card.score}</td>
                  <td className="num">{card.otif_percent}%<div className="muted small">{card.otif_orders}/{card.orders} orders</div></td>
                  <td className="num">{card.rejection_percent}%<div className="muted small">{card.rejected_quantity} of {card.received_quantity}</div></td>
                  <td className="num">{card.avg_lead_days}</td>
                  <td className={`num ${Number(card.price_change_percent) > 0 ? "text-danger" : ""}`}>{card.price_change_percent}%<div className="muted small">{card.previous_price} → {card.current_price}</div></td>
                  <td className="num">{formatMoney(card.open_value)}<div className="muted small">{card.open_orders} open</div></td>
                </tr>
              ))}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "performance" && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Monthly sales budget</h3><p className="muted">Set or replace the budget for a month. Forecasts use the current run rate or trailing actuals.</p></div></div>
            <form className="inline-form" onSubmit={async (event) => {
              event.preventDefault(); setError(null);
              try {
                await adminApi.saveSalesBudget(budgetForm);
                setPerformance((await adminApi.salesPerformance(from, to)).data.rows);
                setBudgets((await adminApi.salesBudgets()).data);
                setTargetNotice("Budget saved.");
              } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the budget."); }
            }}>
              <label>Month<input type="month" value={budgetForm.month} onChange={(event) => setBudgetForm({ ...budgetForm, month: event.target.value })} required /></label>
              <label>Budget amount<input inputMode="decimal" value={budgetForm.amount} onChange={(event) => setBudgetForm({ ...budgetForm, amount: event.target.value })} required /></label>
              <label className="grow">Notes<input value={budgetForm.notes} onChange={(event) => setBudgetForm({ ...budgetForm, notes: event.target.value })} /></label>
              <button className="btn btn-primary btn-sm" type="submit">Save budget</button>
            </form>
          </section>
          <section className="card">
            <div className="card-head"><div><h3>Actual vs budget, target and forecast</h3><p className="muted">{formatDate(from)} → {formatDate(to)} · {budgets.length} budget{budgets.length === 1 ? "" : "s"}</p></div></div>
            {performance.length === 0 ? <p className="muted">No performance data.</p> : (
              <div className="table-wrap"><table>
                <thead><tr><th>Month</th><th className="num">Actual</th><th className="num">Budget</th><th className="num">Variance</th><th className="num">Target</th><th className="num">Target variance</th><th className="num">Forecast</th></tr></thead>
                <tbody>{performance.map((row) => (
                  <tr key={row.Month}>
                    <td className="mono">{row.Month}</td>
                    <td className="num">{formatMoney(row.Actual)}</td><td className="num">{formatMoney(row.Budget)}</td>
                    <td className={`num ${Number(row.Variance) < 0 ? "text-danger" : ""}`}>{formatMoney(row.Variance)}</td>
                    <td className="num">{formatMoney(row.Target)}</td>
                    <td className={`num ${Number(row.TargetVariance) < 0 ? "text-danger" : ""}`}>{formatMoney(row.TargetVariance)}</td>
                    <td className="num">{formatMoney(row.Forecast)}</td>
                  </tr>
                ))}</tbody>
              </table></div>
            )}
          </section>
        </>
      )}

      {tab === "builder" && <CustomReportBuilder me={me} />}

      {tab === "anomalies" && (
        <section className="card">
          <div className="card-head"><div><h3>Metric anomalies</h3><p className="muted">{formatDate(from)} → {formatDate(to)} compared with {anomalies ? `${formatDate(anomalies.baseline_from)} → ${formatDate(anomalies.baseline_to)}` : "the previous period"} · {anomalies?.alerts ?? 0} alert(s)</p></div></div>
          {!anomalies ? <p className="muted">No anomaly data.</p> : (
            <div className="table-wrap"><table>
              <thead><tr><th>Metric</th><th className="num">Current</th><th className="num">Baseline</th><th className="num">Change</th><th>Direction</th><th>Severity</th></tr></thead>
              <tbody>{anomalies.metrics.map((metric) => (
                <tr key={metric.key}>
                  <td><strong>{metric.label}</strong></td>
                  <td className="num">{metric.unit === "percent" ? `${Number(metric.current).toFixed(1)}%` : metric.unit === "count" ? metric.current : formatMoney(metric.current)}</td>
                  <td className="num">{metric.unit === "percent" ? `${Number(metric.baseline).toFixed(1)}%` : metric.unit === "count" ? metric.baseline : formatMoney(metric.baseline)}</td>
                  <td className={`num ${metric.severity === "alert" ? "text-danger" : ""}`}>{metric.change_percent > 0 ? "+" : ""}{metric.change_percent.toFixed(1)}%</td>
                  <td>{metric.direction}</td>
                  <td><span className={`badge ${metric.severity === "alert" ? "badge-danger" : metric.severity === "watch" ? "badge-warning" : "badge-success"}`}>{metric.severity}</span></td>
                </tr>
              ))}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "fx" && (
        <section className="card">
          <div className="card-head"><div><h3>Realized FX gain / loss</h3><p className="muted">Difference between invoice and receipt exchange rates on allocated payments · {formatDate(from)} → {formatDate(to)}</p></div></div>
          {!fxReport ? <p className="muted">No FX data.</p> : (
            <>
              <div className="kpi-grid">
                <Kpi label="Realized gain / loss" value={formatMoney(fxReport.totals.realized_gain)} hint="Receipt rate minus invoice rate" />
                <Kpi label="Base value received" value={formatMoney(fxReport.totals.base_value)} hint="At receipt rates" />
              </div>
              {fxReport.rows.length === 0 ? <p className="muted">No foreign-currency receipts in this period.</p> : (
                <div className="table-wrap"><table>
                  <thead><tr><th>Currency</th><th className="num">Receipts</th><th className="num">Allocated</th><th className="num">Base value</th><th className="num">Realized gain / loss</th></tr></thead>
                  <tbody>{fxReport.rows.map((row) => (
                    <tr key={row.currency}><td className="mono">{row.currency}</td><td className="num">{row.receipts}</td><td className="num">{formatMoney(row.allocated)}</td><td className="num">{formatMoney(row.base_value)}</td><td className={`num ${Number(row.realized_gain) < 0 ? "text-danger" : ""}`}>{formatMoney(row.realized_gain)}</td></tr>
                  ))}</tbody>
                </table></div>
              )}
            </>
          )}
        </section>
      )}

      {tab === "cohorts" && (
        <section className="card">
          <div className="card-head"><div><h3>Buyer retention cohorts</h3><p className="muted">Buyers grouped by their first-order month, retained by later purchasing activity.</p></div></div>
          {!cohorts ? <p className="muted">No cohort data.</p> : (
            <>
              <div className="kpi-grid">
                <Kpi label="Buyers" value={String(cohorts.total_buyers)} hint="In the last 12 cohorts" />
                <Kpi label="Repeat buyers" value={String(cohorts.repeat_buyers)} hint="Ordered again after their first month" />
                <Kpi label="Repeat rate" value={`${cohorts.repeat_rate.toFixed(1)}%`} hint="Share of buyers who returned" />
              </div>
              {cohorts.cohorts.length === 0 ? <p className="muted">No orders in the cohort window.</p> : (
                <div className="table-wrap"><table>
                  <thead><tr><th>First order month</th><th className="num">Buyers</th>{Array.from({ length: 7 }, (_, offset) => <th key={offset} className="num">M+{offset}</th>)}</tr></thead>
                  <tbody>{cohorts.cohorts.map((cohort) => (
                    <tr key={cohort.month}>
                      <td className="mono">{cohort.month}</td>
                      <td className="num">{cohort.size}</td>
                      {Array.from({ length: 7 }, (_, offset) => {
                        const cell = cohort.retention.find((entry) => entry.offset === offset);
                        return <td key={offset} className={`num ${cell ? "cohort-cell" : "muted"}`}>{cell ? `${cell.rate.toFixed(0)}%` : "—"}</td>;
                      })}
                    </tr>
                  ))}</tbody>
                </table></div>
              )}
            </>
          )}
        </section>
      )}

      {tab === "cashflow" && (
        <section className="card">
          <div className="card-head"><div><h3>Cash-flow calendar</h3><p className="muted">Expected customer collections, supplier payments, payroll and expenses by due date · {formatDate(from)} → {formatDate(to)}</p></div></div>
          {!cashFlow ? <p className="muted">No cash-flow data.</p> : (
            <>
              <div className="kpi-grid">
                <Kpi label="Inflow" value={formatMoney(cashFlow.totals.inflow)} hint="Outstanding invoice dues" />
                <Kpi label="Outflow" value={formatMoney(cashFlow.totals.outflow)} hint="Bills, payroll and expenses" />
                <Kpi label="Net movement" value={formatMoney(cashFlow.totals.net)} hint={Number(cashFlow.totals.net) < 0 ? "Cash shortfall" : "Positive period"} />
                <Kpi label="Closing balance" value={formatMoney(cashFlow.totals.closing_balance)} hint={`Opening ${formatMoney(cashFlow.opening_balance)}`} />
              </div>
              <div className="table-wrap"><table>
                <thead><tr><th>Date</th><th className="num">Inflow</th><th className="num">Outflow</th><th className="num">Net</th><th className="num">Cumulative</th></tr></thead>
                <tbody>{cashFlow.rows.filter((row) => row.has_entries).map((row) => (
                  <tr key={row.date}>
                    <td>{formatDate(row.date)}</td>
                    <td className="num">{formatMoney(row.inflow)}</td>
                    <td className="num">{formatMoney(row.outflow)}</td>
                    <td className={`num ${Number(row.net) < 0 ? "text-danger" : ""}`}>{formatMoney(row.net)}</td>
                    <td className={`num ${Number(row.cumulative) < 0 ? "text-danger" : ""}`}>{formatMoney(row.cumulative)}</td>
                  </tr>
                ))}</tbody>
              </table></div>
              {cashFlow.rows.filter((row) => row.has_entries).length === 0 && <p className="muted small">No dated cash movements in this range.</p>}
            </>
          )}
        </section>
      )}

      {tab === "accounting" && (
        <section className="card">
          <div className="card-head"><div><h3>Accounting export</h3><p className="muted">Balanced ledger export for Tally, Zoho Books or QuickBooks import. Includes sales invoices, receipts, supplier bills and expenses for {formatDate(from)} → {formatDate(to)}.</p></div></div>
          <div className="form-actions">
            <a className="btn btn-primary" href={adminApi.accountingExportURL(from, to, "csv")}>Download ledger CSV</a>
            <a className="btn btn-ghost" href={adminApi.accountingExportURL(from, to, "tally")}>Download Tally XML</a>
          </div>
          <p className="muted small">Vouchers: Sales, Receipt, Purchase and Payment. GST is split into output/input ledger rows so debits and credits balance. Live API connectors for Zoho/QuickBooks are not included.</p>
        </section>
      )}

      {tab === "quality" && (
        <section className="card">
          <div className="card-head"><div><h3>Master data quality</h3><p className="muted">{qualityTotal} issue{qualityTotal === 1 ? "" : "s"} across {qualityChecks.length} checks. Fixing these prevents tax and pricing errors.</p></div></div>
          {qualityChecks.length === 0 ? <p className="muted">No checks loaded.</p> : (
            <div className="quality-grid">
              {qualityChecks.map((check) => (
                <article key={check.key} className={`quality-card ${check.count === 0 ? "clean" : ""}`}>
                  <header>
                    <div><strong>{check.label}</strong><p className="muted small">{check.description}</p></div>
                    <span className={`badge ${check.count === 0 ? "badge-success" : check.severity === "warning" ? "badge-warning" : "badge-info"}`}>{check.count}</span>
                  </header>
                  {check.count > 0 && check.sample.length > 0 && (
                    <ul className="quality-samples">
                      {check.sample.map((issue) => <li key={issue.id}><strong>{issue.label}</strong>{issue.detail && <span className="muted small"> · {issue.detail}</span>}</li>)}
                    </ul>
                  )}
                </article>
              ))}
            </div>
          )}
        </section>
      )}

      {tab === "targets" && (
        <>
          {targetNotice && <div className="alert alert-success">{targetNotice}</div>}
          <section className="card">
            <div className="card-head"><div><h3>Set a sales target</h3><p className="muted">Targets are measured against non-cancelled orders attributed to the representative in the period.</p></div></div>
            <form className="stack" onSubmit={async (event) => {
              event.preventDefault(); setError(null);
              try {
                await adminApi.createSalesTarget(targetForm);
                setTargets((await adminApi.salesTargets(from, to)).data);
                setTargetNotice("Sales target saved.");
              } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the target."); }
            }}>
              <div className="form-grid">
                <label>Representative<select value={targetForm.user_id} onChange={(event) => setTargetForm({ ...targetForm, user_id: event.target.value })} required>
                  <option value="">Select a member</option>
                  {members.map((member) => <option key={member.user_id} value={member.user_id}>{member.display_name}</option>)}
                </select></label>
                <label>Territory<input value={targetForm.territory} onChange={(event) => setTargetForm({ ...targetForm, territory: event.target.value })} placeholder="Tiruppur" /></label>
                <label>Period start<input type="date" value={targetForm.period_start} onChange={(event) => setTargetForm({ ...targetForm, period_start: event.target.value })} required /></label>
                <label>Period end<input type="date" value={targetForm.period_end} onChange={(event) => setTargetForm({ ...targetForm, period_end: event.target.value })} required /></label>
                <label>Target amount<input inputMode="decimal" value={targetForm.target_amount} onChange={(event) => setTargetForm({ ...targetForm, target_amount: event.target.value })} required /></label>
                <label>Commission %<input inputMode="decimal" value={targetForm.commission_percent} onChange={(event) => setTargetForm({ ...targetForm, commission_percent: event.target.value })} /></label>
              </div>
              <div className="form-actions"><button className="btn btn-primary" type="submit">Save target</button></div>
            </form>
          </section>
          <section className="card">
            <div className="card-head"><div><h3>Targets and commission</h3><p className="muted">{formatDate(from)} → {formatDate(to)} · {targets.length} target{targets.length === 1 ? "" : "s"}</p></div></div>
            {targets.length === 0 ? <p className="muted">No targets for this period.</p> : (
              <div className="table-wrap"><table>
                <thead><tr><th>Representative</th><th>Territory</th><th>Period</th><th className="num">Target</th><th className="num">Achieved</th><th className="num">Progress</th><th className="num">Commission</th><th /></tr></thead>
                <tbody>{targets.map((target) => (
                  <tr key={target.id}>
                    <td><strong>{target.rep_name}</strong><div className="muted small">{target.order_count} order{target.order_count === 1 ? "" : "s"}</div></td>
                    <td>{target.territory ?? "—"}</td>
                    <td>{formatDate(target.period_start)} → {formatDate(target.period_end)}</td>
                    <td className="num">{formatMoney(target.target_amount)}</td>
                    <td className="num">{formatMoney(target.achieved)}</td>
                    <td className="num"><span className={`badge ${Number(target.progress_percent) >= 100 ? "badge-success" : "badge-info"}`}>{Number(target.progress_percent).toFixed(1)}%</span></td>
                    <td className="num">{formatMoney(target.commission)}</td>
                    <td><button className="link small" onClick={async () => { await adminApi.deleteSalesTarget(target.id); setTargets((await adminApi.salesTargets(from, to)).data); }}>Archive</button></td>
                  </tr>
                ))}</tbody>
              </table></div>
            )}
          </section>
        </>
      )}

      {tab === "gst" && (
        <>
          <section className="card">
            <div className="card-head">
              <div><h3>GSTR-1 working file</h3><p className="muted">Supplier GSTIN {gst?.gstin || "not set"} · {formatDate(from)} → {formatDate(to)}</p></div>
              <div className="row-actions">
                <button className="btn btn-ghost btn-sm" onClick={() => void adminApi.gstr1CSV(from, to)}>GSTR-1 CSV</button>
                <button className="btn btn-ghost btn-sm" onClick={() => void adminApi.gstr3bCSV(from, to)}>GSTR-3B CSV</button>
                <button className="btn btn-primary btn-sm" onClick={async () => {
                  setError(null); setPeriodNotice(null);
                  try {
                    await adminApi.closeTaxPeriod(from, to);
                    setPeriodNotice(`GST period ${from} → ${to} closed.`);
                  } catch (err) { setError(err instanceof ApiError ? err.message : "Could not close the period."); }
                }}>Close period</button>
              </div>
            </div>
            {periodNotice && <div className="alert alert-success">{periodNotice}</div>}
            {gstStatus?.note && <div className="alert alert-info">{gstStatus.note}</div>}
            {!gst ? <p className="muted">No GSTR-1 data.</p> : (
              <>
                <div className="kpi-grid">
                  <Kpi label="Invoices" value={String(gst.totals.invoices)} hint={formatMoney(gst.totals.invoice_value)} />
                  <Kpi label="Taxable value" value={formatMoney(gst.totals.taxable_value)} hint="" />
                  <Kpi label="CGST / SGST" value={formatMoney(gst.totals.cgst)} hint={formatMoney(gst.totals.sgst)} />
                  <Kpi label="IGST" value={formatMoney(gst.totals.igst)} hint={formatMoney(gst.totals.cess)} />
                </div>
                <div className="subsection">
                  <div className="card-head"><div><h4>B2B invoices</h4><p className="muted">{gst.b2b.length} rate-wise lines</p></div></div>
                  {gst.b2b.length === 0 ? <p className="muted">No B2B invoices in this period.</p> : (
                    <div className="table-wrap"><table>
                      <thead><tr><th>Invoice</th><th>Date</th><th>Buyer GSTIN</th><th>POS</th><th className="num">Rate</th><th className="num">Taxable</th><th className="num">CGST</th><th className="num">SGST</th><th className="num">IGST</th></tr></thead>
                      <tbody>{gst.b2b.map((line, index) => (
                        <tr key={`${line.invoice_number}-${index}`}>
                          <td className="mono">{line.invoice_number}</td><td>{formatDate(line.invoice_date)}</td>
                          <td className="mono">{line.gstin}</td><td>{line.place_of_supply || "—"}</td>
                          <td className="num">{line.rate}%</td><td className="num">{formatMoney(line.taxable_value)}</td>
                          <td className="num">{formatMoney(line.cgst)}</td><td className="num">{formatMoney(line.sgst)}</td>
                          <td className="num">{formatMoney(line.igst)}</td>
                        </tr>
                      ))}</tbody>
                    </table></div>
                  )}
                </div>
                <div className="subsection">
                  <div className="card-head"><div><h4>B2C summary</h4><p className="muted">{gst.b2cs.length} rate/POS buckets</p></div></div>
                  {gst.b2cs.length === 0 ? <p className="muted">No B2C invoices in this period.</p> : (
                    <div className="table-wrap"><table>
                      <thead><tr><th>POS</th><th className="num">Rate</th><th className="num">Taxable</th><th className="num">CGST</th><th className="num">SGST</th><th className="num">IGST</th></tr></thead>
                      <tbody>{gst.b2cs.map((line, index) => (
                        <tr key={`b2cs-${index}`}><td>{line.place_of_supply || "—"}</td><td className="num">{line.rate}%</td>
                          <td className="num">{formatMoney(line.taxable_value)}</td><td className="num">{formatMoney(line.cgst)}</td>
                          <td className="num">{formatMoney(line.sgst)}</td><td className="num">{formatMoney(line.igst)}</td></tr>
                      ))}</tbody>
                    </table></div>
                  )}
                </div>
                <div className="subsection">
                  <div className="card-head"><div><h4>HSN summary</h4><p className="muted">{gst.hsn.length} HSN/rate buckets</p></div></div>
                  {gst.hsn.length === 0 ? <p className="muted">No HSN data.</p> : (
                    <div className="table-wrap"><table>
                      <thead><tr><th>HSN</th><th>Unit</th><th className="num">Quantity</th><th className="num">Taxable</th><th className="num">CGST</th><th className="num">SGST</th><th className="num">IGST</th></tr></thead>
                      <tbody>{gst.hsn.map((row, index) => (
                        <tr key={`hsn-${index}`}><td className="mono">{row.hsn || "—"}</td><td>{row.uqc}</td>
                          <td className="num">{Number(row.quantity).toLocaleString("en-IN")}</td><td className="num">{formatMoney(row.taxable_value)}</td>
                          <td className="num">{formatMoney(row.cgst)}</td><td className="num">{formatMoney(row.sgst)}</td><td className="num">{formatMoney(row.igst)}</td></tr>
                      ))}</tbody>
                    </table></div>
                  )}
                </div>
                {gst.notes.length > 0 && <ul className="muted small">{gst.notes.map((note, index) => <li key={index}>{note}</li>)}</ul>}
              </>
            )}
          </section>
          <section className="card">
            <div className="card-head"><div><h3>GSTR-3B working summary</h3><p className="muted">Output tax less input tax credit for the same period. Reconcile credit notes before filing.</p></div></div>
            {!gstr3b ? <p className="muted">No GSTR-3B data.</p> : (
              <div className="table-wrap"><table>
                <thead><tr><th>Section</th><th className="num">Taxable value</th><th className="num">CGST</th><th className="num">SGST</th><th className="num">IGST</th><th className="num">Cess</th></tr></thead>
                <tbody>
                  {[
                    ["3.1 Outward taxable supplies", gstr3b.outward_taxable_supplies],
                    ["3.1 Exempt / nil rated", gstr3b.exempt_nil_rated],
                    ["4 Input tax credit", gstr3b.input_tax_credit],
                    ["Net tax payable", gstr3b.net_tax_payable],
                  ].map(([label, row]) => {
                    const section = row as GSTR3BReport["outward_taxable_supplies"];
                    return <tr key={String(label)}><td><strong>{String(label)}</strong></td><td className="num">{formatMoney(section.taxable_value)}</td><td className="num">{formatMoney(section.cgst)}</td><td className="num">{formatMoney(section.sgst)}</td><td className="num">{formatMoney(section.igst)}</td><td className="num">{formatMoney(section.cess)}</td></tr>;
                  })}
                </tbody>
              </table></div>
            )}
            {gstr3b && gstr3b.notes.length > 0 && <ul className="muted small">{gstr3b.notes.map((note, index) => <li key={index}>{note}</li>)}</ul>}
          </section>
        </>
      )}

      {tab === "operations" && (
        <>
          <section className="card">
            <div className="toolbar-filters">
              <label className="inline-label">Report
                <select value={opsReport} onChange={(e) => setOpsReport(e.target.value)}>
                  <option value="production">Production by worker/machine/stage</option>
                  <option value="plan-actual">Planned vs actual production</option>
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
                  <option value="withholding">TDS / TCS register</option>
                </select>
              </label>
              {(opsReport === "production" || opsReport === "plan-actual") && (
                <label className="inline-label">Group by
                  <select value={opsGroup} onChange={(e) => setOpsGroup(e.target.value)}>
                    <option value="worker">Worker</option><option value="machine">Machine</option><option value="stage">Stage</option><option value="product">Product</option>
                  </select>
                </label>
              )}
              <button className="btn btn-primary" onClick={load}>Run report</button>
            </div>
          </section>
          <section className="card">
            <div className="card-head"><div><h3>{humanize(opsReport)}</h3><p className="muted">{formatDate(from)} → {formatDate(to)}</p></div></div>
            {loading ? <PageLoading label="Running report…" /> : <ReportResult data={opsData} />}
          </section>
        </>
      )}

      {tab === "audit" && (
        <section className="card">
          <div className="card-head"><div><h3>Audit log</h3><p className="muted">{audit.length} recent events</p></div></div>
          {loading ? <PageLoading label="Loading audit log…" /> : audit.length === 0 ? <PageEmpty title="No audit events yet" description="Security-relevant actions will appear here as your team works." /> : (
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
