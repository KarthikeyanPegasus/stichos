-- Transporter and e-way bill details for dispatches.

ALTER TABLE deliveries
  ADD COLUMN transporter_name VARCHAR(160),
  ADD COLUMN transporter_gstin VARCHAR(15),
  ADD COLUMN transporter_id VARCHAR(40),
  ADD COLUMN transporter_phone VARCHAR(32),
  ADD COLUMN vehicle_number VARCHAR(40),
  ADD COLUMN transport_mode VARCHAR(20) NOT NULL DEFAULT 'road'
    CHECK (transport_mode IN ('road','rail','air','ship','pipeline','other')),
  ADD COLUMN transport_distance_km INT CHECK (transport_distance_km IS NULL OR transport_distance_km >= 0),
  ADD COLUMN eway_bill_number VARCHAR(40),
  ADD COLUMN eway_bill_date DATE,
  ADD COLUMN eway_valid_until TIMESTAMPTZ,
  ADD COLUMN eway_status VARCHAR(20) NOT NULL DEFAULT 'not_required'
    CHECK (eway_status IN ('not_required','pending','generated','cancelled'));
