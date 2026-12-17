import { useEffect, useState } from "react";
import { api, PublicPlan } from "./api";
import { sewioLogo } from "./assets";
import { siteURL } from "./host";

type LandingPlan = {
  code: string;
  name: string;
  description: string;
  price: string;
  currency: string;
  billingInterval: string;
  users: number | null;
  locations: number | null;
  features: string[];
};

const planFeatures: Record<string, string[]> = {
  starter: [
    "Orders, customers and quotations",
    "Invoices and receipts",
    "Production and inventory basics",
    "Setup wizard and data import",
  ],
  growth: [
    "Everything in Starter",
    "Procurement, BOM and MRP",
    "Workforce, payroll and machines",
    "Quality, rework and returns",
    "Storefront and integrations",
  ],
  enterprise: [
    "Everything in Growth",
    "Higher user and location limits",
    "Custom roles and plan entitlements",
    "Integration credentials per tenant",
    "Platform administration and metrics",
  ],
};

const fallbackPlans: LandingPlan[] = [
  {
    code: "starter", name: "Starter", description: "For a unit that wants to run one real order before deciding.",
    price: "1499", currency: "INR", billingInterval: "monthly", users: 5, locations: 1, features: planFeatures.starter,
  },
  {
    code: "growth", name: "Growth", description: "For a team that wants the floor, the office and buyers on one system.",
    price: "3999", currency: "INR", billingInterval: "monthly", users: 20, locations: 5, features: planFeatures.growth,
  },
  {
    code: "enterprise", name: "Enterprise", description: "For multi-unit groups that need more users, locations and control.",
    price: "9999", currency: "INR", billingInterval: "monthly", users: null, locations: null, features: planFeatures.enterprise,
  },
];

function planFromAPI(plan: PublicPlan): LandingPlan {
  const entitlement = (key: string) => plan.entitlements.find((item) => item.feature_key === key)?.limit_value ?? null;
  const users = entitlement("users");
  const locations = entitlement("locations");
  return {
    code: plan.code,
    name: plan.name,
    description: plan.description,
    price: plan.price,
    currency: plan.currency,
    billingInterval: plan.billing_interval,
    users,
    locations,
    features: planFeatures[plan.code] ?? [
      plan.description || "Full workspace access",
      users == null ? "Unlimited users" : `Up to ${users} users`,
      locations == null ? "Unlimited locations" : `Up to ${locations} locations`,
      "Core modules, reports and integrations",
    ],
  };
}

function planPrice(plan: LandingPlan) {
  const amount = Number(plan.price);
  if (!Number.isFinite(amount) || amount <= 0) return "Free";
  return `${plan.currency} ${amount.toLocaleString("en-IN", { maximumFractionDigits: 2 })}`;
}

const navLinks = [
  { href: "#modules", label: "Modules" },
  { href: "#notifications", label: "Notifications" },
  { href: "#orders", label: "Orders" },
  { href: "#operations", label: "Production" },
  { href: "#storefront", label: "Storefront" },
  { href: "#pricing", label: "Plans" },
  { href: "#faq", label: "FAQ" },
];

const stats = [
  { value: "16", label: "connected modules" },
  { value: "1", label: "order timeline" },
  { value: "9", label: "seeded staff roles" },
  { value: "0", label: "re-keyed order lines" },
];

const painPoints = [
  {
    title: "The order lives in three places",
    body: "A PDF in WhatsApp, a line in a notebook and a spreadsheet the merchandiser keeps privately. Nobody is sure which one the floor is working from.",
    fix: "One order record carries the buyer, spec, lines, promised date and every stage until dispatch.",
  },
  {
    title: "Production news arrives at 10pm",
    body: "Supervisors write output on paper, the manager re-enters it at night, and by morning the number has already changed.",
    fix: "Supervisors log input, good, reject and rework against a machine and shift as the roll comes off.",
  },
  {
    title: "Stock is discovered, not known",
    body: "Fabric is found short only when the line is already set up. Yarn bags are counted twice and still disagree.",
    fix: "Receipts, issues, transfers, reservations and counts update one ledger your team can actually trust.",
  },
  {
    title: "Month-end is a reconciliation project",
    body: "Invoices, receipts, credit notes and statements are stitched together after the fact, and someone still has to call the buyer.",
    fix: "GST invoices, receipts, allocations and ageing stay connected, so the ledger closes with the month.",
  },
];

const modules = [
  { name: "Customers & CRM", body: "Buyer records, GST details, credit terms, per-customer prices and statements." },
  { name: "Quotations", body: "Draft, send, accept and convert to a confirmed order without retyping lines." },
  { name: "Sales orders", body: "Order specs, priorities, promised dates, reschedules and cancellations with a reason." },
  { name: "Calendar", body: "Received, promised and delivery events in month and agenda views, with overdue flags." },
  { name: "Products & BOM", body: "Catalogue, variants, units and multi-level bill of materials with revisions." },
  { name: "Inventory", body: "Warehouses, lots, reservations, transfers, adjustments and posted stock counts." },
  { name: "Procurement", body: "Requisitions, purchase orders, goods receipts, supplier bills and payments." },
  { name: "Production", body: "Routes, work orders, stage hand-offs, daily entries and WIP ageing." },
  { name: "Planning & capacity", body: "Work centres, capacity by date range and machine-aware scheduling." },
  { name: "Workforce & payroll", body: "Workers, attendance, leave, shifts and monthly, daily, hourly or piece-rate payroll." },
  { name: "Machines & maintenance", body: "Machine registry, breakdowns, downtime and preventive maintenance schedules." },
  { name: "Quality & rework", body: "Inspections, defects, rework orders and customer returns with disposition." },
  { name: "Billing & GST", body: "Tax invoices, credit and debit notes, receipts, allocations and ageing." },
  { name: "Reports", body: "Orders, stock, production, labour, profitability, tax and machine utilisation." },
  { name: "Storefront", body: "A branded public order page for buyers, with its own catalogue and checkout." },
  { name: "Integrations & MCP", body: "Razorpay, Stripe, PayPal, calendars, webhooks, WhatsApp and agent access." },
];

const reports = [
  "Order register with status and promised dates",
  "Production output by worker, machine and stage",
  "WIP quantity, value and ageing buckets",
  "Material consumption and shortage",
  "Stock valuation and ledger movement",
  "Procurement spend and open purchase orders",
  "Machine utilisation and downtime",
  "Quality rejects, rework and returns",
  "Dispatch register and pending deliveries",
  "Labour cost and payroll summary",
  "Order profitability",
  "Receivables ageing and tax summary",
];

const roles = [
  { role: "Owner", body: "One view of sales, production, cash and risk. Approve plans, control prices and see which buyers carry the order book." },
  { role: "Merchandiser", body: "Own the buyer relationship: quotations, samples, order changes, promised dates and the conversation around them." },
  { role: "Production manager", body: "Plan routes, release work orders, watch stage balances and capacity, and unblock the floor before a date slips." },
  { role: "Supervisor", body: "Record output by shift and machine in seconds, hand off to the next stage and flag rejects while the cause is still visible." },
  { role: "Storekeeper", body: "Receive yarn and trims against lots, issue to work orders, transfer between locations and post an honest count." },
  { role: "Accountant", body: "Issue invoices, record receipts, apply credit notes, chase ageing and reconcile the buyer statement without chasing the floor." },
];

const implementation = [
  { step: "01", title: "Start the workspace", body: "Create the organisation, invite the first owners and open the five-step setup wizard." },
  { step: "02", title: "Shape the unit", body: "Add the business profile and logo, locations, shifts and invite the team with the right roles." },
  { step: "03", title: "Bring your data", body: "Import customers, suppliers and catalogue items, then create the first order or quotation manually to check the flow." },
  { step: "04", title: "Walk one order", body: "Take a real order from confirmation through a work order, production entry, QC and delivery so the team learns on familiar work." },
  { step: "05", title: "Turn on the perimeter", body: "Add payment credentials, calendar sync, notifications and the buyer storefront when the core loop feels settled." },
];

const faqs = [
  {
    q: "Is Sewio only for knitting units?",
    a: "No. The product is shaped around garment work generally: knitting, winding, dyeing, cutting, stitching, finishing, packing and job work processing. The order specification includes yarn and fabric fields such as GSM, counts, loop length, texture, mill and roll weight, but you only fill in what your unit actually uses.",
  },
  {
    q: "Can we record outsourced stages and job work?",
    a: "Yes. Routes can include outsourced operations, and accepted or rejected quantities are tracked when material comes back. Stage hand-offs, WIP balances and capacity views keep outsourced work visible next to in-house work.",
  },
  {
    q: "How does GST billing work?",
    a: "Invoices are calculated server-side from line quantities, rates and tax rates, with tenant and customer snapshots, round-off and amount in words. You can issue, void, record receipts against one or many invoices, raise credit and debit notes, and see ageing by bucket. A customer-level GST switch lets you bill selected buyers at zero tax while keeping the rest unchanged.",
  },
  {
    q: "Can we import our existing customers and products?",
    a: "Settings includes import and export for the main records, with job feedback as rows are processed. Exports can also be scheduled. The safest path is to import customers and catalogue items first, then create the first few orders by hand so the team understands the flow before bulk history arrives.",
  },
  {
    q: "How do buyers place orders on the storefront?",
    a: "You publish a storefront from Settings, choose a theme and copy, and share the address, for example order.yourcompany.com/your-slug. Buyers browse your active catalogue, build quantities, add their contact details and send the order. It arrives as a draft sales order with a matched or newly created customer, ready for your team to confirm.",
  },
  {
    q: "Can we stop a supervisor from seeing prices or payroll?",
    a: "Yes. Sewio ships with seeded roles and permission codes, and permissions are enforced on the server, not only hidden in the interface. You can create custom roles and assign them per member. Cross-tenant access returns not-found rather than leaking another company's record.",
  },
  {
    q: "Does it work on the factory floor?",
    a: "The workspace is responsive and the production flow is built around short forms: work order, stage, machine, shift, worker, unit and quantities. Supervisors can record a shift from a tablet or phone without opening a spreadsheet.",
  },
  {
    q: "What about multiple units or locations?",
    a: "A workspace can hold several workshops, warehouses and storage locations. Stock, production, machines and shifts are scoped to the tenant, and plans can limit users and locations. The super-admin console tracks those limits per plan.",
  },
  {
    q: "Which integrations are available?",
    a: "Payment credentials for Razorpay, Stripe and PayPal; Google Calendar sync and a subscribeable iCal feed; a notification center with branded email templates, staff inbox, customer updates, webhook and WhatsApp channels; and an MCP endpoint with scoped API keys so an AI agent can read customers, orders, the dashboard and the catalogue. Each integration has a configuration screen and a connection test where applicable.",
  },
  {
    q: "Can we let an AI agent read our data?",
    a: "The MCP tab issues scoped API keys for the Sewio MCP server. An agent can list customers, orders and products and read the dashboard summary, limited by the scopes and expiry you choose. Keys are shown once and stored as hashes; revoking one takes effect on the next request.",
  },
  {
    q: "How long does setup take?",
    a: "The workspace can be opened in an afternoon: profile, locations, shifts and team. Most of the time goes into agreeing your catalogue, routes and opening balances, not into configuring software. Start with one real order and one real work order, then widen the rollout.",
  },
  {
    q: "What happens to our data if we stop?",
    a: "Your records are tenant-scoped and exportable from Settings. Imports and scheduled exports cover the core registers, and invoices, challans and statements print as PDFs. Platform administration is separate from the business workspace, so an owner keeps control of their company data.",
  },
];

const comparison = [
  { area: "Order and sample history", sheets: "Scattered files and chat", erp: "Often a custom project", sewio: "Built in from day one" },
  { area: "Production by machine and shift", sheets: "Paper, re-typed later", erp: "Bolted-on module", sewio: "Native floor capture" },
  { area: "Yarn and fabric specifications", sheets: "Free-text columns", erp: "Rarely modelled", sewio: "GSM, counts, loop, texture, mill" },
  { area: "Storefront for buyers", sheets: "Not possible", erp: "Separate commerce stack", sewio: "Included, themed per tenant" },
  { area: "Billing and receivables", sheets: "Manual reconciliation", erp: "Finance-only view", sewio: "Connected to orders and dispatch" },
  { area: "Setup time", sheets: "Instant, then endless upkeep", erp: "Weeks or months", sewio: "Guided wizard, days not quarters" },
];

export function Landing() {
  const [plans, setPlans] = useState<LandingPlan[]>([]);
  const [pricingMeta, setPricingMeta] = useState({ trial_days: 14, default_plan_code: "starter" });

  useEffect(() => {
    let cancelled = false;
    api.publicPlans()
      .then((result) => {
        if (cancelled) return;
        if (result.data.length > 0) setPlans(result.data.map(planFromAPI));
        const meta = result.meta as { trial_days?: number; default_plan_code?: string } | undefined;
        if (meta) {
          setPricingMeta({
            trial_days: meta.trial_days ?? 14,
            default_plan_code: meta.default_plan_code ?? "starter",
          });
        }
      })
      .catch(() => undefined);
    return () => { cancelled = true; };
  }, []);

  const pricingPlans = plans.length > 0 ? plans : fallbackPlans;
  const trialDays = pricingMeta.trial_days;
  const defaultPlanName = pricingPlans.find((plan) => plan.code === pricingMeta.default_plan_code)?.name ?? "Starter";

  const auth = siteURL("auth");
  const admin = siteURL("admin");
  const superadmin = siteURL("superadmin");
  const order = siteURL("order");

  return (
    <div className="landing" id="top">
      <header className="landing-nav">
        <a className="landing-brand" href="/">
          <img src={sewioLogo} alt="Sewio" />
        </a>
        <nav className="landing-nav-links" aria-label="Product">
          {navLinks.map((link) => <a key={link.href} href={link.href}>{link.label}</a>)}
        </nav>
        <div className="landing-nav-actions">
          <a className="btn btn-ghost btn-sm" href={auth}>Sign in</a>
          <a className="btn btn-primary btn-sm" href={admin}>Open workspace</a>
        </div>
      </header>

      <main>
        <section className="landing-hero">
          <span className="landing-eyebrow">Built for garment manufacturing</span>
          <h1>Run the mill.<br />Not the spreadsheets.</h1>
          <p>
            Sewio is the operating system for a garment unit: orders, sampling, planning,
            production, inventory, quality, workforce, billing and a buyer storefront on one
            timeline. Your team spends the day making, not reconciling three versions of the truth.
          </p>
          <div className="landing-hero-actions">
            <a className="btn btn-primary" href={auth}>Start with your team</a>
            <a className="btn btn-ghost" href={order}>Order portal</a>
          </div>
          <div className="landing-trust">
            <span>Knitting</span><span>Winding</span><span>Stitching</span><span>Dyeing</span><span>Finishing</span><span>Job work</span>
          </div>

          <div className="landing-window" aria-hidden="true">
            <div className="landing-window-bar">
              <span /><span /><span />
              <small>admin-sewio.sewio.app</small>
            </div>
            <div className="landing-window-body">
              <div className="landing-window-side">
                <strong>Overview</strong>
                <span>Orders</span>
                <span>Production</span>
                <span>Customers</span>
                <span>Inventory</span>
                <span>Billing</span>
              </div>
              <div className="landing-window-main">
                <div className="landing-window-kpis">
                  <div><small>Open orders</small><strong>18</strong></div>
                  <div><small>In production</small><strong>7</strong></div>
                  <div><small>Outstanding</small><strong>₹4.2L</strong></div>
                </div>
                <div className="landing-window-chart">
                  <span style={{ height: "38%" }} /><span style={{ height: "62%" }} />
                  <span style={{ height: "48%" }} /><span style={{ height: "84%" }} />
                  <span style={{ height: "70%" }} /><span style={{ height: "92%" }} />
                  <span style={{ height: "76%" }} />
                </div>
              </div>
            </div>
          </div>
        </section>

        <section className="landing-stats-band" aria-label="Platform at a glance">
          {stats.map((stat) => (
            <div key={stat.label}><strong>{stat.value}</strong><span>{stat.label}</span></div>
          ))}
        </section>

        <section className="landing-section" id="why">
          <div className="landing-section-head landing-section-head-wide">
            <span className="landing-eyebrow">Why teams switch</span>
            <h2>The work is hard enough. The tracking should not be.</h2>
            <p>
              Most units do not lack effort; they lack a single record. The order, the roll, the
              invoice and the buyer conversation all drift apart, and someone spends the evening
              putting them back together. Sewio is built around the one loop that matters: a buyer
              asks, you make, you deliver, you get paid.
            </p>
          </div>
          <div className="landing-pain-grid">
            {painPoints.map((point, index) => (
              <article className="landing-pain" key={point.title}>
                <span className="landing-feature-index">0{index + 1}</span>
                <h3>{point.title}</h3>
                <p>{point.body}</p>
                <div className="landing-pain-fix"><strong>With Sewio</strong><span>{point.fix}</span></div>
              </article>
            ))}
          </div>
        </section>

        <section className="landing-section" id="modules">
          <div className="landing-section-head landing-section-head-wide">
            <span className="landing-eyebrow">One workspace</span>
            <h2>Sixteen modules. One tenant, one permission model, one audit trail.</h2>
            <p>
              You do not have to buy a different product for the floor, the store and the office.
              Each module is scoped to your company, shares the same customers, products and units,
              and is protected by the same roles. Start with two modules and switch on the rest as
              the team is ready.
            </p>
          </div>
          <div className="landing-module-grid">
            {modules.map((module, index) => (
              <article className="landing-module" key={module.name}>
                <div className="landing-module-head">
                  <span className="landing-module-index">{String(index + 1).padStart(2, "0")}</span>
                  <h3>{module.name}</h3>
                </div>
                <p>{module.body}</p>
              </article>
            ))}
          </div>
        </section>

        <section className="landing-section landing-deep" id="orders">
          <div className="landing-deep-copy">
            <span className="landing-eyebrow">Orders & sampling</span>
            <h2>From the first enquiry to the last challan, one order record.</h2>
            <p>
              A buyer asks for a price, then a sample, then a colour, then a change of date. In
              most units each of those steps lands in a different place. Sewio keeps the quotation,
              the confirmed order, the specification and every reschedule on the same record, with
              a timeline that shows who changed what and why.
            </p>
            <p>
              Order lines carry the fields a garment order actually needs: description, quantity,
              unit, rate and tax, plus yarn and fabric detail such as GSM, mill name, counts, bag
              count, error rate, roll weight, loop length and texture. Deliveries are planned
              against the same lines, over-delivery is blocked, and the order status follows the
              quantities that actually left the gate.
            </p>
            <ul className="landing-check-list">
              <li>Quotations that convert to orders without re-keying</li>
              <li>Per-line delivered quantities and partial dispatch</li>
              <li>Promised date changes with a reason and audit trail</li>
              <li>Customer-specific prices and per-customer GST preference</li>
              <li>Month and agenda calendar with overdue indicators</li>
            </ul>
            <a className="btn btn-primary" href={auth}>Open the order book</a>
          </div>
          <div className="landing-panel landing-order-panel" aria-hidden="true">
            <div className="landing-panel-head">
              <div><small>Sales order</small><strong>ORD-00042</strong></div>
              <span className="landing-panel-badge">In production</span>
            </div>
            <div className="landing-panel-rows">
              <div><span>Buyer</span><strong>Meena Apparel</strong></div>
              <div><span>Promised</span><strong>12 Dec 2026</strong></div>
              <div><span>Spec</span><strong>180 GSM · 24s combed</strong></div>
              <div><span>Mill</span><strong>Sri Mills</strong></div>
              <div><span>Roll weight</span><strong>25.5 kg</strong></div>
            </div>
            <div className="landing-panel-lines">
              <div><span>Combed cotton jersey</span><strong>1,200 kg</strong></div>
              <div><span>Rib 1×1</span><strong>180 kg</strong></div>
              <div><span>Loop length</span><strong>2.85 mm</strong></div>
            </div>
            <div className="landing-panel-foot">
              <span>2 deliveries planned</span><strong>₹3,46,500</strong>
            </div>
          </div>
        </section>

        <section className="landing-section landing-deep landing-deep-reverse" id="operations">
          <div className="landing-deep-copy">
            <span className="landing-eyebrow">Production & the floor</span>
            <h2>Record a shift while the roll is still on the machine.</h2>
            <p>
              Production happens in small exchanges: the machine starts, the roll comes off, the
              bundle moves to stitching, three pieces are set aside. If those exchanges are written
              on paper, the system is already a day behind. Sewio gives supervisors a short form and
              turns each entry into stage balances, work-order totals and WIP ageing.
            </p>
            <p>
              Routes define the ordered stages. Work orders can be raised from a sales order or on
              their own, then released, started, completed or cancelled. Stage hand-offs validate
              quantity before the next operation begins. Outsourced stages are tracked next to
              in-house work, and work centres show capacity by date range so planning is not a
              guess made on a whiteboard.
            </p>
            <ul className="landing-check-list">
              <li>Daily entries by worker, machine, shift, hours and unit</li>
              <li>Input, good, reject and rework quantities per stage</li>
              <li>Stage hand-offs with quantity validation</li>
              <li>WIP quantity, value and ageing buckets</li>
              <li>Capacity by work centre and planned dates</li>
            </ul>
          </div>
          <div className="landing-panel" aria-hidden="true">
            <div className="landing-shift-head">
              <div><small>Production entry</small><strong>Circular 04 · Shift A</strong></div>
              <span className="landing-panel-badge">Posted</span>
            </div>
            <div className="landing-shift-row"><span>Work order</span><strong>WO-00118</strong></div>
            <div className="landing-shift-row"><span>Stage</span><strong>Knitting</strong></div>
            <div className="landing-shift-row"><span>Shift</span><strong>06:00 – 14:00</strong></div>
            <div className="landing-shift-row"><span>Machine</span><strong>Circular 04</strong></div>
            <div className="landing-shift-row"><span>Input</span><strong>1,200 kg</strong></div>
            <div className="landing-shift-row"><span>Good</span><strong>1,164 kg</strong></div>
            <div className="landing-shift-row"><span>Reject</span><strong className="danger">24 kg</strong></div>
            <div className="landing-shift-row"><span>Rework</span><strong>12 kg</strong></div>
            <div className="landing-shift-foot">
              <span>Reject rate</span><strong>2.0%</strong>
            </div>
          </div>
        </section>

        <section className="landing-section landing-deep" id="planning">
          <div className="landing-deep-copy">
            <span className="landing-eyebrow">Planning, BOM and procurement</span>
            <h2>Know what the order needs before the line runs short.</h2>
            <p>
              A confirmed order quietly creates demand for yarn, trims, packing and time. Sewio
              keeps the bill of materials next to the product, previews requirements and compares
              them with what is available, so a shortage is a conversation today rather than a
              stoppage on Friday.
            </p>
            <p>
              Purchasing follows the same thread. Warehouse teams raise requisitions, approvers
              turn them into purchase orders, and goods receipts capture accepted and rejected
              quantities. Posting a receipt updates stock, the ledger and the purchase-order status
              in one step. Supplier bills and payments close the loop without a second spreadsheet.
            </p>
            <ul className="landing-check-list">
              <li>Multi-level BOM with revisions and release</li>
              <li>Gross requirement, availability and shortage preview</li>
              <li>Purchase requisitions with approval and PO conversion</li>
              <li>Goods receipts with accepted and rejected quantities</li>
              <li>Supplier bills, payments and purchase history</li>
            </ul>
          </div>
          <div className="landing-panel" aria-hidden="true">
            <div className="landing-panel-head">
              <div><small>Purchase order</small><strong>PO-00031 · Sri Mills</strong></div>
              <span className="landing-panel-badge">Sent</span>
            </div>
            <div className="landing-panel-lines">
              <div><span>Combed cotton yarn 30s</span><strong>1,800 kg</strong></div>
              <div><span>Polyester filament 150D</span><strong>420 kg</strong></div>
              <div><span>Elastane 40D</span><strong>60 kg</strong></div>
            </div>
            <div className="landing-panel-rows">
              <div><span>Needed by</span><strong>08 Dec 2026</strong></div>
              <div><span>Receipts</span><strong>1 of 2 posted</strong></div>
              <div><span>Accepted</span><strong>1,200 kg</strong></div>
            </div>
            <div className="landing-panel-foot">
              <span>Linked requisition</span><strong>PR-00009</strong>
            </div>
          </div>
        </section>

        <section className="landing-section landing-deep landing-deep-reverse" id="inventory">
          <div className="landing-deep-copy">
            <span className="landing-eyebrow">Inventory & traceability</span>
            <h2>Yarn, trims and finished goods with a history you can follow.</h2>
            <p>
              Stock is not a number typed into a sheet at the end of the week; it is the result of
              every receipt, issue, transfer and adjustment. Sewio keeps an append-only ledger and
              derives balances from it, with lot numbers recorded at receipt and carried into the
              balance rows.
            </p>
            <p>
              Quantity is protected at the edges: over-issue is refused, negative stock is blocked,
              reservations hold material against demand and stock counts post a variance rather than
              silently overwriting what was there. Low-stock alerts catch the items that run out
              without warning.
            </p>
            <ul className="landing-check-list">
              <li>Warehouses and storage locations</li>
              <li>Lot tracking on receipts and balances</li>
              <li>Reservations and release against work</li>
              <li>Transfers and signed adjustments</li>
              <li>Stock counts with submit, approve and post</li>
            </ul>
          </div>
          <div className="landing-panel landing-inventory-panel" aria-hidden="true">
            <div className="landing-panel-head">
              <div><small>Stock balance</small><strong>Yarn warehouse</strong></div>
              <span className="landing-panel-badge">Live</span>
            </div>
            <div className="landing-panel-lines">
              <div><span>Combed cotton 30s · Lot Y-118</span><strong>1,240 kg</strong></div>
              <div><span>Polyester 150D · Lot P-077</span><strong>380 kg</strong></div>
              <div><span>Rib 2×2 · Lot R-024</span><strong>96 kg</strong></div>
            </div>
            <div className="landing-panel-rows">
              <div><span>Reserved</span><strong>520 kg</strong></div>
              <div><span>Available</span><strong>1,196 kg</strong></div>
              <div><span>Reorder alert</span><strong className="danger">Polyester 150D</strong></div>
            </div>
            <div className="landing-panel-foot">
              <span>Ledger entries today</span><strong>14</strong>
            </div>
          </div>
        </section>

        <section className="landing-section" id="workforce">
          <div className="landing-section-head landing-section-head-wide">
            <span className="landing-eyebrow">People, machines and quality</span>
            <h2>The floor is people, machines and a standard. Keep all three visible.</h2>
            <p>
              A production number only helps if it can be traced to the shift that made it and the
              machine that ran it. Sewio connects attendance and wages to the same entries that feed
              output, tracks downtime and maintenance against machines, and records inspections and
              rework against work orders instead of a separate quality file.
            </p>
          </div>
          <div className="landing-triptych">
            <article className="landing-triptych-card">
              <h3>Workforce & payroll</h3>
              <p>Workers with wage type and rate, attendance by date with hours and overtime, leave
                types and requests, shift timings, and payroll runs for monthly, daily, hourly or
                piece-rate wages.</p>
              <ul>
                <li>Attendance and overtime</li>
                <li>Casual and paid leave</li>
                <li>Shift timings used by production</li>
                <li>Payroll by wage type</li>
              </ul>
            </article>
            <article className="landing-triptych-card">
              <h3>Machines & maintenance</h3>
              <p>A machine registry with status, breakdowns and downtime, plus preventive maintenance
                schedules with a due list and completed records. Machine utilisation appears in
                reports next to output and capacity.</p>
              <ul>
                <li>Machine codes and status</li>
                <li>Downtime and breakdowns</li>
                <li>Preventive schedules</li>
                <li>Utilisation reporting</li>
              </ul>
            </article>
            <article className="landing-triptych-card">
              <h3>Quality, rework & returns</h3>
              <p>QC templates and inspections with pass, fail and hold, defects with severity and
                disposition, rework orders that move through their own lifecycle, and customer
                returns that are received, inspected and posted.</p>
              <ul>
                <li>Inspections with quantities</li>
                <li>Defect disposition</li>
                <li>Rework lifecycle</li>
                <li>Returns and credit</li>
              </ul>
            </article>
          </div>
        </section>

        <section className="landing-section landing-deep" id="billing">
          <div className="landing-deep-copy">
            <span className="landing-eyebrow">Billing, GST and cash</span>
            <h2>Invoice the work you actually delivered.</h2>
            <p>
              An invoice is only useful if it agrees with the order and the dispatch. Sewio raises
              tax invoices from an order or from manual lines, snapshots the customer name and GSTIN,
              calculates tax per line, rounds off and writes the amount in words using Indian
              numbering.
            </p>
            <p>
              Receipts can be allocated across several invoices, over-allocation is refused, and
              unallocated balances remain visible. Credit and debit notes adjust the invoice balance,
              statements print as PDFs, and ageing reports show who is late by how much. If a buyer
              prefers to pay online, a payment link can be created through the configured gateway.
            </p>
            <ul className="landing-check-list">
              <li>Draft, issued, partially paid and paid lifecycle</li>
              <li>Receipts with multiple allocations</li>
              <li>Credit and debit notes with PDFs</li>
              <li>Customer statements and receivables ageing</li>
              <li>Razorpay, Stripe and PayPal payment links</li>
            </ul>
          </div>
          <div className="landing-panel landing-invoice-panel" aria-hidden="true">
            <div className="landing-invoice-head">
              <div><small>Tax invoice</small><strong>INV-00087</strong></div>
              <span className="landing-panel-badge">Partially paid</span>
            </div>
            <div className="landing-panel-rows">
              <div><span>Buyer</span><strong>Meena Apparel</strong></div>
              <div><span>GSTIN</span><strong>29AABCK1234F1Z5</strong></div>
              <div><span>Due</span><strong>15 Dec 2026</strong></div>
            </div>
            <div className="landing-panel-lines">
              <div><span>Combed cotton jersey</span><strong>₹3,00,000</strong></div>
              <div><span>Rib 1×1</span><strong>₹50,400</strong></div>
              <div><span>GST 5%</span><strong>₹17,520</strong></div>
            </div>
            <div className="landing-panel-foot">
              <span>Balance outstanding</span><strong>₹2,17,920</strong>
            </div>
            <div className="landing-invoice-actions">
              <span>Pay link ready</span><span>Statement PDF</span>
            </div>
          </div>
        </section>

        <section className="landing-section landing-storefront" id="storefront">
          <div className="landing-storefront-copy">
            <span className="landing-eyebrow">Storefront</span>
            <h2>A buyer portal that looks like your business, not a marketplace.</h2>
            <p>
              Not every buyer wants to send a WhatsApp message and wait for a PDF. Turn on the
              storefront and share one address. Buyers see your logo, colours, story and current
              catalogue, build an order and send it straight into your order book. The order arrives
              as a draft with the buyer matched or created, so your team confirms price and
              availability before production starts.
            </p>
            <p>
              The editor works like a small site builder: headline, subheadline, about copy, contact
              details, footer note, accent and surface colours, typeface, corner radius, up to eight
              content sections, minimum order value and lead time. A live preview shows the result
              before you publish.
            </p>
            <ul className="landing-check-list">
              <li>Publish at order.yourcompany.com/your-slug</li>
              <li>Theme, copy and sections without a developer</li>
              <li>Live catalogue from your active products</li>
              <li>Buyer orders arrive as confirmable drafts</li>
              <li>Logo, colour and type match your unit</li>
            </ul>
            <a className="btn btn-primary" href={admin}>Set up your storefront</a>
          </div>
          <div className="landing-storefront-mock" aria-hidden="true">
            <div className="landing-storefront-top">
              <span className="landing-storefront-mark">P</span>
              <div><strong>Palma Textiles</strong><small>Order from our mill</small></div>
            </div>
            <div className="landing-storefront-hero">
              <h3>Cotton jersey, made in Tiruppur.</h3>
              <p>Browse the catalogue and send your order directly to our team.</p>
            </div>
            <div className="landing-storefront-products">
              <div><span className="mock-swatch" /><strong>Combed cotton jersey</strong><small>₹250 / kg</small></div>
              <div><span className="mock-swatch alt" /><strong>Rib 1×1</strong><small>₹280 / kg</small></div>
            </div>
            <div className="landing-storefront-cart">
              <span>3 items</span><strong>₹18,640</strong>
            </div>
          </div>
        </section>

        <section className="landing-section" id="integrations">
          <div className="landing-section-head landing-section-head-wide">
            <span className="landing-eyebrow">Integrations & agent access</span>
            <h2>Connect payments, calendars, messages and the tools your team already uses.</h2>
            <p>
              Integrations live in Settings with credentials, status and a test where the provider
              supports one. They are tenant-scoped, so each business connects its own accounts.
              Sewio can also expose itself to an AI agent through MCP with narrowly scoped keys.
            </p>
          </div>
          <div className="landing-integration-grid">
            <article><strong>Payments</strong><span>Razorpay</span><span>Stripe</span><span>PayPal</span><p>Test credentials, create a hosted payment link from an invoice and receive signed webhooks.</p></article>
            <article><strong>Calendar</strong><span>Google Calendar</span><span>iCal feed</span><p>Sync promised and delivery dates, or subscribe to a live calendar feed from Outlook or Apple Calendar.</p></article>
            <article><strong>Notifications</strong><span>Email</span><span>In-app</span><span>Webhook</span><span>WhatsApp Cloud</span><p>Send branded order, invoice, payment and customer updates from one notification hub, with templates, delivery history and controlled approvals for copy changes.</p></article>
            <article><strong>Agents</strong><span>MCP server</span><span>Scoped API keys</span><p>Let an agent read customers, orders, products and the dashboard within scopes and an expiry you control.</p></article>
          </div>
        </section>

        <section className="landing-section landing-deep" id="notifications">
          <div className="landing-section-head landing-section-head-wide">
            <span className="landing-eyebrow">Notifications & templates</span>
            <h2>Every update reaches the right people, in the right words.</h2>
            <p>
              Orders, invoices, payments, inventory, production, quality, dispatch, customer updates and CRM follow-ups
              all run through one notification center. Staff see an in-app inbox; customers get clear emails for the
              events you enable. Recipients can be chosen by role or by person, and customer notifications stay
              separate from internal team alerts.
            </p>
          </div>
          <div className="landing-integration-grid">
            <article><strong>One notification center</strong><span>Staff inbox</span><span>Customer email</span><p>Configure which events notify your team and customers, choose channels and recipients, and review delivery history from one place.</p></article>
            <article><strong>Branded email templates</strong><span>Rich HTML + text</span><span>Live preview</span><p>Use rich responsive templates with your organisation name, logo and footer, preview with real sample data, and send a test before going live.</p></article>
            <article><strong>Controlled template changes</strong><span>Draft</span><span>Review</span><span>Publish</span><p>Business owners can tailor notification wording; changes are reviewed and approved before they replace the live template, so unreviewed copy never reaches customers.</p></article>
            <article><strong>Reliable email delivery</strong><span>Queued</span><span>Retries</span><span>Suppression</span><p>Emails use your configured SMTP or email provider, with background delivery, retries on temporary failures, bounce and unsubscribe handling, and delivery logs.</p></article>
          </div>
          <p className="muted small">Notification template customization is available on eligible plans, and each organisation can customise only the events and templates enabled for it.</p>
        </section>

        <section className="landing-section landing-split" id="reports">
          <div>
            <span className="landing-eyebrow">Reporting & insight</span>
            <h2>A dashboard that answers the question before the meeting.</h2>
            <p>
              The overview is not a wall of charts. It opens with four numbers that decide the day:
              open orders, outstanding cash, invoiced this month and received this month. Below that,
              business insight tiles cover revenue growth, average order value, on-time delivery,
              collection rate, days sales outstanding, repeat customers, reject rate and overdue
              receivables. Top customers and receivables ageing sit next to a seven-day sales chart
              and the value of the order book by stage.
            </p>
            <p>
              When you need the detail, the report library covers the registers the accountant and
              the production manager actually ask for. Exports can be immediate or scheduled, and the
              same tenant and permission rules apply to every row.
            </p>
          </div>
          <div className="landing-report-list">
            {reports.map((report) => <span key={report}>{report}</span>)}
          </div>
        </section>

        <section className="landing-section" id="roles">
          <div className="landing-section-head landing-section-head-wide">
            <span className="landing-eyebrow">Built around roles</span>
            <h2>Everyone sees the part of the unit they are responsible for.</h2>
            <p>
              Sewio ships with seeded roles and permission codes, and every check happens on the
              server. Owners see the whole picture; supervisors get a short floor form; accountants
              get billing and receivables without access to the shop floor; custom roles can be built
              when a real team does not match a template.
            </p>
          </div>
          <div className="landing-role-grid">
            {roles.map((role) => (
              <article className="landing-role" key={role.role}>
                <h3>{role.role}</h3>
                <p>{role.body}</p>
              </article>
            ))}
          </div>
        </section>

        <section className="landing-section" id="implementation">
          <div className="landing-section-head landing-section-head-wide">
            <span className="landing-eyebrow">Implementation</span>
            <h2>A first week that ends with a real order, not a demo.</h2>
            <p>
              The setup wizard exists so the first hour is not a blank screen. It walks through the
              business profile, locations, shifts, invitations and a review, then activates the
              workspace. From there, the fastest path is to run one real order end to end before
              loading years of history.
            </p>
          </div>
          <ol className="landing-timeline">
            {implementation.map((item) => (
              <li key={item.step}>
                <span className="landing-timeline-step">{item.step}</span>
                <div>
                  <h3>{item.title}</h3>
                  <p>{item.body}</p>
                </div>
              </li>
            ))}
          </ol>
        </section>

        <section className="landing-section landing-security" id="security">
          <div>
            <span className="landing-eyebrow">Security & scale</span>
            <h2>Tenant isolation is the default, not an add-on.</h2>
            <p>
              Every business record carries a tenant and every query is scoped to it. Cross-tenant
              requests return not-found rather than a hint that something exists. Sessions are
              opaque tokens hashed at rest, roles are checked on the server, and sensitive settings
              such as integrations sit behind manage permissions.
            </p>
          </div>
          <div className="landing-security-grid">
            <div><strong>Tenant-scoped by design</strong><span>Row-level isolation and scoped queries across every module.</span></div>
            <div><strong>Roles enforced server-side</strong><span>Seeded and custom roles with permission codes, not hidden buttons.</span></div>
            <div><strong>Passwords and MFA</strong><span>Hashed credentials, TOTP setup/disable, password reset and email verification.</span></div>
            <div><strong>Session control</strong><span>Hashed session tokens, rotation, logout and per-session active tenant.</span></div>
            <div><strong>Cache and rate limits</strong><span>Redis response cache and distributed rate limiting when configured.</span></div>
            <div><strong>Audit and outbox</strong><span>Recorded actions and events for orders, billing, onboarding and integrations.</span></div>
          </div>
        </section>

        <section className="landing-section" id="compare">
          <div className="landing-section-head landing-section-head-wide">
            <span className="landing-eyebrow">An honest comparison</span>
            <h2>What changes when the unit runs on one record.</h2>
            <p>
              Spreadsheets are excellent at starting and terrible at agreeing. Large ERPs can model
              almost anything, usually after a long configuration project. Sewio sits between the
              two: opinionated enough to work on day one, flexible enough for a real garment unit.
            </p>
          </div>
          <div className="landing-compare-wrap" tabIndex={0} role="region" aria-label="Comparison of Sewio with spreadsheets and generic ERP">
            <table className="landing-compare">
              <thead>
                <tr><th>Area</th><th>Spreadsheets</th><th>Generic ERP</th><th className="is-sewio">Sewio</th></tr>
              </thead>
              <tbody>
                {comparison.map((row) => (
                  <tr key={row.area}>
                    <td>{row.area}</td>
                    <td>{row.sheets}</td>
                    <td>{row.erp}</td>
                    <td className="is-sewio">{row.sewio}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>

        <section className="landing-section landing-pricing" id="pricing">
          <div className="landing-section-head landing-section-head-wide">
            <span className="landing-eyebrow">Plans</span>
            <h2>Start with the loop. Add the rest when it pays for itself.</h2>
            <p>
              Every workspace begins with a trial and a setup wizard. Plans differ by users,
              locations and the entitlements your provider configures. The super-admin console shows
              those limits per plan and lets a platform administrator manage pricing, trials and
              coupon codes without a deploy.
            </p>
          </div>
          <div className="landing-plan-grid">
            {pricingPlans.map((plan, index) => {
              const featured = plan.code === "growth" || (plan.code !== "enterprise" && index === 1);
              const intervalLabel = plan.billingInterval === "yearly" ? "Yearly" : "Monthly";
              const cta = plan.code === "enterprise" ? "Talk to your provider" : "Start your trial";
              return (
                <article className={`landing-plan${featured ? " is-featured" : ""}`} key={plan.code}>
                  <span className="landing-eyebrow">
                    {plan.code === pricingMeta.default_plan_code ? "Start here" : intervalLabel}
                  </span>
                  <h3>{plan.name}</h3>
                  <div className="landing-plan-price">
                    <strong>{planPrice(plan)}</strong>
                    {Number(plan.price) > 0 && <span>/ {plan.billingInterval === "yearly" ? "year" : "month"}</span>}
                  </div>
                  <p>{plan.description}</p>
                  <ul>
                    <li>{plan.users == null ? "Unlimited users" : `Up to ${plan.users} user${plan.users === 1 ? "" : "s"}`}</li>
                    <li>{plan.locations == null ? "Unlimited locations" : `Up to ${plan.locations} location${plan.locations === 1 ? "" : "s"}`}</li>
                    {plan.features.map((feature) => <li key={feature}>{feature}</li>)}
                  </ul>
                  <a className={`btn ${featured ? "btn-primary" : "btn-ghost"}`} href={auth}>{cta}</a>
                </article>
              );
            })}
          </div>
          <p className="landing-pricing-note">
            Prices are shown in {pricingPlans[0]?.currency ?? "INR"} and exclude taxes. Every new workspace
            starts with a {trialDays}-day trial on {defaultPlanName}. Pricing and plan limits are managed
            by your platform provider.
          </p>
        </section>

        <section className="landing-section" id="faq">
          <div className="landing-section-head landing-section-head-wide">
            <span className="landing-eyebrow">Questions</span>
            <h2>What units usually ask before they start.</h2>
          </div>
          <div className="landing-faq">
            {faqs.map((item, index) => (
              <details key={item.q} open={index === 0}>
                <summary>{item.q}</summary>
                <p>{item.a}</p>
              </details>
            ))}
          </div>
        </section>

        <section className="landing-cta">
          <span className="landing-eyebrow landing-eyebrow-inverse">Start with one order</span>
          <h2>Bring the whole unit onto one timeline.</h2>
          <p>
            Open a workspace, run a real order from buyer to dispatch, and add the floor when the
            team is ready. No migration project required to see whether it fits.
          </p>
          <div className="landing-hero-actions">
            <a className="btn btn-primary" href={auth}>Sign in or start</a>
            <a className="btn btn-ghost" href={order}>Order portal</a>
          </div>
        </section>
      </main>

      <footer className="landing-footer">
        <div className="landing-footer-main">
          <div>
            <div className="landing-brand">
              <img src={sewioLogo} alt="Sewio" />
            </div>
            <p>Software for garment units that would rather make than reconcile.</p>
          </div>
          <div className="landing-footer-column">
            <strong>Product</strong>
            <a href="#modules">Modules</a>
            <a href="#orders">Orders</a>
            <a href="#operations">Production</a>
            <a href="#storefront">Storefront</a>
          </div>
          <div className="landing-footer-column">
            <strong>Company</strong>
            <a href="#why">Why Sewio</a>
            <a href="#implementation">Implementation</a>
            <a href="#security">Security</a>
            <a href="#faq">FAQ</a>
            <a href="/privacy">Privacy Policy</a>
            <a href="/terms">Terms &amp; Conditions</a>
          </div>
          <div className="landing-footer-column">
            <strong>Get started</strong>
            <a href={auth}>Sign in</a>
            <a href={admin}>Open workspace</a>
            <a href={order}>Order portal</a>
            <a href={superadmin}>Super admin</a>
          </div>
        </div>
        <div className="landing-footer-base">
          <small>© {new Date().getFullYear()} Sewio. Made for knitting, winding, stitching, dyeing and job-work units.</small>
          <a href="#top">Back to top ↑</a>
        </div>
      </footer>
    </div>
  );
}
