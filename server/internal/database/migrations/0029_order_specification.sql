-- Order specification snapshots; revisions preserve the prior specification.

ALTER TABLE sales_orders
  ADD COLUMN specification JSONB NOT NULL DEFAULT '{}'::jsonb,
  ADD COLUMN specification_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb;
