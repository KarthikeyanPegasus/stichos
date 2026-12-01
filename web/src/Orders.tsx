import { FormEvent, useEffect, useState } from "react";
import { api, ApiError, Customer, Delivery, Me, OrderTimelineEvent, SalesOrder, salesApi } from "./api";
import { addDaysISO, formatDate, formatMoney, humanize, statusTone, todayISO } from "./format";
import { Attachments } from "./Attachments";
import { UnitSelect } from "./UnitSelect";

type Props = {
  me: Me;
  onNavigate: (page: "overview" | "orders" | "calendar" | "customers" | "billing" | "settings") => void;
};

type LineDraft = {
  description: string;
  quantity: string;
  unit: string;
  unit_rate: string;
  tax_rate: string;
};

const newLine = (): LineDraft => ({ description: "", quantity: "1", unit: "pcs", unit_rate: "", tax_rate: "0" });

export function Orders({ me, onNavigate }: Props) {
  const [orders, setOrders] = useState<SalesOrder[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [showForm, setShowForm] = useState(false);
  const [statusFilter, setStatusFilter] = useState("");
  const [selected, setSelected] = useState<SalesOrder | null>(null);
  const [timeline, setTimeline] = useState<OrderTimelineEvent[]>([]);
  const [deliveries, setDeliveries] = useState<Delivery[]>([]);
  const [saving, setSaving] = useState(false);

  const [form, setForm] = useState({
    customer_id: "",
    received_date: todayISO(),
    promised_delivery_date: addDaysISO(7),
    priority: "normal",
    notes: "",
    gsm: "",
    loop_length: "",
    texture: "",
    mill_name: "",
    yarn_thickness_counts: "",
    yarn_bag_count: "",
    error_rate: "",
    roll_weight: "",
  });
  const [lines, setLines] = useState<LineDraft[]>([newLine()]);

  const [rescheduleDate, setRescheduleDate] = useState("");
  const [reason, setReason] = useState("");
  const [deliveryDate, setDeliveryDate] = useState(addDaysISO(1));
  const [carrier, setCarrier] = useState("");
  const [deliveryQty, setDeliveryQty] = useState<Record<string, string>>({});

  const canCreate = me.permissions.includes("orders.create");
  const canEdit = me.permissions.includes("orders.edit");
  const canDispatch = me.permissions.includes("dispatch.create");
  const canBilling = me.permissions.includes("billing.create");

  useEffect(() => {
    void load();
  }, []);

  async function load() {
    setLoading(true);
    setError(null);
    try {
      const [orderRes, customerRes] = await Promise.all([
        salesApi.orders("?limit=100"),
        api.customers("?limit=100"),
      ]);
      setOrders(orderRes.data);
      setCustomers(customerRes.data);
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
          description: line.description,
          quantity: line.quantity,
          unit: line.unit,
          unit_rate: line.unit_rate,
          tax_rate: line.tax_rate,
        })),
      });
      setNotice(`Order ${result.data.order_number} created.`);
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

  async function cancelOrder() {
    if (!selected || !window.confirm(`Cancel order ${selected.order_number}? This cannot be undone.`)) return;
    setSaving(true);
    setError(null);
    try {
      await salesApi.cancelOrder(selected.id, reason || "Cancelled by user");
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

  const visibleOrders = statusFilter ? orders.filter((order) => order.status === statusFilter) : orders;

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
        </div>
        {canCreate && (
          <button className="btn btn-primary" onClick={() => setShowForm((v) => !v)}>
            {showForm ? "Close" : "New order"}
          </button>
        )}
      </section>

      {error && <div className="alert alert-error" role="alert">{error}</div>}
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
                <label className="span-2">
                  Notes
                  <textarea rows={2} value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} />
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
                      Description
                      <input value={line.description} onChange={(e) => updateLine(index, "description", e.target.value)} required />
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
              </p>
            </div>
            <button className="btn btn-ghost btn-sm" onClick={() => setSelected(null)}>Close</button>
          </div>

          <div className="detail-grid compact">
            <dt>Total</dt><dd>{formatMoney(selected.grand_total)}</dd>
            <dt>Priority</dt><dd>{humanize(selected.priority)}</dd>
            <dt>GSM</dt><dd>{selected.gsm ?? "—"}</dd>
            <dt>Mill</dt><dd>{selected.mill_name ?? "—"}</dd>
            <dt>Yarn thickness</dt><dd>{selected.yarn_thickness_counts ?? "—"}</dd>
            <dt>Yarn bags</dt><dd>{selected.yarn_bag_count ?? "—"}</dd>
            <dt>Error rate</dt><dd>{selected.error_rate ? `${selected.error_rate}%` : "—"}</dd>
            <dt>Roll weight</dt><dd>{selected.roll_weight ? `${selected.roll_weight} kg` : "—"}</dd>
            <dt>Loop length</dt><dd>{selected.loop_length || "—"}</dd>
            <dt>Texture</dt><dd>{selected.texture || "—"}</dd>
            <dt>Notes</dt><dd>{selected.notes || "—"}</dd>
          </div>

          <div className="table-wrap">
            <table>
              <thead>
                <tr><th>Description</th><th className="num">Qty</th><th className="num">Delivered</th><th className="num">Rate</th><th className="num">Tax</th><th className="num">Total</th></tr>
              </thead>
              <tbody>
                {(selected.lines ?? []).map((line) => (
                  <tr key={line.id}>
                    <td>{line.description}</td>
                    <td className="num">{Number(line.quantity).toLocaleString("en-IN")} {line.unit}</td>
                    <td className="num">{Number(line.delivered_quantity).toLocaleString("en-IN")}</td>
                    <td className="num">{formatMoney(line.unit_rate)}</td>
                    <td className="num">{Number(line.tax_rate)}%</td>
                    <td className="num">{formatMoney(line.line_total)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          {canEdit && !["delivered", "cancelled", "closed"].includes(selected.status) && (
            <div className="action-panel">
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
                  <input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Customer request" />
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
          <p className="muted">Loading orders…</p>
        ) : visibleOrders.length === 0 ? (
          <div className="empty-state">
            <strong>No orders yet</strong>
            <p>Create an order with a received date and promised delivery date; it will appear on the calendar.</p>
            {canCreate && <button className="btn btn-primary" onClick={() => setShowForm(true)}>New order</button>}
          </div>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Order</th>
                  <th>Customer</th>
                  <th>Received</th>
                  <th>Promised</th>
                  <th>Priority</th>
                  <th>Status</th>
                  <th className="num">Amount</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {visibleOrders.map((order) => (
                  <tr key={order.id} className={order.promised_delivery_date < todayISO() && !["delivered", "cancelled", "closed"].includes(order.status) ? "row-overdue" : ""}>
                    <td className="mono">{order.order_number}</td>
                    <td><strong>{order.customer_name}</strong></td>
                    <td>{formatDate(order.received_date)}</td>
                    <td>{formatDate(order.promised_delivery_date)}</td>
                    <td>{humanize(order.priority)}</td>
                    <td><span className={`badge ${statusTone(order.status)}`}>{humanize(order.status)}</span></td>
                    <td className="num">{formatMoney(order.grand_total)}</td>
                    <td className="row-actions"><button className="link" onClick={() => void openOrder(order.id)}>View</button></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );

  function updateLine(index: number, key: keyof LineDraft, value: string) {
    setLines(lines.map((line, i) => (i === index ? { ...line, [key]: value } : line)));
  }
}
