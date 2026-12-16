-- Sewio Sales & CRM (Super Admin platform-scoped prospect acquisition system).
--
-- These tables are platform-scoped (not tenant-owned) and are only reachable
-- through /api/v1/platform/crm/* endpoints guarded by platform admin auth.
-- Converted leads reference the real tenant via crm_leads.converted_tenant_id
-- so no duplicate organizations are ever created by the CRM.

CREATE TABLE crm_pipeline_stages (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  code        VARCHAR(60) NOT NULL UNIQUE,
  name        VARCHAR(120) NOT NULL,
  sort_order  INT NOT NULL DEFAULT 0,
  color       VARCHAR(20) NOT NULL DEFAULT 'slate',
  is_terminal BOOLEAN NOT NULL DEFAULT FALSE,
  is_default  BOOLEAN NOT NULL DEFAULT FALSE,
  active      BOOLEAN NOT NULL DEFAULT TRUE,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO crm_pipeline_stages (code, name, sort_order, is_terminal, is_default) VALUES
  ('new', 'New', 10, FALSE, TRUE),
  ('research_pending', 'Research Pending', 20, FALSE, FALSE),
  ('contact_identified', 'Contact Identified', 30, FALSE, FALSE),
  ('first_email_sent', 'First Email Sent', 40, FALSE, FALSE),
  ('follow_up_pending', 'Follow-up Pending', 50, FALSE, FALSE),
  ('contacted', 'Contacted', 60, FALSE, FALSE),
  ('meeting_scheduled', 'Meeting Scheduled', 70, FALSE, FALSE),
  ('demo_completed', 'Demo Completed', 80, FALSE, FALSE),
  ('trial_offered', 'Trial Offered', 90, FALSE, FALSE),
  ('negotiation', 'Negotiation', 100, FALSE, FALSE),
  ('converted', 'Converted', 110, TRUE, FALSE),
  ('not_interested', 'Not Interested', 120, TRUE, FALSE),
  ('unresponsive', 'Unresponsive', 130, TRUE, FALSE),
  ('lost', 'Lost', 140, TRUE, FALSE)
ON CONFLICT (code) DO NOTHING;

CREATE TABLE crm_companies (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name               VARCHAR(240) NOT NULL,
  dedupe_key         TEXT NOT NULL UNIQUE,
  website            TEXT,
  city               VARCHAR(120),
  state              VARCHAR(120),
  country            VARCHAR(120),
  business_category  VARCHAR(160),
  company_size       VARCHAR(80),
  employee_count     INT,
  notes              TEXT,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX crm_companies_name_idx ON crm_companies(lower(name));
CREATE INDEX crm_companies_city_idx ON crm_companies(city);
CREATE INDEX crm_companies_category_idx ON crm_companies(business_category);

CREATE TRIGGER crm_companies_set_updated_at BEFORE UPDATE ON crm_companies
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE crm_leads (
  id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  lead_number             VARCHAR(40) NOT NULL UNIQUE,
  company_id              UUID NOT NULL REFERENCES crm_companies(id) ON DELETE RESTRICT,
  contact_name            VARCHAR(200),
  designation             VARCHAR(160),
  email                   CITEXT,
  phone                   VARCHAR(60),
  phone_normalized        VARCHAR(20),
  whatsapp                VARCHAR(60),
  website                 TEXT,
  source                  VARCHAR(160),
  source_url              TEXT,
  original_lead_score     INT,
  current_lead_score      INT NOT NULL DEFAULT 0 CHECK (current_lead_score BETWEEN 0 AND 100),
  manual_score            INT CHECK (manual_score BETWEEN 0 AND 100),
  score_source            VARCHAR(12) NOT NULL DEFAULT 'auto' CHECK (score_source IN ('auto','manual')),
  assigned_to             UUID REFERENCES users(id) ON DELETE SET NULL,
  status_code             VARCHAR(60) NOT NULL DEFAULT 'new' REFERENCES crm_pipeline_stages(code) ON UPDATE CASCADE ON DELETE RESTRICT,
  priority                VARCHAR(20) NOT NULL DEFAULT 'medium' CHECK (priority IN ('low','medium','high','urgent')),
  qualification_label     VARCHAR(30) CHECK (qualification_label IN ('excellent_fit','good_fit','possible_fit','poor_fit','not_qualified')),
  discovery               JSONB NOT NULL DEFAULT '{}'::jsonb,
  discovery_verified      JSONB NOT NULL DEFAULT '{}'::jsonb,
  sequence_paused         BOOLEAN NOT NULL DEFAULT FALSE,
  sequence_paused_reason  TEXT,
  email_opt_out           BOOLEAN NOT NULL DEFAULT FALSE,
  email_bounced           BOOLEAN NOT NULL DEFAULT FALSE,
  replied_at              TIMESTAMPTZ,
  last_contacted_at       TIMESTAMPTZ,
  next_follow_up_at       TIMESTAMPTZ,
  converted_at            TIMESTAMPTZ,
  conversion_tenant_id    UUID REFERENCES tenants(id) ON DELETE SET NULL,
  conversion_plan_code    VARCHAR(60),
  conversion_plan_name    VARCHAR(120),
  subscription_value      NUMERIC(14,2),
  payment_status          VARCHAR(40),
  acquisition_source      VARCHAR(160),
  converted_by            UUID REFERENCES users(id) ON DELETE SET NULL,
  milestones              JSONB NOT NULL DEFAULT '{}'::jsonb,
  notes                   TEXT,
  merged_into_id          UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  created_by              UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at              TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX crm_leads_email_uniq ON crm_leads(lower(email))
  WHERE email IS NOT NULL AND merged_into_id IS NULL;
CREATE UNIQUE INDEX crm_leads_phone_uniq ON crm_leads(phone_normalized)
  WHERE phone_normalized IS NOT NULL AND merged_into_id IS NULL;
CREATE INDEX crm_leads_company_idx ON crm_leads(company_id);
CREATE INDEX crm_leads_status_idx ON crm_leads(status_code);
CREATE INDEX crm_leads_assigned_idx ON crm_leads(assigned_to);
CREATE INDEX crm_leads_score_idx ON crm_leads(current_lead_score DESC);
CREATE INDEX crm_leads_created_idx ON crm_leads(created_at DESC);
CREATE INDEX crm_leads_next_follow_up_idx ON crm_leads(next_follow_up_at) WHERE next_follow_up_at IS NOT NULL;

CREATE TRIGGER crm_leads_set_updated_at BEFORE UPDATE ON crm_leads
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE crm_contacts (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   UUID NOT NULL REFERENCES crm_companies(id) ON DELETE CASCADE,
  lead_id      UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  name         VARCHAR(200),
  designation  VARCHAR(160),
  email        CITEXT,
  phone        VARCHAR(60),
  whatsapp     VARCHAR(60),
  is_primary   BOOLEAN NOT NULL DEFAULT FALSE,
  notes        TEXT,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX crm_contacts_company_idx ON crm_contacts(company_id);
CREATE INDEX crm_contacts_email_idx ON crm_contacts(lower(email));
CREATE INDEX crm_contacts_phone_idx ON crm_contacts(phone);
CREATE TRIGGER crm_contacts_set_updated_at BEFORE UPDATE ON crm_contacts
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE SEQUENCE crm_lead_number_seq START 1;

CREATE TABLE crm_lead_activities (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  lead_id        UUID NOT NULL REFERENCES crm_leads(id) ON DELETE CASCADE,
  activity_type  VARCHAR(40) NOT NULL DEFAULT 'note'
                 CHECK (activity_type IN ('note','call','email','meeting','whatsapp','status_change',
                   'offer','task','research','import','sequence','system','reply','conversion')),
  subject        VARCHAR(240),
  body           TEXT,
  metadata       JSONB NOT NULL DEFAULT '{}'::jsonb,
  occurred_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX crm_lead_activities_lead_idx ON crm_lead_activities(lead_id, occurred_at DESC);

CREATE TABLE crm_lead_status_history (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  lead_id          UUID NOT NULL REFERENCES crm_leads(id) ON DELETE CASCADE,
  from_status_code VARCHAR(60),
  to_status_code   VARCHAR(60) NOT NULL,
  changed_by       UUID REFERENCES users(id) ON DELETE SET NULL,
  reason           TEXT,
  changed_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX crm_lead_status_history_lead_idx ON crm_lead_status_history(lead_id, changed_at DESC);

CREATE TABLE crm_lead_imports (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  file_name       VARCHAR(300) NOT NULL,
  file_size       INT NOT NULL DEFAULT 0,
  status          VARCHAR(24) NOT NULL DEFAULT 'uploaded'
                  CHECK (status IN ('uploaded','mapped','validated','importing','completed','failed','cancelled')),
  total_rows      INT NOT NULL DEFAULT 0,
  valid_rows      INT NOT NULL DEFAULT 0,
  invalid_rows    INT NOT NULL DEFAULT 0,
  duplicate_rows  INT NOT NULL DEFAULT 0,
  skipped_rows    INT NOT NULL DEFAULT 0,
  imported_rows   INT NOT NULL DEFAULT 0,
  updated_rows    INT NOT NULL DEFAULT 0,
  columns         JSONB NOT NULL DEFAULT '[]'::jsonb,
  column_mapping  JSONB NOT NULL DEFAULT '{}'::jsonb,
  duplicate_strategy VARCHAR(20) NOT NULL DEFAULT 'skip' CHECK (duplicate_strategy IN ('skip','update')),
  imported_by     UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  completed_at    TIMESTAMPTZ
);
CREATE INDEX crm_lead_imports_created_idx ON crm_lead_imports(created_at DESC);
CREATE TRIGGER crm_lead_imports_set_updated_at BEFORE UPDATE ON crm_lead_imports
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE crm_lead_import_rows (
  id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  import_id            UUID NOT NULL REFERENCES crm_lead_imports(id) ON DELETE CASCADE,
  row_number           INT NOT NULL,
  source_json          JSONB NOT NULL DEFAULT '{}'::jsonb,
  normalized_json      JSONB NOT NULL DEFAULT '{}'::jsonb,
  status               VARCHAR(20) NOT NULL DEFAULT 'pending'
                       CHECK (status IN ('pending','valid','invalid','duplicate','skipped','imported','updated')),
  error_message        TEXT,
  duplicate_reason     VARCHAR(40),
  duplicate_of_lead_id UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  duplicate_details    JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (import_id, row_number)
);
CREATE INDEX crm_lead_import_rows_import_idx ON crm_lead_import_rows(import_id, row_number);

CREATE TABLE crm_follow_up_tasks (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  lead_id           UUID NOT NULL REFERENCES crm_leads(id) ON DELETE CASCADE,
  type              VARCHAR(40) NOT NULL
                    CHECK (type IN ('email','phone_call','whatsapp','product_demo',
                      'in_person_meeting','internal_research','commercial_discussion')),
  title             VARCHAR(240) NOT NULL,
  notes             TEXT,
  assigned_to       UUID REFERENCES users(id) ON DELETE SET NULL,
  due_at            TIMESTAMPTZ NOT NULL,
  reminder_at       TIMESTAMPTZ,
  reminder_schedule JSONB NOT NULL DEFAULT '{}'::jsonb,
  status            VARCHAR(20) NOT NULL DEFAULT 'open' CHECK (status IN ('open','completed','cancelled')),
  outcome           TEXT,
  completed_at      TIMESTAMPTZ,
  completed_by      UUID REFERENCES users(id) ON DELETE SET NULL,
  created_by        UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX crm_follow_ups_due_idx ON crm_follow_up_tasks(status, due_at);
CREATE INDEX crm_follow_ups_lead_idx ON crm_follow_up_tasks(lead_id, due_at);
CREATE INDEX crm_follow_ups_assigned_idx ON crm_follow_up_tasks(assigned_to, status);
CREATE TRIGGER crm_follow_up_tasks_set_updated_at BEFORE UPDATE ON crm_follow_up_tasks
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE crm_meetings (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  lead_id          UUID NOT NULL REFERENCES crm_leads(id) ON DELETE CASCADE,
  company_id       UUID NOT NULL REFERENCES crm_companies(id) ON DELETE RESTRICT,
  contact_name     VARCHAR(200),
  contact_email    CITEXT,
  title            VARCHAR(240) NOT NULL,
  meeting_date     DATE NOT NULL,
  start_time       TIME NOT NULL,
  duration_minutes INT NOT NULL DEFAULT 30 CHECK (duration_minutes BETWEEN 5 AND 720),
  platform         VARCHAR(80),
  meeting_url      TEXT,
  assigned_to      UUID REFERENCES users(id) ON DELETE SET NULL,
  notes            TEXT,
  outcome          VARCHAR(40) CHECK (outcome IN ('interested','needs_more_information','trial_requested',
                     'offer_requested','not_interested','reschedule')),
  next_action      TEXT,
  status           VARCHAR(20) NOT NULL DEFAULT 'scheduled' CHECK (status IN ('scheduled','completed','cancelled')),
  followup_task_id UUID REFERENCES crm_follow_up_tasks(id) ON DELETE SET NULL,
  created_by       UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX crm_meetings_lead_idx ON crm_meetings(lead_id, meeting_date DESC);
CREATE INDEX crm_meetings_date_idx ON crm_meetings(meeting_date, start_time);
CREATE TRIGGER crm_meetings_set_updated_at BEFORE UPDATE ON crm_meetings
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE crm_feature_requests (
  id                           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name                         VARCHAR(200) NOT NULL,
  normalized_name              TEXT NOT NULL UNIQUE,
  description                  TEXT,
  business_justification       TEXT,
  priority                     VARCHAR(20) NOT NULL DEFAULT 'medium' CHECK (priority IN ('low','medium','high','urgent')),
  estimated_effort             VARCHAR(40),
  current_status               VARCHAR(30) NOT NULL DEFAULT 'requested'
                               CHECK (current_status IN ('requested','under_evaluation','planned','in_development','available','rejected')),
  available_in_sewio           BOOLEAN NOT NULL DEFAULT FALSE,
  included_in_standard         BOOLEAN NOT NULL DEFAULT FALSE,
  requires_paid_customization  BOOLEAN NOT NULL DEFAULT FALSE,
  created_by                   UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at                   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at                   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TRIGGER crm_feature_requests_set_updated_at BEFORE UPDATE ON crm_feature_requests
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE crm_lead_feature_requests (
  id                     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  lead_id                UUID NOT NULL REFERENCES crm_leads(id) ON DELETE CASCADE,
  feature_request_id     UUID NOT NULL REFERENCES crm_feature_requests(id) ON DELETE CASCADE,
  description            TEXT,
  business_justification TEXT,
  priority               VARCHAR(20) NOT NULL DEFAULT 'medium' CHECK (priority IN ('low','medium','high','urgent')),
  requested_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_by             UUID REFERENCES users(id) ON DELETE SET NULL,
  UNIQUE (lead_id, feature_request_id)
);
CREATE INDEX crm_lead_feature_requests_feature_idx ON crm_lead_feature_requests(feature_request_id);
CREATE INDEX crm_lead_feature_requests_lead_idx ON crm_lead_feature_requests(lead_id);

CREATE TABLE crm_offers (
  id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  lead_id               UUID NOT NULL REFERENCES crm_leads(id) ON DELETE CASCADE,
  company_id            UUID NOT NULL REFERENCES crm_companies(id) ON DELETE RESTRICT,
  offer_name            VARCHAR(240) NOT NULL,
  plan_code             VARCHAR(60),
  plan_name             VARCHAR(120),
  original_price        NUMERIC(14,2) NOT NULL DEFAULT 0,
  offered_price         NUMERIC(14,2) NOT NULL DEFAULT 0,
  discount_percentage   NUMERIC(6,2) NOT NULL DEFAULT 0,
  discount_amount       NUMERIC(14,2) NOT NULL DEFAULT 0,
  billing_frequency     VARCHAR(30) NOT NULL DEFAULT 'monthly',
  trial_duration_days   INT NOT NULL DEFAULT 0,
  user_count            INT,
  branch_count          INT,
  additional_modules    JSONB NOT NULL DEFAULT '[]'::jsonb,
  custom_development    TEXT,
  valid_until           DATE,
  commercial_notes      TEXT,
  status                VARCHAR(20) NOT NULL DEFAULT 'draft'
                        CHECK (status IN ('draft','sent','viewed','negotiation','accepted','rejected','expired')),
  created_by            UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  sent_at               TIMESTAMPTZ,
  accepted_at           TIMESTAMPTZ
);
CREATE INDEX crm_offers_lead_idx ON crm_offers(lead_id, created_at DESC);
CREATE INDEX crm_offers_status_idx ON crm_offers(status);
CREATE TRIGGER crm_offers_set_updated_at BEFORE UPDATE ON crm_offers
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE crm_email_templates (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  key         VARCHAR(80) NOT NULL UNIQUE,
  name        VARCHAR(160) NOT NULL,
  category    VARCHAR(60) NOT NULL DEFAULT 'general',
  subject     VARCHAR(300) NOT NULL,
  body        TEXT NOT NULL,
  active      BOOLEAN NOT NULL DEFAULT TRUE,
  is_system   BOOLEAN NOT NULL DEFAULT FALSE,
  created_by  UUID,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TRIGGER crm_email_templates_set_updated_at BEFORE UPDATE ON crm_email_templates
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

INSERT INTO crm_email_templates (key, name, category, subject, body, is_system) VALUES
  ('introduction', 'Introduction to Sewio', 'sequence',
   'Simplifying operations at {{company_name}}',
   E'Hello {{contact_name}},\n\nI am reaching out from Sewio. We help garment manufacturers and exporters replace scattered spreadsheets and paper registers with one system for orders, production, inventory and billing.\n\nWould you be open to a short conversation about how {{company_name}} currently manages these processes?\n\nRegards,\n{{sales_contact}}\n{{sewio_website}}', TRUE),
  ('follow_up_1', 'Follow-up after first email', 'sequence',
   'Following up: Sewio for {{company_name}}',
   E'Hello {{contact_name}},\n\nFollowing up on my earlier note. If tracking orders, production and inventory across spreadsheets is taking time at {{company_name}}, a short demo of Sewio could help.\n\nWould a 20 minute call this week work for you?\n\nRegards,\n{{sales_contact}}\n{{sewio_website}}', TRUE),
  ('follow_up_2', 'Second follow-up', 'sequence',
   'Quick question for {{company_name}}',
   E'Hello {{contact_name}},\n\nI wanted to check whether this is relevant for {{company_name}} right now. We work with textile and garment businesses to streamline production tracking, order follow-ups and inventory management.\n\nLet me know if a brief walkthrough would be useful.\n\nRegards,\n{{sales_contact}}\n{{sewio_website}}', TRUE),
  ('follow_up_3', 'Final follow-up', 'sequence',
   'Should I close the loop, {{contact_name}}?',
   E'Hello {{contact_name}},\n\nI have not heard back, so I will assume the timing is not right for {{company_name}}. If operations software becomes a priority later, simply reply to this email and I will be happy to help.\n\nRegards,\n{{sales_contact}}\n{{sewio_website}}', TRUE),
  ('demo_invitation', 'Product demo invitation', 'meeting',
   'Invitation: Sewio product demo for {{company_name}}',
   E'Hello {{contact_name}},\n\nI would like to invite you to a tailored Sewio product demo for {{company_name}}. We can walk through order tracking, production planning and inventory in the context of your workflows.\n\nSuggested slot: {{demo_date}}\n\nPlease reply with a convenient time.\n\nRegards,\n{{sales_contact}}\n{{sewio_website}}', TRUE),
  ('demo_confirmation', 'Demo confirmation', 'meeting',
   'Confirmed: Sewio demo for {{company_name}}',
   E'Hello {{contact_name}},\n\nYour Sewio demo for {{company_name}} is confirmed for {{demo_date}}.\n\nRegards,\n{{sales_contact}}\n{{sewio_website}}', TRUE),
  ('post_demo_follow_up', 'Post-demo follow-up', 'meeting',
   'Thank you for the Sewio demo, {{contact_name}}',
   E'Hello {{contact_name}},\n\nThank you for your time during the Sewio demo for {{company_name}}. As discussed, I have attached the next steps for evaluating Sewio with your team.\n\nPlease let me know if you have any questions.\n\nRegards,\n{{sales_contact}}\n{{sewio_website}}', TRUE),
  ('trial_invitation', 'Trial invitation', 'trial',
   'Start your Sewio trial for {{company_name}}',
   E'Hello {{contact_name}},\n\nWe would be glad to set up a Sewio trial for {{company_name}}. Your trial would be valid until {{trial_expiry_date}}.\n\nReply to this email and we will help your team get started.\n\nRegards,\n{{sales_contact}}\n{{sewio_website}}', TRUE),
  ('trial_expiry_reminder', 'Trial expiration reminder', 'trial',
   'Your Sewio trial expires on {{trial_expiry_date}}',
   E'Hello {{contact_name}},\n\nA reminder that the Sewio trial for {{company_name}} is scheduled to end on {{trial_expiry_date}}. If you would like to continue, we can share a customised offer.\n\nRegards,\n{{sales_contact}}\n{{sewio_website}}', TRUE),
  ('custom_offer', 'Customised offer', 'offer',
   'Your customised Sewio offer: {{offer_name}}',
   E'Hello {{contact_name}},\n\nThank you for your interest in Sewio. Please find your customised offer, {{offer_name}}, for {{company_name}} at {{offered_price}}.\n\nDo let me know if you would like to discuss any part of it.\n\nRegards,\n{{sales_contact}}\n{{sewio_website}}', TRUE),
  ('offer_expiry_reminder', 'Offer expiration reminder', 'offer',
   'Reminder: {{offer_name}} expires soon',
   E'Hello {{contact_name}},\n\nA quick reminder that your Sewio offer, {{offer_name}}, for {{company_name}} is nearing its validity date. Please reach out if you would like to proceed or discuss adjustments.\n\nRegards,\n{{sales_contact}}\n{{sewio_website}}', TRUE),
  ('re_engagement', 'Re-engagement email', 'sequence',
   'Checking in with {{company_name}}',
   E'Hello {{contact_name}},\n\nIt has been a while since we last spoke about {{company_name}}. We have continued improving Sewio for garment manufacturers and exporters, and I would be glad to share what is new if operations software is on your roadmap.\n\nRegards,\n{{sales_contact}}\n{{sewio_website}}', TRUE)
ON CONFLICT (key) DO NOTHING;

CREATE TABLE crm_campaigns (
  id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name                VARCHAR(200) NOT NULL,
  description           TEXT,
  status              VARCHAR(20) NOT NULL DEFAULT 'draft'
                      CHECK (status IN ('draft','active','paused','completed','cancelled')),
  timezone            VARCHAR(64) NOT NULL DEFAULT 'Asia/Kolkata',
  daily_limit         INT NOT NULL DEFAULT 200 CHECK (daily_limit BETWEEN 1 AND 100000),
  quiet_hours_start   INT NOT NULL DEFAULT 20 CHECK (quiet_hours_start BETWEEN 0 AND 23),
  quiet_hours_end     INT NOT NULL DEFAULT 8 CHECK (quiet_hours_end BETWEEN 0 AND 23),
  steps               JSONB NOT NULL DEFAULT '[]'::jsonb,
  audience_filter     JSONB NOT NULL DEFAULT '{}'::jsonb,
  approved_by         UUID REFERENCES users(id) ON DELETE SET NULL,
  approved_at         TIMESTAMPTZ,
  activated_by        UUID REFERENCES users(id) ON DELETE SET NULL,
  activated_at        TIMESTAMPTZ,
  created_by          UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  cancelled_at        TIMESTAMPTZ
);
CREATE TRIGGER crm_campaigns_set_updated_at BEFORE UPDATE ON crm_campaigns
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE crm_campaign_recipients (
  id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  campaign_id   UUID NOT NULL REFERENCES crm_campaigns(id) ON DELETE CASCADE,
  lead_id       UUID NOT NULL REFERENCES crm_leads(id) ON DELETE CASCADE,
  status        VARCHAR(20) NOT NULL DEFAULT 'pending'
                CHECK (status IN ('pending','active','paused','stopped','completed','cancelled','suppressed')),
  current_step  INT NOT NULL DEFAULT 0,
  next_send_at  TIMESTAMPTZ,
  stop_reason   VARCHAR(80),
  enrolled_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (campaign_id, lead_id)
);
CREATE INDEX crm_campaign_recipients_due_idx ON crm_campaign_recipients(status, next_send_at);
CREATE INDEX crm_campaign_recipients_lead_idx ON crm_campaign_recipients(lead_id);

CREATE TABLE crm_email_logs (
  id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  campaign_id         UUID REFERENCES crm_campaigns(id) ON DELETE SET NULL,
  recipient_id        UUID REFERENCES crm_campaign_recipients(id) ON DELETE SET NULL,
  lead_id             UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  template_id         UUID REFERENCES crm_email_templates(id) ON DELETE SET NULL,
  template_key        VARCHAR(80),
  to_email            CITEXT NOT NULL,
  subject             VARCHAR(400) NOT NULL,
  body                TEXT NOT NULL,
  status              VARCHAR(20) NOT NULL DEFAULT 'queued'
                      CHECK (status IN ('queued','sending','sent','failed','bounced','replied','unsubscribed','suppressed','skipped')),
  provider            VARCHAR(40),
  provider_message_id VARCHAR(240),
  idempotency_key     TEXT NOT NULL UNIQUE,
  attempt_count       INT NOT NULL DEFAULT 0,
  last_error          TEXT,
  scheduled_for       TIMESTAMPTZ,
  sent_at             TIMESTAMPTZ,
  delivered_at        TIMESTAMPTZ,
  bounced_at          TIMESTAMPTZ,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX crm_email_logs_lead_idx ON crm_email_logs(lead_id, created_at DESC);
CREATE INDEX crm_email_logs_campaign_idx ON crm_email_logs(campaign_id, created_at DESC);
CREATE INDEX crm_email_logs_status_idx ON crm_email_logs(status);
CREATE TRIGGER crm_email_logs_set_updated_at BEFORE UPDATE ON crm_email_logs
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE crm_unsubscribes (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  email       CITEXT NOT NULL UNIQUE,
  lead_id     UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  token       VARCHAR(120) NOT NULL UNIQUE,
  reason      TEXT,
  source      VARCHAR(60) NOT NULL DEFAULT 'email_link',
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE crm_suppressions (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  email       CITEXT,
  phone       VARCHAR(60),
  reason      VARCHAR(40) NOT NULL CHECK (reason IN ('unsubscribe','bounce','complaint','manual')),
  notes       TEXT,
  lead_id     UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  created_by  UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX crm_suppressions_email_idx ON crm_suppressions(lower(email));
CREATE INDEX crm_suppressions_phone_idx ON crm_suppressions(phone);

CREATE TABLE crm_conversions (
  id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  lead_id             UUID NOT NULL UNIQUE REFERENCES crm_leads(id) ON DELETE CASCADE,
  tenant_id           UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  plan_code           VARCHAR(60),
  plan_name           VARCHAR(120),
  subscription_value  NUMERIC(14,2),
  payment_status      VARCHAR(40),
  acquisition_source  VARCHAR(160),
  converted_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  converted_by        UUID REFERENCES users(id) ON DELETE SET NULL,
  notes               TEXT,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX crm_conversions_tenant_idx ON crm_conversions(tenant_id);
CREATE INDEX crm_conversions_converted_idx ON crm_conversions(converted_at DESC);

CREATE TABLE crm_scoring_weights (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  factor_key   VARCHAR(80) NOT NULL UNIQUE,
  label        VARCHAR(200) NOT NULL,
  description  TEXT,
  weight       INT NOT NULL DEFAULT 0 CHECK (weight BETWEEN 0 AND 100),
  enabled      BOOLEAN NOT NULL DEFAULT TRUE,
  updated_by   UUID,
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO crm_scoring_weights (factor_key, label, description, weight) VALUES
  ('garment_manufacturer_exporter', 'Garment manufacturer or exporter', 'Business category is garment, textile or export', 20),
  ('uses_excel_or_manual', 'Uses Excel or manual tracking', 'Confirmed use of Excel, paper registers or manual tracking', 15),
  ('multiple_production_processes', 'Multiple production processes', 'Confirmed multiple production units or processes', 10),
  ('inventory_management_problem', 'Inventory management problems', 'Confirmed inventory or raw material tracking problems', 10),
  ('identified_decision_maker', 'Decision-maker identified', 'Confirmed decision-maker name or role', 10),
  ('expressed_interest', 'Expressed interest', 'Confirmed interest in switching or evaluating software', 10),
  ('requested_demo', 'Requested a demo', 'Confirmed demo request', 10),
  ('defined_budget', 'Defined budget', 'Confirmed estimated budget', 8),
  ('requested_commercial_offer', 'Requested commercial offer', 'Confirmed request for a commercial offer', 7)
ON CONFLICT (factor_key) DO NOTHING;

CREATE TABLE crm_settings (
  key         VARCHAR(80) PRIMARY KEY,
  value       JSONB NOT NULL DEFAULT '{}'::jsonb,
  updated_by  UUID,
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO crm_settings (key, value) VALUES
  ('timezone', '"Asia/Kolkata"'::jsonb),
  ('quiet_hours_start', '20'::jsonb),
  ('quiet_hours_end', '8'::jsonb),
  ('daily_send_limit', '200'::jsonb),
  ('reminder_hours_before', '24'::jsonb),
  ('default_sequence', '[{"step_no":1,"day_offset":0,"template_key":"introduction"},{"step_no":2,"day_offset":3,"template_key":"follow_up_1"},{"step_no":3,"day_offset":7,"template_key":"follow_up_2"},{"step_no":4,"day_offset":14,"template_key":"follow_up_3"},{"step_no":5,"day_offset":30,"template_key":"re_engagement"}]'::jsonb),
  ('discovery_fields', '[
    {"key":"uses_excel","label":"Currently using Excel?","type":"boolean"},
    {"key":"uses_paper","label":"Using paper registers?","type":"boolean"},
    {"key":"uses_erp","label":"Using an existing ERP?","type":"boolean"},
    {"key":"erp_name","label":"Which ERP?","type":"text"},
    {"key":"order_management","label":"How do they manage customer orders?","type":"text"},
    {"key":"production_tracking","label":"How do they track production?","type":"text"},
    {"key":"raw_material_management","label":"How do they manage raw materials?","type":"text"},
    {"key":"inventory_management","label":"How do they manage inventory?","type":"text"},
    {"key":"invoicing","label":"How do they generate invoices?","type":"text"},
    {"key":"system_users","label":"How many employees use their current system?","type":"number"},
    {"key":"production_units","label":"How many production units do they operate?","type":"number"},
    {"key":"biggest_problem","label":"Biggest operational problem","type":"text"},
    {"key":"interested_in_switching","label":"Interested in switching software?","type":"boolean"},
    {"key":"estimated_budget","label":"Estimated budget","type":"text"},
    {"key":"decision_maker","label":"Who is the decision-maker?","type":"text"},
    {"key":"multiple_production_processes","label":"Multiple production processes?","type":"boolean"},
    {"key":"inventory_problem","label":"Inventory management problem?","type":"boolean"},
    {"key":"requested_demo","label":"Requested a demo?","type":"boolean"},
    {"key":"requested_offer","label":"Requested a commercial offer?","type":"boolean"}
  ]'::jsonb)
ON CONFLICT (key) DO NOTHING;

CREATE TABLE crm_reminder_deliveries (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  follow_up_id      UUID NOT NULL REFERENCES crm_follow_up_tasks(id) ON DELETE CASCADE,
  kind              VARCHAR(20) NOT NULL CHECK (kind IN ('upcoming','overdue')),
  recipient_email   CITEXT NOT NULL,
  recipient_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  channel           VARCHAR(20) NOT NULL DEFAULT 'email',
  status            VARCHAR(20) NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','sent','failed','skipped')),
  error             TEXT,
  sent_at           TIMESTAMPTZ,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (follow_up_id, kind, recipient_email)
);
