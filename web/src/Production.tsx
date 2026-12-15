import { FormEvent, useEffect, useState } from "react";
import { ProductionRisk } from "./ProductionRisk";
import { ProductionGantt } from "./ProductionGantt";
import { ProductionSamples } from "./ProductionSamples";
import { PageLoading, PageError } from "./PageState";
import { createPortal } from "react-dom";
import { ApiError, CapacityRow, Machine, Me, OutsourcedOperation, ProductionDaily, ProductionEntry, ProductionRoute, SalesOrder, StageHandoff, Supplier, TenantShift, WIPRow, WorkCenter, Worker, WorkOrder, configApi, opsApi, peopleApi, productionApi, productionExtrasApi, salesApi } from "./api";
import { addDaysISO, formatDate, formatMoney, humanize, statusTone, todayISO } from "./format";
import { Attachments } from "./Attachments";
import { UnitSelect } from "./UnitSelect";

type Props = { me: Me };
type Tab = "orders" | "routes" | "wip" | "capacity" | "risk" | "gantt" | "samples";
type QuickRow = {
  work_order_id: string; stage_id: string; production_date: string; unit: string;
  input_quantity: string; good_quantity: string; reject_quantity: string;
  rework_quantity: string; hours_worked: string; notes: string;
  stages: NonNullable<WorkOrder["stages"]>;
};
const emptyQuickRow = (): QuickRow => ({
  work_order_id: "", stage_id: "", production_date: todayISO(), unit: "pcs",
  input_quantity: "", good_quantity: "", reject_quantity: "0", rework_quantity: "0",
  hours_worked: "", notes: "", stages: [],
});

export function Production({ me }: Props) {
  const [tab, setTab] = useState<Tab>("orders");
  const [routes, setRoutes] = useState<ProductionRoute[]>([]);
  const [orders, setOrders] = useState<WorkOrder[]>([]);
  const [entries, setEntries] = useState<ProductionEntry[]>([]);
  const [daily, setDaily] = useState<ProductionDaily[]>([]);
  const [salesOrders, setSalesOrders] = useState<SalesOrder[]>([]);
  const [selected, setSelected] = useState<WorkOrder | null>(null);
  const [wip, setWip] = useState<WIPRow[]>([]);
  const [wipMeta, setWipMeta] = useState<{ total_wip: string; total_wip_value?: string; max_age_days: number; buckets?: Record<string, { count: number; wip: string; value: string }> } | null>(null);
  const [workCenters, setWorkCenters] = useState<WorkCenter[]>([]);
  const [capacity, setCapacity] = useState<CapacityRow[]>([]);
  const [suppliers, setSuppliers] = useState<Supplier[]>([]);
  const [workers, setWorkers] = useState<Worker[]>([]);
  const [machines, setMachines] = useState<Machine[]>([]);
  const [shifts, setShifts] = useState<TenantShift[]>([]);
  const [handoffs, setHandoffs] = useState<StageHandoff[]>([]);
  const [outsourced, setOutsourced] = useState<OutsourcedOperation[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const [showOrderForm, setShowOrderForm] = useState(false);
  const [showRouteForm, setShowRouteForm] = useState(false);
  const [showEntryDrawer, setShowEntryDrawer] = useState(false);
  const [showQuickGrid, setShowQuickGrid] = useState(false);
  const [quickRows, setQuickRows] = useState<QuickRow[]>([]);
  const [entryStages, setEntryStages] = useState<WorkOrder["stages"]>([]);

  const [orderForm, setOrderForm] = useState({
    sales_order_id: "", description: "", target_quantity: "", route_id: "",
    planned_start: todayISO(), planned_end: addDaysISO(7), priority: "normal", notes: "",
  });
  const [routeForm, setRouteForm] = useState({ name: "", stages: "Cutting\nStitching\nFinishing" });
  const [entryForm, setEntryForm] = useState({
    work_order_id: "", work_order_stage_id: "", worker_id: "", machine_id: "", shift_id: "", unit: "pcs",
    production_date: todayISO(), input_quantity: "", good_quantity: "", reject_quantity: "0",
    rework_quantity: "0", hours_worked: "", notes: "",
  });
  const [handoffForm, setHandoffForm] = useState({ from_stage_id: "", to_stage_id: "", quantity: "", notes: "" });
  const [outForm, setOutForm] = useState({ supplier_id: "", work_order_stage_id: "", operation: "", sent_quantity: "", sent_date: todayISO(), charges: "0", notes: "" });
  const [centerForm, setCenterForm] = useState({ name: "", capacity_per_day: "", capacity_unit: "pcs" });

  const canCreate = me.permissions.includes("production.create");
  const canEdit = me.permissions.includes("production.edit");

  useEffect(() => { void load(); }, []);

  useEffect(() => {
    if (!showEntryDrawer) return;
    const onKey = (event: KeyboardEvent) => { if (event.key === "Escape") setShowEntryDrawer(false); };
    document.addEventListener("keydown", onKey);
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = "";
    };
  }, [showEntryDrawer]);

  async function openQuickGrid() {
    setError(null); setNotice(null);
    setQuickRows([emptyQuickRow(), emptyQuickRow(), emptyQuickRow()]);
    setShowQuickGrid(true);
  }

  function updateQuickRow(index: number, patch: Partial<QuickRow>) {
    setQuickRows((rows) => rows.map((row, i) => i === index ? { ...row, ...patch } : row));
  }

  async function quickWorkOrder(index: number, workOrderID: string) {
    updateQuickRow(index, { work_order_id: workOrderID, stage_id: "", stages: [] });
    if (!workOrderID) return;
    try {
      const result = await productionApi.workOrder(workOrderID);
      updateQuickRow(index, { stages: result.data.stages ?? [] });
    } catch {
      setError("Could not load stages for the selected work order.");
    }
  }

  async function submitQuickGrid() {
    const filled = quickRows.filter((row) => row.work_order_id);
    if (filled.length === 0) { setError("Choose at least one work order."); return; }
    setSaving(true); setError(null); setNotice(null);
    try {
      const result = await productionApi.bulkCreateEntries(filled.map((row) => ({
        work_order_id: row.work_order_id,
        work_order_stage_id: row.stage_id,
        production_date: row.production_date,
        unit: row.unit,
        input_quantity: row.input_quantity || "0",
        good_quantity: row.good_quantity || "0",
        reject_quantity: row.reject_quantity || "0",
        rework_quantity: row.rework_quantity || "0",
        hours_worked: row.hours_worked,
        notes: row.notes,
      })));
      setNotice(`${result.data.length} production row${result.data.length === 1 ? "" : "s"} recorded.`);
      setShowQuickGrid(false);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the quick grid.");
    } finally { setSaving(false); }
  }

  async function assignStageWorker(stageID: string, workerID: string) {
    setSaving(true); setError(null);
    try {
      await productionApi.assignStage(stageID, workerID);
      if (selected) await openOrder(selected.id);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not assign the stage.");
    } finally { setSaving(false); }
  }

  async function copyPreviousDay() {
    if (!window.confirm("Copy the most recent production day's entries onto today?")) return;
    setSaving(true); setError(null); setNotice(null);
    try {
      const result = await productionApi.copyPreviousDay(todayISO());
      setNotice(`Copied ${result.data.copied} entr${result.data.copied === 1 ? "y" : "ies"} from ${result.data.from_date}.`);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not copy the previous production day.");
    } finally { setSaving(false); }
  }

  async function load() {
    setLoading(true); setError(null);
    const hasPlanning = me.features?.["module.planning"] !== false;
    const hasProcurement = me.features?.["module.procurement"] !== false;
    const hasWorkforce = me.features?.["module.workforce"] !== false;
    const hasMachines = me.features?.["module.machines"] !== false;
    try {
      const [routeRes, orderRes, entryRes, dailyRes, salesRes, wipRes, centerRes, capacityRes, supplierRes, workerRes, machineRes, shiftRes] = await Promise.all([
        productionApi.routes(),
        productionApi.workOrders(),
        productionApi.entries(),
        productionApi.daily(),
        salesApi.orders("?limit=100").catch((err) => err instanceof ApiError && err.status === 403 ? null : Promise.reject(err)),
        productionExtrasApi.wip().catch(() => null),
        hasMachines ? productionExtrasApi.workCenters().catch(() => null) : Promise.resolve(null),
        hasPlanning ? productionExtrasApi.capacity(todayISO(), addDaysISO(7)).catch(() => null) : Promise.resolve(null),
        hasProcurement ? opsApi.suppliers().catch(() => null) : Promise.resolve(null),
        hasWorkforce ? peopleApi.workers().catch(() => null) : Promise.resolve(null),
        hasMachines ? peopleApi.machines().catch(() => null) : Promise.resolve(null),
        hasWorkforce ? configApi.shifts().catch(() => null) : Promise.resolve(null),
      ]);
      setRoutes(routeRes.data);
      setOrders(orderRes.data);
      setEntries(entryRes.data);
      setDaily(dailyRes.data);
      setSalesOrders(salesRes?.data ?? []);
      setWip(wipRes?.data ?? []);
      setWipMeta((wipRes?.meta as Record<string, unknown> | undefined) as { total_wip: string; total_wip_value?: string; max_age_days: number; buckets?: Record<string, { count: number; wip: string; value: string }> } | null);
      setWorkCenters(centerRes?.data ?? []);
      setCapacity(capacityRes?.data ?? []);
      setSuppliers(supplierRes?.data ?? []);
      setWorkers(workerRes?.data ?? []);
      setMachines(machineRes?.data ?? []);
      setShifts(shiftRes?.data ?? []);
      if (!orderForm.route_id && routeRes.data.length > 0) setOrderForm((p) => ({ ...p, route_id: routeRes.data[0].id }));
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load production data."); }
    finally { setLoading(false); }
  }

  async function createRoute(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      const stages = routeForm.stages.split("\n").map((name) => name.trim()).filter(Boolean).map((name, index) => ({ name, stage_code: `STAGE-${index + 1}`, sequence: index + 1 }));
      await productionApi.createRoute({ name: routeForm.name, stages });
      setNotice("Production route created."); setShowRouteForm(false); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create route."); }
    finally { setSaving(false); }
  }

  async function createOrder(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      const result = await productionApi.createWorkOrder({ ...orderForm });
      setNotice(`Work order ${result.data.work_order_number} created.`);
      setShowOrderForm(false); await load(); setSelected(result.data);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create work order."); }
    finally { setSaving(false); }
  }

  async function orderAction(order: WorkOrder, action: "release" | "start" | "complete" | "cancel") {
    setSaving(true); setError(null);
    try {
      const result = await productionApi.workOrderAction(order.id, action);
      setSelected(result.data); setNotice(`Work order ${order.work_order_number} ${action}ed.`); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update work order."); }
    finally { setSaving(false); }
  }

  async function openOrder(id: string) {
    try {
      const [order, hs, outs] = await Promise.all([
        productionApi.workOrder(id),
        productionExtrasApi.handoffs(id).catch(() => null),
        productionExtrasApi.outsourced(id).catch(() => null),
      ]);
      setSelected(order.data);
      setHandoffs(hs?.data ?? []);
      setOutsourced(outs?.data ?? []);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load work order."); }
  }

  async function createHandoff(e: FormEvent) {
    e.preventDefault(); if (!selected) return; setSaving(true); setError(null);
    try {
      await productionExtrasApi.createHandoff(selected.id, { ...handoffForm });
      setNotice("Stage output handed off."); setHandoffForm({ from_stage_id: "", to_stage_id: "", quantity: "", notes: "" });
      await openOrder(selected.id); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create handoff."); }
    finally { setSaving(false); }
  }

  async function createOutsourced(e: FormEvent) {
    e.preventDefault(); if (!selected) return; setSaving(true); setError(null);
    try {
      await productionExtrasApi.createOutsourced(selected.id, { ...outForm, charges: outForm.charges || "0" });
      setNotice("Outsourced operation created."); setOutForm({ ...outForm, operation: "", sent_quantity: "", charges: "0", notes: "" });
      await openOrder(selected.id);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create outsourced operation."); }
    finally { setSaving(false); }
  }

  async function returnOutsourced(op: OutsourcedOperation) {
    const accepted = window.prompt("Accepted quantity returned?");
    if (accepted === null) return;
    const rejected = window.prompt("Rejected quantity returned?", "0") ?? "0";
    setSaving(true); setError(null);
    try {
      await productionExtrasApi.outsourcedReturn(op.id, { accepted_quantity: accepted, rejected_quantity: rejected });
      setNotice("Outsourced return recorded."); if (selected) await openOrder(selected.id);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record return."); }
    finally { setSaving(false); }
  }

  async function editWorkCenter(center: WorkCenter) {
    const name = window.prompt("Work center name", center.name);
    if (!name) return;
    const capacity = window.prompt("Capacity per day", center.capacity_per_day);
    if (capacity === null) return;
    setSaving(true); setError(null);
    try {
      await productionExtrasApi.updateWorkCenter(center.id, {
        name, capacity_per_day: capacity, capacity_unit: center.capacity_unit, status: center.status,
      });
      setNotice("Work center updated."); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update work center."); }
    finally { setSaving(false); }
  }

  async function removeWorkCenter(center: WorkCenter) {
    if (!window.confirm(`Delete work center ${center.name}?`)) return;
    setSaving(true); setError(null);
    try { await productionExtrasApi.deleteWorkCenter(center.id); setNotice("Work center deleted."); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not delete work center."); }
    finally { setSaving(false); }
  }

  async function createWorkCenter(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      await productionExtrasApi.createWorkCenter({ ...centerForm });
      setNotice("Work center created."); setCenterForm({ name: "", capacity_per_day: "", capacity_unit: "pcs" }); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create work center."); }
    finally { setSaving(false); }
  }

  function openEntryDrawer(order?: WorkOrder) {
    setError(null);
    setEntryForm({
      work_order_id: order?.id ?? selected?.id ?? "",
      work_order_stage_id: "",
      worker_id: "",
      machine_id: "",
      shift_id: shifts[0]?.id ?? "",
      unit: "pcs",
      production_date: todayISO(),
      input_quantity: "",
      good_quantity: "",
      reject_quantity: "0",
      rework_quantity: "0",
      hours_worked: "",
      notes: "",
    });
    setEntryStages(order?.stages ?? (selected?.id === order?.id ? selected?.stages : undefined) ?? []);
    setShowEntryDrawer(true);
  }

  async function chooseEntryWorkOrder(id: string) {
    setEntryForm((current) => ({ ...current, work_order_id: id, work_order_stage_id: "" }));
    setEntryStages([]);
    if (!id) return;
    try {
      const result = await productionApi.workOrder(id);
      setEntryStages(result.data.stages ?? []);
    } catch {
      setEntryStages([]);
    }
  }

  async function createEntry(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      await productionApi.createEntry({ ...entryForm });
      setNotice("Production entry posted.");
      setShowEntryDrawer(false);
      if (selected) await openOrder(selected.id);
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not post production entry."); }
    finally { setSaving(false); }
  }

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="segmented">
          <button className={tab === "orders" ? "active" : ""} onClick={() => setTab("orders")}>Work orders</button>
          <button className={tab === "routes" ? "active" : ""} onClick={() => setTab("routes")}>Routes</button>
          <button className={tab === "wip" ? "active" : ""} onClick={() => setTab("wip")}>WIP ageing</button>
          <button className={tab === "capacity" ? "active" : ""} onClick={() => setTab("capacity")}>Capacity</button>
          <button className={tab === "risk" ? "active" : ""} onClick={() => setTab("risk")}>At risk</button>
          <button className={tab === "gantt" ? "active" : ""} onClick={() => setTab("gantt")}>Gantt</button>
          <button className={tab === "samples" ? "active" : ""} onClick={() => setTab("samples")}>Samples</button>
        </div>
        {tab === "orders" && canCreate && (
          <div className="row-actions">
            <button className="btn btn-ghost" onClick={() => openEntryDrawer()}>Record production</button>
            <button className="btn btn-ghost" onClick={() => void copyPreviousDay()} disabled={saving}>Copy previous day</button>
            <button className="btn btn-ghost" onClick={() => void openQuickGrid()} disabled={saving}>Quick grid</button>
            <button className="btn btn-primary" onClick={() => setShowOrderForm((v) => !v)}>{showOrderForm ? "Close" : "New work order"}</button>
          </div>
        )}
        {tab === "routes" && canCreate && <button className="btn btn-primary" onClick={() => setShowRouteForm((v) => !v)}>{showRouteForm ? "Close" : "New route"}</button>}
      </section>

      {error && <PageError message={error} />}
      {notice && <div className="alert alert-success">{notice}</div>}

      {tab === "orders" && showOrderForm && canCreate && (
        <section className="card">
          <div className="card-head"><div><h3>New work order</h3><p className="muted">Stages are copied from the selected route; production entries update stage and work-order totals.</p></div></div>
          <form className="stack" onSubmit={createOrder}>
            <div className="form-grid">
              <label className="span-2">Description *<input value={orderForm.description} onChange={(e) => setOrderForm({ ...orderForm, description: e.target.value })} required /></label>
              <label>Target quantity *<input value={orderForm.target_quantity} onChange={(e) => setOrderForm({ ...orderForm, target_quantity: e.target.value })} required /></label>
              <label>Priority<select value={orderForm.priority} onChange={(e) => setOrderForm({ ...orderForm, priority: e.target.value })}><option value="low">Low</option><option value="normal">Normal</option><option value="high">High</option><option value="urgent">Urgent</option></select></label>
              <label>Route<select value={orderForm.route_id} onChange={(e) => setOrderForm({ ...orderForm, route_id: e.target.value })}><option value="">Default single stage</option>{routes.map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}</select></label>
              <label>Sales order<select value={orderForm.sales_order_id} onChange={(e) => setOrderForm({ ...orderForm, sales_order_id: e.target.value })}><option value="">Internal / stock production</option>{salesOrders.map((o) => <option key={o.id} value={o.id}>{o.order_number} · {o.customer_name}</option>)}</select></label>
              <label>Planned start<input type="date" value={orderForm.planned_start} onChange={(e) => setOrderForm({ ...orderForm, planned_start: e.target.value })} /></label>
              <label>Planned end<input type="date" value={orderForm.planned_end} min={orderForm.planned_start} onChange={(e) => setOrderForm({ ...orderForm, planned_end: e.target.value })} /></label>
              <label className="span-2">Notes<textarea rows={2} value={orderForm.notes} onChange={(e) => setOrderForm({ ...orderForm, notes: e.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Create work order</button></div>
          </form>
        </section>
      )}

      {tab === "routes" && showRouteForm && (
        <section className="card">
          <div className="card-head"><div><h3>New production route</h3><p className="muted">One stage per line, in execution order.</p></div></div>
          <form className="stack" onSubmit={createRoute}>
            <label>Route name *<input value={routeForm.name} onChange={(e) => setRouteForm({ ...routeForm, name: e.target.value })} required /></label>
            <label>Stages (one per line)<textarea rows={5} value={routeForm.stages} onChange={(e) => setRouteForm({ ...routeForm, stages: e.target.value })} /></label>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Save route</button></div>
          </form>
        </section>
      )}

      {selected && tab === "orders" && createPortal((
        <>
          <div className="drawer-overlay" onClick={() => setSelected(null)} />
          <aside className="side-sheet" role="dialog" aria-modal="true" aria-label={`Work order ${selected.work_order_number}`}>
            <div className="sheet-head">
              <div>
                <span className="eyebrow">Work order</span>
                <h3>{selected.work_order_number} · {selected.description}</h3>
                <p className="muted small">Target {Number(selected.target_quantity).toLocaleString("en-IN")} · completed {Number(selected.completed_quantity).toLocaleString("en-IN")} · rejected {Number(selected.rejected_quantity).toLocaleString("en-IN")}</p>
                <div className="drawer-badges"><span className={`badge ${statusTone(selected.status)}`}>{humanize(selected.status)}</span></div>
              </div>
              <div className="row-actions">
                {canEdit && selected.status === "draft" && <button className="btn btn-primary btn-sm" onClick={() => void orderAction(selected, "release")}>Release</button>}
                {canEdit && selected.status === "released" && <button className="btn btn-primary btn-sm" onClick={() => void orderAction(selected, "start")}>Start</button>}
                {canEdit && ["in_progress", "partially_completed"].includes(selected.status) && <button className="btn btn-primary btn-sm" onClick={() => void orderAction(selected, "complete")}>Complete</button>}
                <button className="icon-btn" onClick={() => setSelected(null)} aria-label="Close">×</button>
              </div>
            </div>
            <div className="sheet-body">
          <div className="table-wrap"><table><thead><tr><th>Stage</th><th className="num">Planned</th><th className="num">Input</th><th className="num">Good</th><th className="num">Rework</th><th className="num">Reject</th><th>Worker</th><th>Status</th></tr></thead>
            <tbody>{(selected.stages ?? []).map((s) => <tr key={s.id}><td><strong>{s.name}</strong><span className="muted small"> · {s.stage_code}</span></td><td className="num">{Number(s.planned_quantity).toLocaleString("en-IN")}</td><td className="num">{Number(s.input_quantity).toLocaleString("en-IN")}</td><td className="num">{Number(s.good_quantity).toLocaleString("en-IN")}</td><td className="num">{Number(s.rework_quantity).toLocaleString("en-IN")}</td><td className="num">{Number(s.reject_quantity).toLocaleString("en-IN")}</td><td>{canEdit ? <select value={s.assigned_worker_id ?? ""} onChange={(e) => void assignStageWorker(s.id, e.target.value)} disabled={saving}><option value="">Unassigned</option>{workers.map((w) => <option key={w.id} value={w.id}>{w.worker_code} · {w.name}</option>)}</select> : (s.assigned_worker_name ?? "—")}</td><td><span className={`badge ${statusTone(s.status)}`}>{humanize(s.status)}</span></td></tr>)}</tbody>
          </table></div>
          {canCreate && !["completed", "closed", "cancelled"].includes(selected.status) && (
            <div className="subsection">
              <div className="card-head">
                <div>
                  <h4>Production entries</h4>
                  <p className="muted">Record output, rejects and rework in the production window.</p>
                </div>
                <button className="btn btn-primary btn-sm" onClick={() => openEntryDrawer(selected)}>Record production</button>
              </div>
            </div>
          )}

          {canCreate && !["completed", "closed", "cancelled"].includes(selected.status) && (
            <div className="subsection">
              <h4>Hand off stage output</h4>
              <form className="inline-form" onSubmit={createHandoff}>
                <label>From stage<select value={handoffForm.from_stage_id} onChange={(e) => setHandoffForm({ ...handoffForm, from_stage_id: e.target.value })} required><option value="">Select</option>{(selected.stages ?? []).map((s) => <option key={s.id} value={s.id}>{s.sequence}. {s.name}</option>)}</select></label>
                <label>To stage<select value={handoffForm.to_stage_id} onChange={(e) => setHandoffForm({ ...handoffForm, to_stage_id: e.target.value })} required><option value="">Select</option>{(selected.stages ?? []).map((s) => <option key={s.id} value={s.id}>{s.sequence}. {s.name}</option>)}</select></label>
                <label>Quantity<input value={handoffForm.quantity} onChange={(e) => setHandoffForm({ ...handoffForm, quantity: e.target.value })} required /></label>
                <label className="grow">Notes<input value={handoffForm.notes} onChange={(e) => setHandoffForm({ ...handoffForm, notes: e.target.value })} /></label>
                <button className="btn btn-primary" type="submit" disabled={saving}>Hand off</button>
              </form>
              {handoffs.length > 0 && <ul className="compact-list">{handoffs.map((h) => <li key={h.id}><div><strong>{h.from_stage_name} → {h.to_stage_name}</strong><span className="muted small"> · {Number(h.quantity).toLocaleString("en-IN")} · {formatDate(h.handoff_at.slice(0, 10))}</span></div></li>)}</ul>}
            </div>
          )}

          <Attachments me={me} entityType="work_order" entityId={selected.id} />

          {canCreate && suppliers.length > 0 && !["completed", "closed", "cancelled"].includes(selected.status) && (
            <div className="subsection">
              <h4>Outsourced operations</h4>
              {outsourced.length > 0 && <ul className="compact-list">{outsourced.map((op) => <li key={op.id}><div><strong>{op.operation}</strong><span className="muted small"> · {op.supplier_name} · sent {Number(op.sent_quantity).toLocaleString("en-IN")} · returned {Number(op.returned_quantity).toLocaleString("en-IN")} · {humanize(op.status)}</span></div>{op.status !== "returned" && op.status !== "closed" && <button className="btn btn-ghost btn-sm" onClick={() => void returnOutsourced(op)}>Record return</button>}</li>)}</ul>}
              <form className="inline-form" onSubmit={createOutsourced}>
                <label>Supplier<select value={outForm.supplier_id} onChange={(e) => setOutForm({ ...outForm, supplier_id: e.target.value })} required><option value="">Select</option>{suppliers.map((sp) => <option key={sp.id} value={sp.id}>{sp.name}</option>)}</select></label>
                <label>Stage<select value={outForm.work_order_stage_id} onChange={(e) => setOutForm({ ...outForm, work_order_stage_id: e.target.value })}><option value="">Whole operation</option>{(selected.stages ?? []).map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}</select></label>
                <label>Operation<input value={outForm.operation} onChange={(e) => setOutForm({ ...outForm, operation: e.target.value })} required /></label>
                <label>Sent qty<input value={outForm.sent_quantity} onChange={(e) => setOutForm({ ...outForm, sent_quantity: e.target.value })} required /></label>
                <label>Sent date<input type="date" value={outForm.sent_date} onChange={(e) => setOutForm({ ...outForm, sent_date: e.target.value })} /></label>
                <label>Charges<input value={outForm.charges} onChange={(e) => setOutForm({ ...outForm, charges: e.target.value })} /></label>
                <button className="btn btn-ghost" type="submit" disabled={saving}>Send out</button>
              </form>
            </div>
          )}
            </div>
          </aside>
        </>
      ), document.body)}

      {tab === "risk" && <ProductionRisk />}
      {tab === "gantt" && <ProductionGantt canEdit={canEdit} />}
      {tab === "samples" && <ProductionSamples canEdit={canEdit} />}

      {tab === "wip" && (
        <section className="card">
          <div className="card-head"><div><h3>WIP ageing</h3><p className="muted">{wipMeta ? `${Number(wipMeta.total_wip).toLocaleString("en-IN")} WIP qty · ${formatMoney(wipMeta.total_wip_value ?? 0)} value · max ${wipMeta.max_age_days} day(s)` : "Work-in-progress by stage"}</p></div></div>
          {wipMeta?.buckets && <div className="kpi-grid">
            {[["0_2", "0–2 days"], ["3_7", "3–7 days"], ["8_14", "8–14 days"], ["15_plus", "15+ days"]].map(([key, label]) => (
              <div className="kpi" key={key}><span className="kpi-label">{label}</span><strong className="kpi-value">{wipMeta.buckets?.[key]?.count ?? 0}</strong><span className="kpi-hint">{Number(wipMeta.buckets?.[key]?.wip ?? 0).toLocaleString("en-IN")} qty · {formatMoney(wipMeta.buckets?.[key]?.value ?? 0)}</span></div>
            ))}
          </div>}
          {wip.length === 0 ? <div className="empty-state"><strong>No WIP</strong><p>Production stages currently in progress will appear here.</p></div> : (
            <div className="table-wrap"><table><thead><tr><th>Work order</th><th>Stage</th><th className="num">Input</th><th className="num">Good</th><th className="num">WIP</th><th className="num">Value</th><th className="num">Age (days)</th><th>Status</th></tr></thead>
              <tbody>{wip.map((row) => <tr key={row.stage_id}><td><strong>{row.work_order_number}</strong><span className="muted small"> · {row.description}</span></td><td>{row.sequence}. {row.stage_name}</td><td className="num">{Number(row.input_quantity).toLocaleString("en-IN")}</td><td className="num">{Number(row.good_quantity).toLocaleString("en-IN")}</td><td className="num"><strong>{Number(row.wip_quantity).toLocaleString("en-IN")}</strong></td><td className="num">{formatMoney(row.wip_value)}</td><td className="num">{row.age_days}</td><td><span className={`badge ${statusTone(row.status)}`}>{humanize(row.status)}</span></td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "capacity" && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Work centers</h3><p className="muted">Daily capacity used by the planning load calculation.</p></div></div>
            <form className="inline-form" onSubmit={createWorkCenter}>
              <label className="grow">Name<input value={centerForm.name} onChange={(e) => setCenterForm({ ...centerForm, name: e.target.value })} required /></label>
              <label>Capacity / day<input value={centerForm.capacity_per_day} onChange={(e) => setCenterForm({ ...centerForm, capacity_per_day: e.target.value })} /></label>
              <label>Unit<UnitSelect value={centerForm.capacity_unit} onChange={(value) => setCenterForm({ ...centerForm, capacity_unit: value })} /></label>
              <button className="btn btn-primary" type="submit" disabled={saving}>Add work center</button>
            </form>
            {workCenters.length > 0 && <ul className="compact-list">{workCenters.map((wc) => <li key={wc.id}><div><strong>{wc.name}</strong><span className="muted small"> · {wc.code} · {Number(wc.capacity_per_day).toLocaleString("en-IN")} {wc.capacity_unit}/day · {humanize(wc.status)}</span></div><div className="row-actions"><button className="link" onClick={() => void editWorkCenter(wc)}>Edit</button><button className="link" onClick={() => void removeWorkCenter(wc)}>Delete</button></div></li>)}</ul>}
          </section>
          <section className="card">
            <div className="card-head"><div><h3>Capacity load · next 7 days</h3><p className="muted">Planned work-order quantities assigned to each work center.</p></div></div>
            {capacity.length === 0 ? <p className="muted">Assign a work center to route stages to see capacity load.</p> : (
              <div className="table-wrap"><table><thead><tr><th>Work center</th><th className="num">Capacity</th><th className="num">Planned load</th><th className="num">Utilization</th></tr></thead>
                <tbody>{capacity.map((row) => <tr key={row.work_center_id}><td><strong>{row.name}</strong><span className="muted small"> · {row.code}</span></td><td className="num">{Number(row.capacity).toLocaleString("en-IN")} {row.capacity_unit}</td><td className="num">{Number(row.planned_load).toLocaleString("en-IN")}</td><td className="num">{Number(row.utilization_percent).toFixed(1)}%</td></tr>)}</tbody>
              </table></div>
            )}
          </section>
        </>
      )}

      {tab === "orders" && (
        <section className="card">
          <div className="card-head"><div><h3>Work orders</h3><p className="muted">{orders.length} work order{orders.length === 1 ? "" : "s"}</p></div></div>
          {loading ? <PageLoading label="Loading work orders…" /> : orders.length === 0 ? <div className="empty-state"><strong>No work orders yet</strong><p>Create a work order, release it and record daily output.</p></div> : (
            <div className="table-wrap"><table><thead><tr><th>WO</th><th>Description</th><th>Dates</th><th>Priority</th><th>Status</th><th className="num">Target</th><th className="num">Completed</th><th /></tr></thead>
              <tbody>{orders.map((o) => <tr key={o.id}><td className="mono">{o.work_order_number}</td><td><strong>{o.description}</strong></td><td>{formatDate(o.planned_start)} → {formatDate(o.planned_end)}</td><td>{humanize(o.priority)}</td><td><span className={`badge ${statusTone(o.status)}`}>{humanize(o.status)}</span></td><td className="num">{Number(o.target_quantity).toLocaleString("en-IN")}</td><td className="num">{Number(o.completed_quantity).toLocaleString("en-IN")}</td><td className="row-actions"><button className="link" onClick={() => void openOrder(o.id)}>View</button></td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "routes" && (
        <section className="card">
          <div className="card-head"><div><h3>Production routes</h3><p className="muted">{routes.length} route{routes.length === 1 ? "" : "s"}</p></div></div>
          {routes.length === 0 ? <div className="empty-state"><strong>No routes yet</strong><p>Create a route with cutting, stitching and finishing stages.</p></div> : (
            <ul className="compact-list">{routes.map((r) => <li key={r.id}><div><strong>{r.name}</strong><span className="muted small"> · {r.code} · {r.stages.length} stage(s)</span></div><span className="muted small">{r.stages.map((s) => s.name).join(" → ")}</span></li>)}</ul>
          )}
        </section>
      )}

      <section className="card">
        <div className="card-head"><div><h3>Daily output</h3><p className="muted">Good, reject and rework by production date</p></div></div>
        {daily.length === 0 ? <p className="muted">No production entries yet.</p> : (
          <div className="table-wrap"><table><thead><tr><th>Date</th><th className="num">Good</th><th className="num">Reject</th><th className="num">Rework</th><th className="num">Hours</th><th className="num">Entries</th></tr></thead>
            <tbody>{daily.map((d) => <tr key={d.date}><td>{formatDate(d.date)}</td><td className="num">{Number(d.good).toLocaleString("en-IN")}</td><td className="num">{Number(d.reject).toLocaleString("en-IN")}</td><td className="num">{Number(d.rework).toLocaleString("en-IN")}</td><td className="num">{Number(d.hours)}</td><td className="num">{d.entries}</td></tr>)}</tbody>
          </table></div>
        )}
      </section>

      {tab === "orders" && entries.length > 0 && (
        <section className="card">
          <div className="card-head"><div><h3>Recent production entries</h3><p className="muted">{entries.length} entries</p></div></div>
          <div className="table-wrap"><table><thead><tr><th>Entry</th><th>Date</th><th>Work order</th><th>Stage</th><th>Machine</th><th>Shift</th><th className="num">Good</th><th className="num">Reject</th><th className="num">Rework</th><th className="num">Hours</th></tr></thead>
            <tbody>{entries.slice(0, 30).map((e) => <tr key={e.id}><td className="mono">{e.entry_number}</td><td>{formatDate(e.production_date)}</td><td>{e.work_order_number}</td><td>{e.stage_name ?? "—"}</td><td>{e.machine_name ?? "—"}</td><td>{e.shift_name ?? "—"}</td><td className="num">{Number(e.good_quantity).toLocaleString("en-IN")} {e.unit}</td><td className="num">{Number(e.reject_quantity).toLocaleString("en-IN")}</td><td className="num">{Number(e.rework_quantity).toLocaleString("en-IN")}</td><td className="num">{Number(e.hours_worked)}</td></tr>)}</tbody>
          </table></div>
        </section>
      )}
      {showQuickGrid && createPortal((
        <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) setShowQuickGrid(false); }}>
          <div className="modal-card quick-grid-card" role="dialog" aria-modal="true" aria-label="Quick production grid" onClick={(event) => event.stopPropagation()}>
            <div className="card-head"><div><h3>Quick production grid</h3><p className="muted">Record a full shift in one transaction. Rows without a work order are skipped.</p></div><button className="icon-btn" onClick={() => setShowQuickGrid(false)} aria-label="Close">×</button></div>
            <div className="table-wrap"><table className="quick-grid">
              <thead><tr><th>Work order</th><th>Stage</th><th>Date</th><th className="num">Input</th><th className="num">Good</th><th className="num">Reject</th><th className="num">Rework</th><th className="num">Hours</th><th>Unit</th><th /></tr></thead>
              <tbody>{quickRows.map((row, index) => (
                <tr key={index}>
                  <td><select value={row.work_order_id} onChange={(event) => void quickWorkOrder(index, event.target.value)}><option value="">Select…</option>{orders.map((order) => <option key={order.id} value={order.id}>{order.work_order_number} · {order.description}</option>)}</select></td>
                  <td><select value={row.stage_id} onChange={(event) => updateQuickRow(index, { stage_id: event.target.value })}><option value="">No stage</option>{row.stages.map((stage) => <option key={stage.id} value={stage.id}>{stage.name}</option>)}</select></td>
                  <td><input type="date" value={row.production_date} onChange={(event) => updateQuickRow(index, { production_date: event.target.value })} /></td>
                  <td><input inputMode="decimal" value={row.input_quantity} onChange={(event) => updateQuickRow(index, { input_quantity: event.target.value })} /></td>
                  <td><input inputMode="decimal" value={row.good_quantity} onChange={(event) => updateQuickRow(index, { good_quantity: event.target.value })} /></td>
                  <td><input inputMode="decimal" value={row.reject_quantity} onChange={(event) => updateQuickRow(index, { reject_quantity: event.target.value })} /></td>
                  <td><input inputMode="decimal" value={row.rework_quantity} onChange={(event) => updateQuickRow(index, { rework_quantity: event.target.value })} /></td>
                  <td><input inputMode="decimal" value={row.hours_worked} onChange={(event) => updateQuickRow(index, { hours_worked: event.target.value })} /></td>
                  <td><select value={row.unit} onChange={(event) => updateQuickRow(index, { unit: event.target.value })}><option value="pcs">Pieces</option><option value="kg">Kilograms</option><option value="rolls">Rolls</option></select></td>
                  <td><button type="button" className="link small" onClick={() => setQuickRows((rows) => rows.filter((_, i) => i !== index))}>Remove</button></td>
                </tr>
              ))}</tbody>
            </table></div>
            <div className="form-actions">
              <button type="button" className="btn btn-ghost" onClick={() => setQuickRows((rows) => [...rows, emptyQuickRow()])}>Add row</button>
              <button type="button" className="btn btn-primary" onClick={() => void submitQuickGrid()} disabled={saving}>{saving ? "Saving…" : "Save rows"}</button>
            </div>
          </div>
        </div>
      ), document.body)}

      {showEntryDrawer && createPortal((
        <div className="modal-overlay" onClick={() => setShowEntryDrawer(false)}>
          <div className="modal-card" role="dialog" aria-modal="true" aria-label="Record production" onClick={(event) => event.stopPropagation()}>
            <div className="modal-head">
              <div>
                <span className="eyebrow">Production</span>
                <h3>Record production</h3>
                <div className="drawer-badges"><span className="badge badge-info">Machine &amp; shift aware</span></div>
              </div>
              <button className="icon-btn" onClick={() => setShowEntryDrawer(false)} aria-label="Close">×</button>
            </div>
            <form onSubmit={createEntry}>
              <div className="modal-body">
              <label>
                Work order *
                <select value={entryForm.work_order_id} onChange={(e) => void chooseEntryWorkOrder(e.target.value)} required>
                  <option value="">Select a work order</option>
                  {orders.map((order) => <option key={order.id} value={order.id}>{order.work_order_number} · {order.description}</option>)}
                </select>
              </label>
              <label>
                Stage
                <select value={entryForm.work_order_stage_id} onChange={(e) => setEntryForm({ ...entryForm, work_order_stage_id: e.target.value })}>
                  <option value="">Whole work order</option>
                  {(entryStages ?? []).map((stage) => <option key={stage.id} value={stage.id}>{stage.sequence}. {stage.name}</option>)}
                </select>
              </label>
              <div className="form-grid">
                <label>
                  Machine
                  <select value={entryForm.machine_id} onChange={(e) => setEntryForm({ ...entryForm, machine_id: e.target.value })}>
                    <option value="">Unassigned</option>
                    {machines.map((machine) => <option key={machine.id} value={machine.id}>{machine.machine_code} · {machine.name}</option>)}
                  </select>
                </label>
                <label>
                  Shift
                  <select value={entryForm.shift_id} onChange={(e) => setEntryForm({ ...entryForm, shift_id: e.target.value })}>
                    <option value="">Unassigned</option>
                    {shifts.map((shift) => <option key={shift.id} value={shift.id}>{shift.name} · {shift.start_time}–{shift.end_time}</option>)}
                  </select>
                </label>
                <label>
                  Worker
                  <select value={entryForm.worker_id} onChange={(e) => setEntryForm({ ...entryForm, worker_id: e.target.value })}>
                    <option value="">Unassigned</option>
                    {workers.map((worker) => <option key={worker.id} value={worker.id}>{worker.worker_code} · {worker.name}</option>)}
                  </select>
                </label>
                <label>
                  Unit
                  <UnitSelect value={entryForm.unit} onChange={(value) => setEntryForm({ ...entryForm, unit: value })} />
                </label>
                <label>
                  Date
                  <input type="date" value={entryForm.production_date} onChange={(e) => setEntryForm({ ...entryForm, production_date: e.target.value })} required />
                </label>
                <label>
                  Hours
                  <input inputMode="decimal" value={entryForm.hours_worked} onChange={(e) => setEntryForm({ ...entryForm, hours_worked: e.target.value })} />
                </label>
                <label>
                  Input quantity
                  <input inputMode="decimal" value={entryForm.input_quantity} onChange={(e) => setEntryForm({ ...entryForm, input_quantity: e.target.value })} />
                </label>
                <label>
                  Good output
                  <input inputMode="decimal" value={entryForm.good_quantity} onChange={(e) => setEntryForm({ ...entryForm, good_quantity: e.target.value })} />
                </label>
                <label>
                  Rejected
                  <input inputMode="decimal" value={entryForm.reject_quantity} onChange={(e) => setEntryForm({ ...entryForm, reject_quantity: e.target.value })} />
                </label>
                <label>
                  Rework
                  <input inputMode="decimal" value={entryForm.rework_quantity} onChange={(e) => setEntryForm({ ...entryForm, rework_quantity: e.target.value })} />
                </label>
              </div>
              <label>
                Notes
                <textarea rows={3} value={entryForm.notes} onChange={(e) => setEntryForm({ ...entryForm, notes: e.target.value })} />
              </label>
              </div>
              <div className="modal-foot">
                <button className="btn btn-ghost" type="button" onClick={() => setShowEntryDrawer(false)}>Cancel</button>
                <button className="btn btn-primary" type="submit" disabled={saving || !entryForm.work_order_id}>{saving ? "Posting…" : "Post production entry"}</button>
              </div>
            </form>
          </div>
        </div>
      ), document.body)}
    </div>
  );
}
