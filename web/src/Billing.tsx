import { BankStatement, BankStatementLine, GSTSubmission, PaymentAttempt, PaymentRefund, WithholdingRule, bankApi, gstApi, paymentRefundApi, withholdingApi } from "./api";
import { DunningSettings } from "./DunningSettings";
import { CustomerAdvances } from "./CustomerAdvances";
import { PageLoading, PageError } from "./PageState";
import { FormEvent, useEffect, useState } from "react";
import { AgingReport, api, ApiError, BusinessProfile, configApi, CreditNote, Customer, Expense, Invoice, Me, Receipt, SalesOrder, salesApi, billingExtrasApi } from "./api";
import { addDaysISO, formatDate, formatMoney, humanize, statusTone, todayISO } from "./format";
import { Attachments } from "./Attachments";
import { UnitSelect } from "./UnitSelect";

type Props = {
  me: Me;
  onNavigate: (page: "overview" | "orders" | "calendar" | "customers" | "billing" | "settings") => void;
  focusInvoiceID?: string;
  onFocusHandled?: () => void;
};

type InvoiceLineDraft = {
  description: string;
  quantity: string;
  unit: string;
  unit_rate: string;
  tax_rate: string;
  discount_percent: string;
  hsn_code: string;
};

const newLine = (): InvoiceLineDraft => ({
  description: "",
  quantity: "1",
  unit: "pcs",
  unit_rate: "",
  tax_rate: "18",
  discount_percent: "0",
  hsn_code: "",
});

const methods = [
  ["cash", "Cash"],
  ["upi", "UPI"],
  ["bank_transfer", "Bank transfer"],
  ["cheque", "Cheque"],
  ["card", "Card"],
  ["other", "Other"],
];

export function Billing({ me, onNavigate, focusInvoiceID, onFocusHandled }: Props) {
  const [tab, setTab] = useState<"invoices" | "payments" | "notes" | "expenses" | "receivables" | "reconciliation" | "reminders">("invoices");
  const [invoices, setInvoices] = useState<Invoice[]>([]);
  const [receipts, setReceipts] = useState<Receipt[]>([]);
  const [expenses, setExpenses] = useState<Expense[]>([]);
  const [aging, setAging] = useState<AgingReport | null>(null);
  const [notes, setNotes] = useState<CreditNote[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [orders, setOrders] = useState<SalesOrder[]>([]);
  const [profile, setProfile] = useState<BusinessProfile | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const [showInvoiceForm, setShowInvoiceForm] = useState(false);
  const [showPaymentForm, setShowPaymentForm] = useState(false);
  const [showExpenseForm, setShowExpenseForm] = useState(false);
  const [showNoteForm, setShowNoteForm] = useState(false);
  const [noteForm, setNoteForm] = useState({ note_type: "credit", invoice_id: "", note_date: todayISO(), reason: "", description: "Adjustment", quantity: "1", unit_rate: "", tax_rate: "18" });
  const [statusFilter, setStatusFilter] = useState("");
  const [selectedInvoice, setSelectedInvoice] = useState<Invoice | null>(null);
  const [gstDocuments, setGstDocuments] = useState<GSTSubmission[]>([]);
  const [withholdingRules, setWithholdingRules] = useState<WithholdingRule[]>([]);
  const [tcsSection, setTcsSection] = useState("");
  const [paymentAttempts, setPaymentAttempts] = useState<PaymentAttempt[]>([]);
  const [refunds, setRefunds] = useState<PaymentRefund[]>([]);
  const [refundForm, setRefundForm] = useState({ payment_attempt_id: "", amount: "", reason: "" });
  const [bankStatements, setBankStatements] = useState<BankStatement[]>([]);
  const [bankLines, setBankLines] = useState<BankStatementLine[]>([]);
  const [selectedStatement, setSelectedStatement] = useState("");
  const [bankForm, setBankForm] = useState({ account_name: "", statement_from: todayISO().slice(0, 8) + "01", statement_to: todayISO(), file_name: "", csv: "" });
  const [payLinkInvoice, setPayLinkInvoice] = useState<Invoice | null>(null);
  const [payLinkProvider, setPayLinkProvider] = useState("razorpay");
  const [payLinkResult, setPayLinkResult] = useState<{ checkout_url: string; provider: string } | null>(null);
  const [payLinkBusy, setPayLinkBusy] = useState(false);

  const [invoiceForm, setInvoiceForm] = useState({
    customer_id: "",
    order_id: "",
    invoice_date: todayISO(),
    due_date: addDaysISO(30),
    currency: "INR",
    fx_rate: "1",
    notes: "",
    order_discount_percent: "0",
    scheme_code: "",
    freight_amount: "0",
    rounding_mode: "nearest",
  });
  const [invoiceLines, setInvoiceLines] = useState<InvoiceLineDraft[]>([newLine()]);
  const [useOrderLines, setUseOrderLines] = useState(true);
  const invoiceCustomer = customers.find((customer) => customer.id === invoiceForm.customer_id);
  const invoiceGSTApplicable = invoiceCustomer?.gst_applicable !== false;

  const [paymentForm, setPaymentForm] = useState({
    customer_id: "",
    receipt_date: todayISO(),
    amount: "",
    method: "upi",
    reference: "",
    notes: "",
  });
  const [openInvoices, setOpenInvoices] = useState<Invoice[]>([]);
  const [allocationAmounts, setAllocationAmounts] = useState<Record<string, string>>({});

  const [expenseForm, setExpenseForm] = useState({
    expense_date: todayISO(),
    category: "",
    vendor: "",
    description: "",
    amount: "",
    tax_amount: "0",
    payment_method: "upi",
    reference: "",
    notes: "",
  });

  const canCreate = me.permissions.includes("billing.create");
  const canPost = me.permissions.includes("billing.post");
  const canVoid = me.permissions.includes("billing.void");
  const canViewExpenses = me.permissions.includes("expenses.view");
  const canCreateExpense = me.permissions.includes("expenses.create");
  const canApproveExpense = me.permissions.includes("expenses.approve");
  const canPostExpense = me.permissions.includes("expenses.post");

  useEffect(() => {
    withholdingApi.rules().then((result) => setWithholdingRules(result.data)).catch(() => undefined);
  }, []);

  useEffect(() => {
    if (!selectedInvoice) { setGstDocuments([]); return; }
    gstApi.submissions(selectedInvoice.id).then((result) => setGstDocuments(result.data)).catch(() => setGstDocuments([]));
    paymentRefundApi.attempts(selectedInvoice.id).then((result) => setPaymentAttempts(result.data)).catch(() => setPaymentAttempts([]));
    paymentRefundApi.refunds(selectedInvoice.id).then((result) => setRefunds(result.data)).catch(() => setRefunds([]));
  }, [selectedInvoice?.id]);

  useEffect(() => {
    void load();
  }, []);

  useEffect(() => {
    if (!focusInvoiceID) return;
    setTab("invoices");
    let active = true;
    void openInvoice(focusInvoiceID).finally(() => {
      if (active) onFocusHandled?.();
    });
    return () => { active = false; };
  }, [focusInvoiceID]);

  async function load() {
    setLoading(true);
    setError(null);
    try {
      const [invoiceRes, receiptRes, customerRes, orderRes, profileRes, expenseRes, agingRes, noteRes] = await Promise.all([
        salesApi.invoices("?limit=100"),
        salesApi.receipts(),
        api.customers("?limit=100"),
        salesApi.orders("?limit=100"),
        api.businessProfile().catch(() => null),
        canViewExpenses ? billingExtrasApi.expenses() : Promise.resolve(null),
        billingExtrasApi.receivablesAging().catch(() => null),
        salesApi.creditNotes().catch(() => null),
      ]);
      setInvoices(invoiceRes.data);
      bankApi.statements().then((result) => setBankStatements(result.data)).catch(() => undefined);
      setReceipts(receiptRes.data);
      setCustomers(customerRes.data);
      setOrders(orderRes.data);
      setProfile(profileRes?.data ?? null);
      setExpenses(expenseRes?.data ?? []);
      setAging(agingRes?.data ?? null);
      setNotes(noteRes?.data ?? []);
      if (!invoiceForm.customer_id && customerRes.data.length > 0) {
        const defaultCustomer = customerRes.data[0].id;
        setInvoiceForm((prev) => ({ ...prev, customer_id: defaultCustomer }));
        setPaymentForm((prev) => ({ ...prev, customer_id: defaultCustomer }));
        const openResult = await salesApi.invoices(`?customer_id=${defaultCustomer}&limit=100`);
        setOpenInvoices(openResult.data.filter((inv) => ["issued", "overdue", "partially_paid"].includes(inv.display_status)));
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load billing data.");
    } finally {
      setLoading(false);
    }
  }

  async function createInvoice(event: FormEvent, issueImmediately: boolean) {
    event.preventDefault();
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const payload: Record<string, unknown> = { ...invoiceForm };
      if (!invoiceForm.order_id || !useOrderLines) {
        payload.lines = invoiceLines.map((line) => (invoiceGSTApplicable ? line : { ...line, tax_rate: "0" }));
      }
      if (!invoiceForm.order_id) delete payload.order_id;
      const created = await salesApi.createInvoice(payload);
      let invoice = created.data;
      if (issueImmediately) {
        const issued = await salesApi.issueInvoice(invoice.id);
        invoice = issued.data;
      }
      setNotice(`Invoice ${invoice.invoice_number} created${issueImmediately ? " and issued" : " as a draft"}.`);
      setShowInvoiceForm(false);
      setInvoiceLines([newLine()]);
      await load();
      setSelectedInvoice(await salesApi.invoice(invoice.id).then((r) => r.data));
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the invoice.");
    } finally {
      setSaving(false);
    }
  }

  async function openInvoice(id: string) {
    setError(null);
    try {
      const result = await salesApi.invoice(id);
      setSelectedInvoice(result.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load the invoice.");
    }
  }

  async function issueInvoice(invoice: Invoice) {
    setSaving(true);
    setError(null);
    try {
      const result = await salesApi.issueInvoice(invoice.id);
      setSelectedInvoice(result.data);
      setNotice(`Invoice ${invoice.invoice_number} issued.`);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not issue the invoice.");
    } finally {
      setSaving(false);
    }
  }

  async function createPaymentLink(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!payLinkInvoice) return;
    setPayLinkBusy(true);
    setError(null);
    setPayLinkResult(null);
    try {
      const result = await configApi.createPaymentLink(payLinkInvoice.id, payLinkProvider);
      setPayLinkResult({ checkout_url: result.data.checkout_url, provider: result.data.provider });
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the payment link.");
    } finally {
      setPayLinkBusy(false);
    }
  }

  async function voidInvoice(invoice: Invoice) {
    if (!window.confirm(`Void invoice ${invoice.invoice_number}?`)) return;
    setSaving(true);
    setError(null);
    try {
      const result = await salesApi.voidInvoice(invoice.id, "Voided by user");
      setSelectedInvoice(result.data);
      setNotice(`Invoice ${invoice.invoice_number} voided.`);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not void the invoice.");
    } finally {
      setSaving(false);
    }
  }

  async function choosePaymentCustomer(customerID: string) {
    setPaymentForm({ ...paymentForm, customer_id: customerID });
    setAllocationAmounts({});
    if (!customerID) {
      setOpenInvoices([]);
      return;
    }
    try {
      const result = await salesApi.invoices(`?customer_id=${customerID}&limit=100`);
      setOpenInvoices(result.data.filter((inv) => ["issued", "overdue", "partially_paid"].includes(inv.display_status)));
    } catch {
      setOpenInvoices([]);
    }
  }

  async function createReceipt(event: FormEvent) {
    event.preventDefault();
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const allocations = Object.entries(allocationAmounts)
        .filter(([, amount]) => Number(amount) > 0)
        .map(([invoice_id, amount]) => ({ invoice_id, amount }));
      const result = await salesApi.createReceipt({
        ...paymentForm,
        amount: paymentForm.amount,
        allocations,
      });
      setNotice(`Receipt ${result.data.receipt_number} posted for ${formatMoney(result.data.amount)}.`);
      setShowPaymentForm(false);
      setPaymentForm({ ...paymentForm, amount: "", reference: "", notes: "" });
      setAllocationAmounts({});
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not post the payment.");
    } finally {
      setSaving(false);
    }
  }

  const visibleInvoices = statusFilter
    ? invoices.filter((invoice) => invoice.display_status === statusFilter)
    : invoices;

  async function createNote(event: FormEvent) {
    event.preventDefault(); setSaving(true); setError(null);
    try {
      const invoice = invoices.find((item) => item.id === noteForm.invoice_id);
      if (!invoice) { setError("Select an invoice for the note."); setSaving(false); return; }
      const created = await salesApi.createCreditNote({
        note_type: noteForm.note_type, customer_id: invoice.customer_id, invoice_id: invoice.id,
        note_date: noteForm.note_date, reason: noteForm.reason,
        lines: [{ description: noteForm.description, quantity: noteForm.quantity,
          unit_rate: noteForm.unit_rate, tax_rate: noteForm.tax_rate }],
      });
      const issued = await salesApi.issueCreditNote(created.data.id);
      setNotice(`${issued.data.note_type === "credit" ? "Credit" : "Debit"} note ${issued.data.note_number} issued.`);
      setShowNoteForm(false); await load();
    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the note."); }
    finally { setSaving(false); }
  }

  async function voidNote(note: CreditNote) {
    setSaving(true); setError(null);
    try { await salesApi.voidCreditNote(note.id); setNotice(`Note ${note.note_number} voided.`); await load(); }
    catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not void the note."); }
    finally { setSaving(false); }
  }

  const customerOrders = invoiceForm.customer_id
    ? orders.filter((order) => order.customer_id === invoiceForm.customer_id && order.status !== "cancelled")
    : orders;

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <div className="segmented">
          <button className={tab === "invoices" ? "active" : ""} onClick={() => setTab("invoices")}>Invoices</button>
          <button className={tab === "payments" ? "active" : ""} onClick={() => setTab("payments")}>Payments</button>
          <button className={tab === "notes" ? "active" : ""} onClick={() => setTab("notes")}>Credit / debit notes</button>
          <button className={tab === "expenses" ? "active" : ""} onClick={() => setTab("expenses")}>Expenses</button>
          <button className={tab === "receivables" ? "active" : ""} onClick={() => setTab("receivables")}>Receivables</button>
          <button className={tab === "reconciliation" ? "active" : ""} onClick={() => setTab("reconciliation")}>Reconciliation</button>
          <button className={tab === "reminders" ? "active" : ""} onClick={() => setTab("reminders")}>Reminders</button>
        </div>
        <div className="toolbar-filters">
          {tab === "invoices" && (
            <>
              <label className="inline-label">
                Status
                <select value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)}>
                  <option value="">All</option>
                  <option value="draft">Draft</option>
                  <option value="issued">Issued</option>
                  <option value="partially_paid">Partially paid</option>
                  <option value="paid">Paid</option>
                  <option value="overdue">Overdue</option>
                  <option value="void">Void</option>
                </select>
              </label>
              {canCreate && <button className="btn btn-primary" onClick={() => setShowInvoiceForm((v) => !v)}>{showInvoiceForm ? "Close" : "New invoice"}</button>}
            </>
          )}
          {tab === "payments" && canPost && (
            <button className="btn btn-primary" onClick={() => setShowPaymentForm((v) => !v)}>{showPaymentForm ? "Close" : "Record payment"}</button>
          )}
          {tab === "notes" && canCreate && (
            <button className="btn btn-primary" onClick={() => setShowNoteForm((v) => !v)}>{showNoteForm ? "Close" : "New note"}</button>
          )}
          {tab === "expenses" && canCreateExpense && (
            <button className="btn btn-primary" onClick={() => setShowExpenseForm((v) => !v)}>{showExpenseForm ? "Close" : "New expense"}</button>
          )}
        </div>
      </section>

      {error && <PageError message={error} />}
      {notice && <div className="alert alert-success">{notice}</div>}

      {tab === "invoices" && showInvoiceForm && canCreate && (
        <section className="card">
          <div className="card-head">
            <div>
              <h3>New invoice</h3>
              <p className="muted">Bill from an order or enter service lines manually. Tax and round-off are calculated server-side.</p>
            </div>
          </div>
          {customers.length === 0 ? (
            <div className="empty-state">
              <strong>Add a customer first</strong>
              <button className="btn btn-primary" onClick={() => onNavigate("customers")}>Go to customers</button>
            </div>
          ) : (
            <form className="stack" onSubmit={(event) => void createInvoice(event, false)}>
              <div className="form-grid">
                <label>
                  Customer *
                  <select
                    value={invoiceForm.customer_id}
                    onChange={(e) => {
                      const customer = customers.find((item) => item.id === e.target.value);
                      setInvoiceForm({ ...invoiceForm, customer_id: e.target.value });
                      if (customer && !customer.gst_applicable) {
                        setInvoiceLines((lines) => lines.map((line) => ({ ...line, tax_rate: "0" })));
                      }
                    }}
                    required
                  >
                    {customers.map((customer) => <option key={customer.id} value={customer.id}>{customer.name} ({customer.code})</option>)}
                  </select>
                </label>
                <label>
                  From order (optional)
                  <select value={invoiceForm.order_id} onChange={(e) => { setInvoiceForm({ ...invoiceForm, order_id: e.target.value }); setUseOrderLines(true); }}>
                    <option value="">Manual invoice</option>
                    {customerOrders.map((order) => (
                      <option key={order.id} value={order.id}>{order.order_number} · {order.customer_name} · {formatMoney(order.grand_total)}</option>
                    ))}
                  </select>
                </label>
                <label>
                  Invoice date *
                  <input type="date" value={invoiceForm.invoice_date} onChange={(e) => setInvoiceForm({ ...invoiceForm, invoice_date: e.target.value })} required />
                </label>
                <label>
                  Due date *
                  <input type="date" value={invoiceForm.due_date} min={invoiceForm.invoice_date} onChange={(e) => setInvoiceForm({ ...invoiceForm, due_date: e.target.value })} required />
                </label>
                <label>
                  Currency
                  <select value={invoiceForm.currency} onChange={(e) => setInvoiceForm({ ...invoiceForm, currency: e.target.value })}>
                    <option value="INR">INR</option><option value="USD">USD</option><option value="EUR">EUR</option><option value="GBP">GBP</option><option value="AED">AED</option>
                  </select>
                </label>
                <label>
                  FX rate to base currency
                  <input inputMode="decimal" value={invoiceForm.fx_rate} onChange={(e) => setInvoiceForm({ ...invoiceForm, fx_rate: e.target.value })} placeholder="1.00" />
                </label>
                <label className="span-2">
                  Notes / terms
                  <textarea rows={2} value={invoiceForm.notes} onChange={(e) => setInvoiceForm({ ...invoiceForm, notes: e.target.value })} />
                </label>
                <label>
                  Order discount %
                  <input inputMode="decimal" value={invoiceForm.order_discount_percent} onChange={(e) => setInvoiceForm({ ...invoiceForm, order_discount_percent: e.target.value })} />
                </label>
                <label>
                  Scheme code
                  <input value={invoiceForm.scheme_code} onChange={(e) => setInvoiceForm({ ...invoiceForm, scheme_code: e.target.value })} placeholder="e.g. EARLY10" />
                </label>
                <label>
                  Freight
                  <input inputMode="decimal" value={invoiceForm.freight_amount} onChange={(e) => setInvoiceForm({ ...invoiceForm, freight_amount: e.target.value })} />
                </label>
                <label>
                  Rounding
                  <select value={invoiceForm.rounding_mode} onChange={(e) => setInvoiceForm({ ...invoiceForm, rounding_mode: e.target.value })}>
                    <option value="nearest">Nearest unit</option>
                    <option value="none">No rounding</option>
                    <option value="up">Round up</option>
                    <option value="down">Round down</option>
                  </select>
                </label>
              </div>

              {!invoiceGSTApplicable && (
                <p className="muted small">
                  GST is turned off for {invoiceCustomer?.name ?? "this customer"} in Customer settings, so this invoice is billed without tax.
                </p>
              )}

              {invoiceForm.order_id ? (
                <label className="checkbox">
                  <input type="checkbox" checked={useOrderLines} onChange={(e) => setUseOrderLines(e.target.checked)} />
                  Copy order lines (uncheck to enter invoice lines manually)
                </label>
              ) : null}

              {(!invoiceForm.order_id || !useOrderLines) && (
                <div className="line-editor">
                  <div className="line-editor-head">
                    <strong>Invoice lines</strong>
                    <button className="btn btn-ghost btn-sm" type="button" onClick={() => setInvoiceLines([...invoiceLines, newLine()])}>Add line</button>
                  </div>
                  {invoiceLines.map((line, index) => (
                    <div className="line-row" key={index}>
                      <label className="grow">
                        Description
                        <input value={line.description} onChange={(e) => updateInvoiceLine(index, "description", e.target.value)} required />
                      </label>
                      <label>
                        Qty
                        <input inputMode="decimal" value={line.quantity} onChange={(e) => updateInvoiceLine(index, "quantity", e.target.value)} required />
                      </label>
                      <label>
                        Unit
                        <UnitSelect value={line.unit} onChange={(value) => updateInvoiceLine(index, "unit", value)} />
                      </label>
                      <label>
                        Rate
                        <input inputMode="decimal" value={line.unit_rate} onChange={(e) => updateInvoiceLine(index, "unit_rate", e.target.value)} required />
                      </label>
                      <label>
                        Tax %
                        <input
                          inputMode="decimal"
                          value={invoiceGSTApplicable ? line.tax_rate : "0"}
                          onChange={(e) => updateInvoiceLine(index, "tax_rate", e.target.value)}
                          disabled={!invoiceGSTApplicable}
                        />
                      </label>
                      <label>
                        Disc %
                        <input inputMode="decimal" value={line.discount_percent} onChange={(e) => updateInvoiceLine(index, "discount_percent", e.target.value)} />
                      </label>
                      <button className="btn btn-ghost btn-sm" type="button" onClick={() => setInvoiceLines(invoiceLines.length > 1 ? invoiceLines.filter((_, i) => i !== index) : [newLine()])}>Remove</button>
                    </div>
                  ))}
                </div>
              )}

              <div className="form-actions">
                <button className="btn btn-primary" type="submit" disabled={saving}>{saving ? "Creating…" : "Create draft"}</button>
                {canPost && <button className="btn btn-ghost" type="button" disabled={saving} onClick={(event) => void createInvoice(event, true)}>Create & issue</button>}
                <button className="btn btn-ghost" type="button" onClick={() => setShowInvoiceForm(false)}>Cancel</button>
              </div>
            </form>
          )}
        </section>
      )}

      {tab === "payments" && showPaymentForm && canPost && (
        <section className="card">
          <div className="card-head">
            <div>
              <h3>Record customer payment</h3>
              <p className="muted">Post a receipt and allocate it across one or more open invoices.</p>
            </div>
          </div>
          <form className="stack" onSubmit={createReceipt}>
            <div className="form-grid">
              <label>
                Customer *
                <select value={paymentForm.customer_id} onChange={(e) => void choosePaymentCustomer(e.target.value)} required>
                  <option value="">Select customer</option>
                  {customers.map((customer) => <option key={customer.id} value={customer.id}>{customer.name}</option>)}
                </select>
              </label>
              <label>
                Receipt date *
                <input type="date" value={paymentForm.receipt_date} onChange={(e) => setPaymentForm({ ...paymentForm, receipt_date: e.target.value })} required />
              </label>
              <label>
                Amount *
                <input inputMode="decimal" value={paymentForm.amount} onChange={(e) => setPaymentForm({ ...paymentForm, amount: e.target.value })} required />
              </label>
              <label>
                Method
                <select value={paymentForm.method} onChange={(e) => setPaymentForm({ ...paymentForm, method: e.target.value })}>
                  {methods.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
                </select>
              </label>
              <label>
                Reference
                <input value={paymentForm.reference} onChange={(e) => setPaymentForm({ ...paymentForm, reference: e.target.value })} placeholder="UPI / cheque / transaction ref" />
              </label>
              <label>
                Notes
                <input value={paymentForm.notes} onChange={(e) => setPaymentForm({ ...paymentForm, notes: e.target.value })} />
              </label>
            </div>

            <div className="subsection">
              <h4>Allocate to invoices</h4>
              {openInvoices.length === 0 ? (
                <p className="muted">No open invoices for this customer. The receipt will be recorded as unallocated.</p>
              ) : (
                <ul className="compact-list">
                  {openInvoices.map((invoice) => (
                    <li key={invoice.id}>
                      <div>
                        <strong>{invoice.invoice_number}</strong>
                        <span className="muted small"> · due {formatDate(invoice.due_date)} · outstanding {formatMoney(invoice.outstanding)}</span>
                      </div>
                      <input
                        className="allocation-input"
                        inputMode="decimal"
                        placeholder="0.00"
                        value={allocationAmounts[invoice.id] ?? ""}
                        onChange={(e) => setAllocationAmounts({ ...allocationAmounts, [invoice.id]: e.target.value })}
                      />
                    </li>
                  ))}
                </ul>
              )}
            </div>

            <div className="form-actions">
              <button className="btn btn-primary" type="submit" disabled={saving}>{saving ? "Posting…" : "Post receipt"}</button>
              <button className="btn btn-ghost" type="button" onClick={() => setShowPaymentForm(false)}>Cancel</button>
            </div>
          </form>
        </section>
      )}

      {tab === "notes" && showNoteForm && canCreate && (
        <section className="card">
          <div className="card-head"><div><h3>New credit or debit note</h3><p className="muted">Issuing a note adjusts the linked invoice balance.</p></div></div>
          <form className="stack" onSubmit={createNote}>
            <div className="form-grid">
              <label>Type<select value={noteForm.note_type} onChange={(e) => setNoteForm({ ...noteForm, note_type: e.target.value })}><option value="credit">Credit note</option><option value="debit">Debit note</option></select></label>
              <label>Invoice<select value={noteForm.invoice_id} onChange={(e) => setNoteForm({ ...noteForm, invoice_id: e.target.value })} required>
                <option value="">Select an invoice</option>
                {invoices.filter((inv) => ["issued", "partially_paid", "paid", "overdue"].includes(inv.display_status)).map((inv) => <option key={inv.id} value={inv.id}>{inv.invoice_number} · {inv.customer_name}</option>)}
              </select></label>
              <label>Note date<input type="date" value={noteForm.note_date} onChange={(e) => setNoteForm({ ...noteForm, note_date: e.target.value })} required /></label>
              <label className="span-2">Reason<input value={noteForm.reason} onChange={(e) => setNoteForm({ ...noteForm, reason: e.target.value })} /></label>
              <label className="span-2">Description<input value={noteForm.description} onChange={(e) => setNoteForm({ ...noteForm, description: e.target.value })} required /></label>
              <label>Quantity<input value={noteForm.quantity} onChange={(e) => setNoteForm({ ...noteForm, quantity: e.target.value })} required /></label>
              <label>Unit rate<input value={noteForm.unit_rate} onChange={(e) => setNoteForm({ ...noteForm, unit_rate: e.target.value })} required /></label>
              <label>Tax %<input value={noteForm.tax_rate} onChange={(e) => setNoteForm({ ...noteForm, tax_rate: e.target.value })} /></label>
            </div>
            <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={saving}>Create and issue note</button></div>
          </form>
        </section>
      )}

      {tab === "notes" && (
        <section className="card">
          <div className="card-head"><div><h3>Credit and debit notes</h3><p className="muted">{notes.length} note{notes.length === 1 ? "" : "s"}</p></div></div>
          {notes.length === 0 ? <div className="empty-state"><strong>No notes</strong><p>Adjust issued invoices with credit or debit notes.</p></div> : (
            <div className="table-wrap"><table><thead><tr><th>Number</th><th>Type</th><th>Customer</th><th>Invoice</th><th>Date</th><th>Status</th><th className="num">Total</th><th /></tr></thead>
              <tbody>{notes.map((note) => <tr key={note.id}><td><strong>{note.note_number}</strong></td><td>{humanize(note.note_type)}</td><td>{note.customer_name}</td><td>{note.invoice_number ?? "—"}</td><td>{formatDate(note.note_date)}</td><td><span className={`badge ${statusTone(note.status)}`}>{humanize(note.status)}</span></td><td className="num">{formatMoney(note.grand_total)}</td>
                <td className="row-actions">
                  <a className="link" href={`/api/v1/credit-notes/${note.id}/pdf`} onClick={(e) => { e.preventDefault(); window.open(`/api/v1/credit-notes/${note.id}/pdf`, "_blank"); }}>PDF</a>
                  {canVoid && note.status === "issued" && <button className="link" disabled={saving} onClick={() => void voidNote(note)}>Void</button>}
                </td></tr>)}</tbody>
            </table></div>
          )}
        </section>
      )}

      {tab === "expenses" && showExpenseForm && canCreateExpense && (
        <section className="card">
          <div className="card-head">
            <div>
              <h3>New expense</h3>
              <p className="muted">Capture operational spend, then approve and post it according to your permissions.</p>
            </div>
          </div>
          <form className="stack" onSubmit={createExpense}>
            <div className="form-grid">
              <label>
                Expense date *
                <input type="date" value={expenseForm.expense_date} onChange={(e) => setExpenseForm({ ...expenseForm, expense_date: e.target.value })} required />
              </label>
              <label>
                Category *
                <input value={expenseForm.category} onChange={(e) => setExpenseForm({ ...expenseForm, category: e.target.value })} placeholder="Transport, electricity, repairs…" required />
              </label>
              <label>
                Vendor
                <input value={expenseForm.vendor} onChange={(e) => setExpenseForm({ ...expenseForm, vendor: e.target.value })} />
              </label>
              <label>
                Payment method
                <select value={expenseForm.payment_method} onChange={(e) => setExpenseForm({ ...expenseForm, payment_method: e.target.value })}>
                  {methods.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
                </select>
              </label>
              <label className="span-2">
                Description *
                <input value={expenseForm.description} onChange={(e) => setExpenseForm({ ...expenseForm, description: e.target.value })} required />
              </label>
              <label>
                Amount *
                <input inputMode="decimal" value={expenseForm.amount} onChange={(e) => setExpenseForm({ ...expenseForm, amount: e.target.value })} required />
              </label>
              <label>
                Tax amount
                <input inputMode="decimal" value={expenseForm.tax_amount} onChange={(e) => setExpenseForm({ ...expenseForm, tax_amount: e.target.value })} />
              </label>
              <label>
                Reference
                <input value={expenseForm.reference} onChange={(e) => setExpenseForm({ ...expenseForm, reference: e.target.value })} />
              </label>
              <label>
                Notes
                <input value={expenseForm.notes} onChange={(e) => setExpenseForm({ ...expenseForm, notes: e.target.value })} />
              </label>
            </div>
            <div className="form-actions">
              <button className="btn btn-primary" type="submit" disabled={saving}>{saving ? "Saving…" : "Submit expense"}</button>
              <button className="btn btn-ghost" type="button" onClick={() => setShowExpenseForm(false)}>Cancel</button>
            </div>
          </form>
        </section>
      )}

      {selectedInvoice && (
        <section className="card invoice-detail">
          <div className="card-head no-print">
            <div>
              <h3>{selectedInvoice.invoice_number} · {selectedInvoice.customer_name}</h3>
              <p className="muted">
                {formatDate(selectedInvoice.invoice_date)} · due {formatDate(selectedInvoice.due_date)} ·
                <span className={`badge ${statusTone(selectedInvoice.display_status)}`}>{humanize(selectedInvoice.display_status)}</span>
              </p>
            </div>
            <div className="row-actions">
              <a className="btn btn-ghost btn-sm" href={`/api/v1/invoices/${selectedInvoice.id}/pdf`}>PDF</a>
              <button className="btn btn-ghost btn-sm" onClick={() => window.print()}>Print</button>
              {selectedInvoice.status === "draft" && canPost && (
                <button className="btn btn-primary btn-sm" onClick={() => void issueInvoice(selectedInvoice)} disabled={saving}>Issue invoice</button>
              )}
              {canVoid && selectedInvoice.status !== "paid" && selectedInvoice.status !== "void" && selectedInvoice.amount_paid === "0.0000" && (
                <button className="btn btn-danger-ghost btn-sm" onClick={() => void voidInvoice(selectedInvoice)} disabled={saving}>Void</button>
              )}
              <button className="btn btn-ghost btn-sm" onClick={() => setSelectedInvoice(null)}>Close</button>
            </div>
          </div>

          <div className="invoice-print">
            <div className="invoice-print-head">
              <div>
                {profile?.logo_url && <img className="invoice-logo" src={profile.logo_url} alt="Business logo" />}
                <h2>{profile?.business_name ?? me.active_tenant?.display_name}</h2>
                {profile?.address?.line1 && <p>{profile.address.line1}</p>}
                {(profile?.address?.city || profile?.address?.state) && <p>{[profile.address.city, profile.address.state, profile.address.postal_code].filter(Boolean).join(", ")}</p>}
                {profile?.gstin && <p>GSTIN: {profile.gstin}</p>}
                {profile?.phone && <p>{profile.phone}</p>}
              </div>
              <div className="invoice-title">
                <span>TAX INVOICE</span>
                <strong>{selectedInvoice.invoice_number}</strong>
                <p>Invoice date: {formatDate(selectedInvoice.invoice_date)}</p>
                <p>Due date: {formatDate(selectedInvoice.due_date)}</p>
              </div>
            </div>

            <div className="invoice-parties">
              <div>
                <span className="eyebrow">Bill to</span>
                <strong>{selectedInvoice.customer_name}</strong>
                {selectedInvoice.customer_gstin && <p>GSTIN: {selectedInvoice.customer_gstin}</p>}
                {selectedInvoice.order_id && <p className="muted small">Against order {orders.find((o) => o.id === selectedInvoice.order_id)?.order_number ?? selectedInvoice.order_id}</p>}
              </div>
              <div>
                <span className="eyebrow">Status</span>
                <p><span className={`badge ${statusTone(selectedInvoice.display_status)}`}>{humanize(selectedInvoice.display_status)}</span></p>
              </div>
            </div>

            <div className="table-wrap">
              <table className="invoice-table">
                <thead>
                  <tr><th>#</th><th>Particulars</th><th>HSN</th><th className="num">Qty</th><th className="num">Rate</th><th className="num">Disc</th><th className="num">Tax %</th><th className="num">Taxable</th><th className="num">Tax</th><th className="num">Amount</th></tr>
                </thead>
                <tbody>
                  {(selectedInvoice.lines ?? []).map((line, index) => (
                    <tr key={line.id}>
                      <td>{index + 1}</td>
                      <td>{line.description}</td>
                      <td>{line.hsn_code ?? "—"}</td>
                      <td className="num">{Number(line.quantity).toLocaleString("en-IN")} {line.unit}</td>
                      <td className="num">{formatMoney(line.unit_rate)}</td>
                      <td className="num">{Number(line.discount_percent)}%</td>
                      <td className="num">{Number(line.tax_rate)}%</td>
                      <td className="num">{formatMoney(line.taxable_amount)}</td>
                      <td className="num">{formatMoney(line.tax_amount)}</td>
                      <td className="num">{formatMoney(line.line_total)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            <div className="invoice-summary">
              <div className="invoice-words">
                <span className="eyebrow">Amount in words</span>
                <p>{selectedInvoice.amount_in_words}</p>
                {selectedInvoice.notes && <p className="muted small">{selectedInvoice.notes}</p>}
              </div>
              <dl>
                <dt>Subtotal</dt><dd>{formatMoney(selectedInvoice.subtotal)}</dd>
                {Number(selectedInvoice.discount_total) > 0 && <><dt>Discounts</dt><dd>−{formatMoney(selectedInvoice.discount_total)}</dd></>}
                <dt>{selectedInvoice.tax_label ?? "Tax"}</dt><dd>{formatMoney(selectedInvoice.tax_total)}</dd>
                {Number(selectedInvoice.freight_total) > 0 && <><dt>Freight</dt><dd>{formatMoney(selectedInvoice.freight_total)}</dd></>}
                <dt>Round-off</dt><dd>{formatMoney(selectedInvoice.round_off)}</dd>
                <dt className="total">Total</dt><dd className="total">{formatMoney(selectedInvoice.grand_total)}</dd>
                <dt>Paid</dt><dd>{formatMoney(selectedInvoice.amount_paid)}</dd>
                <dt>Outstanding</dt><dd>{formatMoney(selectedInvoice.outstanding)}</dd>
              </dl>
            </div>
            {profile?.bank_details?.bank_name && (
              <div className="invoice-bank">
                <span className="eyebrow">Bank details</span>
                <p>{profile.bank_details.bank_name} · {profile.bank_details.account_name} · A/C {profile.bank_details.account_number} · IFSC {profile.bank_details.ifsc}</p>
              </div>
            )}
            <p className="invoice-footer">{profile?.invoice_footer ?? "Thank you for your business."}</p>
          </div>
          <div className="no-print">
            <Attachments me={me} entityType="sales_invoice" entityId={selectedInvoice.id} />
          </div>
              {paymentAttempts.length > 0 && (
                <div className="subsection">
                  <h4>Refunds</h4>
                  <p className="muted small">Refund a paid attempt in full or in part. Submission requires a connected payment provider; processed refunds reduce the invoice paid amount.</p>
                  {refunds.length > 0 && (
                    <ul className="compact-list">{refunds.map((refund) => (
                      <li key={refund.id}>
                        <div><strong>{formatMoney(refund.amount, refund.currency)}</strong><span className="muted small"> · {refund.status}{refund.reason ? ` · ${refund.reason}` : ""}</span></div>
                        <div className="row-actions">
                          {refund.status === "pending" && <button className="link small" onClick={async () => { try { await paymentRefundApi.submit(refund.id); setRefunds((await paymentRefundApi.refunds(selectedInvoice.id)).data); setNotice("Refund submitted."); } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not submit the refund."); } }}>Submit</button>}
                          {(refund.status === "pending" || refund.status === "submitted") && <button className="link small" onClick={async () => { try { await paymentRefundApi.complete(refund.id, "processed", "manual"); setRefunds((await paymentRefundApi.refunds(selectedInvoice.id)).data); setSelectedInvoice((await salesApi.invoice(selectedInvoice.id)).data); setNotice("Refund processed."); } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not complete the refund."); } }}>Mark processed</button>}
                        </div>
                      </li>
                    ))}</ul>
                  )}
                  <form className="inline-form" onSubmit={async (event) => {
                    event.preventDefault(); setError(null);
                    try {
                      await paymentRefundApi.create(refundForm);
                      setRefunds((await paymentRefundApi.refunds(selectedInvoice.id)).data);
                      setRefundForm({ ...refundForm, amount: "", reason: "" });
                      setNotice("Refund requested.");
                    } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not request the refund."); }
                  }}>
                    <label>Payment<select value={refundForm.payment_attempt_id} onChange={(event) => setRefundForm({ ...refundForm, payment_attempt_id: event.target.value })} required>
                      <option value="">Select attempt</option>
                      {paymentAttempts.map((attempt) => <option key={attempt.id} value={attempt.id}>{attempt.provider} · {formatMoney(attempt.amount, attempt.currency)} · refunded {formatMoney(attempt.refunded_amount, attempt.currency)}</option>)}
                    </select></label>
                    <label>Amount<input inputMode="decimal" value={refundForm.amount} onChange={(event) => setRefundForm({ ...refundForm, amount: event.target.value })} required /></label>
                    <label className="grow">Reason<input value={refundForm.reason} onChange={(event) => setRefundForm({ ...refundForm, reason: event.target.value })} /></label>
                    <button className="btn btn-ghost btn-sm" type="submit">Request refund</button>
                  </form>
                </div>
              )}

              {selectedInvoice.status === "draft" && (
                <div className="subsection">
                  <h4>Tax collected at source (TCS)</h4>
                  <p className="muted small">Applied on the taxable value before the invoice is issued. Current TCS: {selectedInvoice.tcs_section ? `${selectedInvoice.tcs_section} · ${formatMoney(selectedInvoice.tcs_amount)}` : "none"}.</p>
                  <div className="inline-form">
                    <label>Section<select value={tcsSection} onChange={(event) => setTcsSection(event.target.value)}><option value="">Select TCS section</option>{withholdingRules.filter((rule) => rule.kind === "tcs" && rule.enabled).map((rule) => <option key={rule.id} value={rule.section}>{rule.section} · {rule.name} ({Number(rule.rate)}%)</option>)}</select></label>
                    <button className="btn btn-ghost btn-sm" disabled={!tcsSection} onClick={async () => {
                      try { setSelectedInvoice((await withholdingApi.applyInvoiceTCS(selectedInvoice.id, { section: tcsSection })).data); setNotice("TCS applied."); }
                      catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not apply TCS."); }
                    }}>Apply TCS</button>
                    {selectedInvoice.tcs_section && <button className="btn btn-ghost btn-sm" onClick={async () => {
                      try { setSelectedInvoice((await withholdingApi.applyInvoiceTCS(selectedInvoice.id, { clear: true })).data); setNotice("TCS cleared."); }
                      catch (err) { setError(err instanceof ApiError ? err.message : "Could not clear TCS."); }
                    }}>Clear</button>}
                  </div>
                </div>
              )}

              <div className="subsection">
                <div className="card-head"><div><h4>GST documents</h4><p className="muted">E-invoice and e-way bill submissions through the configured GSP.</p></div><span className="badge badge-info">{gstDocuments.length}</span></div>
                {gstDocuments.length === 0 ? <p className="muted small">No submissions yet.</p> : (
                  <ul className="compact-list">{gstDocuments.map((doc) => (
                    <li key={doc.id}>
                      <div>
                        <strong>{doc.document_type === "e_invoice" ? "E-invoice" : "E-way bill"} · {doc.status}</strong>
                        {doc.irn && <span className="muted small"> · IRN {doc.irn}</span>}
                        {doc.ewb_number && <span className="muted small"> · EWB {doc.ewb_number}</span>}
                        {doc.error_message && <div className="muted small">{doc.error_message}</div>}
                      </div>
                      <div className="row-actions">
                        {(doc.status === "failed" || doc.status === "cancelled") && <button className="link small" onClick={async () => { await gstApi.retry(doc.id); setGstDocuments((await gstApi.submissions(selectedInvoice.id)).data); }}>Retry</button>}
                        {doc.status !== "generated" && doc.status !== "cancelled" && <button className="link small" onClick={async () => { await gstApi.cancel(doc.id); setGstDocuments((await gstApi.submissions(selectedInvoice.id)).data); }}>Cancel</button>}
                      </div>
                    </li>
                  ))}</ul>
                )}
                {selectedInvoice.status !== "draft" && selectedInvoice.status !== "void" && (
                  <div className="form-actions">
                    <button className="btn btn-ghost btn-sm" onClick={async () => {
                      try { await gstApi.submit(selectedInvoice.id, "e-invoice"); setGstDocuments((await gstApi.submissions(selectedInvoice.id)).data); }
                      catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not submit the e-invoice."); }
                    }}>Submit e-invoice</button>
                    <button className="btn btn-ghost btn-sm" onClick={async () => {
                      const vehicle = window.prompt("Vehicle number for the e-way bill") ?? "";
                      if (!vehicle) return;
                      try { await gstApi.submit(selectedInvoice.id, "e-way-bill", { transport_mode: "road", vehicle_number: vehicle }); setGstDocuments((await gstApi.submissions(selectedInvoice.id)).data); }
                      catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not submit the e-way bill."); }
                    }}>Submit e-way bill</button>
                  </div>
                )}
              </div>
</section>
      )}

      {tab === "reminders" && <DunningSettings me={me} />}

      {tab === "reconciliation" && (
        <>
          <section className="card">
            <div className="card-head"><div><h3>Import bank statement</h3><p className="muted">CSV columns: date, description, reference, debit, credit, balance. Dates accept YYYY-MM-DD or DD/MM/YYYY.</p></div></div>
            <form className="stack" onSubmit={async (event) => {
              event.preventDefault(); setError(null);
              try {
                const result = await bankApi.import(bankForm);
                setBankStatements((await bankApi.statements()).data);
                setNotice(`Imported ${result.data.line_count} statement lines.`);
                setBankForm({ ...bankForm, file_name: "", csv: "" });
              } catch (err) { setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not import the statement."); }
            }}>
              <div className="form-grid">
                <label>Account name<input value={bankForm.account_name} onChange={(event) => setBankForm({ ...bankForm, account_name: event.target.value })} required /></label>
                <label>File name<input value={bankForm.file_name} onChange={(event) => setBankForm({ ...bankForm, file_name: event.target.value })} placeholder="statement.csv" /></label>
                <label>From<input type="date" value={bankForm.statement_from} onChange={(event) => setBankForm({ ...bankForm, statement_from: event.target.value })} /></label>
                <label>To<input type="date" value={bankForm.statement_to} onChange={(event) => setBankForm({ ...bankForm, statement_to: event.target.value })} /></label>
                <label className="span-2">CSV<textarea rows={5} value={bankForm.csv} onChange={(event) => setBankForm({ ...bankForm, csv: event.target.value })} placeholder="date,description,reference,debit,credit,balance" required /></label>
              </div>
              <div className="form-actions"><button className="btn btn-primary" type="submit">Import statement</button></div>
            </form>
          </section>
          <section className="card">
            <div className="card-head"><div><h3>Statements</h3><p className="muted">{bankStatements.length} imported statement{bankStatements.length === 1 ? "" : "s"}</p></div></div>
            {bankStatements.length === 0 ? <p className="muted">No statements imported.</p> : (
              <div className="table-wrap"><table>
                <thead><tr><th>Account</th><th>Period</th><th className="num">Lines</th><th className="num">Matched</th><th className="num">Unmatched</th><th /></tr></thead>
                <tbody>{bankStatements.map((statement) => (
                  <tr key={statement.id}>
                    <td><strong>{statement.account_name}</strong>{statement.file_name && <div className="muted small">{statement.file_name}</div>}</td>
                    <td>{statement.statement_from ? formatDate(statement.statement_from) : "—"} → {statement.statement_to ? formatDate(statement.statement_to) : "—"}</td>
                    <td className="num">{statement.line_count}</td><td className="num">{statement.matched_count}</td><td className="num">{statement.unmatched_count}</td>
                    <td className="row-actions"><button className="link small" onClick={async () => { setSelectedStatement(statement.id); setBankLines((await bankApi.lines(statement.id)).data); }}>View lines</button><button className="link small" onClick={async () => { const result = await bankApi.autoMatch(statement.id); setNotice(`${result.data.matched} line(s) auto-matched.`); setBankStatements((await bankApi.statements()).data); setBankLines((await bankApi.lines(statement.id)).data); }}>Auto-match</button></td>
                  </tr>
                ))}</tbody>
              </table></div>
            )}
          </section>
          {selectedStatement && (
            <section className="card">
              <div className="card-head"><div><h3>Statement lines</h3><p className="muted">Matched lines are linked to receipts or expenses; ignore bank charges and other non-ledger items.</p></div><button className="btn btn-ghost btn-sm" onClick={() => setSelectedStatement("")}>Close</button></div>
              <div className="table-wrap"><table>
                <thead><tr><th>Date</th><th>Description</th><th>Reference</th><th className="num">Debit</th><th className="num">Credit</th><th>Status</th><th /></tr></thead>
                <tbody>{bankLines.map((line) => (
                  <tr key={line.id}>
                    <td>{formatDate(line.txn_date)}</td><td>{line.description}</td><td className="mono small">{line.reference ?? "—"}</td>
                    <td className="num">{formatMoney(line.debit)}</td><td className="num">{formatMoney(line.credit)}</td>
                    <td><span className={`badge ${line.status === "matched" ? "badge-success" : line.status === "ignored" ? "badge-neutral" : "badge-warning"}`}>{line.status}{line.matched_type ? ` · ${line.matched_type.replace(/_/g, " ")}` : ""}</span></td>
                    <td>{line.status === "unmatched" && <button className="link small" onClick={async () => { await bankApi.ignore(line.id); setBankLines((await bankApi.lines(selectedStatement)).data); }}>Ignore</button>}</td>
                  </tr>
                ))}</tbody>
              </table></div>
            </section>
          )}
        </>
      )}

      {tab === "invoices" && (
        <section className="card">
          <div className="card-head">
            <div>
              <h3>Invoices</h3>
              <p className="muted">{visibleInvoices.length} invoice{visibleInvoices.length === 1 ? "" : "s"} shown</p>
            </div>
          </div>
          {loading ? (
            <PageLoading label="Loading invoices…" />
          ) : visibleInvoices.length === 0 ? (
            <div className="empty-state">
              <strong>No invoices yet</strong>
              <p>Create an invoice from a delivered order or a manual service line.</p>
              {canCreate && <button className="btn btn-primary" onClick={() => setShowInvoiceForm(true)}>New invoice</button>}
            </div>
          ) : (
            <div className="table-wrap">
              <table>
                <thead>
                  <tr><th>Invoice</th><th>Customer</th><th>Date</th><th>Due</th><th>Status</th><th className="num">Total</th><th className="num">Paid</th><th className="num">Outstanding</th><th /></tr>
                </thead>
                <tbody>
                  {visibleInvoices.map((invoice) => (
                    <tr key={invoice.id} className={invoice.display_status === "overdue" ? "row-overdue" : ""}>
                      <td className="mono">{invoice.invoice_number}</td>
                      <td><strong>{invoice.customer_name}</strong></td>
                      <td>{formatDate(invoice.invoice_date)}</td>
                      <td>{formatDate(invoice.due_date)}</td>
                      <td><span className={`badge ${statusTone(invoice.display_status)}`}>{humanize(invoice.display_status)}</span></td>
                      <td className="num">{formatMoney(invoice.grand_total)}</td>
                      <td className="num">{formatMoney(invoice.amount_paid)}</td>
                      <td className="num">{formatMoney(invoice.outstanding)}</td>
                      <td className="row-actions">
                        <button className="link" onClick={() => void openInvoice(invoice.id)}>View</button>
                        {canCreate && Number(invoice.outstanding) > 0 && invoice.status !== "draft" && invoice.status !== "void" && (
                          <button className="link" onClick={() => { setPayLinkInvoice(invoice); setPayLinkResult(null); }}>Pay link</button>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}

      {tab === "payments" && (
        <CustomerAdvances me={me} customers={customers} />
      )}
      {tab === "payments" && (
        <section className="card">
          <div className="card-head">
            <div>
              <h3>Customer receipts</h3>
              <p className="muted">{receipts.length} receipt{receipts.length === 1 ? "" : "s"}</p>
            </div>
          </div>
          {loading ? (
            <PageLoading label="Loading receipts…" />
          ) : receipts.length === 0 ? (
            <div className="empty-state"><strong>No payments recorded</strong><p>Record a receipt and allocate it to open invoices.</p></div>
          ) : (
            <div className="table-wrap">
              <table>
                <thead><tr><th>Receipt</th><th>Customer</th><th>Date</th><th>Method</th><th>Status</th><th className="num">Amount</th><th className="num">Allocated</th><th className="num">Unallocated</th></tr></thead>
                <tbody>
                  {receipts.map((receipt) => (
                    <tr key={receipt.id}>
                      <td className="mono">{receipt.receipt_number}</td>
                      <td><strong>{receipt.customer_name}</strong></td>
                      <td>{formatDate(receipt.receipt_date)}</td>
                      <td>{methodLabel(receipt.method)}</td>
                      <td><span className={`badge ${statusTone(receipt.status)}`}>{humanize(receipt.status)}</span></td>
                      <td className="num">{formatMoney(receipt.amount)}</td>
                      <td className="num">{formatMoney(receipt.allocated)}</td>
                      <td className="num">{formatMoney(receipt.unallocated)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}

      {tab === "expenses" && (
        <section className="card">
          <div className="card-head">
            <div>
              <h3>Expenses</h3>
              <p className="muted">{expenses.length} expense{expenses.length === 1 ? "" : "s"} · total {formatMoney(expenses.reduce((sum, e) => sum + Number(e.total), 0).toFixed(2))}</p>
            </div>
          </div>
          {!canViewExpenses ? (
            <p className="muted">You do not have permission to view expenses.</p>
          ) : expenses.length === 0 ? (
            <div className="empty-state">
              <strong>No expenses recorded</strong>
              <p>Capture transport, utilities, repairs and other operating costs.</p>
              {canCreateExpense && <button className="btn btn-primary" onClick={() => setShowExpenseForm(true)}>New expense</button>}
            </div>
          ) : (
            <div className="table-wrap">
              <table>
                <thead><tr><th>Expense</th><th>Date</th><th>Category</th><th>Description</th><th>Vendor</th><th>Status</th><th className="num">Total</th><th /></tr></thead>
                <tbody>
                  {expenses.map((expense) => (
                    <tr key={expense.id}>
                      <td className="mono">{expense.expense_number}</td>
                      <td>{formatDate(expense.expense_date)}</td>
                      <td>{expense.category}</td>
                      <td>{expense.description}</td>
                      <td>{expense.vendor ?? "—"}</td>
                      <td><span className={`badge ${statusTone(expense.status)}`}>{humanize(expense.status)}</span></td>
                      <td className="num">{formatMoney(expense.total)}</td>
                      <td className="row-actions">
                        {expense.status === "submitted" && canApproveExpense && (
                          <>
                            <button className="btn btn-ghost btn-sm" onClick={() => void expenseAction(expense, "approve")} disabled={saving}>Approve</button>
                            <button className="btn btn-danger-ghost btn-sm" onClick={() => void expenseAction(expense, "reject")} disabled={saving}>Reject</button>
                          </>
                        )}
                        {expense.status === "approved" && canPostExpense && (
                          <button className="btn btn-primary btn-sm" onClick={() => void expenseAction(expense, "post")} disabled={saving}>Post</button>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}

      {tab === "receivables" && (
        <section className="card">
          <div className="card-head">
            <div>
              <h3>Receivables ageing</h3>
              <p className="muted">Outstanding invoices as of {aging ? formatDate(aging.as_of) : "today"}.</p>
            </div>
          </div>
          {!aging ? (
            <p className="muted">No receivable data available.</p>
          ) : (
            <>
              <div className="kpi-grid">
                <Kpi label="Current" value={formatMoney(aging.buckets.current)} hint="Not yet due" />
                <Kpi label="1–30 days" value={formatMoney(aging.buckets.days_1_30)} hint="Overdue" />
                <Kpi label="31–60 days" value={formatMoney(aging.buckets.days_31_60)} hint="Overdue" />
                <Kpi label="61–90 days" value={formatMoney(aging.buckets.days_61_90)} hint="Overdue" />
                <Kpi label="90+ days" value={formatMoney(aging.buckets.over_90)} hint="Overdue" />
                <Kpi label="Total outstanding" value={formatMoney(aging.buckets.total)} hint="All buckets" />
              </div>
              <div className="table-wrap">
                <table>
                  <thead><tr><th>Customer</th><th className="num">Invoices</th><th className="num">Current</th><th className="num">1–30</th><th className="num">31–60</th><th className="num">61–90</th><th className="num">90+</th><th className="num">Total</th></tr></thead>
                  <tbody>
                    {aging.customers.map((row) => (
                      <tr key={row.customer_id}>
                        <td><strong>{row.customer_name}</strong></td>
                        <td className="num">{row.invoices}</td>
                        <td className="num">{formatMoney(row.current)}</td>
                        <td className="num">{formatMoney(row.days_1_30)}</td>
                        <td className="num">{formatMoney(row.days_31_60)}</td>
                        <td className="num">{formatMoney(row.days_61_90)}</td>
                        <td className="num">{formatMoney(row.over_90)}</td>
                        <td className="num">{formatMoney(row.total)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </>
          )}
        </section>
      )}

      {payLinkInvoice && (
        <div className="modal-overlay" onClick={() => setPayLinkInvoice(null)}>
          <div className="modal-card" role="dialog" aria-modal="true" aria-label="Create payment link" onClick={(event) => event.stopPropagation()}>
            <div className="sheet-head">
              <div>
                <span className="eyebrow">Payment link</span>
                <h3>{payLinkInvoice.invoice_number} · {payLinkInvoice.customer_name}</h3>
                <p className="muted small">Outstanding {formatMoney(payLinkInvoice.outstanding)}</p>
              </div>
              <button className="icon-btn" onClick={() => setPayLinkInvoice(null)} aria-label="Close">×</button>
            </div>
            <form className="sheet-body" onSubmit={createPaymentLink}>
              {!payLinkResult ? (
                <>
                  <label>
                    Provider
                    <select value={payLinkProvider} onChange={(event) => setPayLinkProvider(event.target.value)}>
                      <option value="razorpay">Razorpay</option>
                      <option value="stripe">Stripe</option>
                      <option value="paypal">PayPal</option>
                    </select>
                  </label>
                  <p className="muted small">The provider must be configured and enabled in Settings → Integrations.</p>
                  <div className="form-actions">
                    <button className="btn btn-primary" type="submit" disabled={payLinkBusy}>{payLinkBusy ? "Creating…" : "Create link"}</button>
                    <button className="btn btn-ghost" type="button" onClick={() => setPayLinkInvoice(null)}>Cancel</button>
                  </div>
                </>
              ) : (
                <>
                  <div className="secret-box"><code className="mono">{payLinkResult.checkout_url}</code></div>
                  <div className="form-actions">
                    <a className="btn btn-primary" href={payLinkResult.checkout_url} target="_blank" rel="noreferrer">Open checkout</a>
                    <button className="btn btn-ghost" type="button" onClick={() => void navigator.clipboard.writeText(payLinkResult.checkout_url)}>Copy link</button>
                    <button className="btn btn-ghost" type="button" onClick={() => setPayLinkInvoice(null)}>Done</button>
                  </div>
                </>
              )}
            </form>
          </div>
        </div>
      )}
    </div>
  );

  async function createExpense(event: FormEvent) {
    event.preventDefault();
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const result = await billingExtrasApi.createExpense({ ...expenseForm });
      setNotice(`Expense ${result.data.expense_number} submitted for approval.`);
      setShowExpenseForm(false);
      setExpenseForm({ ...expenseForm, category: "", vendor: "", description: "", amount: "", tax_amount: "0", reference: "", notes: "" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the expense.");
    } finally {
      setSaving(false);
    }
  }

  async function expenseAction(expense: Expense, actionName: "approve" | "post" | "reject") {
    setSaving(true);
    setError(null);
    try {
      const result = await billingExtrasApi.expenseAction(expense.id, actionName);
      setNotice(`Expense ${expense.expense_number} marked ${result.data.status}.`);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update the expense.");
    } finally {
      setSaving(false);
    }
  }

  function updateInvoiceLine(index: number, key: keyof InvoiceLineDraft, value: string) {
    setInvoiceLines(invoiceLines.map((line, i) => (i === index ? { ...line, [key]: value } : line)));
  }
}

function methodLabel(method: string) {
  if (method === "upi") return "UPI";
  return humanize(method);
}

function Kpi({ label, value, hint }: { label: string; value: string; hint: string }) {
  return (
    <div className="kpi">
      <span className="kpi-label">{label}</span>
      <strong className="kpi-value">{value}</strong>
      <span className="kpi-hint">{hint}</span>
    </div>
  );
}
