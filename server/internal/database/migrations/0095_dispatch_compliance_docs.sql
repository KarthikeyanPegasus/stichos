-- Test certificates and compliance documents attached to deliveries.

CREATE TABLE dispatch_compliance_docs (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  delivery_id      UUID NOT NULL REFERENCES deliveries(id) ON DELETE CASCADE,
  doc_type         VARCHAR(40) NOT NULL DEFAULT 'test_certificate'
                   CHECK (doc_type IN ('test_certificate','certificate_of_analysis','compliance_certificate','inspection_report','other')),
  document_number  VARCHAR(120) NOT NULL DEFAULT '',
  title            VARCHAR(200) NOT NULL,
  issuer           VARCHAR(200) NOT NULL DEFAULT '',
  issued_date      DATE,
  expiry_date      DATE,
  result           VARCHAR(20) NOT NULL DEFAULT 'pass' CHECK (result IN ('pass','fail','not_applicable')),
  attachment_id    UUID REFERENCES attachments(id) ON DELETE SET NULL,
  notes            TEXT,
  visible_to_buyer BOOLEAN NOT NULL DEFAULT TRUE,
  created_by       UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX dispatch_compliance_docs_delivery_idx ON dispatch_compliance_docs(tenant_id, delivery_id, created_at DESC);
