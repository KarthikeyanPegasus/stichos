-- Shipment tracking, proof of delivery and packing-list detail.

ALTER TABLE deliveries
  ADD COLUMN dispatched_at TIMESTAMPTZ,
  ADD COLUMN delivered_at TIMESTAMPTZ,
  ADD COLUMN pod_received_at TIMESTAMPTZ,
  ADD COLUMN pod_received_by_name VARCHAR(160),
  ADD COLUMN pod_notes TEXT,
  ADD COLUMN package_count INT NOT NULL DEFAULT 0,
  ADD COLUMN gross_weight NUMERIC(19,4);

CREATE TABLE delivery_events (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  delivery_id UUID NOT NULL REFERENCES deliveries(id) ON DELETE CASCADE,
  status      VARCHAR(30) NOT NULL
              CHECK (status IN ('in_transit','out_for_delivery','delivered','exception','note')),
  location    VARCHAR(200),
  note        TEXT,
  occurred_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_by  UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX delivery_events_delivery_idx ON delivery_events(tenant_id, delivery_id, occurred_at);
