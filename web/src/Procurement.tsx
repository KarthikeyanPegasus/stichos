import { FormEvent, useEffect, useState } from "react";
import { ApiError, GoodsReceipt, Material, Me, PurchaseOrder, PurchaseRequisition, Supplier, SupplierBill, SupplierHistory, SupplierPayment, Warehouse, opsApi, procurementApi } from "./api";
import { addDaysISO, formatDate, formatMoney, humanize, statusTone, todayISO } from "./format";
import { ReorderSuggestions } from "./ReorderSuggestions";
import { PurchaseReturns } from "./PurchaseReturns";
import { PurchaseApprovals } from "./PurchaseApprovals";
import { LandedCosts } from "./LandedCosts";
import { RFQs } from "./RFQs";
import { SubcontractBills } from "./SubcontractBills";

type Props = { me: Me; focusSupplierID?: string; onFocusHandled?: () => void };
type Tab = "suppliers" | "orders" | "receipts" | "requisitions" | "bills" | "reorder" | "returns" | "approvals" | "rfqs" | "subcontract";

export function Procurement({ me, focusSupplierID, onFocusHandled }: Props) {
  const [tab, setTab] = useState<Tab>("suppliers");
  const [suppliers, setSuppliers] = useState<Supplier[]>([]);
  const [orders, setOrders] = useState<PurchaseOrder[]>([]);
  const [receipts, setReceipts] = useState<GoodsReceipt[]>([]);
  const [bills, setBills] = useState<SupplierBill[]>([]);
  const [payments, setPayments] = useState<SupplierPayment[]>([]);
  const [requisitions, setRequisitions] = useState<PurchaseRequisition[]>([]);
  const [supplierHistory, setSupplierHistory] = useState<SupplierHistory | null>(null);
  const [materials, setMaterials] = useState<Material[]>([]);
  const [warehouses, setWarehouses] = useState<Warehouse[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [selectedOrder, setSelectedOrder] = useState<PurchaseOrder | null>(null);

  const [showSupplier, setShowSupplier] = useState(false);
  const [showOrder, setShowOrder] = useState(false);
  const [showReceipt, setShowReceipt] = useState(false);
  const [showBill, setShowBill] = useState(false);
  const [showPayment, setShowPayment] = useState(false);
  const [showRequisition, setShowRequisition] = useState(false);
  const [landedGRN, setLandedGRN] = useState<GoodsReceipt | null>(null);
  const [requisitionSupplier, setRequisitionSupplier] = useState("");
  const [requisitionForm, setRequisitionForm] = useState({ requested_by: "", department: "", required_date: addDaysISO(14), material_id: "", quantity: "1", estimated_unit_rate: "" });

  const [supplierForm, setSupplierForm] = useState({ name: "", gstin: "", phone: "", payment_terms_days: "30" });
  const [orderForm, setOrderForm] = useState({ supplier_id: "", order_date: todayISO(), expected_date: addDaysISO(7), material_id: "", description: "", quantity: "1", unit_rate: "", tax_rate: "18" });
  const [receiptForm, setReceiptForm] = useState({ purchase_order_id: "", received_date: todayISO(), supplier_invoice_ref: "", challan_ref: "", notes: "" });
  const [receiptLines, setReceiptLines] = useState<Record<string, { received: string; accepted: string; location: string; cost: string }>>({});
  const [billForm, setBillForm] = useState({ supplier_id: "", purchase_order_id: "", bill_number: "", bill_date: todayISO(), due_date: addDaysISO(30), description: "", quantity: "1", unit_rate: "", tax_rate: "18" });
  const [paymentForm, setPaymentForm] = useState({ supplier_id: "", payment_date: todayISO(), amount: "", method: "bank_transfer", reference: "", bill_id: "", bill_amount: "" });

  const canSuppliers = me.permissions.includes("suppliers.view");
  const canProcurement = me.permissions.includes("procurement.view");
  const canCreatePO = me.permissions.includes("procurement.create");
  const canApprovePO = me.permissions.includes("procurement.approve");
  const canPostGRN = me.permissions.includes("procurement.post");

  useEffect(() => { void load(); }, []);

  useEffect(() => {
    if (!focusSupplierID) return;
    setTab("suppliers");
    let active = true;
    void loadSupplierHistory(focusSupplierID).finally(() => {
      if (active) onFocusHandled?.();
    });
    return () => { active = false; };
  }, [focusSupplierID]);

  async function load() {
    setLoading(true); setError(null);
    try {
      const [supplierRes, orderRes, receiptRes, materialRes, warehouseRes, billRes, paymentRes, requisitionRes] = await Promise.all([
        canSuppliers ? opsApi.suppliers() : Promise.resolve(null),
        canProcurement ? opsApi.purchaseOrders() : Promise.resolve(null),
        canProcurement ? opsApi.goodsReceipts() : Promise.resolve(null),
        opsApi.materials().catch(() => null),
        opsApi.warehouses().catch(() => null),
        canProcurement ? procurementApi.bills() : Promise.resolve(null),
        canProcurement ? procurementApi.payments() : Promise.resolve(null),
        canProcurement ? procurementApi.requisitions() : Promise.resolve(null),
      ]);
      setSuppliers(supplierRes?.data ?? []);
      setOrders(orderRes?.data ?? []);
      setReceipts(receiptRes?.data ?? []);
      setMaterials(materialRes?.data ?? []);
      setWarehouses(warehouseRes?.data ?? []);
      setBills(billRes?.data ?? []);
      setPayments(paymentRes?.data ?? []);
      setRequisitions(requisitionRes?.data ?? []);
      if (!requisitionSupplier && supplierRes?.data?.length) setRequisitionSupplier(supplierRes.data[0].id);
      if (!requisitionForm.material_id && materialRes?.data?.length) setRequisitionForm((prev) => ({ ...prev, material_id: materialRes.data[0].id }));
      if (!orderForm.supplier_id && supplierRes?.data?.length) setOrderForm((p) => ({ ...p, supplier_id: supplierRes.data[0].id }));
      if (!orderForm.material_id && materialRes?.data?.length) setOrderForm((p) => ({ ...p, material_id: materialRes.data[0].id }));
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load procurement data.");
    } finally { setLoading(false); }
  }

  async function openSupplierHistory(supplier: Supplier) {
    await loadSupplierHistory(supplier.id);
  }

  async function loadSupplierHistory(supplierID: string) {
    setError(null);
    try { setSupplierHistory((await opsApi.supplierHistory(supplierID)).data); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not load supplier history."); }
  }

  async function createSupplier(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      await opsApi.createSupplier({ ...supplierForm, payment_terms_days: Number(supplierForm.payment_terms_days) || 0 });
      setNotice("Supplier created."); setShowSupplier(false); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create supplier."); }
    finally { setSaving(false); }
  }

  async function createOrder(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      const result = await opsApi.createPurchaseOrder({
        supplier_id: orderForm.supplier_id,
        order_date: orderForm.order_date,
        expected_date: orderForm.expected_date,
        lines: [{ material_id: orderForm.material_id, description: orderForm.description || "Material purchase", quantity: orderForm.quantity, unit_rate: orderForm.unit_rate, tax_rate: orderForm.tax_rate }],
      });
      setNotice(`Purchase order ${result.data.po_number} created.`); setShowOrder(false); await load(); setSelectedOrder(result.data);
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create purchase order."); }
    finally { setSaving(false); }
  }

  async function orderAction(order: PurchaseOrder, action: "submit" | "approve" | "send" | "cancel") {
    setSaving(true); setError(null);
    try { await opsApi.purchaseOrderAction(order.id, action); setNotice(`Purchase order ${order.po_number} ${action}ed.`); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update purchase order."); }
    finally { setSaving(false); }
  }

  async function chooseOrder(orderID: string) {
    setReceiptForm({ ...receiptForm, purchase_order_id: orderID });
    setReceiptLines({});
    if (!orderID) return;
    try {
      const result = await opsApi.purchaseOrder(orderID);
      setSelectedOrder(result.data);
      const lines: typeof receiptLines = {};
      for (const line of result.data.lines ?? []) {
        const remaining = Math.max(0, Number(line.quantity) - Number(line.received_quantity));
        lines[line.id] = {
          received: String(remaining),
          accepted: String(remaining),
          location: warehouses[0]?.id ?? "",
          cost: line.unit_rate,
        };
      }
      setReceiptLines(lines);
    } catch (err) { setError(err instanceof ApiError ? err.message : "Could not load purchase order."); }
  }

  async function createReceipt(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      const lines = Object.entries(receiptLines)
        .filter(([, value]) => Number(value.received) > 0)
        .map(([purchase_order_line_id, value]) => ({
          purchase_order_line_id,
          received_quantity: value.received,
          accepted_quantity: value.accepted,
          rejected_quantity: String(Number(value.received) - Number(value.accepted)),
          location_id: value.location,
          unit_cost: value.cost,
        }));
      if (lines.length === 0) throw new Error("Enter a received quantity for at least one line.");
      const result = await opsApi.createGoodsReceipt({ ...receiptForm, lines });
      setNotice(`Goods receipt ${result.data.grn_number} created.`);
      setShowReceipt(false); setReceiptForm({ ...receiptForm, purchase_order_id: "" }); setReceiptLines({});
      await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : err instanceof Error ? err.message : "Could not create goods receipt."); }
    finally { setSaving(false); }
  }

  async function receiptAction(receipt: GoodsReceipt, action: "inspect" | "post" | "cancel") {
    setSaving(true); setError(null);
    try { await opsApi.goodsReceiptAction(receipt.id, action); setNotice(`Goods receipt ${receipt.grn_number} ${action}ed.`); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update goods receipt."); }
    finally { setSaving(false); }
  }

  async function createBill(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      const lines = billForm.purchase_order_id ? undefined : [{ description: billForm.description, quantity: billForm.quantity, unit_rate: billForm.unit_rate, tax_rate: billForm.tax_rate }];
      const result = await procurementApi.createBill({ supplier_id: billForm.supplier_id, purchase_order_id: billForm.purchase_order_id || undefined, bill_number: billForm.bill_number, bill_date: billForm.bill_date, due_date: billForm.due_date, lines });
      setNotice(`Supplier bill ${result.data.bill_number} created.`); setShowBill(false); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create supplier bill."); }
    finally { setSaving(false); }
  }

  async function approveBill(bill: SupplierBill) {
    setSaving(true); setError(null);
    try { await procurementApi.approveBill(bill.id); setNotice(`Bill ${bill.bill_number} approved.`); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not approve bill."); }
    finally { setSaving(false); }
  }

  async function createSupplierPayment(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      const allocations = paymentForm.bill_id && Number(paymentForm.bill_amount) > 0 ? [{ bill_id: paymentForm.bill_id, amount: paymentForm.bill_amount }] : [];
      await procurementApi.createPayment({ supplier_id: paymentForm.supplier_id, payment_date: paymentForm.payment_date, amount: paymentForm.amount, method: paymentForm.method, reference: paymentForm.reference, allocations });
      setNotice("Supplier payment posted."); setShowPayment(false); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not post supplier payment."); }
    finally { setSaving(false); }
  }

  const suppliableOrders = orders.filter((o) => ["approved", "sent", "partially_received"].includes(o.status));

  async function createRequisition(e: FormEvent) {
    e.preventDefault(); setSaving(true); setError(null);
    try {
      await procurementApi.createRequisition({
        requested_by: requisitionForm.requested_by, department: requisitionForm.department,
        required_date: requisitionForm.required_date,
        lines: [{ material_id: requisitionForm.material_id, quantity: requisitionForm.quantity,
          estimated_unit_rate: requisitionForm.estimated_unit_rate }],
      });
      setNotice("Purchase requisition created."); setShowRequisition(false); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create requisition."); }
    finally { setSaving(false); }
  }

  async function requisitionAction(req: PurchaseRequisition, action: "submit" | "approve" | "reject" | "cancel") {
    setSaving(true); setError(null);
    try { await procurementApi.requisitionAction(req.id, action); setNotice(`Requisition ${action}ed.`); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update requisition."); }
    finally { setSaving(false); }
  }

  async function convertRequisition(req: PurchaseRequisition) {
    if (!requisitionSupplier) { setError("Select a supplier before converting."); return; }
    setSaving(true); setError(null);
    try {
      const result = await procurementApi.convertRequisition(req.id, requisitionSupplier);
      setNotice(`Purchase order ${result.data.po_number} created from requisition.`); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not convert requisition."); }
    finally { setSaving(false); }
  }

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="segmented">
          <button className={tab === "suppliers" ? "active" : ""} onClick={() => setTab("suppliers")}>Suppliers</button>
          <button className={tab === "orders" ? "active" : ""} onClick={() => setTab("orders")}>Purchase orders</button>
          <button className={tab === "receipts" ? "active" : ""} onClick={() => setTab("receipts")}>Goods receipts</button>
          <button className={tab === "requisitions" ? "active" : ""} onClick={() => setTab("requisitions")}>Requisitions</button>
          <button className={tab === "bills" ? "active" : ""} onClick={() => setTab("bills")}>Bills & payments</button>
          <button className={tab === "reorder" ? "active" : ""} onClick={() => setTab("reorder")}>Reorder</button>
          <button className={tab === "returns" ? "active" : ""} onClick={() => setTab("returns")}>Returns & debit notes</button>
          <button className={tab === "approvals" ? "active" : ""} onClick={() => setTab("approvals")}>Approvals</button>
          <button className={tab === "rfqs" ? "active" : ""} onClick={() => setTab("rfqs")}>RFQs & quotes</button>
          <button className={tab === "subcontract" ? "active" : ""} onClick={() => setTab("subcontract")}>Subcontract</button>
        </div>
        {tab === "suppliers" && <button className="btn btn-primary" onClick={() => setShowSupplier((v) => !v)}>{showSupplier ? "Close" : "New supplier"}</button>}
        {tab === "orders" && canCreatePO && <button className="btn btn-primary" onClick={() => setShowOrder((v) => !v)}>{showOrder ? "Close" : "New purchase order"}</button>}
        {tab === "receipts" && canPostGRN && <button className="btn btn-primary" onClick={() => setShowReceipt((v) => !v)}>{showReceipt ? "Close" : "New goods receipt"}</button>}
        {tab === "requisitions" && canCreatePO && <button className="btn btn-primary" onClick={() => setShowRequisition((v) => !v)}>{showRequisition ? "Close" : "New requisition"}</button>}
        {tab === "bills" && canCreatePO && <button className="btn btn-primary" onClick={() => setShowBill((v) => !v)}>{showBill ? "Close" : "New supplier bill"}</button>}
        {tab === "bills" && canPostGRN && <button className="btn btn-ghost" onClick={() => setShowPayment((v) => !v)}>{showPayment ? "Close" : "Record supplier payment"}</button>}
      </section>

      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {notice && <div className="alert alert-success">{notice}</div>}

      {tab === "reorder" && <ReorderSuggestions me={me} suppliers={suppliers} onGenerated={() => void load()} />}
      {tab === "approvals" && <PurchaseApprovals me={me} orders={orders} onChanged={() => void load()} />}
      {tab === "rfqs" && <RFQs me={me} suppliers={suppliers} materials={materials} onChanged={() => void load()} />}
      {tab === "subcontract" && <SubcontractBills me={me} />}
      {tab === "returns" && <PurchaseReturns me={me} suppliers={suppliers} materials={materials}
        warehouses={warehouses} receipts={receipts} bills={bills} onChanged={() => void load()} />}

      {tab === "suppliers" && showSupplier && (
        <section className="card">
          <div className="card-head"><div><h3>New supplier</h3><p className="muted">Suppliers can be linked to purchase orders and goods receipts.</p></div></div>
          <form className="stack" onSubmit={createSupplier}>
            <div className="form-grid">
              <label>Name *<input value={supplierForm.name} onChange={(e) => setSupplierForm({ ...supplierForm, name: e.target.value })} required /></label>
              <label>GSTIN<input value={supplierForm.gstin} onChange={(e) => setSupplierForm({ ...supplierForm, gstin: e.target.value.toUpperCase() })} maxLength={15} /></label>
              <label>Phone<input value={supplierForm.phone} onChange={(e) => setSupplierForm({ ...supplierForm, phone: e.target.value })} /></label>
              <label>Payment terms (days)<input type="number" value={supplierForm.payment_terms_days} onChange={(e) => setSupplierForm({ ...supplierForm, payment_terms_days: e.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Save supplier</button></div>
          </form>
        </section>
      )}

      {tab === "suppliers" && (
        <section className="card">
          <div className="card-head"><div><h3>Supplier directory</h3><p className="muted">{suppliers.length} supplier{suppliers.length === 1 ? "" : "s"} · purchases, payables and lead times</p></div></div>
          {loading ? <p className="muted">Loading suppliers…</p> : suppliers.length === 0 ? (
            <div className="empty-state"><strong>No suppliers yet</strong><p>Add a supplier to create purchase orders and receive stock.</p><button className="btn btn-primary" onClick={() => setShowSupplier(true)}>New supplier</button></div>
          ) : (
            <div className="table-wrap"><table><thead><tr><th>Code</th><th>Supplier</th><th>Contact</th><th>GSTIN</th><th className="num">Terms</th><th>Status</th><th /></tr></thead>
              <tbody>{suppliers.map((s) => <tr key={s.id}><td className="mono">{s.code}</td><td><strong>{s.name}</strong></td><td>{s.phone ?? s.email ?? "—"}</td><td className="mono">{s.gstin ?? "—"}</td><td className="num">{s.payment_terms_days} days</td><td><span className={`badge ${statusTone(s.status)}`}>{s.status}</span></td><td className="row-actions"><button className="link" onClick={() => void openSupplierHistory(s)}>History</button></td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {supplierHistory && (
        <section className="card">
          <div className="card-head"><div><h3>Supplier history · {supplierHistory.supplier.name}</h3><p className="muted">Purchases, receipts, payables and recent rates.</p></div><button className="btn btn-ghost btn-sm" onClick={() => setSupplierHistory(null)}>Close</button></div>
          <div className="kpi-grid">
            <div className="kpi"><span className="kpi-label">Purchase orders</span><strong className="kpi-value">{supplierHistory.summary.purchase_orders}</strong><span className="kpi-hint">{formatMoney(supplierHistory.summary.purchase_value)} ordered</span></div>
            <div className="kpi"><span className="kpi-label">Received</span><strong className="kpi-value">{Number(supplierHistory.summary.received_quantity).toLocaleString("en-IN")}</strong><span className="kpi-hint">{supplierHistory.summary.goods_receipts} receipts</span></div>
            <div className="kpi"><span className="kpi-label">Billed</span><strong className="kpi-value">{formatMoney(supplierHistory.summary.billed)}</strong><span className="kpi-hint">{formatMoney(supplierHistory.summary.paid)} paid</span></div>
            <div className="kpi"><span className="kpi-label">Outstanding</span><strong className="kpi-value">{formatMoney(supplierHistory.summary.outstanding)}</strong><span className="kpi-hint">{supplierHistory.summary.average_lead_days ? `${supplierHistory.summary.average_lead_days} days lead time` : "No lead-time data"}</span></div>
          </div>
          <div className="form-grid">
            <div><h4>Recent purchase orders</h4>{supplierHistory.recent_orders.length === 0 ? <p className="muted">No orders.</p> : <ul className="compact-list">{supplierHistory.recent_orders.map((order) => <li key={order.id}><div><strong>{order.po_number}</strong><span className="muted small"> · {formatDate(order.order_date)} · {humanize(order.status)}</span></div><span>{formatMoney(order.grand_total)}</span></li>)}</ul>}</div>
            <div><h4>Price history</h4>{supplierHistory.price_history.length === 0 ? <p className="muted">No priced lines.</p> : <ul className="compact-list">{supplierHistory.price_history.slice(0, 10).map((price, index) => <li key={index}><div><strong>{price.material_code}</strong><span className="muted small"> · {price.material_name}</span></div><span>{formatMoney(price.unit_rate)} · {formatDate(price.order_date)}</span></li>)}</ul>}</div>
          </div>
        </section>
      )}

      {tab === "orders" && showOrder && (
        <section className="card">
          <div className="card-head"><div><h3>New purchase order</h3><p className="muted">Order materials, then receive them into a warehouse.</p></div></div>
          {suppliers.length === 0 ? <div className="empty-state"><strong>Add a supplier first</strong><button className="btn btn-primary" onClick={() => { setTab("suppliers"); setShowSupplier(true); }}>New supplier</button></div> : (
            <form className="stack" onSubmit={createOrder}>
              <div className="form-grid">
                <label>Supplier<select value={orderForm.supplier_id} onChange={(e) => setOrderForm({ ...orderForm, supplier_id: e.target.value })} required>{suppliers.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}</select></label>
                <label>Material<select value={orderForm.material_id} onChange={(e) => setOrderForm({ ...orderForm, material_id: e.target.value })} required>{materials.map((m) => <option key={m.id} value={m.id}>{m.code} · {m.name}</option>)}</select></label>
                <label>Order date<input type="date" value={orderForm.order_date} onChange={(e) => setOrderForm({ ...orderForm, order_date: e.target.value })} required /></label>
                <label>Expected date<input type="date" value={orderForm.expected_date} min={orderForm.order_date} onChange={(e) => setOrderForm({ ...orderForm, expected_date: e.target.value })} required /></label>
                <label className="span-2">Description<input value={orderForm.description} onChange={(e) => setOrderForm({ ...orderForm, description: e.target.value })} placeholder="40s cotton yarn" /></label>
                <label>Quantity<input value={orderForm.quantity} onChange={(e) => setOrderForm({ ...orderForm, quantity: e.target.value })} required /></label>
                <label>Unit rate<input inputMode="decimal" value={orderForm.unit_rate} onChange={(e) => setOrderForm({ ...orderForm, unit_rate: e.target.value })} required /></label>
                <label>Tax %<input inputMode="decimal" value={orderForm.tax_rate} onChange={(e) => setOrderForm({ ...orderForm, tax_rate: e.target.value })} /></label>
              </div>
              <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Create purchase order</button></div>
            </form>
          )}
        </section>
      )}

      {tab === "orders" && (
        <section className="card">
          <div className="card-head"><div><h3>Purchase orders</h3><p className="muted">{orders.length} order{orders.length === 1 ? "" : "s"}</p></div></div>
          {loading ? <p className="muted">Loading purchase orders…</p> : orders.length === 0 ? <div className="empty-state"><strong>No purchase orders yet</strong><p>Create a PO and approve/send it before receiving stock.</p></div> : (
            <div className="table-wrap"><table><thead><tr><th>PO</th><th>Supplier</th><th>Ordered</th><th>Expected</th><th>Status</th><th className="num">Total</th><th /></tr></thead>
              <tbody>{orders.map((o) => <tr key={o.id}><td className="mono">{o.po_number}</td><td><strong>{o.supplier_name}</strong></td><td>{formatDate(o.order_date)}</td><td>{formatDate(o.expected_date)}</td><td><span className={`badge ${statusTone(o.status)}`}>{humanize(o.status)}</span></td><td className="num">{formatMoney(o.grand_total)}</td><td className="row-actions">
                {o.status === "draft" && canCreatePO && <button className="btn btn-ghost btn-sm" onClick={() => void orderAction(o, "submit")}>Submit</button>}
                {(o.status === "pending_approval" || o.status === "draft") && canApprovePO && <button className="btn btn-primary btn-sm" onClick={() => void orderAction(o, "approve")}>Approve</button>}
                {o.status === "approved" && <button className="btn btn-primary btn-sm" onClick={() => void orderAction(o, "send")}>Send</button>}
                {["approved", "sent", "partially_received"].includes(o.status) && canPostGRN && <button className="btn btn-ghost btn-sm" onClick={() => { setTab("receipts"); setShowReceipt(true); void chooseOrder(o.id); }}>Receive</button>}
              </td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "receipts" && showReceipt && (
        <section className="card">
          <div className="card-head"><div><h3>New goods receipt</h3><p className="muted">Record accepted and rejected quantities against a purchase order.</p></div></div>
          <form className="stack" onSubmit={createReceipt}>
            <div className="form-grid">
              <label>Purchase order<select value={receiptForm.purchase_order_id} onChange={(e) => void chooseOrder(e.target.value)} required><option value="">Select sent PO</option>{suppliableOrders.map((o) => <option key={o.id} value={o.id}>{o.po_number} · {o.supplier_name}</option>)}</select></label>
              <label>Received date<input type="date" value={receiptForm.received_date} onChange={(e) => setReceiptForm({ ...receiptForm, received_date: e.target.value })} required /></label>
              <label>Supplier invoice ref<input value={receiptForm.supplier_invoice_ref} onChange={(e) => setReceiptForm({ ...receiptForm, supplier_invoice_ref: e.target.value })} /></label>
              <label>Challan ref<input value={receiptForm.challan_ref} onChange={(e) => setReceiptForm({ ...receiptForm, challan_ref: e.target.value })} /></label>
            </div>
            {selectedOrder && Object.keys(receiptLines).length > 0 && (
              <div className="table-wrap"><table><thead><tr><th>Material</th><th>Ordered</th><th className="num">Received</th><th className="num">Accepted</th><th>Warehouse</th><th className="num">Unit cost</th></tr></thead>
                <tbody>{(selectedOrder.lines ?? []).map((line) => {
                  const value = receiptLines[line.id] ?? { received: "", accepted: "", location: "", cost: "" };
                  return <tr key={line.id}><td>{line.material_name}</td><td>{Number(line.quantity).toLocaleString("en-IN")} {line.unit}</td><td><input className="allocation-input" value={value.received} onChange={(e) => setReceiptLines({ ...receiptLines, [line.id]: { ...value, received: e.target.value } })} /></td><td><input className="allocation-input" value={value.accepted} onChange={(e) => setReceiptLines({ ...receiptLines, [line.id]: { ...value, accepted: e.target.value } })} /></td><td><select value={value.location} onChange={(e) => setReceiptLines({ ...receiptLines, [line.id]: { ...value, location: e.target.value } })}><option value="">Select</option>{warehouses.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select></td><td><input className="allocation-input" value={value.cost} onChange={(e) => setReceiptLines({ ...receiptLines, [line.id]: { ...value, cost: e.target.value } })} /></td></tr>;
                })}</tbody>
              </table></div>
            )}
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving || !selectedOrder}>Create goods receipt</button></div>
          </form>
        </section>
      )}

      {tab === "requisitions" && showRequisition && canCreatePO && (
        <section className="card">
          <div className="card-head"><div><h3>New purchase requisition</h3><p className="muted">Submit for approval, then convert an approved requisition into a draft purchase order.</p></div></div>
          <form className="stack" onSubmit={createRequisition}>
            <div className="form-grid">
              <label>Requested by<input value={requisitionForm.requested_by} onChange={(e) => setRequisitionForm({ ...requisitionForm, requested_by: e.target.value })} /></label>
              <label>Department<input value={requisitionForm.department} onChange={(e) => setRequisitionForm({ ...requisitionForm, department: e.target.value })} /></label>
              <label>Required date<input type="date" value={requisitionForm.required_date} onChange={(e) => setRequisitionForm({ ...requisitionForm, required_date: e.target.value })} required /></label>
              <label>Material<select value={requisitionForm.material_id} onChange={(e) => setRequisitionForm({ ...requisitionForm, material_id: e.target.value })} required>{materials.map((m) => <option key={m.id} value={m.id}>{m.code} · {m.name}</option>)}</select></label>
              <label>Quantity<input value={requisitionForm.quantity} onChange={(e) => setRequisitionForm({ ...requisitionForm, quantity: e.target.value })} required /></label>
              <label>Estimated unit rate<input value={requisitionForm.estimated_unit_rate} onChange={(e) => setRequisitionForm({ ...requisitionForm, estimated_unit_rate: e.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Create requisition</button></div>
          </form>
        </section>
      )}

      {tab === "requisitions" && (
        <section className="card">
          <div className="card-head"><div><h3>Purchase requisitions</h3><p className="muted">{requisitions.length} requisition{requisitions.length === 1 ? "" : "s"}</p></div>
            {canCreatePO && <label className="inline-label">Convert to supplier
              <select value={requisitionSupplier} onChange={(e) => setRequisitionSupplier(e.target.value)}>
                {suppliers.map((supplier) => <option key={supplier.id} value={supplier.id}>{supplier.name}</option>)}
              </select>
            </label>}
          </div>
          {requisitions.length === 0 ? <div className="empty-state"><strong>No requisitions</strong><p>Raise a requisition when production needs materials.</p></div> : (
            <div className="table-wrap"><table><thead><tr><th>Number</th><th>Department</th><th>Required</th><th>Lines</th><th>Status</th><th /></tr></thead>
              <tbody>{requisitions.map((req) => <tr key={req.id}><td><strong>{req.requisition_number}</strong></td><td>{req.department ?? "—"}</td><td>{formatDate(req.required_date)}</td><td>{req.lines?.length ?? "—"}</td><td><span className={`badge ${statusTone(req.status)}`}>{humanize(req.status)}</span></td>
                <td className="row-actions">
                  {canCreatePO && req.status === "draft" && <button className="link" disabled={saving} onClick={() => void requisitionAction(req, "submit")}>Submit</button>}
                  {canApprovePO && req.status === "submitted" && <button className="link" disabled={saving} onClick={() => void requisitionAction(req, "approve")}>Approve</button>}
                  {canApprovePO && req.status === "submitted" && <button className="link" disabled={saving} onClick={() => void requisitionAction(req, "reject")}>Reject</button>}
                  {canCreatePO && req.status === "approved" && <button className="link" disabled={saving} onClick={() => void convertRequisition(req)}>Convert</button>}
                </td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "bills" && showBill && (
        <section className="card">
          <div className="card-head"><div><h3>New supplier bill</h3><p className="muted">Bill from a purchase order or enter a manual line.</p></div></div>
          <form className="stack" onSubmit={createBill}>
            <div className="form-grid">
              <label>Supplier<select value={billForm.supplier_id} onChange={(e) => setBillForm({ ...billForm, supplier_id: e.target.value })} required><option value="">Select</option>{suppliers.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}</select></label>
              <label>Purchase order<select value={billForm.purchase_order_id} onChange={(e) => setBillForm({ ...billForm, purchase_order_id: e.target.value })}><option value="">Manual bill</option>{orders.map((o) => <option key={o.id} value={o.id}>{o.po_number} · {o.supplier_name}</option>)}</select></label>
              <label>Supplier bill no. *<input value={billForm.bill_number} onChange={(e) => setBillForm({ ...billForm, bill_number: e.target.value })} required /></label>
              <label>Bill date<input type="date" value={billForm.bill_date} onChange={(e) => setBillForm({ ...billForm, bill_date: e.target.value })} required /></label>
              <label>Due date<input type="date" value={billForm.due_date} min={billForm.bill_date} onChange={(e) => setBillForm({ ...billForm, due_date: e.target.value })} required /></label>
              {!billForm.purchase_order_id && <>
                <label className="span-2">Description<input value={billForm.description} onChange={(e) => setBillForm({ ...billForm, description: e.target.value })} required /></label>
                <label>Quantity<input value={billForm.quantity} onChange={(e) => setBillForm({ ...billForm, quantity: e.target.value })} /></label>
                <label>Unit rate<input value={billForm.unit_rate} onChange={(e) => setBillForm({ ...billForm, unit_rate: e.target.value })} /></label>
                <label>Tax %<input value={billForm.tax_rate} onChange={(e) => setBillForm({ ...billForm, tax_rate: e.target.value })} /></label>
              </>}
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Save supplier bill</button></div>
          </form>
        </section>
      )}

      {tab === "bills" && showPayment && (
        <section className="card">
          <div className="card-head"><div><h3>Record supplier payment</h3><p className="muted">Allocate to one approved or partially paid bill.</p></div></div>
          <form className="stack" onSubmit={createSupplierPayment}>
            <div className="form-grid">
              <label>Supplier<select value={paymentForm.supplier_id} onChange={(e) => setPaymentForm({ ...paymentForm, supplier_id: e.target.value })} required><option value="">Select</option>{suppliers.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}</select></label>
              <label>Payment date<input type="date" value={paymentForm.payment_date} onChange={(e) => setPaymentForm({ ...paymentForm, payment_date: e.target.value })} required /></label>
              <label>Amount<input value={paymentForm.amount} onChange={(e) => setPaymentForm({ ...paymentForm, amount: e.target.value })} required /></label>
              <label>Method<select value={paymentForm.method} onChange={(e) => setPaymentForm({ ...paymentForm, method: e.target.value })}><option value="bank_transfer">Bank transfer</option><option value="upi">UPI</option><option value="cash">Cash</option><option value="cheque">Cheque</option><option value="card">Card</option></select></label>
              <label>Bill<select value={paymentForm.bill_id} onChange={(e) => setPaymentForm({ ...paymentForm, bill_id: e.target.value })}><option value="">Unallocated</option>{bills.filter((b) => ["approved", "partially_paid"].includes(b.status) && (!paymentForm.supplier_id || b.supplier_id === paymentForm.supplier_id)).map((b) => <option key={b.id} value={b.id}>{b.bill_number} · outstanding {formatMoney(b.outstanding)}</option>)}</select></label>
              <label>Allocate amount<input value={paymentForm.bill_amount} onChange={(e) => setPaymentForm({ ...paymentForm, bill_amount: e.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Post payment</button></div>
          </form>
        </section>
      )}

      {tab === "bills" && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Supplier bills</h3><p className="muted">{bills.length} bill{bills.length === 1 ? "" : "s"}</p></div></div>
            {bills.length === 0 ? <p className="muted">No supplier bills yet.</p> : (
              <div className="table-wrap"><table><thead><tr><th>Bill</th><th>Supplier</th><th>Due</th><th>Status</th><th className="num">Total</th><th className="num">Outstanding</th><th /></tr></thead>
                <tbody>{bills.map((b) => <tr key={b.id}><td className="mono">{b.bill_number}</td><td><strong>{b.supplier_name}</strong>{b.po_number && <span className="muted small"> · {b.po_number}</span>}</td><td>{formatDate(b.due_date)}</td><td><span className={`badge ${statusTone(b.status)}`}>{humanize(b.status)}</span></td><td className="num">{formatMoney(b.grand_total)}</td><td className="num">{formatMoney(b.outstanding)}</td><td className="row-actions">{b.status === "draft" && canApprovePO && <button className="btn btn-primary btn-sm" onClick={() => void approveBill(b)}>Approve</button>}</td></tr>)}</tbody>
              </table></div>
            )}
          </section>
          <section className="card">
            <div className="card-head"><div><h3>Supplier payments</h3><p className="muted">{payments.length} payment{payments.length === 1 ? "" : "s"}</p></div></div>
            {payments.length === 0 ? <p className="muted">No supplier payments yet.</p> : (
              <div className="table-wrap"><table><thead><tr><th>Payment</th><th>Supplier</th><th>Date</th><th>Method</th><th className="num">Amount</th><th className="num">Allocated</th></tr></thead>
                <tbody>{payments.map((p) => <tr key={p.id}><td className="mono">{p.payment_number}</td><td>{p.supplier_name}</td><td>{formatDate(p.payment_date)}</td><td>{humanize(p.method)}</td><td className="num">{formatMoney(p.amount)}</td><td className="num">{formatMoney(p.allocated)}</td></tr>)}</tbody>
              </table></div>
            )}
          </section>
        </>
      )}

      {landedGRN && <LandedCosts me={me} grnID={landedGRN.id} grnNumber={landedGRN.grn_number} onClose={() => setLandedGRN(null)} />}

      {tab === "receipts" && (
        <section className="card">
          <div className="card-head"><div><h3>Goods receipts</h3><p className="muted">{receipts.length} receipt{receipts.length === 1 ? "" : "s"}</p></div></div>
          {receipts.length === 0 ? <div className="empty-state"><strong>No goods receipts yet</strong><p>Receive stock against a purchase order to update inventory.</p></div> : (
            <div className="table-wrap"><table><thead><tr><th>GRN</th><th>PO</th><th>Supplier</th><th>Received</th><th>Status</th><th /></tr></thead>
              <tbody>{receipts.map((r) => <tr key={r.id}><td className="mono">{r.grn_number}</td><td className="mono">{r.po_number}</td><td>{r.supplier_name}</td><td>{formatDate(r.received_date)}</td><td><span className={`badge ${statusTone(r.status)}`}>{humanize(r.status)}</span></td><td className="row-actions">
                {r.status === "draft" && <button className="btn btn-ghost btn-sm" onClick={() => void receiptAction(r, "inspect")}>Inspect</button>}
                {(r.status === "draft" || r.status === "inspected") && <button className="btn btn-primary btn-sm" onClick={() => void receiptAction(r, "post")}>Post</button>}
                {r.status === "posted" && <button className="link small" onClick={() => setLandedGRN(r)}>Landed cost</button>}
              </td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}
    </div>
  );
}
