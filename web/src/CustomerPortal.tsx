import { FormEvent, useEffect, useState } from "react";
import { ApiError, BuyerNotification, CustomerAccount, CustomerOrderDetail, CustomerOrderSummary, PublicStorefront, TeamData, storefrontApi } from "./api";
import { formatMoney } from "./format";
import { sewioMark } from "./assets";
import { siteURL } from "./host";

type Props = {
  store: PublicStorefront;
  account: CustomerAccount | null;
  initialView?: "login" | "register" | "orders";
  initialResetToken?: string;
  initialInviteToken?: string;
  onAccountChange: (account: CustomerAccount | null) => void;
  onClose: () => void;
};

type View = "login" | "register" | "forgot" | "reset" | "invite" | "orders" | "detail" | "notifications" | "team" | "profile";

const statusMeta: Record<string, { label: string; tone: string }> = {
  draft: { label: "Awaiting confirmation", tone: "pending" },
  confirmed: { label: "Confirmed", tone: "open" },
  in_production: { label: "In production", tone: "progress" },
  ready_to_dispatch: { label: "Ready to dispatch", tone: "progress" },
  partially_delivered: { label: "Partially delivered", tone: "progress" },
  delivered: { label: "Delivered", tone: "done" },
  cancelled: { label: "Cancelled", tone: "muted" },
  closed: { label: "Closed", tone: "muted" },
};

export function CustomerPortal({ store, account, initialView, initialResetToken, initialInviteToken, onAccountChange, onClose }: Props) {
  const [current, setCurrent] = useState<CustomerAccount | null>(account);
  const [view, setView] = useState<View>(
    initialResetToken ? "reset" : initialInviteToken ? "invite" : account ? "orders" : initialView ?? "login"
  );
  const [orders, setOrders] = useState<CustomerOrderSummary[]>([]);
  const [selected, setSelected] = useState<CustomerOrderDetail | null>(null);
  const [loading, setLoading] = useState(Boolean(account));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [form, setForm] = useState({ email: "", password: "", name: "", company: "", phone: "" });
  const [resetToken, setResetToken] = useState(initialResetToken ?? "");
  const [newPassword, setNewPassword] = useState("");
  const [notifications, setNotifications] = useState<BuyerNotification[]>([]);
  const [team, setTeam] = useState<TeamData | null>(null);
  const [inviteForm, setInviteForm] = useState({ email: "", display_name: "", role: "buyer", token: initialInviteToken ?? "", name: "", password: "" });
  const [inviteToken, setInviteToken] = useState("");
  const [depositBusy, setDepositBusy] = useState(false);
  const [profile, setProfile] = useState({
    display_name: account?.display_name ?? "",
    phone: account?.phone ?? "",
  });

  useEffect(() => {
    if (!current) return;
    setProfile({ display_name: current.display_name, phone: current.phone });
    void loadOrders();
    void loadNotifications();
    void loadTeam();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [current?.id]);

  async function loadOrders() {
    setLoading(true);
    setError(null);
    try {
      const result = await storefrontApi.accountOrders(store.slug);
      setOrders(result.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load your orders.");
    } finally {
      setLoading(false);
    }
  }

  async function loadNotifications() {
    try {
      const result = await storefrontApi.notifications(store.slug);
      setNotifications(result.data);
    } catch { /* not fatal */ }
  }

  async function loadTeam() {
    try {
      const result = await storefrontApi.team(store.slug);
      setTeam(result.data);
    } catch { /* not fatal */ }
  }

  async function markAllRead() {
    await storefrontApi.markNotificationsRead(store.slug).catch(() => undefined);
    setNotifications((current) => current.map((item) => ({ ...item, read_at: item.read_at ?? new Date().toISOString() })));
  }

  async function inviteMember(event: FormEvent) {
    event.preventDefault();
    setBusy(true); setError(null); setInviteToken("");
    try {
      const result = await storefrontApi.inviteMember(store.slug, inviteForm);
      setInviteToken(result.data.invite_token ?? "");
      setNotice(result.data.invite_token
        ? "Invitation created. Share the code below with your teammate."
        : "Invitation created.");
      setInviteForm({ ...inviteForm, email: "", display_name: "" });
      await loadTeam();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the invitation.");
    } finally { setBusy(false); }
  }

  async function acceptInvite(event: FormEvent) {
    event.preventDefault();
    setBusy(true); setError(null);
    try {
      const result = await storefrontApi.acceptInvite(store.slug, {
        token: inviteForm.token.trim(), name: inviteForm.name.trim(), password: inviteForm.password,
      });
      applyAccount(result.data);
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not accept the invitation.");
    } finally { setBusy(false); }
  }

  async function resendInvite(inviteID: string) {
    setBusy(true); setError(null);
    try {
      const result = await storefrontApi.resendInvite(store.slug, inviteID);
      setInviteToken(result.data.invite_token ?? "");
      setNotice(result.data.invite_token
        ? "Invitation resent. Share the new code below with your teammate."
        : "Invitation resent.");
      await loadTeam();
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not resend the invitation.");
    } finally { setBusy(false); }
  }

  async function revokeInvite(inviteID: string) {
    if (!window.confirm("Revoke this invitation?")) return;
    setBusy(true); setError(null);
    try { await storefrontApi.revokeInvite(store.slug, inviteID); await loadTeam(); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Could not revoke the invitation."); }
    finally { setBusy(false); }
  }

  async function changeRole(memberID: string, role: string) {
    setBusy(true);
    try {
      await storefrontApi.updateMember(store.slug, memberID, role);
      await loadTeam();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not update the role.");
    } finally { setBusy(false); }
  }

  async function removeMember(memberID: string) {
    if (!window.confirm("Remove this teammate's access?")) return;
    setBusy(true);
    try {
      await storefrontApi.removeMember(store.slug, memberID);
      await loadTeam();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not remove the teammate.");
    } finally { setBusy(false); }
  }

  async function payDeposit(orderID: string) {
    setDepositBusy(true); setError(null);
    try {
      const result = await storefrontApi.depositLink(store.slug, orderID);
      window.open(result.data.checkout_url, "_blank", "noopener,noreferrer");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the deposit link.");
    } finally { setDepositBusy(false); }
  }

  function applyAccount(next: CustomerAccount | null) {
    setCurrent(next);
    onAccountChange(next);
    if (next) {
      setView("orders");
      setNotice(null);
    } else {
      setView("login");
    }
  }

  async function submitAuth(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const result = view === "register"
        ? await storefrontApi.register(store.slug, {
          name: form.name.trim(),
          email: form.email.trim(),
          password: form.password,
          phone: form.phone.trim(),
          company: form.company.trim(),
        })
        : await storefrontApi.login(store.slug, form.email.trim(), form.password);
      applyAccount(result.data);
      setForm({ email: "", password: "", name: "", company: "", phone: "" });
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not sign in.");
    } finally {
      setBusy(false);
    }
  }

  async function signOut() {
    await storefrontApi.logout(store.slug).catch(() => undefined);
    applyAccount(null);
    setOrders([]);
    setSelected(null);
  }

  async function openOrder(orderID: string) {
    setBusy(true);
    setError(null);
    try {
      const result = await storefrontApi.accountOrder(store.slug, orderID);
      setSelected(result.data);
      setView("detail");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load that order.");
    } finally {
      setBusy(false);
    }
  }

  async function requestReset(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const result = await storefrontApi.forgotPassword(store.slug, form.email.trim());
      if (result.data.reset_token) {
        setResetToken(result.data.reset_token);
        setView("reset");
      } else {
        setNotice("If an account exists for that email, a reset link has been sent.");
        setView("login");
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not start the reset.");
    } finally {
      setBusy(false);
    }
  }

  async function completeReset(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await storefrontApi.resetPassword(store.slug, resetToken, newPassword);
      setNewPassword("");
      setResetToken("");
      setView("login");
      setNotice("Password updated. Sign in with your new password.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not reset the password.");
    } finally {
      setBusy(false);
    }
  }

  async function deleteAccount() {
    if (!window.confirm("Delete your account? You will no longer be able to sign in. Your order history stays with the supplier for their accounting records.")) {
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await storefrontApi.deleteAccount(store.slug);
      applyAccount(null);
      setNotice("Your account has been deleted. You can create a new one at any time.");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not delete your account.");
    } finally {
      setBusy(false);
    }
  }

  async function saveProfile(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const result = await storefrontApi.updateAccount(store.slug, {
        display_name: profile.display_name.trim(),
        phone: profile.phone.trim(),
      });
      applyAccount(result.data);
      setView("orders");
      setNotice("Profile updated.");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not save your profile.");
    } finally {
      setBusy(false);
    }
  }

  const status = (value: string) => statusMeta[value] ?? { label: value.replace(/_/g, " "), tone: "open" };

  return (
    <div className="sf-portal">
      <header className="sf-portal-head">
        <button type="button" className="sf-portal-back" onClick={onClose}>← Back to catalogue</button>
        <div className="sf-portal-brand">
          {store.logo_url ? <img src={store.logo_url} alt="" /> : <span className="sf-mark">{store.business_name.slice(0, 1)}</span>}
          <div><strong>{store.business_name}</strong><small>Customer account</small></div>
        </div>
        {current && (
          <button type="button" className="sf-portal-signout" onClick={() => void signOut()}>Sign out</button>
        )}
      </header>

      {!current ? (
        <div className="sf-auth-wrap">
          <div className="sf-auth-card">
            {(view === "login" || view === "register") && (
              <div className="sf-auth-tabs">
                <button type="button" className={view === "login" ? "active" : ""} onClick={() => { setView("login"); setError(null); }}>Sign in</button>
                <button type="button" className={view === "register" ? "active" : ""} onClick={() => { setView("register"); setError(null); }}>Create account</button>
              </div>
            )}
            <h1>
              {view === "register" ? "Create your account"
                : view === "forgot" ? "Reset your password"
                  : view === "reset" ? "Choose a new password"
                    : view === "invite" ? "Accept your invitation"
                      : "Welcome back"}
            </h1>
            <p>
              {view === "register"
                ? "Track every order you place, see production status and keep your contact details in one place."
                : view === "forgot"
                  ? "Enter the email you use for this supplier and we will start a reset."
                  : view === "reset"
                    ? "Set a new password for your buyer account."
                    : view === "invite"
                      ? "Enter the code from your teammate and choose a password."
                      : "Sign in to see your previous orders, current status and delivery dates."}
            </p>
            {error && <div className="sf-portal-alert" role="alert">{error}</div>}
            {notice && <div className="sf-portal-notice" role="status">{notice}</div>}
            {view === "forgot" ? (
              <form onSubmit={requestReset} className="sf-auth-form">
                <label>Email<input type="email" value={form.email} onChange={(event) => setForm({ ...form, email: event.target.value })} required autoComplete="email" /></label>
                <button type="submit" className="sf-button" disabled={busy}>{busy ? "Please wait…" : "Send reset link"}</button>
              </form>
            ) : view === "reset" ? (
              <form onSubmit={completeReset} className="sf-auth-form">
                <label>New password<input type="password" value={newPassword} onChange={(event) => setNewPassword(event.target.value)} required minLength={8} autoComplete="new-password" /></label>
                <button type="submit" className="sf-button" disabled={busy}>{busy ? "Please wait…" : "Update password"}</button>
              </form>
            ) : view === "invite" ? (
              <form onSubmit={acceptInvite} className="sf-auth-form">
                <label>Invite code<input value={inviteForm.token} onChange={(event) => setInviteForm({ ...inviteForm, token: event.target.value })} required /></label>
                <label>Your name<input value={inviteForm.name} onChange={(event) => setInviteForm({ ...inviteForm, name: event.target.value })} placeholder="Optional" /></label>
                <label>Choose a password<input type="password" value={inviteForm.password} onChange={(event) => setInviteForm({ ...inviteForm, password: event.target.value })} required minLength={8} autoComplete="new-password" /></label>
                <button type="submit" className="sf-button" disabled={busy}>{busy ? "Please wait…" : "Join the account"}</button>
              </form>
            ) : (
              <form onSubmit={submitAuth} className="sf-auth-form">
                {view === "register" && (
                  <>
                    <label>Your name<input value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} required autoComplete="name" /></label>
                    <label>Company<input value={form.company} onChange={(event) => setForm({ ...form, company: event.target.value })} placeholder="Optional" autoComplete="organization" /></label>
                  </>
                )}
                <label>Email<input type="email" value={form.email} onChange={(event) => setForm({ ...form, email: event.target.value })} required autoComplete="email" /></label>
                <label>Password<input type="password" value={form.password} onChange={(event) => setForm({ ...form, password: event.target.value })} required minLength={8} autoComplete={view === "register" ? "new-password" : "current-password"} /></label>
                {view === "register" && (
                  <label>Phone<input value={form.phone} onChange={(event) => setForm({ ...form, phone: event.target.value })} placeholder="Optional" autoComplete="tel" /></label>
                )}
                <button type="submit" className="sf-button" disabled={busy}>
                  {busy ? "Please wait…" : view === "register" ? "Create account" : "Sign in"}
                </button>
              </form>
            )}
            <p className="sf-auth-switch">
              {view === "register" && <>Already have an account? <button type="button" onClick={() => setView("login")}>Sign in</button></>}
              {view === "login" && <><button type="button" onClick={() => { setView("forgot"); setError(null); }}>Forgot password?</button> · New here? <button type="button" onClick={() => setView("register")}>Create an account</button> · <button type="button" onClick={() => { setView("invite"); setError(null); }}>Have an invite code?</button></>}
              {view === "forgot" && <button type="button" onClick={() => setView("login")}>← Back to sign in</button>}
              {view === "reset" && <button type="button" onClick={() => setView("login")}>← Back to sign in</button>}
              {view === "invite" && <button type="button" onClick={() => setView("login")}>← Back to sign in</button>}
            </p>
            <p className="sf-auth-note">
              Your account is specific to {store.business_name}. Orders placed while signed in appear here automatically.
            </p>
          </div>
        </div>
      ) : (
        <div className="sf-portal-body">
          <aside className="sf-portal-nav">
            <div className="sf-portal-identity">
              <span className="sf-portal-avatar">{current.display_name.slice(0, 1).toUpperCase()}</span>
              <div><strong>{current.display_name}</strong><small>{current.email}</small></div>
            </div>
            <nav>
              <button type="button" className={view === "orders" || view === "detail" ? "active" : ""} onClick={() => setView("orders")}>Previous orders</button>
              <button type="button" className={view === "notifications" ? "active" : ""} onClick={() => setView("notifications")}>
                Notifications {notifications.filter((item) => !item.read_at).length > 0 && <em>{notifications.filter((item) => !item.read_at).length}</em>}
              </button>
              <button type="button" className={view === "team" ? "active" : ""} onClick={() => setView("team")}>Team</button>
              <button type="button" className={view === "profile" ? "active" : ""} onClick={() => { setView("profile"); setError(null); }}>Profile</button>
              <button type="button" onClick={() => void signOut()}>Sign out</button>
            </nav>
            <dl className="sf-portal-stats">
              <div><dt>Orders</dt><dd>{current.order_count}</dd></div>
              <div><dt>Open</dt><dd>{current.open_orders}</dd></div>
              <div><dt>Value</dt><dd>{formatMoney(current.total_value, store.currency)}</dd></div>
            </dl>
          </aside>

          <section className="sf-portal-main">
            {error && <div className="sf-portal-alert" role="alert">{error}</div>}
            {notice && <div className="sf-portal-notice" role="status">{notice}</div>}

            {view === "orders" && (
              <>
                <div className="sf-portal-title">
                  <div>
                    <span className="sf-eyebrow">Your account</span>
                    <h1>Previous orders</h1>
                    <p>{current.customer_name} · {current.customer_code}</p>
                  </div>
                  <button type="button" className="sf-button" onClick={onClose}>Start a new order</button>
                </div>
                {loading ? (
                  <p className="sf-muted">Loading your orders…</p>
                ) : orders.length === 0 ? (
                  <div className="sf-portal-empty">
                    <h2>No orders yet</h2>
                    <p>When you send an order from the catalogue, it will appear here with its status.</p>
                    <button type="button" className="sf-button" onClick={onClose}>Browse the catalogue</button>
                  </div>
                ) : (
                  <ul className="sf-order-list">
                    {orders.map((order) => {
                      const meta = status(order.status);
                      return (
                        <li key={order.id}>
                          <button type="button" className="sf-order-row" onClick={() => void openOrder(order.id)}>
                            <div className="sf-order-row-main">
                              <strong>{order.order_number}</strong>
                              <small>
                                Placed {formatDate(order.created_at.slice(0, 10))} · {order.line_count} line{order.line_count === 1 ? "" : "s"}
                              </small>
                            </div>
                            <div className="sf-order-row-meta">
                              <span className={`sf-status sf-status-${meta.tone}`}>{meta.label}</span>
                              <small>Due {formatDate(order.promised_delivery_date)}</small>
                            </div>
                            <div className="sf-order-row-total">
                              <strong>{formatMoney(order.grand_total, order.currency)}</strong>
                              <span>View →</span>
                            </div>
                          </button>
                        </li>
                      );
                    })}
                  </ul>
                )}
              </>
            )}

            {view === "detail" && selected && (
              <>
                <div className="sf-portal-title">
                  <div>
                    <button type="button" className="sf-portal-back" onClick={() => { setView("orders"); setSelected(null); }}>← All orders</button>
                    <h1>{selected.order_number}</h1>
                    <p>Placed {formatDate(selected.created_at.slice(0, 10))}</p>
                  </div>
                  <span className={`sf-status sf-status-${status(selected.status).tone}`}>{status(selected.status).label}</span>
                </div>
                <div className="sf-detail-grid">
                  <div className="sf-detail-card">
                    <small>Status</small>
                    <strong>{status(selected.status).label}</strong>
                    <span>We will update this as the order moves through production and dispatch.</span>
                  </div>
                  <div className="sf-detail-card">
                    <small>Promised delivery</small>
                    <strong>{formatDate(selected.promised_delivery_date)}</strong>
                    <span>Requested {formatDate(selected.received_date)}</span>
                  </div>
                  <div className="sf-detail-card">
                    <small>Order value</small>
                    <strong>{formatMoney(selected.grand_total, selected.currency)}</strong>
                    <span>Including {formatMoney(selected.tax_total, selected.currency)} tax</span>
                  </div>
                </div>
                <div className="sf-detail-lines">
                  <table>
                    <thead><tr><th>Item</th><th>Quantity</th><th>Rate</th><th>Line total</th></tr></thead>
                    <tbody>
                      {selected.lines.map((line) => (
                        <tr key={line.id}>
                          <td>{line.description}</td>
                          <td>{Number(line.quantity).toLocaleString("en-IN")} {line.unit}</td>
                          <td>{formatMoney(line.unit_rate, selected.currency)}</td>
                          <td>{formatMoney(line.line_total, selected.currency)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
                {(selected.gsm || selected.mill_name || selected.yarn_thickness_counts) && (
                  <dl className="sf-detail-spec">
                    {selected.gsm && <div><dt>GSM</dt><dd>{selected.gsm}</dd></div>}
                    {selected.mill_name && <div><dt>Mill</dt><dd>{selected.mill_name}</dd></div>}
                    {selected.yarn_thickness_counts && <div><dt>Yarn counts</dt><dd>{selected.yarn_thickness_counts}</dd></div>}
                  </dl>
                )}
                {store.settings.deposit_percent > 0 && (
                  <div className="sf-deposit-box">
                    <div>
                      <strong>Pay {store.settings.deposit_percent}% deposit</strong>
                      <span>Secure the order with a deposit of {formatMoney(Number(selected.grand_total) * store.settings.deposit_percent / 100, selected.currency)}.</span>
                    </div>
                    <button type="button" className="sf-button" disabled={depositBusy} onClick={() => void payDeposit(selected.id)}>
                      {depositBusy ? "Opening…" : "Pay deposit"}
                    </button>
                  </div>
                )}
                <p className="sf-portal-help">
                  Need to change this order? Reply to your confirmation email or contact {store.business_name}
                  {store.settings.contact_email ? <> at <a href={`mailto:${store.settings.contact_email}`}>{store.settings.contact_email}</a></> : null}.
                </p>
              </>
            )}

            {view === "notifications" && (
              <>
                <div className="sf-portal-title">
                  <div>
                    <span className="sf-eyebrow">Updates</span>
                    <h1>Notifications</h1>
                    <p>Order status changes from {store.business_name}.</p>
                  </div>
                  {notifications.some((item) => !item.read_at) && (
                    <button type="button" className="sf-portal-link" onClick={() => void markAllRead()}>Mark all read</button>
                  )}
                </div>
                {notifications.length === 0 ? (
                  <div className="sf-portal-empty"><h2>Nothing yet</h2><p>Status updates will appear here.</p></div>
                ) : (
                  <ul className="sf-notification-list">
                    {notifications.map((item) => (
                      <li key={item.id} className={item.read_at ? "read" : "unread"}>
                        <span className="sf-notification-dot" />
                        <div>
                          <strong>{item.title}</strong>
                          <p>{item.body}</p>
                          <small>{new Date(item.created_at).toLocaleString("en-IN", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" })}</small>
                        </div>
                      </li>
                    ))}
                  </ul>
                )}
              </>
            )}

            {view === "team" && (
              <>
                <div className="sf-portal-title">
                  <div>
                    <span className="sf-eyebrow">Company account</span>
                    <h1>Team</h1>
                    <p>{current.customer_name} · your role is {current.role}.</p>
                  </div>
                </div>
                <div className="sf-team-list">
                  {(team?.members ?? []).map((member) => (
                    <div className="sf-team-member" key={member.id}>
                      <span className="sf-portal-avatar">{member.display_name.slice(0, 1).toUpperCase()}</span>
                      <div><strong>{member.display_name}</strong><small>{member.email}</small></div>
                      {current.role === "owner" && member.id !== current.id ? (
                        <select value={member.role} disabled={busy} onChange={(event) => void changeRole(member.id, event.target.value)}>
                          <option value="owner">Owner</option>
                          <option value="buyer">Buyer</option>
                          <option value="viewer">Viewer</option>
                        </select>
                      ) : (
                        <span className="sf-team-role">{member.role}</span>
                      )}
                      {current.role === "owner" && member.id !== current.id && (
                        <button type="button" className="sf-portal-link" disabled={busy} onClick={() => void removeMember(member.id)}>Remove</button>
                      )}
                    </div>
                  ))}
                </div>
                {current.role === "owner" && (team?.invites ?? []).length > 0 && (
                  <div className="sf-team-list">
                    {(team?.invites ?? []).map((invite) => (
                      <div className="sf-team-member" key={invite.id}>
                        <span className="sf-portal-avatar">✉</span>
                        <div><strong>{invite.display_name}</strong><small>{invite.email} · {invite.role} · expires {formatDate(invite.expires_at.slice(0, 10))}</small></div>
                        <span className="sf-team-role">{invite.email_status === "sent" ? "email sent" : invite.email_status === "failed" ? "email failed" : "email queued"}</span>
                        <button type="button" className="sf-portal-link" disabled={busy} onClick={() => void resendInvite(invite.id)}>Resend</button>
                        <button type="button" className="sf-portal-link" disabled={busy} onClick={() => void revokeInvite(invite.id)}>Revoke</button>
                      </div>
                    ))}
                  </div>
                )}
                {current.role === "owner" && (
                  <form className="sf-auth-form sf-team-invite" onSubmit={inviteMember}>
                    <div className="sf-portal-title"><div><h2>Invite a teammate</h2><p>They will see the same orders and documents.</p></div></div>
                    <label>Email<input type="email" value={inviteForm.email} onChange={(event) => setInviteForm({ ...inviteForm, email: event.target.value })} required /></label>
                    <label>Name<input value={inviteForm.display_name} onChange={(event) => setInviteForm({ ...inviteForm, display_name: event.target.value })} placeholder="Optional" /></label>
                    <label>Role<select value={inviteForm.role} onChange={(event) => setInviteForm({ ...inviteForm, role: event.target.value })}><option value="buyer">Buyer</option><option value="viewer">Viewer</option><option value="owner">Owner</option></select></label>
                    <button type="submit" className="sf-button" disabled={busy}>{busy ? "Creating…" : "Create invitation"}</button>
                    {inviteToken && <p className="sf-portal-notice">Invite code: <code>{inviteToken}</code></p>}
                  </form>
                )}
              </>
            )}

            {view === "profile" && (
              <>
                <div className="sf-portal-title">
                  <div>
                    <span className="sf-eyebrow">Your account</span>
                    <h1>Profile</h1>
                    <p>Update the name and phone number your supplier sees.</p>
                  </div>
                </div>
                <form className="sf-portal-form" onSubmit={saveProfile}>
                  <label>Display name<input value={profile.display_name} onChange={(event) => setProfile({ ...profile, display_name: event.target.value })} required /></label>
                  <label>Phone<input value={profile.phone} onChange={(event) => setProfile({ ...profile, phone: event.target.value })} /></label>
                  <label>Email<input value={current.email} disabled /></label>
                  <label>Company<input value={current.customer_name} disabled /></label>
                  <div className="sf-portal-form-actions">
                    <button type="submit" className="sf-button" disabled={busy}>{busy ? "Saving…" : "Save profile"}</button>
                    <button type="button" className="sf-portal-link" onClick={() => setView("orders")}>Cancel</button>
                  </div>
                </form>
                <div className="sf-danger-zone">
                  <div>
                    <strong>Delete account</strong>
                    <span>Removes your sign-in and contact details from the portal. Order history stays with the supplier for tax and accounting records.</span>
                  </div>
                  <button type="button" className="sf-danger-button" onClick={() => void deleteAccount()} disabled={busy}>
                    Delete my account
                  </button>
                </div>
              </>
            )}
          </section>
        </div>
      )}

      <a className="sf-portal-powered" href={siteURL("www")}>
        <img src={sewioMark} alt="" />
        <span>Powered by <strong>Sewio</strong></span>
      </a>
    </div>
  );
}

function formatDate(value?: string) {
  if (!value) return "—";
  const parsed = new Date(value.includes("T") ? value : `${value}T00:00:00`);
  if (Number.isNaN(parsed.getTime())) return value;
  return parsed.toLocaleDateString("en-IN", { day: "numeric", month: "short", year: "numeric" });
}
