import { FormEvent, useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { api, ApiError, Customer, CustomerPrice, Me, Product, opsApi } from "./api";

type Props = { me: Me };

const emptyForm = {
  name: "",
  phone: "",
  email: "",
  gstin: "",
  gst_applicable: true,
  credit_limit: "",
  payment_terms_days: "0",
};

type DrawerPanel = "actions" | "settings" | "prices";

export function Customers({ me }: Props) {
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [query, setQuery] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [showForm, setShowForm] = useState(false);
  const [form, setForm] = useState(emptyForm);
  const [saving, setSaving] = useState(false);
  const [warnings, setWarnings] = useState<{ id: string; name: string; code: string; matched_on: string }[]>([]);
  const [savedName, setSavedName] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [selected, setSelected] = useState<Customer | null>(null);
  const [panel, setPanel] = useState<DrawerPanel>("actions");
  const [settingsForm, setSettingsForm] = useState({
    gst_applicable: true,
    credit_limit: "",
    payment_terms_days: "0",
    notes: "",
  });
  const [prices, setPrices] = useState<CustomerPrice[]>([]);
  const [products, setProducts] = useState<Product[]>([]);
  const [priceForm, setPriceForm] = useState({ product_id: "", price: "", min_quantity: "1" });

  const canCreate = me.permissions.includes("customers.create");
  const canEdit = me.permissions.includes("customers.edit");

  useEffect(() => {
    void load();
  }, []);

  useEffect(() => {
    if (!selected) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") closeDrawer();
    };
    document.addEventListener("keydown", onKey);
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = "";
    };
  }, [selected]);

  async function load(q = query) {
    setLoading(true);
    setError(null);
    try {
      const [result, productRes] = await Promise.all([
        api.customers(`?limit=100${q ? `&q=${encodeURIComponent(q)}` : ""}`),
        opsApi.products().catch(() => null),
      ]);
      setCustomers(result.data);
      setProducts(productRes?.data ?? []);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load customers.");
    } finally {
      setLoading(false);
    }
  }

  async function search(event: FormEvent) {
    event.preventDefault();
    await load(query);
  }

  async function create(event: FormEvent) {
    event.preventDefault();
    setSaving(true);
    setError(null);
    setWarnings([]);
    try {
      const result = await api.createCustomer({
        ...form,
        payment_terms_days: Number(form.payment_terms_days) || 0,
        customer_type: "business",
      });
      const found = (result.meta?.warnings as typeof warnings | undefined) ?? [];
      setWarnings(found);
      setSavedName(result.data.name);
      setForm(emptyForm);
      setShowForm(false);
      await load("");
      setQuery("");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the customer.");
    } finally {
      setSaving(false);
    }
  }

  function openCustomer(customer: Customer) {
    setError(null);
    setNotice(null);
    setSelected(customer);
    setPanel("actions");
    setSettingsForm({
      gst_applicable: customer.gst_applicable,
      credit_limit: customer.credit_limit ?? "",
      payment_terms_days: String(customer.payment_terms_days),
      notes: customer.notes ?? "",
    });
    setPrices([]);
  }

  function closeDrawer() {
    setSelected(null);
    setPanel("actions");
    setPrices([]);
    setPriceForm({ product_id: "", price: "", min_quantity: "1" });
  }

  function updateCustomerInList(updated: Customer) {
    setCustomers((current) => current.map((c) => (c.id === updated.id ? updated : c)));
    setSelected(updated);
  }

  async function saveSettings(event: FormEvent) {
    event.preventDefault();
    if (!selected) return;
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const result = await api.updateCustomer(selected.id, {
        version: selected.version,
        gst_applicable: settingsForm.gst_applicable,
        credit_limit: settingsForm.credit_limit,
        payment_terms_days: Number(settingsForm.payment_terms_days) || 0,
        notes: settingsForm.notes,
      });
      updateCustomerInList(result.data);
      setPanel("actions");
      setNotice(`${result.data.name} settings saved.`);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the customer settings.");
    } finally {
      setSaving(false);
    }
  }

  async function archive(customer: Customer) {
    if (customer.status === "active" && !window.confirm(`Archive ${customer.name}? Open orders or receivables will block this.`)) {
      return;
    }
    setError(null);
    setNotice(null);
    try {
      if (customer.status === "active") {
        await api.archiveCustomer(customer.id, "Archived from customer list");
        setNotice(`${customer.name} archived.`);
      } else {
        await api.unarchiveCustomer(customer.id);
        setNotice(`${customer.name} restored.`);
      }
      closeDrawer();
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not update the customer.");
    }
  }

  function openStatement(customer: Customer) {
    window.open(`/api/v1/customers/${customer.id}/statement/pdf`, "_blank");
  }

  async function openPrices() {
    if (!selected) return;
    setPanel("prices");
    setError(null);
    try {
      setPrices((await api.customerPrices(selected.id)).data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load customer prices.");
    }
  }

  async function addPrice(e: FormEvent) {
    e.preventDefault();
    if (!selected) return;
    setError(null);
    try {
      await api.createCustomerPrice(selected.id, priceForm);
      setPrices((await api.customerPrices(selected.id)).data);
      setPriceForm({ product_id: "", price: "", min_quantity: "1" });
      setNotice("Customer price saved.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save the price.");
    }
  }

  async function removePrice(price: CustomerPrice) {
    if (!selected) return;
    try {
      await api.deleteCustomerPrice(selected.id, price.id);
      setPrices((await api.customerPrices(selected.id)).data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not delete the price.");
    }
  }

  return (
    <div className="page-stack">
      <section className="page-toolbar">
        <form className="search" onSubmit={search} role="search">
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search name, code, phone or GSTIN"
            aria-label="Search customers"
          />
          <button className="btn btn-ghost" type="submit">Search</button>
        </form>
        {canCreate && (
          <button className="btn btn-primary" onClick={() => setShowForm((v) => !v)}>
            {showForm ? "Close" : "New customer"}
          </button>
        )}
      </section>

      {error && <div className="alert alert-error" role="alert">{error}</div>}
      {savedName && <div className="alert alert-success">{savedName} was added to your customer list.</div>}

      {warnings.length > 0 && (
        <div className="alert alert-warning" role="status">
          <strong>Possible duplicate.</strong> The new customer was saved, but these existing records look similar:
          <ul>
            {warnings.map((w) => (
              <li key={w.id}>
                {w.name} ({w.code}) — matched on {w.matched_on}
              </li>
            ))}
          </ul>
        </div>
      )}

      {showForm && canCreate && (
        <section className="card">
          <div className="card-head">
            <div>
              <h3>New customer</h3>
              <p className="muted">Quick-create the essentials; addresses and contacts can be added later.</p>
            </div>
          </div>
          <form className="stack" onSubmit={create}>
            <div className="form-grid">
              <label className="span-2">
                Customer name *
                <input
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                  placeholder="Sree Textiles"
                  required
                />
              </label>
              <label>
                Phone
                <input
                  value={form.phone}
                  onChange={(e) => setForm({ ...form, phone: e.target.value })}
                  placeholder="+91…"
                />
              </label>
              <label>
                Email
                <input
                  type="email"
                  value={form.email}
                  onChange={(e) => setForm({ ...form, email: e.target.value })}
                />
              </label>
              <label>
                GSTIN
                <input
                  value={form.gstin}
                  onChange={(e) => setForm({ ...form, gstin: e.target.value.toUpperCase() })}
                  maxLength={15}
                />
              </label>
              <label>
                Credit limit
                <input
                  inputMode="decimal"
                  value={form.credit_limit}
                  onChange={(e) => setForm({ ...form, credit_limit: e.target.value })}
                  placeholder="0.00"
                />
              </label>
              <label>
                Payment terms (days)
                <input
                  type="number"
                  min={0}
                  max={3650}
                  value={form.payment_terms_days}
                  onChange={(e) => setForm({ ...form, payment_terms_days: e.target.value })}
                />
              </label>
              <label className="checkbox span-2">
                <input
                  type="checkbox"
                  checked={form.gst_applicable}
                  onChange={(e) => setForm({ ...form, gst_applicable: e.target.checked })}
                />
                Add GST to this customer's invoices
              </label>
            </div>
            <div className="form-actions">
              <button className="btn btn-primary" type="submit" disabled={saving}>
                {saving ? "Saving…" : "Save customer"}
              </button>
              <button className="btn btn-ghost" type="button" onClick={() => setShowForm(false)}>
                Cancel
              </button>
            </div>
          </form>
        </section>
      )}

      <section className="card">
        <div className="card-head">
          <div>
            <h3>Customer directory</h3>
            <p className="muted">{customers.length} record{customers.length === 1 ? "" : "s"} shown · select a customer to open its actions</p>
          </div>
        </div>

        {loading ? (
          <p className="muted">Loading customers…</p>
        ) : customers.length === 0 ? (
          <div className="empty-state">
            <strong>No customers yet</strong>
            <p>Add your first buyer to start creating orders and invoices.</p>
            {canCreate && <button className="btn btn-primary" onClick={() => setShowForm(true)}>Add customer</button>}
          </div>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Code</th>
                  <th>Customer</th>
                  <th>Contact</th>
                  <th>GSTIN</th>
                  <th className="num">Credit limit</th>
                  <th className="num">Terms</th>
                  <th>Status</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {customers.map((c) => (
                  <tr
                    key={c.id}
                    className="customer-row"
                    tabIndex={0}
                    aria-label={`Open ${c.name}`}
                    onClick={() => openCustomer(c)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" || e.key === " ") {
                        e.preventDefault();
                        openCustomer(c);
                      }
                    }}
                  >
                    <td className="mono">{c.code}</td>
                    <td><strong>{c.name}</strong></td>
                    <td>
                      {c.phone && <div>{c.phone}</div>}
                      {c.email && <div className="muted small">{c.email}</div>}
                      {!c.phone && !c.email && <span className="muted">—</span>}
                    </td>
                    <td className="mono">
                      {c.gstin ?? "—"}
                      {!c.gst_applicable && <span className="badge badge-neutral gst-off">GST off</span>}
                    </td>
                    <td className="num">{c.credit_limit ? formatMoney(c.credit_limit) : "—"}</td>
                    <td className="num">{c.payment_terms_days} days</td>
                    <td>
                      <span className={`badge ${c.status === "active" ? "badge-success" : "badge-neutral"}`}>
                        {c.status}
                      </span>
                    </td>
                    <td className="row-chevron" aria-hidden="true">›</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {notice && <div className="alert alert-success">{notice}</div>}

      {selected && createPortal((
        <>
          <div className="drawer-overlay" onClick={closeDrawer} />
          <aside className="customer-drawer" role="dialog" aria-modal="true" aria-label={`${selected.name} actions`}>
            <div className="drawer-head">
              <div>
                <span className="eyebrow">Customer · {selected.code}</span>
                <h3>{selected.name}</h3>
                <div className="drawer-badges">
                  <span className={`badge ${selected.status === "active" ? "badge-success" : "badge-neutral"}`}>{selected.status}</span>
                  <span className={`badge ${selected.gst_applicable ? "badge-info" : "badge-neutral"}`}>
                    {selected.gst_applicable ? "GST applied" : "GST not applied"}
                  </span>
                </div>
              </div>
              <button className="icon-btn" onClick={closeDrawer} aria-label="Close">×</button>
            </div>

            <div className="drawer-body">
              {panel === "actions" && (
                <>
                  <dl className="drawer-detail">
                    <dt>Contact</dt>
                    <dd>{selected.phone || "—"}</dd>
                    <dt>Email</dt>
                    <dd>{selected.email || "—"}</dd>
                    <dt>GSTIN</dt>
                    <dd className="mono">{selected.gstin || "—"}</dd>
                    <dt>Credit limit</dt>
                    <dd>{selected.credit_limit ? formatMoney(selected.credit_limit) : "—"}</dd>
                    <dt>Payment terms</dt>
                    <dd>{selected.payment_terms_days} days</dd>
                    <dt>Billing GST</dt>
                    <dd>{selected.gst_applicable ? "Added to invoices" : "Not added to invoices"}</dd>
                  </dl>

                  <div className="drawer-actions">
                    {canEdit && (
                      <button className="drawer-action" onClick={() => setPanel("settings")}>
                        <span className="quick-action-icon">⚙</span>
                        <span><strong>Settings</strong><small>GST, credit limit, payment terms and notes</small></span>
                      </button>
                    )}
                    <button className="drawer-action" onClick={() => openStatement(selected)}>
                      <span className="quick-action-icon">▤</span>
                      <span><strong>Statement</strong><small>Open the customer statement PDF</small></span>
                    </button>
                    <button className="drawer-action" onClick={() => void openPrices()}>
                      <span className="quick-action-icon">₹</span>
                      <span><strong>Prices</strong><small>Customer-specific product rates</small></span>
                    </button>
                    {canCreate && (
                      <button className="drawer-action danger" onClick={() => void archive(selected)}>
                        <span className="quick-action-icon">⌫</span>
                        <span>
                          <strong>{selected.status === "active" ? "Archive" : "Restore"}</strong>
                          <small>{selected.status === "active" ? "Hide this customer from active lists" : "Bring this customer back"}</small>
                        </span>
                      </button>
                    )}
                  </div>
                </>
              )}

              {panel === "settings" && (
                <form className="drawer-panel" onSubmit={saveSettings}>
                  <div className="drawer-panel-head">
                    <button className="link" type="button" onClick={() => setPanel("actions")}>‹ Back</button>
                    <h4>Customer settings</h4>
                  </div>
                  <label className="checkbox">
                    <input
                      type="checkbox"
                      checked={settingsForm.gst_applicable}
                      onChange={(e) => setSettingsForm({ ...settingsForm, gst_applicable: e.target.checked })}
                    />
                    Add GST to this customer's invoices
                  </label>
                  <p className="muted small">When off, invoices and credit notes for this customer are billed without GST, even if a line has a tax rate.</p>
                  <label>
                    Credit limit
                    <input
                      inputMode="decimal"
                      value={settingsForm.credit_limit}
                      onChange={(e) => setSettingsForm({ ...settingsForm, credit_limit: e.target.value })}
                      placeholder="0.00"
                    />
                  </label>
                  <label>
                    Payment terms (days)
                    <input
                      type="number"
                      min={0}
                      max={3650}
                      value={settingsForm.payment_terms_days}
                      onChange={(e) => setSettingsForm({ ...settingsForm, payment_terms_days: e.target.value })}
                    />
                  </label>
                  <label>
                    Notes
                    <textarea
                      rows={3}
                      value={settingsForm.notes}
                      onChange={(e) => setSettingsForm({ ...settingsForm, notes: e.target.value })}
                    />
                  </label>
                  <div className="form-actions">
                    <button className="btn btn-primary" type="submit" disabled={saving}>{saving ? "Saving…" : "Save settings"}</button>
                    <button className="btn btn-ghost" type="button" onClick={() => setPanel("actions")}>Cancel</button>
                  </div>
                </form>
              )}

              {panel === "prices" && (
                <div className="drawer-panel">
                  <div className="drawer-panel-head">
                    <button className="link" type="button" onClick={() => setPanel("actions")}>‹ Back</button>
                    <h4>Customer prices</h4>
                  </div>
                  <form className="stack" onSubmit={addPrice}>
                    <label>
                      Product
                      <select value={priceForm.product_id} onChange={(e) => setPriceForm({ ...priceForm, product_id: e.target.value })} required>
                        <option value="">Select a product</option>
                        {products.map((product) => <option key={product.id} value={product.id}>{product.sku} · {product.name}</option>)}
                      </select>
                    </label>
                    <div className="form-grid">
                      <label>
                        Price
                        <input value={priceForm.price} onChange={(e) => setPriceForm({ ...priceForm, price: e.target.value })} required />
                      </label>
                      <label>
                        Min quantity
                        <input value={priceForm.min_quantity} onChange={(e) => setPriceForm({ ...priceForm, min_quantity: e.target.value })} />
                      </label>
                    </div>
                    <button className="btn btn-primary" type="submit">Save price</button>
                  </form>
                  {prices.length === 0 ? <p className="muted">No customer-specific prices.</p> : (
                    <div className="table-wrap">
                      <table>
                        <thead><tr><th>Product</th><th className="num">Min qty</th><th className="num">Price</th><th /></tr></thead>
                        <tbody>
                          {prices.map((price) => (
                            <tr key={price.id}>
                              <td><strong>{price.product_name}</strong><span className="muted small"> · {price.product_sku}</span></td>
                              <td className="num">{Number(price.min_quantity)}</td>
                              <td className="num">{formatMoney(price.price)}</td>
                              <td className="row-actions"><button className="link" onClick={() => void removePrice(price)}>Delete</button></td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </div>
              )}
            </div>
          </aside>
        </>
      ), document.body)}
    </div>
  );
}

function formatMoney(value: string) {
  const n = Number(value);
  return Number.isFinite(n)
    ? n.toLocaleString("en-IN", { style: "currency", currency: "INR", maximumFractionDigits: 2 })
    : value;
}
