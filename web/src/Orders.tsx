import { FormEvent, useEffect, useState } from "react";
import { PageLoading, PageError, PageEmpty } from "./PageState";
import { adminApi, api, ApiError, BuyerChangeRequest, Customer, Delivery, Me, OrderMessage, OrderTimelineEvent, Product, ProductVariant, SalesOrder, SavedView, TenantMember, opsApi, orderApprovalApi, salesApi } from "./api";
import { addDaysISO, formatDate, formatMoney, humanize, statusTone, todayISO } from "./format";
import { Attachments } from "./Attachments";
import { UnitSelect } from "./UnitSelect";
import { ComplianceDocs } from "./ComplianceDocs";
import { DeliveryRoutes } from "./DeliveryRoutes";

type Props = {
  me: Me;
  onNavigate: (page: "overview" | "orders" | "calendar" | "customers" | "billing" | "settings") => void;
  newOrderSignal?: number;
  focusOrderID?: string;
  onFocusHandled?: () => void;
};

const ORDER_COLUMN_DEFS = [
  { key: "order", label: "Order" },
  { key: "customer", label: "Customer" },
  { key: "received", label: "Received" },
  { key: "promised", label: "Promised" },
  { key: "priority", label: "Priority" },
  { key: "status", label: "Status" },
  { key: "amount", label: "Amount" },
];

type LineDraft = {
  product_id: string;
  variant_id: string;
  size: string;
  color: string;
  description: string;
  quantity: string;
  unit: string;
  unit_rate: string;
  tax_rate: string;
  discount_percent: string;
};

const newLine = (): LineDraft => ({
  product_id: "", variant_id: "", size: "", color: "",
  description: "", quantity: "1", unit: "pcs", unit_rate: "", tax_rate: "0", discount_percent: "0",
});

export function Orders({ me, onNavigate, newOrderSignal = 0, focusOrderID, onFocusHandled }: Props) {
  const [orders, setOrders] = useState<SalesOrder[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [products, setProducts] = useState<Product[]>([]);
  const [variantsByProduct, setVariantsByProduct] = useState<Record<string, ProductVariant[]>>({});
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [showForm, setShowForm] = useState(false);
  const [statusFilter, setStatusFilter] = useState("");
  const [viewMode, setViewMode] = useState<"list" | "board">("list");
  const [savedViews, setSavedViews] = useState<SavedView[]>([]);
  const [selectedViewID, setSelectedViewID] = useState("");
  const [selected, setSelected] = useState<SalesOrder | null>(null);
  const [members, setMembers] = useState<TenantMember[]>([]);
  const [messages, setMessages] = useState<OrderMessage[]>([]);
  const [changeRequests, setChangeRequests] = useState<BuyerChangeRequest[]>([]);
  const [columns, setColumns] = useState<string[]>(ORDER_COLUMN_DEFS.map((column) => column.key));
  const [showColumns, setShowColumns] = useState(false);
  const [selectedIDs, setSelectedIDs] = useState<string[]>([]);
  const [messageText, setMessageText] = useState("");
  const [timeline, setTimeline] = useState<OrderTimelineEvent[]>([]);
  const [deliveries, setDeliveries] = useState<Delivery[]>([]);
  const [saving, setSaving] = useState(false);

  const [form, setForm] = useState({
    customer_id: "",
    received_date: todayISO(),
    promised_delivery_date: addDaysISO(7),
    priority: "normal",
    notes: "",
    sales_rep_user_id: "",
    territory: "",
    customer_po_number: "",
    delivery_address: "",
    shipping_terms: "",
    gsm: "",
    loop_length: "",
    texture: "",
    mill_name: "",
    yarn_thickness_counts: "",
    yarn_bag_count: "",
    error_rate: "",
    roll_weight: "",
    order_discount_percent: "0",
    scheme_code: "",
    freight_amount: "0",
    rounding_mode: "none",
  });
  const [lines, setLines] = useState<LineDraft[]>([newLine()]);

  const [rescheduleDate, setRescheduleDate] = useState("");
  const [reason, setReason] = useState("");
  const [complianceDelivery, setComplianceDelivery] = useState<Delivery | null>(null);
  const [transportDelivery, setTransportDelivery] = useState<Delivery | null>(null);
  const [transportForm, setTransportForm] = useState({
    carrier: "", transporter_name: "", transporter_gstin: "", transporter_id: "",
    transporter_phone: "", vehicle_number: "", transport_mode: "road",
    transport_distance_km: "", eway_bill_number: "", eway_bill_date: "", eway_status: "not_required",
  });
  const [showRoutes, setShowRoutes] = useState(false);
  const [approvalNotes, setApprovalNotes] = useState("");
  const [deliveryDate, setDeliveryDate] = useState(addDaysISO(1));
  const [carrier, setCarrier] = useState("");
  const [deliveryQty, setDeliveryQty] = useState<Record<string, string>>({});

  const canCreate = me.permissions.includes("orders.create");

  useEffect(() => {
    if (newOrderSignal > 0 && me.permissions.includes("orders.create")) setShowForm(true);
  }, [newOrderSignal, me.permissions]);
  const canEdit = me.permissions.includes("orders.edit");
  const canDispatch = me.permissions.includes("dispatch.create");
  const canBilling = me.permissions.includes("billing.create");
  const canApprove = me.permissions.includes("orders.approve");

  useEffect(() => {
    void load();
  }, []);

  useEffect(() => {
    if (!focusOrderID) return;
    let active = true;
    void openOrder(focusOrderID).finally(() => {
      if (active) onFocusHandled?.();
    });
    return () => { active = false; };
  }, [focusOrderID]);

  async function load() {
    setLoading(true);
    setError(null);
    api.savedViews("orders").then((result) => setSavedViews(result.data)).catch(() => undefined);
    api.tablePreference("orders").then((result) => { if (result.data.columns && result.data.columns.length > 0) setColumns(result.data.columns); }).catch(() => undefined);
    adminApi.members().then((result) => setMembers(result.data)).catch(() => undefined);
    try {
      const [orderRes, customerRes, productRes] = await Promise.all([
        salesApi.orders("?limit=100"),
        api.customers("?limit=100"),
        opsApi.products("?limit=200").catch(() => null),
      ]);
      setOrders(orderRes.data);
      setCustomers(customerRes.data);
      setProducts((productRes?.data ?? []).filter((product) => product.status === "active"));
      if (!form.customer_id && customerRes.data.length > 0) {
        setForm((prev) => ({ ...prev, customer_id: customerRes.data[0].id }));
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load orders.");
    } finally {
      setLoading(false);
    }
  }

  async function createOrder(event: FormEvent) {
    event.preventDefault();
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const result = await salesApi.createOrder({
        ...form,
        lines: lines.map((line) => ({
          product_id: line.product_id,
          variant_id: line.variant_id,
          size: line.size,
          color: line.color,
          description: line.description,
          quantity: line.quantity,
          unit: line.unit,
          unit_rate: line.unit_rate,
          tax_rate: line.tax_rate,
          discount_percent: line.discount_percent,
        })),
      });
      const warnings = Array.isArray(result.meta?.warnings) ? result.meta?.warnings as string[] : [];
      setNotice(warnings.length > 0
        ? `Order ${result.data.order_number} created. ${warnings.join(" ")}`
        : `Order ${result.data.order_number} created.`);
      setShowForm(false);
      setLines([newLine()]);
      await load();
      await openOrder(result.data.id);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the order.");
    } finally {
      setSaving(false);
    }
  }

  async function openOrder(id: string) {
    setError(null);
    try {
      const [orderRes, deliveryRes, timelineRes] = await Promise.all([
        salesApi.order(id),
        salesApi.deliveries(id),
        salesApi.orderTimeline(id).catch(() => null),
      ]);
      setSelected(orderRes.data);
      setDeliveries(deliveryRes.data);
      setTimeline(timelineRes?.data ?? []);
      setRescheduleDate(orderRes.data.promised_delivery_date);
      const qty: Record<string, string> = {};
      for (const line of orderRes.data.lines ?? []) {
        const remaining = Number(line.quantity) - Number(line.delivered_quantity);
        qty[line.id] = remaining > 0 ? String(remaining) : "0";
      }
      setDeliveryQty(qty);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load the order.");
    }
  }

  async function refreshSelected() {
    if (selected) await openOrder(selected.id);
    await load();
  }

  async function reschedule(event: FormEvent) {
    event.preventDefault();
    if (!selected) return;
    setSaving(true);
    setError(null);
    try {
      await salesApi.rescheduleOrder(selected.id, rescheduleDate, reason);
      setNotice(`Delivery date for ${selected.order_number} updated.`);
      setReason("");
      await refreshSelected();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not reschedule the order.");
    } finally {
      setSaving(false);
    }
  }

  useEffect(() => {
    if (!selected) { setMessages([]); setChangeRequests([]); return; }
    salesApi.orderMessages(selected.id).then((result) => setMessages(result.data)).catch(() => undefined);
    salesApi.orderChangeRequests(selected.id).then((result) => setChangeRequests(result.data)).catch(() => undefined);
  }, [selected?.id]);

  async function decideChangeRequest(request: BuyerChangeRequest, status: "approved" | "rejected") {
    if (!selected) return;
    const response = window.prompt(status === "approved" ? "Approval note to the buyer" : "Reason for rejecting") ?? "";
    setError(null);
    try {
      setChangeRequests((await salesApi.decideChangeRequest(selected.id, request.id, status, response)).data);
      setSelected((await salesApi.order(selected.id)).data);
      setNotice(`Change request ${status}.`);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update the request.");
    }
  }

  async function trackDelivery(id: string) {
    const status = window.prompt("Tracking status: in_transit, out_for_delivery, delivered, exception or note", "in_transit");
    if (!status) return;
    const location = window.prompt("Location (optional)") ?? "";
    const note = window.prompt("Note (optional)") ?? "";
    setError(null);
    try {
      await salesApi.addDeliveryEvent(id, { status, location, note });
      if (selected) setDeliveries((await salesApi.deliveries(selected.id)).data);
      setNotice("Tracking event added.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the tracking event.");
    }
  }

  async function recordPOD(id: string) {
    const receivedBy = window.prompt("Name of the person who received the goods");
    if (!receivedBy) return;
    const notes = window.prompt("POD notes (optional)") ?? "";
    setError(null);
    try {
      await salesApi.recordPOD(id, { received_by_name: receivedBy, notes });
      if (selected) {
        setSelected((await salesApi.order(selected.id)).data);
        setDeliveries((await salesApi.deliveries(selected.id)).data);
      }
      setNotice("Proof of delivery recorded.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record the POD.");
    }
  }

  async function sendOrderMessage(event: FormEvent) {
    event.preventDefault();
    if (!selected || !messageText.trim()) return;
    setError(null);
    try {
      const result = await salesApi.sendOrderMessage(selected.id, messageText.trim());
      setMessages(result.data); setMessageText("");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not send the message.");
    }
  }

  async function sendOrderConfirmation() {
    if (!selected) return;
    setError(null); setNotice(null);
    try {
      const result = await salesApi.sendOrderConfirmation(selected.id);
      setNotice(`Order confirmation queued to ${result.data.to}. ${result.data.note}`);
      const fresh = await salesApi.order(selected.id);
      setSelected(fresh.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not send the confirmation.");
    }
  }

  async function cancelOrder() {
    if (!selected) return;
    const cancellationReason = reason.trim();
    if (cancellationReason.length < 3) {
      setError("Enter a cancellation reason of at least 3 characters before cancelling the order.");
      return;
    }
    if (!window.confirm(`Cancel order ${selected.order_number}? Open work orders, planned deliveries and reservations will be reconciled.`)) return;
    setSaving(true);
    setError(null);
    try {
      await salesApi.cancelOrder(selected.id, cancellationReason);
      setNotice(`Order ${selected.order_number} cancelled.`);
      await refreshSelected();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not cancel the order.");
    } finally {
      setSaving(false);
    }
  }

  async function planDelivery(event: FormEvent) {
    event.preventDefault();
    if (!selected) return;
    setSaving(true);
    setError(null);
    try {
      const payloadLines = Object.entries(deliveryQty)
        .filter(([, qty]) => Number(qty) > 0)
        .map(([order_line_id, quantity]) => ({ order_line_id, quantity }));
      if (payloadLines.length === 0) throw new Error("Enter a quantity for at least one line.");
      await salesApi.createDelivery({
        order_id: selected.id,
        delivery_date: deliveryDate,
        carrier,
        lines: payloadLines,
      });
      setNotice(`Delivery planned for ${selected.order_number}.`);
      setCarrier("");
      await refreshSelected();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : err instanceof Error ? err.message : "Could not plan the delivery.");
    } finally {
      setSaving(false);
    }
  }

  async function decideApproval(decision: "approve" | "reject") {
    if (!selected) return;
    setError(null);
    try {
      await orderApprovalApi.decide(selected.id, decision, approvalNotes);
      setNotice(decision === "approve" ? "Order approved and credit hold released." : "Order rejected and cancelled.");
      setApprovalNotes("");
      await openOrder(selected.id);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not record the approval decision.");
    }
  }

  async function advanceDelivery(id: string, action: "dispatch" | "deliver") {
    setSaving(true);
    setError(null);
    try {
      if (action === "dispatch") await salesApi.dispatchDelivery(id);
      else await salesApi.deliverDelivery(id);
      await refreshSelected();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update the delivery.");
    } finally {
      setSaving(false);
    }
  }

  function applySavedView(id: string) {
    setSelectedViewID(id);
    const view = savedViews.find((item) => item.id === id);
    if (!view) return;
    setStatusFilter(String(view.filters.status ?? ""));
    setViewMode(view.filters.view === "board" ? "board" : "list");
  }

  async function saveCurrentView() {
    const name = window.prompt("Name this view");
    if (!name || name.trim().length < 2) return;
    setError(null);
    try {
      await api.createSavedView({
        entity_type: "orders", name: name.trim(),
        filters: { status: statusFilter, view: viewMode },
        is_shared: window.confirm("Share this view with the whole workspace? Cancel keeps it private."),
      });
      setSavedViews((await api.savedViews("orders")).data);
      setNotice("View saved.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the view.");
    }
  }

  async function toggleColumn(key: string) {
    const next = columns.includes(key) ? columns.filter((column) => column !== key) : [...columns, key];
    if (next.length === 0) return;
    setColumns(next);
    try { await api.saveTablePreference("orders", next); } catch { /* keep local */ }
  }

  function toggleSelected(id: string) {
    setSelectedIDs((ids) => ids.includes(id) ? ids.filter((value) => value !== id) : [...ids, id]);
  }

  async function bulkCancel() {
    if (selectedIDs.length === 0) return;
    const reason = window.prompt(`Reason for cancelling ${selectedIDs.length} selected order(s)?`) ?? "";
    if (!reason.trim()) return;
    setSaving(true); setError(null); setNotice(null);
    let cancelled = 0; let failed = 0;
    for (const id of selectedIDs) {
      try { await salesApi.cancelOrder(id, reason.trim()); cancelled++; }
      catch { failed++; }
    }
    setSelectedIDs([]);
    await load();
    setNotice(`${cancelled} order(s) cancelled${failed ? `, ${failed} could not be cancelled` : ""}.`);
    setSaving(false);
  }

  async function deleteCurrentView() {
    if (!selectedViewID) return;
    if (!window.confirm("Delete this saved view?")) return;
    try {
      await api.deleteSavedView(selectedViewID);
      setSelectedViewID("");
      setSavedViews((await api.savedViews("orders")).data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not delete the view.");
    }
  }

  const visibleOrders = statusFilter ? orders.filter((order) => order.status === statusFilter) : orders;
  const boardColumns = [
    { key: "confirmed", label: "Confirmed" },
    { key: "in_production", label: "In production" },
    { key: "ready_to_dispatch", label: "Ready to dispatch" },
    { key: "partially_delivered", label: "Partially delivered" },
    { key: "delivered", label: "Delivered" },
  ];

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="toolbar-filters">
          <label className="inline-label">
            Status
            <select value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)}>
              <option value="">All orders</option>
              <option value="confirmed">Confirmed</option>
              <option value="in_production">In production</option>
              <option value="partially_delivered">Partially delivered</option>
              <option value="delivered">Delivered</option>
              <option value="cancelled">Cancelled</option>
            </select>
          </label>
          <button className="btn btn-ghost" onClick={() => onNavigate("calendar")}>Open calendar</button>
          <div className="segmented">
            <button className={viewMode === "list" ? "active" : ""} onClick={() => setViewMode("list")}>List</button>
            <button className={viewMode === "board" ? "active" : ""} onClick={() => setViewMode("board")}>Board</button>
          </div>
          <label className="inline-label">Saved view
            <select value={selectedViewID} onChange={(event) => applySavedView(event.target.value)}>
              <option value="">Current filters</option>
              {savedViews.map((view) => <option key={view.id} value={view.id}>{view.name}{view.is_shared ? " · shared" : ""}</option>)}
            </select>
          </label>
          <button className="btn btn-ghost btn-sm" onClick={() => void saveCurrentView()}>Save view</button>
          <button className="btn btn-ghost btn-sm" onClick={() => setShowColumns((value) => !value)}>Columns</button>
          {selectedViewID && <button className="btn btn-ghost btn-sm" onClick={() => void deleteCurrentView()}>Delete view</button>}
        </div>
        {canCreate && (
          <button className="btn btn-primary" onClick={() => setShowForm((v) => !v)}>
            {showForm ? "Close" : "New order"}
          </button>
        )}
      </section>

      {showColumns && (
        <section className="card">
          <div className="card-head"><div><h4>Visible columns</h4><p className="muted small">Saved per user for this table.</p></div></div>
          <div className="chip-row">{ORDER_COLUMN_DEFS.map((column) => (
            <button key={column.key} type="button" className={`chip${columns.includes(column.key) ? " active" : ""}`} onClick={() => void toggleColumn(column.key)}>{column.label}</button>
          ))}</div>
        </section>
      )}

      {selectedIDs.length > 0 && (
        <div className="bulk-bar">
          <span><strong>{selectedIDs.length}</strong> selected</span>
          <div className="row-actions">
            <button className="btn btn-danger-ghost btn-sm" onClick={() => void bulkCancel()} disabled={saving}>Cancel selected</button>
            <button className="btn btn-ghost btn-sm" onClick={() => setSelectedIDs([])}>Clear</button>
          </div>
        </div>
      )}

      {error && <PageError message={error} />}
      {notice && <div className="alert alert-success">{notice}</div>}

      {showForm && canCreate && (
        <section className="card">
          <div className="card-head">
            <div>
              <h3>New sales order</h3>
              <p className="muted">Capture the received date and promised delivery date so the order appears on the calendar.</p>
            </div>
          </div>
          {customers.length === 0 ? (
            <div className="empty-state">
              <strong>Add a customer first</strong>
              <button className="btn btn-primary" onClick={() => onNavigate("customers")}>Go to customers</button>
            </div>
          ) : (
            <form className="stack" onSubmit={createOrder}>
              <div className="form-grid">
                <label>
                  Customer *
                  <select value={form.customer_id} onChange={(e) => setForm({ ...form, customer_id: e.target.value })} required>
                    {customers.map((customer) => (
                      <option key={customer.id} value={customer.id}>{customer.name} ({customer.code})</option>
                    ))}
                  </select>
                </label>
                <label>
                  Sales representative
                  <select value={form.sales_rep_user_id} onChange={(e) => setForm({ ...form, sales_rep_user_id: e.target.value })}>
                    <option value="">Unassigned</option>
                    {members.map((member) => (
                      <option key={member.user_id} value={member.user_id}>{member.display_name}</option>
                    ))}
                  </select>
                </label>
                <label>
                  Territory
                  <input value={form.territory} onChange={(e) => setForm({ ...form, territory: e.target.value })} placeholder="Tiruppur / Coimbatore" />
                </label>
                <label>
                  Priority
                  <select value={form.priority} onChange={(e) => setForm({ ...form, priority: e.target.value })}>
                    <option value="low">Low</option>
                    <option value="normal">Normal</option>
                    <option value="high">High</option>
                    <option value="urgent">Urgent</option>
                  </select>
                </label>
                <label>
                  Order received *
                  <input type="date" value={form.received_date} onChange={(e) => setForm({ ...form, received_date: e.target.value })} required />
                </label>
                <label>
                  Promised delivery *
                  <input type="date" value={form.promised_delivery_date} min={form.received_date} onChange={(e) => setForm({ ...form, promised_delivery_date: e.target.value })} required />
                </label>
                <label>
                  GSM
                  <input inputMode="decimal" value={form.gsm} onChange={(e) => setForm({ ...form, gsm: e.target.value })} placeholder="e.g. 220" />
                </label>
                <label>
                  Mill name
                  <input value={form.mill_name} onChange={(e) => setForm({ ...form, mill_name: e.target.value })} placeholder="Spinning mill" />
                </label>
                <label>
                  Yarn thickness (counts)
                  <input value={form.yarn_thickness_counts} onChange={(e) => setForm({ ...form, yarn_thickness_counts: e.target.value })} placeholder="e.g. 30s" />
                </label>
                <label>
                  Yarn bags
                  <input inputMode="numeric" value={form.yarn_bag_count} onChange={(e) => setForm({ ...form, yarn_bag_count: e.target.value })} placeholder="0" />
                </label>
                <label>
                  Error rate (%)
                  <input inputMode="decimal" value={form.error_rate} onChange={(e) => setForm({ ...form, error_rate: e.target.value })} placeholder="0.00" />
                </label>
                <label>
                  Roll weight (kg)
                  <input inputMode="decimal" value={form.roll_weight} onChange={(e) => setForm({ ...form, roll_weight: e.target.value })} placeholder="0.000" />
                </label>
                <label>
                  Loop length
                  <input value={form.loop_length} onChange={(e) => setForm({ ...form, loop_length: e.target.value })} placeholder="Optional" />
                </label>
                <label>
                  Texture
                  <input value={form.texture} onChange={(e) => setForm({ ...form, texture: e.target.value })} placeholder="Optional" />
                </label>
                <label>
                  Customer PO
                  <input value={form.customer_po_number} onChange={(e) => setForm({ ...form, customer_po_number: e.target.value })} placeholder="Buyer's PO reference" />
                </label>
                <label>
                  Shipping terms
                  <input value={form.shipping_terms} onChange={(e) => setForm({ ...form, shipping_terms: e.target.value })} placeholder="e.g. Ex-works Tiruppur" />
                </label>
                <label className="span-2">
                  Delivery address
                  <textarea rows={2} value={form.delivery_address} onChange={(e) => setForm({ ...form, delivery_address: e.target.value })} placeholder="Where the goods should be delivered" />
                </label>
                <label className="span-2">
                  Notes
                  <textarea rows={2} value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} />
                </label>
                <label>
                  Order discount %
                  <input inputMode="decimal" value={form.order_discount_percent} onChange={(e) => setForm({ ...form, order_discount_percent: e.target.value })} placeholder="0" />
                </label>
                <label>
                  Scheme code
                  <input value={form.scheme_code} onChange={(e) => setForm({ ...form, scheme_code: e.target.value })} placeholder="e.g. EARLY10" />
                </label>
                <label>
                  Freight
                  <input inputMode="decimal" value={form.freight_amount} onChange={(e) => setForm({ ...form, freight_amount: e.target.value })} placeholder="0.00" />
                </label>
                <label>
                  Rounding
                  <select value={form.rounding_mode} onChange={(e) => setForm({ ...form, rounding_mode: e.target.value })}>
                    <option value="none">No rounding</option>
                    <option value="nearest">Nearest unit</option>
                    <option value="up">Round up</option>
                    <option value="down">Round down</option>
                  </select>
                </label>
              </div>

              <div className="line-editor">
                <div className="line-editor-head">
                  <strong>Order lines</strong>
                  <button className="btn btn-ghost btn-sm" type="button" onClick={() => setLines([...lines, newLine()])}>Add line</button>
                </div>
                {lines.map((line, index) => (
                  <div className="line-row" key={index}>
                    <label className="grow">
                      Style / product
                      <select value={line.product_id} onChange={(e) => setLineProduct(index, e.target.value)}>
                        <option value="">Custom / free text</option>
                        {products.map((product) => (
                          <option key={product.id} value={product.id}>{product.name} · {product.sku}</option>
                        ))}
                      </select>
                    </label>
                    {line.product_id && (
                      <label>
                        Variant
                        <select value={line.variant_id} onChange={(e) => setLineVariant(index, e.target.value)}>
                          <option value="">No specific variant</option>
                          {(variantsByProduct[line.product_id] ?? []).filter((variant) => variant.status === "active").map((variant) => (
                            <option key={variant.id} value={variant.id}>
                              {variant.variant_code}{variant.size ? ` · ${variant.size}` : ""}{variant.color ? ` · ${variant.color}` : ""}
                            </option>
                          ))}
                        </select>
                      </label>
                    )}
                    <label className="grow">
                      Description
                      <input
                        value={line.description}
                        onChange={(e) => updateLine(index, "description", e.target.value)}
                        placeholder={line.product_id ? "Auto from product / variant" : "Item or style description"}
                        required={!line.product_id}
                      />
                    </label>
                    <label>
                      Qty
                      <input inputMode="decimal" value={line.quantity} onChange={(e) => updateLine(index, "quantity", e.target.value)} required />
                    </label>
                    <label>
                      Unit
                      <UnitSelect value={line.unit} onChange={(value) => updateLine(index, "unit", value)} />
                    </label>
                    <label>
                      Rate
                      <input inputMode="decimal" value={line.unit_rate} onChange={(e) => updateLine(index, "unit_rate", e.target.value)} required />
                    </label>
                    <label>
                      Tax %
                      <input inputMode="decimal" value={line.tax_rate} onChange={(e) => updateLine(index, "tax_rate", e.target.value)} />
                    </label>
                    <label>
                      Disc %
                      <input inputMode="decimal" value={line.discount_percent} onChange={(e) => updateLine(index, "discount_percent", e.target.value)} />
                    </label>
                    <button
                      className="btn btn-ghost btn-sm"
                      type="button"
                      onClick={() => setLines(lines.length > 1 ? lines.filter((_, i) => i !== index) : [newLine()])}
                    >
                      Remove
                    </button>
                  </div>
                ))}
              </div>

              <div className="form-actions">
                <button className="btn btn-primary" type="submit" disabled={saving}>
                  {saving ? "Creating…" : "Create order"}
                </button>
                <button className="btn btn-ghost" type="button" onClick={() => setShowForm(false)}>Cancel</button>
              </div>
            </form>
          )}
        </section>
      )}

      {selected && (
        <section className="card order-detail">
          <div className="card-head">
            <div>
              <h3>{selected.order_number} · {selected.customer_name}</h3>
              <p className="muted">
                Received {formatDate(selected.received_date)} · Promised {formatDate(selected.promised_delivery_date)} ·
                <span className={`badge ${statusTone(selected.status)}`}>{humanize(selected.status)}</span>
                {selected.approval_status === "pending" && <span className="badge badge-warning">Approval pending</span>}
                {selected.credit_hold && <span className="badge badge-danger">Credit hold</span>}
              </p>
            </div>
            <button className="btn btn-ghost btn-sm" onClick={() => setSelected(null)}>Close</button>
          </div>

          <div className="detail-grid compact">
            <dt>Total</dt><dd>{formatMoney(selected.grand_total)}</dd>
            <dt>Discounts</dt><dd>{formatMoney(selected.discount_total)}{selected.scheme_code ? ` · ${selected.scheme_code}` : ""}</dd>
            <dt>Freight</dt><dd>{formatMoney(selected.freight_total)}</dd>
            <dt>Round-off</dt><dd>{formatMoney(selected.round_off)} ({humanize(selected.rounding_mode)})</dd>
            <dt>Sales rep</dt><dd>{selected.sales_rep_name ?? "—"}</dd>
            <dt>Territory</dt><dd>{selected.territory ?? "—"}</dd>
            <dt>Priority</dt><dd>{humanize(selected.priority)}</dd>
            <dt>GSM</dt><dd>{selected.gsm ?? "—"}</dd>
            <dt>Mill</dt><dd>{selected.mill_name ?? "—"}</dd>
            <dt>Yarn thickness</dt><dd>{selected.yarn_thickness_counts ?? "—"}</dd>
            <dt>Yarn bags</dt><dd>{selected.yarn_bag_count ?? "—"}</dd>
            <dt>Error rate</dt><dd>{selected.error_rate ? `${selected.error_rate}%` : "—"}</dd>
            <dt>Roll weight</dt><dd>{selected.roll_weight ? `${selected.roll_weight} kg` : "—"}</dd>
            <dt>Loop length</dt><dd>{selected.loop_length || "—"}</dd>
            <dt>Texture</dt><dd>{selected.texture || "—"}</dd>
            <dt>Customer PO</dt><dd>{selected.customer_po_number || "—"}</dd>
            <dt>Shipping terms</dt><dd>{selected.shipping_terms || "—"}</dd>
            <dt>Delivery address</dt><dd>{selected.delivery_address || "—"}</dd>
            <dt>Notes</dt><dd>{selected.notes || "—"}</dd>
          </div>

          <div className="form-actions">
            <a className="btn btn-ghost btn-sm" href={salesApi.orderConfirmationURL(selected.id)}>Order confirmation PDF</a>
            {canEdit && <button className="btn btn-primary btn-sm" onClick={() => void sendOrderConfirmation()}>Email confirmation</button>}
          </div>

          <div className="table-wrap">
            <table>
              <thead>
                <tr><th>Description</th><th className="num">Qty</th><th className="num">Delivered</th><th className="num">Rate</th><th className="num">Disc</th><th className="num">Tax</th><th className="num">Total</th></tr>
              </thead>
              <tbody>
                {(selected.lines ?? []).map((line) => (
                  <tr key={line.id}>
                    <td>
                      {line.description}
                      {line.variant_code && !line.description.includes(line.variant_code) && (
                        <span className="muted small"> · {[line.variant_code, line.size, line.color].filter(Boolean).join(" / ")}</span>
                      )}
                    </td>
                    <td className="num">{Number(line.quantity).toLocaleString("en-IN")} {line.unit}</td>
                    <td className="num">{Number(line.delivered_quantity).toLocaleString("en-IN")}</td>
                    <td className="num">{formatMoney(line.unit_rate)}</td>
                    <td className="num">{Number(line.discount_percent)}%</td>
                    <td className="num">{Number(line.tax_rate)}%</td>
                    <td className="num">{formatMoney(line.line_total)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          {selected.approval_status === "pending" && canApprove && (
            <div className="alert alert-warning">
              <div><strong>This order needs approval.</strong>{selected.credit_hold ? " The customer is over their credit limit." : " The order matches an approval rule."}</div>
              <div className="inline-form">
                <label className="grow">Decision notes<input value={approvalNotes} onChange={(event) => setApprovalNotes(event.target.value)} placeholder="Credit or approval note" /></label>
                <button className="btn btn-primary btn-sm" type="button" onClick={() => void decideApproval("approve")}>Approve</button>
                <button className="btn btn-ghost btn-sm" type="button" onClick={() => void decideApproval("reject")}>Reject</button>
              </div>
            </div>
          )}

          {canEdit && !["delivered", "cancelled", "closed"].includes(selected.status) && (
            <div className="action-panel">
              <div className="subsection">
                <h4>Buyer change requests</h4>
                {changeRequests.length === 0 ? <p className="muted small">No change requests.</p> : (
                  <ul className="compact-list">{changeRequests.map((request) => (
                    <li key={request.id}>
                      <div><strong>{request.request_type.replace(/_/g, " ")}</strong><span className="muted small"> · {request.status}</span><div className="muted small">{request.details}</div></div>
                      {request.status === "pending" && canEdit && (
                        <div className="row-actions">
                          <button className="link small" onClick={() => void decideChangeRequest(request, "approved")}>Approve</button>
                          <button className="link small" onClick={() => void decideChangeRequest(request, "rejected")}>Reject</button>
                        </div>
                      )}
                    </li>
                  ))}</ul>
                )}
              </div>

              <div className="subsection">
                <h4>Buyer messages</h4>
                {messages.length === 0 ? <p className="muted small">No messages on this order.</p> : (
                  <ul className="order-message-thread compact">{messages.map((item) => (
                    <li key={item.id} className={item.author_role}>
                      <header><strong>{item.author_name}</strong><span>{new Date(item.created_at).toLocaleString("en-IN")}</span></header>
                      <p>{item.body}</p>
                    </li>
                  ))}</ul>
                )}
                <form className="inline-form" onSubmit={sendOrderMessage}>
                  <label className="grow">Reply to the buyer<input value={messageText} onChange={(event) => setMessageText(event.target.value)} placeholder="Share an update…" /></label>
                  <button className="btn btn-ghost btn-sm" type="submit" disabled={!messageText.trim()}>Send</button>
                </form>
              </div>

              <div className="subsection">
                <h4>Timeline · revision {selected.revision}</h4>
                {timeline.length === 0 ? <p className="muted">No timeline events.</p> : (
                  <ul className="compact-list">{timeline.map((event, index) => <li key={index}><div><strong>{humanize(event.event_type)}</strong><span className="muted small"> · {event.summary}</span></div><span className="muted small">{event.actor ? `${event.actor} · ` : ""}{new Date(event.occurred_at).toLocaleString("en-IN")}</span></li>)}</ul>
                )}
              </div>

              <form className="inline-form" onSubmit={reschedule}>
                <label>
                  Move promised date
                  <input type="date" value={rescheduleDate} min={selected.received_date} onChange={(e) => setRescheduleDate(e.target.value)} required />
                </label>
                <label className="grow">
                  Reason
                  <input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Required to cancel · optional for reschedule" />
                </label>
                <button className="btn btn-primary" type="submit" disabled={saving}>Reschedule</button>
              </form>
              {selected.status !== "delivered" && (
                <button className="btn btn-danger-ghost" onClick={cancelOrder} disabled={saving}>Cancel order</button>
              )}
            </div>
          )}

          <div className="subsection">
            <div className="card-head">
              <div>
                <h4>Deliveries</h4>
                <p className="muted">Plan partial or complete deliveries against the ordered quantities.</p>
              </div>
              <button className="btn btn-ghost btn-sm" type="button" onClick={() => setShowRoutes(true)}>Route planning</button>
            </div>
            {deliveries.length === 0 ? (
              <p className="muted">No deliveries planned.</p>
            ) : (
              <ul className="compact-list">
                {deliveries.map((delivery) => (
                  <li key={delivery.id}>
                    <div>
                      <strong>{delivery.delivery_number}</strong>
                      <span className="muted small"> · {formatDate(delivery.delivery_date)} · {humanize(delivery.status)}</span>
                      {delivery.carrier && <span className="muted small"> · {delivery.carrier}</span>}
                    </div>
                    <div className="row-actions">
                      <a className="link small" href={`/api/v1/deliveries/${delivery.id}/challan`}>Challan</a>
                      <a className="link small" href={salesApi.packingListURL(delivery.id)}>Packing list</a>
                      <button className="link small" onClick={() => openTransport(delivery)}>Transport / E-way</button>
                      <button className="link small" onClick={() => setComplianceDelivery(delivery)}>Compliance</button>
                      <button className="link small" onClick={() => void trackDelivery(delivery.id)}>Track</button>
                      {(delivery.status === "planned" || delivery.status === "dispatched") && (
                        <button className="link small" onClick={async () => {
                          setError(null); setNotice(null);
                          try {
                            const result = await salesApi.bookCourierShipment(delivery.id);
                            setNotice(`Booked with ${result.data.booking.carrier}: ${result.data.booking.tracking_number}`);
                            setSelected((await salesApi.order(selected.id)).data);
                          } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not book the courier."); }
                        }}>Book courier</button>
                      )}
                      {delivery.tracking_number && (
                        <button className="link small" onClick={async () => {
                          setError(null);
                          try {
                            const result = await salesApi.trackCourierShipment(delivery.id);
                            setNotice(`Courier tracking: ${result.data.added} new scan${result.data.added === 1 ? "" : "s"}.`);
                            setSelected((await salesApi.order(selected.id)).data);
                          } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not pull courier tracking."); }
                        }}>Courier track</button>
                      )}
                      <button className="link small" onClick={() => void recordPOD(delivery.id)}>POD</button>
                      {delivery.status === "planned" && (
                        <button className="btn btn-ghost btn-sm" onClick={() => advanceDelivery(delivery.id, "dispatch")} disabled={saving}>Dispatch</button>
                      )}
                      {(delivery.status === "planned" || delivery.status === "dispatched") && (
                        <button className="btn btn-primary btn-sm" onClick={() => advanceDelivery(delivery.id, "deliver")} disabled={saving}>Mark delivered</button>
                      )}
                    </div>
                  </li>
                ))}
              </ul>
            )}

            {transportDelivery && (
              <form className="stack" onSubmit={saveTransport}>
                <div className="card-head"><div><h4>Transporter and e-way bill · {transportDelivery.delivery_number}</h4><p className="muted">These details appear on the challan, packing list and buyer portal.</p></div><button className="btn btn-ghost btn-sm" type="button" onClick={() => setTransportDelivery(null)}>Close</button></div>
                <div className="form-grid">
                  <label>Carrier<input value={transportForm.carrier} onChange={(e) => setTransportForm({ ...transportForm, carrier: e.target.value })} placeholder="BlueDart, own vehicle" /></label>
                  <label>Transporter name<input value={transportForm.transporter_name} onChange={(e) => setTransportForm({ ...transportForm, transporter_name: e.target.value })} /></label>
                  <label>Transporter GSTIN<input value={transportForm.transporter_gstin} onChange={(e) => setTransportForm({ ...transportForm, transporter_gstin: e.target.value.toUpperCase() })} placeholder="33AABCS1429B1ZX" /></label>
                  <label>Transporter ID<input value={transportForm.transporter_id} onChange={(e) => setTransportForm({ ...transportForm, transporter_id: e.target.value })} /></label>
                  <label>Transporter phone<input value={transportForm.transporter_phone} onChange={(e) => setTransportForm({ ...transportForm, transporter_phone: e.target.value })} /></label>
                  <label>Vehicle number<input value={transportForm.vehicle_number} onChange={(e) => setTransportForm({ ...transportForm, vehicle_number: e.target.value.toUpperCase() })} placeholder="TN38AB1234" /></label>
                  <label>Mode<select value={transportForm.transport_mode} onChange={(e) => setTransportForm({ ...transportForm, transport_mode: e.target.value })}><option value="road">Road</option><option value="rail">Rail</option><option value="air">Air</option><option value="ship">Ship</option><option value="pipeline">Pipeline</option><option value="other">Other</option></select></label>
                  <label>Distance (km)<input inputMode="numeric" value={transportForm.transport_distance_km} onChange={(e) => setTransportForm({ ...transportForm, transport_distance_km: e.target.value })} /></label>
                  <label>E-way bill number<input value={transportForm.eway_bill_number} onChange={(e) => setTransportForm({ ...transportForm, eway_bill_number: e.target.value })} placeholder="EWB-..." /></label>
                  <label>E-way bill date<input type="date" value={transportForm.eway_bill_date} onChange={(e) => setTransportForm({ ...transportForm, eway_bill_date: e.target.value })} /></label>
                  <label>E-way status<select value={transportForm.eway_status} onChange={(e) => setTransportForm({ ...transportForm, eway_status: e.target.value })}><option value="not_required">Not required</option><option value="pending">Pending</option><option value="generated">Generated</option><option value="cancelled">Cancelled</option></select></label>
                </div>
                <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Save transport details</button></div>
              </form>
            )}

            {canDispatch && selected.status !== "delivered" && selected.status !== "cancelled" && (
              <form className="stack delivery-form" onSubmit={planDelivery}>
                <div className="form-grid">
                  <label>
                    Delivery date
                    <input type="date" value={deliveryDate} onChange={(e) => setDeliveryDate(e.target.value)} required />
                  </label>
                  <label>
                    Carrier / transport
                    <input value={carrier} onChange={(e) => setCarrier(e.target.value)} placeholder="BlueDart, own vehicle…" />
                  </label>
                </div>
                {(selected.lines ?? []).map((line) => {
                  const remaining = Number(line.quantity) - Number(line.delivered_quantity);
                  return (
                    <label key={line.id} className="delivery-line">
                      {line.description} <span className="muted small">(remaining {remaining.toLocaleString("en-IN")} {line.unit})</span>
                      <input
                        inputMode="decimal"
                        value={deliveryQty[line.id] ?? ""}
                        onChange={(e) => setDeliveryQty({ ...deliveryQty, [line.id]: e.target.value })}
                      />
                    </label>
                  );
                })}
                <div className="form-actions">
                  <button className="btn btn-primary" type="submit" disabled={saving}>Plan delivery</button>
                </div>
              </form>
            )}
          </div>

          <Attachments me={me} entityType="sales_order" entityId={selected.id} />

          {canBilling && (
            <div className="form-actions">
              <button className="btn btn-ghost" onClick={() => onNavigate("billing")}>Create invoice in Billing</button>
            </div>
          )}
        </section>
      )}

      <section className="card">
        <div className="card-head">
          <div>
            <h3>Sales orders</h3>
            <p className="muted">{visibleOrders.length} order{visibleOrders.length === 1 ? "" : "s"} shown</p>
          </div>
        </div>
        {loading ? (
          <PageLoading label="Loading orders…" />
        ) : visibleOrders.length === 0 ? (
          <PageEmpty title="No orders yet"
            description="Create an order with a received date and promised delivery date; it will appear on the calendar."
            action={canCreate ? <button className="btn btn-primary" onClick={() => setShowForm(true)}>New order</button> : undefined} />
        ) : viewMode === "board" ? (
          <div className="order-board">
            {boardColumns.map((column) => {
              const columnOrders = visibleOrders.filter((order) => order.status === column.key);
              return (
                <div className="order-board-column" key={column.key}>
                  <header><strong>{column.label}</strong><span className="badge badge-info">{columnOrders.length}</span></header>
                  <div className="order-board-cards">
                    {columnOrders.map((order) => (
                      <button key={order.id} className="order-board-card" onClick={() => void openOrder(order.id)}>
                        <div className="order-board-card-head"><strong>{order.order_number}</strong><span className="muted small">{humanize(order.priority)}</span></div>
                        <span>{order.customer_name}</span>
                        <div className="order-board-meta">
                          <span>{formatMoney(order.grand_total)}</span>
                          <span className={order.promised_delivery_date < todayISO() ? "text-danger" : ""}>{formatDate(order.promised_delivery_date)}</span>
                        </div>
                      </button>
                    ))}
                    {columnOrders.length === 0 && <p className="muted small">No orders.</p>}
                  </div>
                </div>
              );
            })}
          </div>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th><input type="checkbox" aria-label="Select all" checked={visibleOrders.length > 0 && selectedIDs.length === visibleOrders.length} onChange={(event) => setSelectedIDs(event.target.checked ? visibleOrders.map((order) => order.id) : [])} /></th>
                  {columns.includes("order") && <th>Order</th>}
                  {columns.includes("customer") && <th>Customer</th>}
                  {columns.includes("received") && <th>Received</th>}
                  {columns.includes("promised") && <th>Promised</th>}
                  {columns.includes("priority") && <th>Priority</th>}
                  {columns.includes("status") && <th>Status</th>}
                  {columns.includes("amount") && <th className="num">Amount</th>}
                  <th />
                </tr>
              </thead>
              <tbody>
                {visibleOrders.map((order) => (
                  <tr key={order.id} className={order.promised_delivery_date < todayISO() && !["delivered", "cancelled", "closed"].includes(order.status) ? "row-overdue" : ""}>
                    <td><input type="checkbox" aria-label={`Select ${order.order_number}`} checked={selectedIDs.includes(order.id)} onChange={() => toggleSelected(order.id)} /></td>
                    {columns.includes("order") && <td className="mono">{order.order_number}</td>}
                    {columns.includes("customer") && <td><strong>{order.customer_name}</strong></td>}
                    {columns.includes("received") && <td>{formatDate(order.received_date)}</td>}
                    {columns.includes("promised") && <td>{formatDate(order.promised_delivery_date)}</td>}
                    {columns.includes("priority") && <td>{humanize(order.priority)}</td>}
                    {columns.includes("status") && <td><span className={`badge ${statusTone(order.status)}`}>{humanize(order.status)}</span></td>}
                    {columns.includes("amount") && <td className="num">{formatMoney(order.grand_total)}</td>}
                    <td className="row-actions"><button className="link" onClick={() => void openOrder(order.id)}>View</button></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {showRoutes && (
        <DeliveryRoutes me={me} deliveries={deliveries} onClose={() => setShowRoutes(false)}
          onChanged={() => { if (selected) void salesApi.order(selected.id).then((result) => setSelected(result.data)).catch(() => undefined); }} />
      )}

      {complianceDelivery && (
        <ComplianceDocs me={me} deliveryID={complianceDelivery.id}
          deliveryNumber={complianceDelivery.delivery_number} onClose={() => setComplianceDelivery(null)} />
      )}
    </div>
  );

  function openTransport(delivery: Delivery) {
    setTransportDelivery(delivery);
    setTransportForm({
      carrier: delivery.carrier ?? "", transporter_name: delivery.transporter_name ?? "",
      transporter_gstin: delivery.transporter_gstin ?? "", transporter_id: delivery.transporter_id ?? "",
      transporter_phone: delivery.transporter_phone ?? "", vehicle_number: delivery.vehicle_number ?? "",
      transport_mode: delivery.transport_mode || "road",
      transport_distance_km: delivery.transport_distance_km != null ? String(delivery.transport_distance_km) : "",
      eway_bill_number: delivery.eway_bill_number ?? "", eway_bill_date: delivery.eway_bill_date ?? "",
      eway_status: delivery.eway_status || "not_required",
    });
  }

  async function saveTransport(event: FormEvent) {
    event.preventDefault();
    if (!transportDelivery || !selected) return;
    setSaving(true); setError(null); setNotice(null);
    try {
      await salesApi.updateDeliveryTransport(transportDelivery.id, transportForm);
      setNotice("Transporter and e-way bill details saved.");
      setTransportDelivery(null);
      setDeliveries((await salesApi.deliveries(selected.id)).data);
      setSelected((await salesApi.order(selected.id)).data);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save transport details."); }
    finally { setSaving(false); }
  }

  function updateLine(index: number, key: keyof LineDraft, value: string) {
    setLines(lines.map((line, i) => (i === index ? { ...line, [key]: value } : line)));
  }

  function autoDescription(line: LineDraft): string {
    const product = products.find((item) => item.id === line.product_id);
    if (!product) return line.description;
    const variant = (variantsByProduct[line.product_id] ?? []).find((item) => item.id === line.variant_id);
    const attrs = variant
      ? [variant.variant_code, variant.size ? `Size ${variant.size}` : "", variant.color ? `Colour ${variant.color}` : ""].filter(Boolean)
      : [line.size ? `Size ${line.size}` : "", line.color ? `Colour ${line.color}` : ""].filter(Boolean);
    return attrs.length > 0 ? `${product.name} (${attrs.join(", ")})` : product.name;
  }

  function setLineProduct(index: number, productID: string) {
    const product = products.find((item) => item.id === productID);
    setLines((current) => current.map((line, i) => {
      if (i !== index) return line;
      const next: LineDraft = {
        ...line, product_id: productID, variant_id: "", size: "", color: "", description: "",
        unit_rate: line.unit_rate || (product?.default_sale_rate ?? ""),
        tax_rate: line.tax_rate !== "0" ? line.tax_rate : (product?.default_tax_rate ?? "0"),
      };
      next.description = product ? autoDescription(next) : "";
      return next;
    }));
    if (productID && !variantsByProduct[productID]) {
      opsApi.productVariants(productID)
        .then((result) => setVariantsByProduct((current) => ({ ...current, [productID]: result.data })))
        .catch(() => setVariantsByProduct((current) => ({ ...current, [productID]: [] })));
    }
  }

  function setLineVariant(index: number, variantID: string) {
    setLines((current) => current.map((line, i) => {
      if (i !== index) return line;
      const variant = (variantsByProduct[line.product_id] ?? []).find((item) => item.id === variantID);
      const next: LineDraft = {
        ...line, variant_id: variantID,
        size: variant?.size ?? "", color: variant?.color ?? "",
      };
      next.description = autoDescription(next);
      return next;
    }));
  }
}
