import { CSSProperties, FormEvent, useEffect, useState } from "react";
import { ApiError, CustomerAccount, PublicStorefront, PublicStorefrontProduct, StorefrontOrderResult, storefrontApi } from "./api";
import { CustomerPortal } from "./CustomerPortal";
import { formatMoney, todayISO } from "./format";
import { sewioMark } from "./assets";
import { siteURL } from "./host";

type Props = { slug: string };

const fontStacks: Record<string, string> = {
  system: '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Segoe UI", sans-serif',
  serif: 'ui-serif, Georgia, "Times New Roman", serif',
  rounded: 'ui-rounded, "SF Pro Rounded", "Avenir Next", "Nunito", sans-serif',
  mono: 'ui-monospace, "SF Mono", Menlo, monospace',
};

type CartLine = {
  product: PublicStorefrontProduct;
  quantity: number;
  description: string;
  unit: string;
  rate: string;
  taxRate: string;
  discountPercent: string;
};

type LineOptions = Omit<CartLine, "product" | "quantity">;

const emptyOrderForm = {
  name: "", company: "", email: "", phone: "", requested_date: "", notes: "",
  customer_po_number: "", delivery_address: "", shipping_terms: "",
  priority: "normal", gsm: "", mill_name: "", yarn_thickness_counts: "",
  yarn_bag_count: "", error_rate: "", roll_weight: "", loop_length: "", texture: "",
};

function defaultLineOptions(product: PublicStorefrontProduct): LineOptions {
  return {
    description: product.name,
    unit: product.unit || "pcs",
    rate: product.price,
    taxRate: product.tax_rate,
    discountPercent: "0",
  };
}

export function Storefront({ slug }: Props) {
  const [store, setStore] = useState<PublicStorefront | null>(null);
  const [language, setLanguage] = useState("");
  const [currency, setCurrency] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [cart, setCart] = useState<Record<string, number>>({});
  const [lineOptions, setLineOptions] = useState<Record<string, LineOptions>>({});
  const [expandedLine, setExpandedLine] = useState<string | null>(null);
  const [form, setForm] = useState({ ...emptyOrderForm });
  const [placing, setPlacing] = useState(false);
  const [placed, setPlaced] = useState<StorefrontOrderResult | null>(null);
  const [account, setAccount] = useState<CustomerAccount | null>(null);
  const [authLink] = useState<{ reset?: string; invite?: string }>(() => {
    const params = new URLSearchParams(window.location.search);
    return { reset: params.get("reset_token") ?? undefined, invite: params.get("invite_token") ?? undefined };
  });
  const [portalOpen, setPortalOpen] = useState(Boolean(authLink.reset || authLink.invite));
  const [depositBusy, setDepositBusy] = useState(false);
  const [catalogueQuery, setCatalogueQuery] = useState("");
  const [catalogueCategory, setCatalogueCategory] = useState("all");
  const [catalogueSort, setCatalogueSort] = useState<"name" | "price-low" | "price-high">("name");

  useEffect(() => {
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [slug, language, currency]);

  useEffect(() => {
    if (!account) return;
    setForm((current) => ({
      ...current,
      name: current.name || account.display_name,
      email: current.email || account.email,
      phone: current.phone || account.phone,
      company: current.company || (account.customer_name !== account.display_name ? account.customer_name : ""),
    }));
  }, [account?.id]);

  useEffect(() => {
    setCart({});
    setLineOptions({});
    setExpandedLine(null);
  }, [currency]);

  async function load() {
    setLoading(true);
    setError(null);
    try {
      const result = await storefrontApi.public(slug, language, currency);
      const data = result.data;
      const storefront: PublicStorefront = {
        ...data,
        language: data.language || data.default_language || "en",
        currency: data.currency || data.base_currency || "INR",
        languages: Array.isArray(data.languages) && data.languages.length > 0
          ? data.languages
          : [data.language || data.default_language || "en"],
        currencies: Array.isArray(data.currencies) ? data.currencies : [],
        products: Array.isArray(data.products) ? data.products : [],
        gallery: Array.isArray(data.gallery) ? data.gallery : [],
        settings: {
          ...data.settings,
          sections: Array.isArray(data.settings?.sections) ? data.settings.sections : [],
        },
      };
      if (!language) setLanguage(storefront.language);
      if (!currency) setCurrency(storefront.currency);
      setStore(storefront);
      document.title = `${storefront.business_name} · Order online`;
      storefrontApi.account(slug)
        .then((current) => setAccount(current.data))
        .catch(() => setAccount(null));
    } catch (err) {
      setError(err instanceof ApiError && err.status === 404
        ? "This supplier's order page is not available."
        : err instanceof ApiError ? err.message : "Could not open the order page.");
    } finally {
      setLoading(false);
    }
  }

  if (loading) {
    return <div className="sf-shell sf-simple"><p className="sf-loading">Opening the order page…</p></div>;
  }

  if (error || !store) {
    return (
      <div className="sf-shell sf-simple">
        <div className="sf-empty-card">
          <h1>Order page unavailable</h1>
          <p>{error ?? "This supplier has not published an order page yet."}</p>
          <a className="sf-button" href="/">Open order portal</a>
        </div>
      </div>
    );
  }

  const settings = store.settings;
  const theme: CSSProperties = {
    "--sf-accent": settings.accent_color,
    "--sf-bg": settings.background_color,
    "--sf-surface": settings.surface_color,
    "--sf-text": settings.text_color,
    "--sf-radius": `${settings.corner_radius}px`,
    "--sf-font": fontStacks[settings.font_family] ?? fontStacks.system,
  } as CSSProperties;

  const lines: CartLine[] = Object.entries(cart)
    .map(([id, quantity]) => {
      const product = store.products.find((item) => item.id === id);
      if (!product) return null;
      return { product, quantity, ...(lineOptions[id] ?? defaultLineOptions(product)) };
    })
    .filter((line): line is CartLine => Boolean(line) && line!.quantity > 0);

  const pricedLines = lines.map((line) => {
    const gross = Number(line.rate || 0) * line.quantity;
    const discount = gross * Number(line.discountPercent || 0) / 100;
    const taxable = gross - discount;
    const lineTax = taxable * Number(line.taxRate || 0) / 100;
    return { line, gross, discount, tax: lineTax, total: taxable + lineTax };
  });
  const subtotal = pricedLines.reduce((sum, line) => sum + line.gross, 0);
  const discountTotal = pricedLines.reduce((sum, line) => sum + line.discount, 0);
  const tax = pricedLines.reduce((sum, line) => sum + line.tax, 0);
  const grandTotal = subtotal - discountTotal + tax;
  const minOrder = Number(settings.min_order_value) || 0;
  const belowMinimum = minOrder > 0 && grandTotal > 0 && grandTotal < minOrder;
  const canOrder = settings.ordering_enabled && store.products.length > 0;
  const categories = [...new Set(store.products.map((product) => product.category?.trim()).filter((category): category is string => Boolean(category)))];
  const visibleProducts = store.products
    .filter((product) => {
      const term = catalogueQuery.trim().toLowerCase();
      const matchesQuery = !term ||
        (product.name ?? "").toLowerCase().includes(term) ||
        (product.sku ?? "").toLowerCase().includes(term) ||
        (product.category ?? "").toLowerCase().includes(term);
      const matchesCategory = catalogueCategory === "all" || product.category?.trim() === catalogueCategory;
      return matchesQuery && matchesCategory;
    })
    .sort((a, b) => {
      if (catalogueSort === "price-low") return Number(a.price) - Number(b.price);
      if (catalogueSort === "price-high") return Number(b.price) - Number(a.price);
      return a.name.localeCompare(b.name);
    });

  function add(product: PublicStorefrontProduct) {
    setCart((current) => ({ ...current, [product.id]: (current[product.id] ?? 0) + 1 }));
    setLineOptions((current) => (current[product.id] ? current : { ...current, [product.id]: defaultLineOptions(product) }));
    setExpandedLine(product.id);
  }

  function setQuantity(productID: string, quantity: number) {
    setCart((current) => {
      const next = { ...current };
      if (quantity <= 0) delete next[productID];
      else next[productID] = quantity;
      return next;
    });
    if (quantity <= 0) {
      setLineOptions((current) => {
        const next = { ...current };
        delete next[productID];
        return next;
      });
      setExpandedLine((current) => (current === productID ? null : current));
    }
  }

  function updateLineOption(product: PublicStorefrontProduct, key: keyof LineOptions, value: string) {
    setLineOptions((current) => ({
      ...current,
      [product.id]: { ...(current[product.id] ?? defaultLineOptions(product)), [key]: value },
    }));
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (lines.length === 0) {
      setError("Add at least one product to your order.");
      return;
    }
    for (const line of lines) {
      if (!line.description.trim()) {
        setError(`Add a description for ${line.product.name}.`);
        return;
      }
      if (!line.unit.trim()) {
        setError(`Choose a unit for ${line.description || line.product.name}.`);
        return;
      }
      const rate = Number(line.rate);
      const taxRate = Number(line.taxRate || 0);
      const discountPercent = Number(line.discountPercent || 0);
      if (!Number.isFinite(rate) || rate < 0) {
        setError(`Enter a valid rate for ${line.description || line.product.name}.`);
        return;
      }
      if (!Number.isFinite(taxRate) || taxRate < 0 || taxRate > 100) {
        setError(`Tax must be between 0 and 100 for ${line.description || line.product.name}.`);
        return;
      }
      if (!Number.isFinite(discountPercent) || discountPercent < 0 || discountPercent > 100) {
        setError(`Discount must be between 0 and 100 for ${line.description || line.product.name}.`);
        return;
      }
    }
    if (belowMinimum) {
      setError(`The minimum order value is ${formatMoney(minOrder, store!.currency)}.`);
      return;
    }
    setPlacing(true);
    setError(null);
    try {
      const result = await storefrontApi.placeOrder(slug, {
        customer: { name: form.name.trim(), email: form.email.trim(), phone: form.phone.trim(), company: form.company.trim() },
        lines: lines.map((line) => ({
          product_id: line.product.id,
          description: line.description.trim(),
          quantity: String(line.quantity),
          unit: line.unit.trim(),
          unit_rate: line.rate,
          tax_rate: line.taxRate,
          discount_percent: line.discountPercent,
        })),
        notes: form.notes.trim(),
        requested_date: form.requested_date,
        customer_po_number: form.customer_po_number.trim(),
        delivery_address: form.delivery_address.trim(),
        shipping_terms: form.shipping_terms.trim(),
        priority: form.priority,
        gsm: form.gsm.trim(),
        mill_name: form.mill_name.trim(),
        yarn_thickness_counts: form.yarn_thickness_counts.trim(),
        yarn_bag_count: form.yarn_bag_count.trim(),
        error_rate: form.error_rate.trim(),
        roll_weight: form.roll_weight.trim(),
        loop_length: form.loop_length.trim(),
        texture: form.texture.trim(),
        currency: store?.currency,
      });
      setPlaced(result.data);
      setCart({});
      setLineOptions({});
      setExpandedLine(null);
      if (account) {
        storefrontApi.account(slug)
          .then((current) => setAccount(current.data))
          .catch(() => undefined);
      }
      window.scrollTo({ top: 0, behavior: "smooth" });
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not place the order.");
    } finally {
      setPlacing(false);
    }
  }

  async function payDeposit(orderID: string) {
    setDepositBusy(true);
    setError(null);
    try {
      const result = await storefrontApi.depositLink(slug, orderID);
      window.open(result.data.checkout_url, "_blank", "noopener,noreferrer");
    } catch (err) {
      setError(err instanceof ApiError ? err.details?.[0]?.message ?? err.message : "Could not create the deposit link.");
    } finally {
      setDepositBusy(false);
    }
  }

  if (portalOpen) {
    return (
      <div className="sf-shell" style={theme}>
        <CustomerPortal
          store={store}
          account={account}
          initialResetToken={authLink.reset}
          initialInviteToken={authLink.invite}
          onAccountChange={setAccount}
          onClose={() => setPortalOpen(false)}
        />
      </div>
    );
  }

  if (placed) {
    return (
      <div className="sf-shell" style={theme}>
        <div className="sf-success">
          <span className="sf-success-mark">✓</span>
          <h1>Order sent</h1>
          <p>
            Your order <strong>{placed.order_number}</strong> has been sent to {store.business_name}.
            The team will confirm it and get in touch.
          </p>
          <dl>
            <div><dt>Total</dt><dd>{formatMoney(placed.grand_total, placed.currency)}</dd></div>
            <div><dt>Requested delivery</dt><dd>{formatDate(placed.promised_delivery_date)}</dd></div>
            <div><dt>Status</dt><dd>Awaiting confirmation</dd></div>
          </dl>
          <div className="sf-success-actions">
            <button type="button" className="sf-button" onClick={() => { setPlaced(null); setForm({ ...emptyOrderForm }); }}>
              Place another order
            </button>
            {account && store.settings.deposit_percent > 0 && (
              <button type="button" className="sf-button" disabled={depositBusy} onClick={() => void payDeposit(placed.id)}>
                {depositBusy ? "Opening…" : `Pay ${store.settings.deposit_percent}% deposit`}
              </button>
            )}
            {account && (
              <button type="button" className="sf-button sf-button-ghost" onClick={() => { setPlaced(null); setPortalOpen(true); }}>
                View my orders
              </button>
            )}
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="sf-shell" style={theme}>
      <a className="skip-link" href="#sf-main">Skip to content</a>
      <header className="sf-header">
        <div className="sf-brand">
          {store.logo_url ? (
            <img src={store.logo_url} alt="" className="sf-logo" />
          ) : (
            <span className="sf-mark">{store.business_name.slice(0, 1).toUpperCase()}</span>
          )}
          <div>
            <strong>{store.business_name}</strong>
            <small>Order online</small>
          </div>
        </div>
        <div className="sf-header-actions">
          <div className="sf-header-contact">
            {settings.contact_email && <a href={`mailto:${settings.contact_email}`}>{settings.contact_email}</a>}
            {settings.contact_phone && <a href={`tel:${settings.contact_phone}`}>{settings.contact_phone}</a>}
          </div>
          <button type="button" className="sf-account-button" onClick={() => setPortalOpen(true)}>
            <span className="sf-account-dot" aria-hidden="true">{account ? account.display_name.slice(0, 1).toUpperCase() : "◎"}</span>
            {account ? account.display_name : "My account"}
          </button>
        </div>
      </header>

      <main id="sf-main" tabIndex={-1}>
      <section className={`sf-hero${store.hero_url ? " has-image" : " has-art"}`}>
        <div className="sf-hero-copy">
          <span className="sf-eyebrow">Order online</span>
          <h1>{settings.headline}</h1>
          {settings.subheadline && <p>{settings.subheadline}</p>}
          {settings.about && <p className="sf-about">{settings.about}</p>}
          <div className="sf-hero-meta">
            <span>{store.products.length} product{store.products.length === 1 ? "" : "s"}</span>
            {settings.lead_time_days > 0 && <span>Typical lead time {settings.lead_time_days} days</span>}
            {minOrder > 0 && <span>Minimum order {formatMoney(minOrder, store.currency)}</span>}
            <label className="sf-locale"><span>{store.translations.language ?? "Language"}</span>
              <select value={language} onChange={(event) => setLanguage(event.target.value)}>
                {store.languages.map((code) => <option key={code} value={code}>{code === "en" ? "English" : code === "hi" ? "हिन्दी" : code === "ta" ? "தமிழ்" : "ગુજરાતી"}</option>)}
              </select>
            </label>
            <label className="sf-locale"><span>{store.translations.currency ?? "Currency"}</span>
              <select value={currency} onChange={(event) => setCurrency(event.target.value)}>
                {[{ code: store.base_currency, symbol: "" }, ...store.currencies.filter((item) => item.code !== store.base_currency)].map((item) => <option key={item.code} value={item.code}>{item.code}</option>)}
              </select>
            </label>
          </div>
        </div>
        {store.hero_url ? (
          <div className="sf-hero-media">
            <img src={store.hero_url} alt={`${store.business_name} cover`} />
          </div>
        ) : (
          <div className="sf-hero-art" aria-hidden="true">
            <div className="sf-swatch-stack">
              <span /><span /><span />
            </div>
            <div className="sf-hero-art-card">
              <small>Mill note</small>
              <strong>Knitted · Dyed · Finished</strong>
              <span>Every lot traceable, sampling in-house.</span>
            </div>
          </div>
        )}
      </section>

      {error && <div className="sf-alert" role="alert" aria-live="assertive">{error}</div>}

      <div className="sf-layout">
        <section className="sf-catalogue" aria-label="Catalogue">
          <div className="sf-catalogue-head">
            <div>
              <span className="sf-eyebrow">Catalogue</span>
              <h2>Choose your fabrics</h2>
            </div>
            <span className="sf-catalogue-count" role="status" aria-live="polite">
              {visibleProducts.length} of {store.products.length} product{store.products.length === 1 ? "" : "s"}
            </span>
          </div>

          {store.products.length > 0 && (
            <div className="sf-catalogue-tools">
              <label className="sf-catalogue-search">
                <span aria-hidden="true">⌕</span>
                <input
                  value={catalogueQuery}
                  onChange={(event) => setCatalogueQuery(event.target.value)}
                  placeholder="Search fabrics, SKU or category"
                  aria-label="Search catalogue"
                />
              </label>
              {categories.length > 0 && (
                <div className="sf-category-chips" role="group" aria-label="Filter by category">
                  <button type="button" className={catalogueCategory === "all" ? "active" : ""} aria-pressed={catalogueCategory === "all"} onClick={() => setCatalogueCategory("all")}>All</button>
                  {categories.map((category) => (
                    <button
                      type="button"
                      key={category}
                      className={catalogueCategory === category ? "active" : ""}
                      aria-pressed={catalogueCategory === category}
                      onClick={() => setCatalogueCategory(category)}
                    >
                      {category}
                    </button>
                  ))}
                </div>
              )}
              <select value={catalogueSort} onChange={(event) => setCatalogueSort(event.target.value as typeof catalogueSort)} aria-label="Sort catalogue">
                <option value="name">Sort: Name</option>
                <option value="price-low">Price: low to high</option>
                <option value="price-high">Price: high to low</option>
              </select>
              {(catalogueQuery || catalogueCategory !== "all") && (
                <button type="button" className="sf-filter-clear" onClick={() => { setCatalogueQuery(""); setCatalogueCategory("all"); }}>
                  Clear filters
                </button>
              )}
            </div>
          )}

          {store.products.length === 0 ? (
            <div className="sf-empty-card">
              <h2>No products published yet</h2>
              <p>{store.business_name} has not added products to this order page. Contact the team to order directly.</p>
            </div>
          ) : visibleProducts.length === 0 ? (
            <div className="sf-empty-card">
              <h2>No fabrics match</h2>
              <p>Try a different search or category.</p>
              <button type="button" className="sf-button sf-button-ghost" onClick={() => { setCatalogueQuery(""); setCatalogueCategory("all"); }}>Clear filters</button>
            </div>
          ) : (
            <div className="sf-product-grid">
              {visibleProducts.map((product, index) => {
                const quantity = cart[product.id] ?? 0;
                const gsm = gsmFromName(product.name);
                const leadDays = product.lead_time_days ?? settings.lead_time_days;
                const inStock = product.stock_status !== "out_of_stock";
                return (
                  <article className={`sf-product ${quantity > 0 ? "is-selected" : ""}`} key={product.id}>
                    <div className={`sf-product-art shade-${(index % 4) + 1}`}>
                      {product.image_url ? (
                        <img className="sf-product-image" src={product.image_url} alt={product.name} loading="lazy" />
                      ) : (
                        <span className="sf-product-weave" aria-hidden="true" />
                      )}
                      <span className="sf-product-gsm">{gsm || product.sku}</span>
                      <span className="sf-product-index">0{index + 1}</span>
                    </div>
                    <div className="sf-product-body">
                      <div className="sf-product-head">
                        <h3>{product.name}</h3>
                        <span className="sf-product-sku">{product.sku}</span>
                      </div>
                      {product.description && <p>{product.description}</p>}
                      <div className="sf-product-tags">
                        <span className={`sf-stock sf-stock-${product.stock_status}`}>
                          {product.stock_status === "in_stock" ? "In stock" : product.stock_status === "out_of_stock" ? "Out of stock" : "Made to order"}
                        </span>
                        {leadDays > 0 && product.stock_status !== "in_stock" && <span>{leadDays}-day lead</span>}
                        {product.category && <span>{product.category}</span>}
                        <span>per {product.unit}</span>
                        {Number(product.tax_rate) > 0 && <span>+{Number(product.tax_rate)}% tax</span>}
                      </div>
                    </div>
                    <div className="sf-product-foot">
                      <div className="sf-product-price">
                        <strong>{formatMoney(product.price, store.currency)}</strong>
                        <span>per {product.unit}</span>
                      </div>
                      <div className="sf-product-action">
                        {!inStock ? (
                          <button type="button" className="sf-button" disabled>Out of stock</button>
                        ) : quantity === 0 ? (
                          <button type="button" className="sf-button" onClick={() => add(product)} disabled={!canOrder}>
                            Add
                          </button>
                        ) : (
                          <div className="sf-stepper">
                            <button type="button" onClick={() => setQuantity(product.id, quantity - 1)} aria-label={`Remove one ${product.name}`}>−</button>
                            <input
                              type="number"
                              min={1}
                              value={quantity}
                              aria-label={`Quantity of ${product.name}`}
                              onChange={(event) => setQuantity(product.id, Math.max(0, Number(event.target.value) || 0))}
                            />
                            <button type="button" onClick={() => setQuantity(product.id, quantity + 1)} aria-label={`Add one ${product.name}`}>+</button>
                          </div>
                        )}
                      </div>
                    </div>
                  </article>
                );
              })}
            </div>
          )}

          {store.products.length > 0 && (
            <div className="sf-catalogue-note">
              <div>
                <span className="sf-eyebrow">How ordering works</span>
                <h3>Send it, we confirm it, then we make it.</h3>
                <p>Every order arrives with your fabric selection and contact details. The team checks availability and confirms before production starts.</p>
              </div>
              <ol>
                <li><span>1</span><div><strong>Add fabrics</strong><small>Pick products and quantities.</small></div></li>
                <li><span>2</span><div><strong>Send the order</strong><small>Add your contact and delivery notes.</small></div></li>
                <li><span>3</span><div><strong>Track it</strong><small>Sign in to see status and dates.</small></div></li>
              </ol>
            </div>
          )}
        </section>

        <aside className="sf-side" aria-label="Your order">
          {canOrder ? (
            <form className="sf-order-card" onSubmit={submit}>
              <div className="sf-order-head">
                <div>
                  <span className="sf-eyebrow">Order summary</span>
                  <h2>Your order</h2>
                </div>
                <span className="sf-order-count">{lines.reduce((sum, line) => sum + line.quantity, 0)} item{lines.reduce((sum, line) => sum + line.quantity, 0) === 1 ? "" : "s"}</span>
              </div>

              {account && (
                <div className="sf-signed-in">
                  <span>Signed in as <strong>{account.display_name}</strong></span>
                  <button type="button" onClick={() => setPortalOpen(true)}>View my orders</button>
                </div>
              )}

              {lines.length === 0 ? (
                <p className="sf-muted">Add products from the catalogue to start an order.</p>
              ) : (
                <div className="sf-cart-wrap">
                  <ul className="sf-cart">
                    {pricedLines.map(({ line, total }) => {
                      const optionsOpen = expandedLine === line.product.id;
                      return (
                        <li className={`sf-cart-line${optionsOpen ? " is-open" : ""}`} key={line.product.id}>
                          <div className="sf-cart-line-head">
                            <div className="sf-cart-line-copy">
                              <strong>{line.description || line.product.name}</strong>
                              <small>{line.product.sku} · {line.quantity} {line.unit} × {formatMoney(line.rate || "0", store.currency)}</small>
                            </div>
                            <span className="sf-cart-line-total">{formatMoney(total, store.currency)}</span>
                            <button type="button" className="sf-remove" onClick={() => setQuantity(line.product.id, 0)} aria-label={`Remove ${line.description || line.product.name}`}>×</button>
                          </div>
                          <div className="sf-cart-line-actions">
                            <div className="sf-cart-qty">
                              <button type="button" onClick={() => setQuantity(line.product.id, line.quantity - 1)} aria-label={`Remove one ${line.description || line.product.name}`}>−</button>
                              <input
                                type="number"
                                min={1}
                                value={line.quantity}
                                aria-label={`Quantity of ${line.description || line.product.name}`}
                                onChange={(event) => setQuantity(line.product.id, Math.max(0, Number(event.target.value) || 0))}
                              />
                              <button type="button" onClick={() => setQuantity(line.product.id, line.quantity + 1)} aria-label={`Add one ${line.description || line.product.name}`}>+</button>
                            </div>
                            <button
                              type="button"
                              className="sf-line-options-toggle"
                              aria-expanded={optionsOpen}
                              onClick={() => setExpandedLine(optionsOpen ? null : line.product.id)}
                            >
                              {optionsOpen ? "Hide options" : "Edit options"}
                            </button>
                          </div>
                          {optionsOpen && (
                            <div className="sf-line-options">
                              <label className="span-2">Description<input value={line.description} onChange={(event) => updateLineOption(line.product, "description", event.target.value)} /></label>
                              <label>Quantity<input type="number" min={1} value={line.quantity} onChange={(event) => setQuantity(line.product.id, Math.max(0, Number(event.target.value) || 0))} /></label>
                              <label>Unit<input list="sf-unit-options" value={line.unit} onChange={(event) => updateLineOption(line.product, "unit", event.target.value)} /></label>
                              <label>Rate<input inputMode="decimal" value={line.rate} onChange={(event) => updateLineOption(line.product, "rate", event.target.value)} /></label>
                              <label>Tax %<input inputMode="decimal" value={line.taxRate} onChange={(event) => updateLineOption(line.product, "taxRate", event.target.value)} /></label>
                              <label>Discount %<input inputMode="decimal" value={line.discountPercent} onChange={(event) => updateLineOption(line.product, "discountPercent", event.target.value)} /></label>
                            </div>
                          )}
                        </li>
                      );
                    })}
                  </ul>
                  <button type="button" className="sf-clear-cart" onClick={() => { setCart({}); setLineOptions({}); setExpandedLine(null); }}>Clear order</button>
                </div>
              )}
              <datalist id="sf-unit-options">
                <option value="pcs" /><option value="kg" /><option value="g" /><option value="m" /><option value="roll" /><option value="set" /><option value="dozen" />
              </datalist>

              <dl className="sf-totals">
                <div><dt>Subtotal</dt><dd>{formatMoney(subtotal, store.currency)}</dd></div>
                {discountTotal > 0 && <div><dt>Discount</dt><dd>−{formatMoney(discountTotal, store.currency)}</dd></div>}
                <div><dt>Tax</dt><dd>{formatMoney(tax, store.currency)}</dd></div>
                <div className="sf-total-row"><dt>Total</dt><dd>{formatMoney(grandTotal, store.currency)}</dd></div>
              </dl>
              {belowMinimum && <p className="sf-note">Minimum order is {formatMoney(minOrder, store.currency)}.</p>}

              {lines.length > 0 ? (
                <>
                  <div className="sf-order-label">Your details</div>
                  <div className="sf-fields sf-fields-grid">
                    <label>Your name<input value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} required /></label>
                    <label>Company<input value={form.company} onChange={(event) => setForm({ ...form, company: event.target.value })} placeholder="Optional" /></label>
                    <label>Email<input type="email" value={form.email} onChange={(event) => setForm({ ...form, email: event.target.value })} placeholder="you@company.com" /></label>
                    <label>Phone<input value={form.phone} onChange={(event) => setForm({ ...form, phone: event.target.value })} placeholder="Phone or WhatsApp" /></label>
                  </div>

                  <div className="sf-order-label">Delivery</div>
                  <div className="sf-fields sf-fields-grid">
                    <label>Required by<input type="date" min={todayISO()} value={form.requested_date} onChange={(event) => setForm({ ...form, requested_date: event.target.value })} /></label>
                    <label>Priority
                      <select value={form.priority} onChange={(event) => setForm({ ...form, priority: event.target.value })}>
                        <option value="normal">Normal</option><option value="high">High</option><option value="urgent">Urgent</option><option value="low">Low</option>
                      </select>
                    </label>
                    <label>Customer PO<input value={form.customer_po_number} onChange={(event) => setForm({ ...form, customer_po_number: event.target.value })} placeholder="Your PO reference" /></label>
                    <label>Shipping terms<input value={form.shipping_terms} onChange={(event) => setForm({ ...form, shipping_terms: event.target.value })} placeholder="e.g. Ex-works" /></label>
                    <label className="span-2">Delivery address<textarea rows={2} value={form.delivery_address} onChange={(event) => setForm({ ...form, delivery_address: event.target.value })} placeholder="Where the goods should go" /></label>
                  </div>

                  <details className="sf-specs">
                    <summary><span>Fabric specification</span><small>Optional</small></summary>
                    <div className="sf-fields sf-fields-grid">
                      <label>GSM<input inputMode="decimal" value={form.gsm} onChange={(event) => setForm({ ...form, gsm: event.target.value })} placeholder="e.g. 220" /></label>
                      <label>Mill name<input value={form.mill_name} onChange={(event) => setForm({ ...form, mill_name: event.target.value })} placeholder="Spinning mill" /></label>
                      <label>Yarn thickness<input value={form.yarn_thickness_counts} onChange={(event) => setForm({ ...form, yarn_thickness_counts: event.target.value })} placeholder="e.g. 30s" /></label>
                      <label>Yarn bags<input inputMode="numeric" value={form.yarn_bag_count} onChange={(event) => setForm({ ...form, yarn_bag_count: event.target.value })} placeholder="0" /></label>
                      <label>Error rate %<input inputMode="decimal" value={form.error_rate} onChange={(event) => setForm({ ...form, error_rate: event.target.value })} placeholder="0.00" /></label>
                      <label>Roll weight (kg)<input inputMode="decimal" value={form.roll_weight} onChange={(event) => setForm({ ...form, roll_weight: event.target.value })} placeholder="0.000" /></label>
                      <label>Loop length<input value={form.loop_length} onChange={(event) => setForm({ ...form, loop_length: event.target.value })} placeholder="Optional" /></label>
                      <label>Texture<input value={form.texture} onChange={(event) => setForm({ ...form, texture: event.target.value })} placeholder="Optional" /></label>
                    </div>
                  </details>

                  <div className="sf-order-label">Notes</div>
                  <div className="sf-fields">
                    <label>Order notes<textarea rows={3} value={form.notes} onChange={(event) => setForm({ ...form, notes: event.target.value })} placeholder="Shade, packing, labels or delivery notes" /></label>
                  </div>

                  <button className="sf-button sf-submit" type="submit" disabled={placing || belowMinimum}>
                    {placing ? "Sending…" : "Send order"}
                  </button>
                  <p className="sf-note">The supplier will confirm your order before production starts.</p>
                </>
              ) : (
                <p className="sf-order-empty-hint">Add a fabric from the catalogue to continue.</p>
              )}
            </form>
          ) : (
            <div className="sf-order-card">
              <h2>Ordering is paused</h2>
              <p className="sf-muted">
                {store.business_name} is not accepting online orders right now.
                {settings.contact_email && <> Email <a href={`mailto:${settings.contact_email}`}>{settings.contact_email}</a> to order.</>}
              </p>
            </div>
          )}

          {settings.sections.map((section) => (
            <div className="sf-section-card" key={section.id}>
              <h3>{section.title}</h3>
              <p>{section.body}</p>
            </div>
          ))}
        </aside>
      </div>

      {store.gallery.length > 0 && (
        <section className="sf-gallery" aria-label="Gallery">
          <div className="sf-gallery-head">
            <div>
              <span className="sf-eyebrow">Inside the unit</span>
              <h2>From the floor to the finish.</h2>
            </div>
            <span>{store.gallery.length} photo{store.gallery.length === 1 ? "" : "s"}</span>
          </div>
          <div className="sf-gallery-grid">
            {store.gallery.map((image, index) => (
              <figure key={image.id} className={`sf-gallery-item${index === 0 && store.gallery.length >= 3 ? " is-featured" : ""}`}>
                <img src={image.url} alt={`${store.business_name} gallery ${index + 1}`} loading="lazy" />
              </figure>
            ))}
          </div>
        </section>
      )}

      </main>
      <footer className="sf-powered-footer">
        <div className="sf-powered-inner">
          <div className="sf-powered-top">
            <div>
              <strong>{store.business_name}</strong>
              <span>Order online · {store.currency}</span>
              {settings.footer_note && <p>{settings.footer_note}</p>}
            </div>
            <div className="sf-powered-links">
              {settings.contact_email && <a href={`mailto:${settings.contact_email}`}>{settings.contact_email}</a>}
              {settings.contact_phone && <a href={`tel:${settings.contact_phone}`}>{settings.contact_phone}</a>}
              <a href="/">Order portal</a>
            </div>
          </div>
          <a className="sf-powered-mark" href={siteURL("www")}>
            <span>Powered by</span>
            <span className="sf-powered-brand">
              <img src={sewioMark} alt="" />
              <strong>Sewio</strong>
            </span>
          </a>
          <div className="sf-powered-base">
            <small>© {new Date().getFullYear()} {store.business_name}. All rights reserved.</small>
            <small>Garment manufacturing, on one timeline.</small>
          </div>
        </div>
      </footer>
    </div>
  );
}

function gsmFromName(name: string) {
  const match = name.match(/(\d{2,4})\s*gsm/i);
  return match ? `${match[1]} GSM` : "";
}

function formatDate(value: string) {
  const parsed = new Date(`${value}T00:00:00`);
  if (Number.isNaN(parsed.getTime())) return value;
  return parsed.toLocaleDateString("en-IN", { day: "numeric", month: "short", year: "numeric" });
}
