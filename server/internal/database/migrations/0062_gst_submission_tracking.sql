-- Provider callback tracking for e-invoice and e-way bill submissions.

ALTER TABLE gst_document_submissions
  ADD COLUMN ack_no VARCHAR(60),
  ADD COLUMN ack_date TIMESTAMPTZ,
  ADD COLUMN signed_qr TEXT,
  ADD COLUMN ewb_valid_until TIMESTAMPTZ,
  ADD COLUMN transport_mode VARCHAR(40),
  ADD COLUMN vehicle_number VARCHAR(40),
  ADD COLUMN distance_km INT,
  ADD COLUMN attempts INT NOT NULL DEFAULT 0,
  ADD COLUMN last_error TEXT,
  ADD COLUMN next_attempt_at TIMESTAMPTZ;

CREATE UNIQUE INDEX gst_submissions_provider_reference_idx
  ON gst_document_submissions(provider, reference)
  WHERE reference IS NOT NULL;
