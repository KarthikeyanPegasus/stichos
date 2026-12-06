import { FormEvent, useEffect, useState } from "react";
import { PageLoading, PageError, PageEmpty } from "./PageState";
import { createPortal } from "react-dom";
import { api, ApiError, Customer, CustomerAddress, CustomerCommunication, CustomerContact, CustomerPrice, Me, Product, opsApi } from "./api";
import { formatDate, humanize, todayISO } from "./format";

type Props = { me: Me; focusCustomerID?: string; onFocusHandled?: () => void };

const emptyForm = {
  name: "",
  phone: "",
  email: "",
  gstin: "",
  gst_applicable: true,
  credit_limit: "",
  payment_terms_days: "0",
};

type DrawerPanel = "actions" | "settings" | "prices" | "profile";

export function Customers({ me, focusCustomerID, onFocusHandled }: Props) {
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
  const [addresses, setAddresses] = useState<CustomerAddress[]>([]);
  const [contacts, setContacts] = useState<CustomerContact[]>([]);
  const [communications, setCommunications] = useState<CustomerCommunication[]>([]);
  const [addressForm, setAddressForm] = useState({ address_type: "billing", line1: "", city: "", state_code: "", postal_code: "", is_default: false });
  const [contactForm, setContactForm] = useState({ name: "", designation: "", phone: "", email: "", is_primary: false });
  const [commForm, setCommForm] = useState({ channel: "call", direction: "outbound", subject: "", body: "", occurred_at: todayISO(), follow_up_at: "" });

  const canCreate = me.permissions.includes("customers.create");
  const canEdit = me.permissions.includes("customers.edit");

  useEffect(() => {
    void load();
  }, []);

  useEffect(() => {
    if (!focusCustomerID) return;
    let active = true;
    api.customer(focusCustomerID)
      .then((result) => {
        if (active) openCustomer(result.data);
      })
      .catch((err) => {
        if (active) setError(err instanceof ApiError ? err.message : "Could not open the customer.");
      })
      .finally(() => {
        if (active) onFocusHandled?.();
      });
    return () => { active = false; };
  }, [focusCustomerID]);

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

  async function openProfile() {
    if (!selected) return;
    setPanel("profile"); setError(null);
    try {
      const [addressRes, contactRes, commRes] = await Promise.all([
        api.customerAddresses(selected.id),
        api.customerContacts(selected.id),
        api.customerCommunications(selected.id),
      ]);
      setAddresses(addressRes.data); setContacts(contactRes.data); setCommunications(commRes.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load the customer profile.");
    }
  }

  async function addAddress(event: FormEvent) {
    event.preventDefault();
    if (!selected) return;
    setError(null);
    try {
      await api.createCustomerAddress(selected.id, addressForm);
      setAddressForm({ address_type: "billing", line1: "", city: "", state_code: "", postal_code: "", is_default: false });
      setAddresses((await api.customerAddresses(selected.id)).data);
      setNotice("Address added.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the address.");
    }
  }

  async function addContact(event: FormEvent) {
    event.preventDefault();
    if (!selected) return;
    setError(null);
    try {
      await api.createCustomerContact(selected.id, contactForm);
      setContactForm({ name: "", designation: "", phone: "", email: "", is_primary: false });
      setContacts((await api.customerContacts(selected.id)).data);
      setNotice("Contact added.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not add the contact.");
    }
  }

  async function logCommunication(event: FormEvent) {
    event.preventDefault();
    if (!selected) return;
    setError(null);
    try {
      await api.createCustomerCommunication(selected.id, commForm);
      setCommForm({ ...commForm, subject: "", body: "", follow_up_at: "" });
      setCommunications((await api.customerCommunications(selected.id)).data);
      setNotice("Communication logged.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not log the communication.");
    }
  }

  async function completeFollowUp(item: CustomerCommunication) {
    if (!selected) return;
    try {
      await api.updateCustomerCommunication(selected.id, item.id, { follow_up_done: true });
      setCommunications((await api.customerCommunications(selected.id)).data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not complete the follow-up.");
    }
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

      {error && <PageError message={error} />}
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
          <PageLoading label="Loading customers…" />
        ) : customers.length === 0 ? (
          <PageEmpty title="No customers yet"
            description="Add your first buyer to start creating orders and invoices."
            action={canCreate ? <button className="btn btn-primary" onClick={() => setShowForm(true)}>Add customer</button> : undefined} />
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
                    <button className="drawer-action" onClick={() => void openProfile()}>
                      <span className="quick-action-icon">☰</span>
                      <span><strong>Profile</strong><small>Addresses, contacts and communication history</small></span>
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

              {panel === "profile" && (
                <div className="drawer-panel">
                  <div className="drawer-panel-head">
                    <button className="link" type="button" onClick={() => setPanel("actions")}>‹ Back</button>
                    <h4>Customer profile</h4>
                  </div>

                  <div className="subsection">
                    <h5>Addresses</h5>
                    {addresses.length === 0 ? <p className="muted small">No addresses yet.</p> : (
                      <ul className="compact-list">{addresses.map((address) => (
                        <li key={address.id}>
                          <div><strong>{humanize(address.address_type)}{address.is_default ? " · default" : ""}</strong><span className="muted small"> · {address.line1}{address.city ? `, ${address.city}` : ""}</span></div>
                          {canEdit && <button className="link small" onClick={async () => { await api.deleteCustomerAddress(selected.id, address.id); setAddresses((await api.customerAddresses(selected.id)).data); }}>Remove</button>}
                        </li>
                      ))}</ul>
                    )}
                    {canEdit && (
                      <form className="stack" onSubmit={addAddress}>
                        <div className="form-grid">
                          <label>Type<select value={addressForm.address_type} onChange={(event) => setAddressForm({ ...addressForm, address_type: event.target.value })}><option value="billing">Billing</option><option value="shipping">Shipping</option><option value="other">Other</option></select></label>
                          <label>Line 1<input value={addressForm.line1} onChange={(event) => setAddressForm({ ...addressForm, line1: event.target.value })} required /></label>
                          <label>City<input value={addressForm.city} onChange={(event) => setAddressForm({ ...addressForm, city: event.target.value })} /></label>
                          <label>State code<input value={addressForm.state_code} onChange={(event) => setAddressForm({ ...addressForm, state_code: event.target.value })} maxLength={2} /></label>
                          <label>Postal code<input value={addressForm.postal_code} onChange={(event) => setAddressForm({ ...addressForm, postal_code: event.target.value })} /></label>
                          <label className="checkbox"><input type="checkbox" checked={addressForm.is_default} onChange={(event) => setAddressForm({ ...addressForm, is_default: event.target.checked })} /> Default for this type</label>
                        </div>
                        <div className="form-actions"><button className="btn btn-ghost btn-sm" type="submit">Add address</button></div>
                      </form>
                    )}
                  </div>

                  <div className="subsection">
                    <h5>Contacts</h5>
                    {contacts.length === 0 ? <p className="muted small">No contacts yet.</p> : (
                      <ul className="compact-list">{contacts.map((contact) => (
                        <li key={contact.id}>
                          <div><strong>{contact.name}{contact.is_primary ? " · primary" : ""}</strong><span className="muted small"> · {contact.designation || "—"} · {contact.email || contact.phone || "no contact detail"}</span></div>
                          {canEdit && <button className="link small" onClick={async () => { await api.deleteCustomerContact(selected.id, contact.id); setContacts((await api.customerContacts(selected.id)).data); }}>Remove</button>}
                        </li>
                      ))}</ul>
                    )}
                    {canEdit && (
                      <form className="stack" onSubmit={addContact}>
                        <div className="form-grid">
                          <label>Name<input value={contactForm.name} onChange={(event) => setContactForm({ ...contactForm, name: event.target.value })} required /></label>
                          <label>Designation<input value={contactForm.designation} onChange={(event) => setContactForm({ ...contactForm, designation: event.target.value })} /></label>
                          <label>Phone<input value={contactForm.phone} onChange={(event) => setContactForm({ ...contactForm, phone: event.target.value })} /></label>
                          <label>Email<input type="email" value={contactForm.email} onChange={(event) => setContactForm({ ...contactForm, email: event.target.value })} /></label>
                          <label className="checkbox"><input type="checkbox" checked={contactForm.is_primary} onChange={(event) => setContactForm({ ...contactForm, is_primary: event.target.checked })} /> Primary contact</label>
                        </div>
                        <div className="form-actions"><button className="btn btn-ghost btn-sm" type="submit">Add contact</button></div>
                      </form>
                    )}
                  </div>

                  <div className="subsection">
                    <h5>Communication log</h5>
                    {communications.length === 0 ? <p className="muted small">No communications logged.</p> : (
                      <ul className="compact-list">{communications.map((item) => (
                        <li key={item.id}>
                          <div><strong>{humanize(item.channel)} · {humanize(item.direction)}</strong><span className="muted small"> · {formatDate(item.occurred_at.slice(0, 10))}{item.subject ? ` · ${item.subject}` : ""}</span>{item.body && <div className="muted small">{item.body}</div>}</div>
                          {item.follow_up_at && !item.follow_up_done && (
                            <button className="link small" onClick={() => void completeFollowUp(item)}>Follow up {formatDate(item.follow_up_at!.slice(0, 10))}</button>
                          )}
                        </li>
                      ))}</ul>
                    )}
                    {canEdit && (
                      <form className="stack" onSubmit={logCommunication}>
                        <div className="form-grid">
                          <label>Channel<select value={commForm.channel} onChange={(event) => setCommForm({ ...commForm, channel: event.target.value })}><option value="call">Call</option><option value="email">Email</option><option value="whatsapp">WhatsApp</option><option value="meeting">Meeting</option><option value="note">Note</option></select></label>
                          <label>Direction<select value={commForm.direction} onChange={(event) => setCommForm({ ...commForm, direction: event.target.value })}><option value="outbound">Outbound</option><option value="inbound">Inbound</option></select></label>
                          <label>Date<input type="date" value={commForm.occurred_at} onChange={(event) => setCommForm({ ...commForm, occurred_at: event.target.value })} /></label>
                          <label>Follow up<input type="date" value={commForm.follow_up_at} onChange={(event) => setCommForm({ ...commForm, follow_up_at: event.target.value })} /></label>
                          <label className="span-2">Subject<input value={commForm.subject} onChange={(event) => setCommForm({ ...commForm, subject: event.target.value })} /></label>
                          <label className="span-2">Notes<textarea rows={2} value={commForm.body} onChange={(event) => setCommForm({ ...commForm, body: event.target.value })} /></label>
                        </div>
                        <div className="form-actions"><button className="btn btn-ghost btn-sm" type="submit">Log communication</button></div>
                      </form>
                    )}
                  </div>
                </div>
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
