-- Contextual help topics, role-based onboarding guides and completion tracking.

CREATE TABLE help_topics (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  key         VARCHAR(80) NOT NULL UNIQUE,
  module      VARCHAR(60) NOT NULL,
  role_scope  VARCHAR(40) NOT NULL DEFAULT 'all',
  title       VARCHAR(200) NOT NULL,
  summary     TEXT NOT NULL DEFAULT '',
  body        TEXT NOT NULL DEFAULT '',
  steps       JSONB NOT NULL DEFAULT '[]'::jsonb,
  sort_order  INT NOT NULL DEFAULT 0,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE help_progress (
  tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  topic_key    VARCHAR(80) NOT NULL,
  completed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, user_id, topic_key)
);

CREATE TABLE role_guides (
  role_code   VARCHAR(40) PRIMARY KEY,
  title       VARCHAR(160) NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  steps       JSONB NOT NULL DEFAULT '[]'::jsonb
);

INSERT INTO role_guides (role_code, title, description, steps) VALUES
  ('owner', 'Owner quick start', 'Set the workspace up, invite the team and run the first order.',
   '[{"title":"Complete the business profile","body":"Add GSTIN, address and logo in Settings → General.","page":"settings"},{"title":"Invite your team","body":"Add accounts, store and production users in Settings → Team & access.","page":"settings"},{"title":"Create a customer and order","body":"Add a customer, then record the first sales order.","page":"orders"},{"title":"Connect payments and email","body":"Configure a payment provider and SMTP in Settings → Integrations.","page":"settings"}]'::jsonb),
  ('manager', 'Manager quick start', 'Run orders, production and dispatch end to end.',
   '[{"title":"Review the order board","body":"Use the order board to see workload by stage.","page":"orders"},{"title":"Plan a work order","body":"Create a route and work order, then assign stages to workers.","page":"production"},{"title":"Dispatch and POD","body":"Plan a delivery, add tracking and record proof of delivery.","page":"orders"}]'::jsonb),
  ('accountant', 'Accountant quick start', 'Keep invoices, receipts and tax filings accurate.',
   '[{"title":"Set GST state and terms","body":"Configure supplier state code and invoice terms in Settings → Operations.","page":"settings"},{"title":"Raise invoices","body":"Issue invoices from orders and record receipts.","page":"billing"},{"title":"Prepare GST returns","body":"Download GSTR-1 and the GSTR-3B working summary from Reports.","page":"reports"}]'::jsonb),
  ('storekeeper', 'Storekeeper quick start', 'Receive, store and issue materials accurately.',
   '[{"title":"Load materials and suppliers","body":"Import or add materials, then create suppliers.","page":"inventory"},{"title":"Receive goods","body":"Post goods receipts against purchase orders.","page":"procurement"},{"title":"Count and adjust stock","body":"Run a stock count and post adjustments.","page":"inventory"}]'::jsonb),
  ('production', 'Production quick start', 'Release work orders and capture floor output.',
   '[{"title":"Create a route","body":"Define the stage sequence once per product family.","page":"production"},{"title":"Release a work order","body":"Create a work order from an order and release it.","page":"production"},{"title":"Set worker PINs","body":"Give operators a PIN so they can use the floor portal.","page":"workforce"}]'::jsonb),
  ('sales', 'Sales quick start', 'Turn enquiries into confirmed orders.',
   '[{"title":"Add customers","body":"Capture GSTIN, contacts and delivery addresses.","page":"customers"},{"title":"Send quotations","body":"Create and convert a quotation into an order.","page":"quotations"},{"title":"Track targets","body":"Attribute orders to a sales rep and review targets in Reports.","page":"reports"}]'::jsonb),
  ('worker', 'Floor quick start', 'Sign in and record your production.',
   '[{"title":"Sign in to the floor portal","body":"Use the company code, worker code and PIN at /worker.","page":"production"},{"title":"Open your assigned work","body":"Pick an assigned stage and record good, reject and rework quantities.","page":"production"}]'::jsonb)
ON CONFLICT (role_code) DO NOTHING;

INSERT INTO help_topics (key, module, role_scope, title, summary, body, steps, sort_order) VALUES
  ('getting-started', 'general', 'all', 'Getting started with Sewio', 'Set up the workspace and invite your team.',
   'Start with the business profile, locations and team, then add customers and your first order.', '["Complete Settings → General","Invite team members","Add a customer","Create the first order"]'::jsonb, 10),
  ('orders', 'orders', 'all', 'Orders and the board', 'Create orders, use the board and track deliveries.',
   'Orders carry customer PO, delivery address and shipping terms. Switch between list and board, save views, and open an order for deliveries, messages and change requests.', '["Create an order","Switch to Board","Open an order","Plan a delivery"]'::jsonb, 20),
  ('production', 'production', 'all', 'Production and workers', 'Release work orders and capture floor output.',
   'Create a route, release a work order, assign stages and use the quick grid or worker portal for entries.', '["Create a route","Release a work order","Assign a worker","Record output"]'::jsonb, 30),
  ('billing', 'billing', 'all', 'Invoices and receipts', 'Bill orders and record payments.',
   'Generate invoices from orders, issue them, record receipts and send reminders.', '["Create an invoice","Issue the invoice","Record a receipt"]'::jsonb, 40),
  ('gst', 'reports', 'accountant', 'GST returns', 'GSTR-1, GSTR-3B and period close.',
   'Download GSTR-1 and the GSTR-3B working summary, then close the period to snapshot totals.', '["Set the GST state code","Download GSTR-1","Review GSTR-3B","Close the period"]'::jsonb, 50),
  ('inventory', 'inventory', 'storekeeper', 'Materials and stock', 'Receipts, issues and stock counts.',
   'Post goods receipts, issue materials to production and reconcile counts.', '["Add materials","Post a goods receipt","Run a stock count"]'::jsonb, 60),
  ('workforce', 'workforce', 'all', 'Workers and attendance', 'Worker records, PINs and payroll.',
   'Create workers, set floor PINs, record attendance and run payroll.', '["Add a worker","Set a floor PIN","Record attendance"]'::jsonb, 70),
  ('support', 'general', 'all', 'Getting help', 'Support tickets and the status page.',
   'Open a support ticket from the Support page. Check service health on /status.', '["Open Support","Create a ticket","Check /status"]'::jsonb, 80)
ON CONFLICT (key) DO NOTHING;
