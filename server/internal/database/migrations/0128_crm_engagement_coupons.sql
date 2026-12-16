-- Sales & CRM engagement tracking, signup attribution, coupon campaigns and
-- engagement-based automation. Extends the existing CRM email/campaign/lead
-- tables without duplicating leads, campaigns, emails or subscriptions.

-- ---------------------------------------------------------------------------
-- Leads: separate engagement score from company-fit score
-- ---------------------------------------------------------------------------
ALTER TABLE crm_leads
  ADD COLUMN IF NOT EXISTS engagement_score INT NOT NULL DEFAULT 0 CHECK (engagement_score BETWEEN 0 AND 100),
  ADD COLUMN IF NOT EXISTS engagement_score_updated_at TIMESTAMPTZ;

ALTER TABLE crm_scoring_weights
  ADD COLUMN IF NOT EXISTS score_type VARCHAR(20) NOT NULL DEFAULT 'fit'
  CHECK (score_type IN ('fit','engagement'));

INSERT INTO crm_scoring_weights (factor_key, label, description, weight, score_type) VALUES
  ('engagement_email_delivered', 'Email delivered', 'At least one CRM email was confirmed delivered', 5, 'engagement'),
  ('engagement_email_opened', 'Email opened (estimated)', 'Estimated open from tracking pixel or provider event; kept deliberately low', 3, 'engagement'),
  ('engagement_pricing_clicked', 'Pricing link clicked', 'Recipient clicked a pricing/plans link', 20, 'engagement'),
  ('engagement_demo_clicked', 'Demo link clicked', 'Recipient clicked a demo request link', 20, 'engagement'),
  ('engagement_signup_visited', 'Signup page visited', 'Recipient clicked through to the signup page', 12, 'engagement'),
  ('engagement_trial_started', 'Trial started', 'Tenant trial exists for this lead', 20, 'engagement'),
  ('engagement_coupon_redeemed', 'Coupon redeemed', 'Assigned coupon was redeemed', 25, 'engagement'),
  ('engagement_payment_completed', 'Payment completed', 'Subscription payment completed', 40, 'engagement')
ON CONFLICT (factor_key) DO NOTHING;

-- ---------------------------------------------------------------------------
-- Email message engagement fields
-- ---------------------------------------------------------------------------
ALTER TABLE crm_email_logs
  ADD COLUMN IF NOT EXISTS tracking_token TEXT,
  ADD COLUMN IF NOT EXISTS open_tracking_enabled BOOLEAN NOT NULL DEFAULT TRUE,
  ADD COLUMN IF NOT EXISTS html_body TEXT,
  ADD COLUMN IF NOT EXISTS delivery_status VARCHAR(20) NOT NULL DEFAULT 'queued'
    CHECK (delivery_status IN ('queued','sending','accepted','delivered','deferred','bounced','complained','failed')),
  ADD COLUMN IF NOT EXISTS bounce_type VARCHAR(20) CHECK (bounce_type IN ('temporary','permanent')),
  ADD COLUMN IF NOT EXISTS bounce_reason TEXT,
  ADD COLUMN IF NOT EXISTS provider_response TEXT,
  ADD COLUMN IF NOT EXISTS complained_at TIMESTAMPTZ,
  ADD COLUMN IF NOT EXISTS first_opened_at TIMESTAMPTZ,
  ADD COLUMN IF NOT EXISTS last_opened_at TIMESTAMPTZ;

-- Backfill rows that existed before this migration from their send lifecycle.
-- A legacy 'sent' row only proves provider acceptance, never delivery.
UPDATE crm_email_logs SET delivery_status = CASE status
  WHEN 'sent' THEN 'accepted'
  WHEN 'failed' THEN 'failed'
  WHEN 'sending' THEN 'sending'
  ELSE 'queued' END
WHERE delivery_status='queued' AND status IN ('sent','failed','sending');

CREATE UNIQUE INDEX IF NOT EXISTS crm_email_logs_tracking_token_uq
  ON crm_email_logs(tracking_token) WHERE tracking_token IS NOT NULL;
CREATE INDEX IF NOT EXISTS crm_email_logs_provider_message_idx
  ON crm_email_logs(provider, provider_message_id) WHERE provider_message_id IS NOT NULL;

-- ---------------------------------------------------------------------------
-- Coupon campaigns / coupons / assignments / redemptions
-- ---------------------------------------------------------------------------
CREATE TABLE crm_coupon_campaigns (
  id                              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name                            VARCHAR(200) NOT NULL,
  description                     TEXT,
  mode                            VARCHAR(12) NOT NULL DEFAULT 'shared' CHECK (mode IN ('shared','unique')),
  code_prefix                     VARCHAR(30),
  discount_type                   VARCHAR(30) NOT NULL
                                  CHECK (discount_type IN ('percentage','fixed','free_trial_extension','fixed_intro_price')),
  discount_value                  NUMERIC(14,2) NOT NULL DEFAULT 0 CHECK (discount_value >= 0),
  min_purchase_amount             NUMERIC(14,2) CHECK (min_purchase_amount IS NULL OR min_purchase_amount >= 0),
  max_discount_amount             NUMERIC(14,2) CHECK (max_discount_amount IS NULL OR max_discount_amount >= 0),
  applicable_plans                JSONB NOT NULL DEFAULT '[]'::jsonb,
  applicable_billing_frequencies  JSONB NOT NULL DEFAULT '[]'::jsonb,
  starts_at                       TIMESTAMPTZ,
  expires_at                      TIMESTAMPTZ,
  max_redemptions                 INT CHECK (max_redemptions IS NULL OR max_redemptions >= 0),
  max_redemptions_per_customer    INT NOT NULL DEFAULT 1 CHECK (max_redemptions_per_customer >= 1),
  eligible_segments               JSONB NOT NULL DEFAULT '{}'::jsonb,
  new_customers_eligible          BOOLEAN NOT NULL DEFAULT TRUE,
  existing_customers_eligible     BOOLEAN NOT NULL DEFAULT TRUE,
  discount_duration               VARCHAR(20) NOT NULL DEFAULT 'one_time' CHECK (discount_duration IN ('one_time','recurring')),
  status                          VARCHAR(20) NOT NULL DEFAULT 'draft'
                                  CHECK (status IN ('draft','active','paused','expired','cancelled')),
  created_by                      UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at                      TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at                      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TRIGGER crm_coupon_campaigns_set_updated_at BEFORE UPDATE ON crm_coupon_campaigns
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE crm_coupons (
  id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  coupon_campaign_id    UUID NOT NULL REFERENCES crm_coupon_campaigns(id) ON DELETE CASCADE,
  code                  VARCHAR(80) NOT NULL,
  mode                  VARCHAR(12) NOT NULL CHECK (mode IN ('shared','unique')),
  lead_id               UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  email_log_id          UUID REFERENCES crm_email_logs(id) ON DELETE SET NULL,
  email_campaign_id     UUID REFERENCES crm_campaigns(id) ON DELETE SET NULL,
  assigned_to_email     CITEXT,
  expires_at            TIMESTAMPTZ,
  status                VARCHAR(20) NOT NULL DEFAULT 'active'
                        CHECK (status IN ('active','assigned','emailed','viewed','applied','redeemed','expired','revoked')),
  redemption_count      INT NOT NULL DEFAULT 0 CHECK (redemption_count >= 0),
  redeemed_count        INT NOT NULL DEFAULT 0 CHECK (redeemed_count >= 0),
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX crm_coupons_code_uq ON crm_coupons(upper(code));
CREATE UNIQUE INDEX crm_coupons_unique_lead_uq ON crm_coupons(coupon_campaign_id, lead_id)
  WHERE mode='unique' AND lead_id IS NOT NULL;
CREATE INDEX crm_coupons_campaign_idx ON crm_coupons(coupon_campaign_id, status);
CREATE INDEX crm_coupons_lead_idx ON crm_coupons(lead_id);
CREATE TRIGGER crm_coupons_set_updated_at BEFORE UPDATE ON crm_coupons
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE crm_coupon_assignments (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  coupon_id          UUID NOT NULL REFERENCES crm_coupons(id) ON DELETE CASCADE,
  coupon_campaign_id UUID NOT NULL REFERENCES crm_coupon_campaigns(id) ON DELETE CASCADE,
  lead_id            UUID REFERENCES crm_leads(id) ON DELETE CASCADE,
  email_campaign_id  UUID REFERENCES crm_campaigns(id) ON DELETE SET NULL,
  email_log_id       UUID REFERENCES crm_email_logs(id) ON DELETE SET NULL,
  status             VARCHAR(20) NOT NULL DEFAULT 'assigned'
                     CHECK (status IN ('assigned','emailed','viewed','applied','redeemed','expired','revoked')),
  assigned_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  emailed_at         TIMESTAMPTZ,
  clicked_at         TIMESTAMPTZ,
  applied_at         TIMESTAMPTZ,
  redeemed_at        TIMESTAMPTZ,
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (coupon_id, lead_id)
);
CREATE INDEX crm_coupon_assignments_lead_idx ON crm_coupon_assignments(lead_id, status);
CREATE INDEX crm_coupon_assignments_campaign_idx ON crm_coupon_assignments(coupon_campaign_id, status);
CREATE INDEX crm_coupon_assignments_email_idx ON crm_coupon_assignments(email_log_id);
CREATE TRIGGER crm_coupon_assignments_set_updated_at BEFORE UPDATE ON crm_coupon_assignments
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE crm_coupon_redemptions (
  id                       UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  coupon_id                UUID NOT NULL REFERENCES crm_coupons(id) ON DELETE RESTRICT,
  coupon_campaign_id       UUID NOT NULL REFERENCES crm_coupon_campaigns(id) ON DELETE RESTRICT,
  coupon_code              VARCHAR(80) NOT NULL,
  lead_id                  UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  tenant_id                UUID REFERENCES tenants(id) ON DELETE SET NULL,
  user_id                  UUID REFERENCES users(id) ON DELETE SET NULL,
  subscription_id          UUID REFERENCES subscriptions(id) ON DELETE SET NULL,
  subscription_checkout_id UUID REFERENCES subscription_checkouts(id) ON DELETE SET NULL,
  customer_email           CITEXT,
  plan_code                VARCHAR(60),
  billing_frequency        VARCHAR(30),
  original_price           NUMERIC(14,2) NOT NULL DEFAULT 0,
  discount_applied         NUMERIC(14,2) NOT NULL DEFAULT 0,
  final_price              NUMERIC(14,2) NOT NULL DEFAULT 0,
  trial_extension_days     INT NOT NULL DEFAULT 0,
  payment_status           VARCHAR(20) NOT NULL DEFAULT 'pending'
                           CHECK (payment_status IN ('pending','paid','failed','refunded','not_applicable')),
  redemption_status        VARCHAR(24) NOT NULL DEFAULT 'applied'
                           CHECK (redemption_status IN ('applied','redeemed','payment_completed','cancelled','expired')),
  metadata                 JSONB NOT NULL DEFAULT '{}'::jsonb,
  applied_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
  redeemed_at              TIMESTAMPTZ,
  payment_completed_at     TIMESTAMPTZ,
  created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at               TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX crm_coupon_redemptions_coupon_idx ON crm_coupon_redemptions(coupon_id, redemption_status);
CREATE INDEX crm_coupon_redemptions_campaign_idx ON crm_coupon_redemptions(coupon_campaign_id);
CREATE INDEX crm_coupon_redemptions_tenant_idx ON crm_coupon_redemptions(tenant_id);
CREATE INDEX crm_coupon_redemptions_lead_idx ON crm_coupon_redemptions(lead_id);
CREATE UNIQUE INDEX crm_coupon_redemptions_checkout_uq ON crm_coupon_redemptions(subscription_checkout_id)
  WHERE subscription_checkout_id IS NOT NULL;
CREATE TRIGGER crm_coupon_redemptions_set_updated_at BEFORE UPDATE ON crm_coupon_redemptions
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ---------------------------------------------------------------------------
-- Campaign tracking options and coupon link
-- ---------------------------------------------------------------------------
ALTER TABLE crm_campaigns
  ADD COLUMN IF NOT EXISTS coupon_campaign_id UUID REFERENCES crm_coupon_campaigns(id) ON DELETE SET NULL,
  ADD COLUMN IF NOT EXISTS open_tracking_enabled BOOLEAN NOT NULL DEFAULT TRUE,
  ADD COLUMN IF NOT EXISTS click_tracking_enabled BOOLEAN NOT NULL DEFAULT TRUE;

-- ---------------------------------------------------------------------------
-- Email events, tracking links, clicks
-- ---------------------------------------------------------------------------
CREATE TABLE crm_email_events (
  id                       UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  email_log_id             UUID NOT NULL REFERENCES crm_email_logs(id) ON DELETE CASCADE,
  lead_id                  UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  campaign_id              UUID REFERENCES crm_campaigns(id) ON DELETE SET NULL,
  event_type               VARCHAR(40) NOT NULL
                           CHECK (event_type IN ('delivered','deferred','bounced','complained','opened','clicked',
                             'unsubscribed','signup_page_visited','coupon_link_clicked')),
  event_source             VARCHAR(30) NOT NULL DEFAULT 'system'
                           CHECK (event_source IN ('provider_webhook','pixel','redirect','system','manual')),
  url                      TEXT,
  user_agent               TEXT,
  ip_hash                  TEXT,
  is_suspected_automated   BOOLEAN NOT NULL DEFAULT FALSE,
  provider_event_id        VARCHAR(240),
  metadata                 JSONB NOT NULL DEFAULT '{}'::jsonb,
  occurred_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at               TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX crm_email_events_log_idx ON crm_email_events(email_log_id, event_type, occurred_at DESC);
CREATE INDEX crm_email_events_lead_idx ON crm_email_events(lead_id, occurred_at DESC);
CREATE INDEX crm_email_events_campaign_idx ON crm_email_events(campaign_id, event_type);
CREATE INDEX crm_email_events_occurred_idx ON crm_email_events(occurred_at DESC);
CREATE UNIQUE INDEX crm_email_events_provider_event_uq
  ON crm_email_events(email_log_id, event_type, provider_event_id)
  WHERE provider_event_id IS NOT NULL AND provider_event_id <> '';

CREATE TABLE crm_email_tracking_links (
  id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  email_log_id       UUID NOT NULL REFERENCES crm_email_logs(id) ON DELETE CASCADE,
  lead_id            UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  campaign_id        UUID REFERENCES crm_campaigns(id) ON DELETE SET NULL,
  original_url       TEXT NOT NULL,
  token              TEXT NOT NULL UNIQUE,
  coupon_code        VARCHAR(80),
  click_count        INT NOT NULL DEFAULT 0,
  first_clicked_at   TIMESTAMPTZ,
  last_clicked_at    TIMESTAMPTZ,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at         TIMESTAMPTZ NOT NULL,
  UNIQUE (email_log_id, original_url)
);
CREATE INDEX crm_email_tracking_links_log_idx ON crm_email_tracking_links(email_log_id);
CREATE INDEX crm_email_tracking_links_lead_idx ON crm_email_tracking_links(lead_id);

CREATE TABLE crm_email_clicks (
  id                     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tracking_link_id       UUID NOT NULL REFERENCES crm_email_tracking_links(id) ON DELETE CASCADE,
  email_log_id           UUID NOT NULL REFERENCES crm_email_logs(id) ON DELETE CASCADE,
  lead_id                UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  campaign_id            UUID REFERENCES crm_campaigns(id) ON DELETE SET NULL,
  destination_url        TEXT NOT NULL,
  user_agent             TEXT,
  ip_hash                TEXT,
  is_suspected_automated BOOLEAN NOT NULL DEFAULT FALSE,
  clicked_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at             TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX crm_email_clicks_log_idx ON crm_email_clicks(email_log_id);
CREATE INDEX crm_email_clicks_lead_idx ON crm_email_clicks(lead_id, clicked_at DESC);
CREATE INDEX crm_email_clicks_campaign_idx ON crm_email_clicks(campaign_id);

CREATE TABLE crm_attribution_tokens (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  token           TEXT NOT NULL UNIQUE,
  email_log_id    UUID REFERENCES crm_email_logs(id) ON DELETE SET NULL,
  click_id        UUID REFERENCES crm_email_clicks(id) ON DELETE SET NULL,
  lead_id         UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  campaign_id     UUID REFERENCES crm_campaigns(id) ON DELETE SET NULL,
  coupon_code     VARCHAR(80),
  destination_url TEXT NOT NULL,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at      TIMESTAMPTZ NOT NULL,
  used_at         TIMESTAMPTZ
);
CREATE INDEX crm_attribution_tokens_lead_idx ON crm_attribution_tokens(lead_id);
CREATE INDEX crm_attribution_tokens_expires_idx ON crm_attribution_tokens(expires_at);

-- ---------------------------------------------------------------------------
-- Signup attribution and campaign conversions
-- ---------------------------------------------------------------------------
CREATE TABLE crm_signup_attributions (
  id                         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id                    UUID REFERENCES users(id) ON DELETE SET NULL,
  tenant_id                  UUID REFERENCES tenants(id) ON DELETE CASCADE,
  registered_email           CITEXT NOT NULL,
  lead_id                    UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  token_lead_id              UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  token_id                   UUID REFERENCES crm_attribution_tokens(id) ON DELETE SET NULL,
  status                     VARCHAR(24) NOT NULL DEFAULT 'attributed'
                             CHECK (status IN ('attributed','unattributed','needs_review','manual')),
  match_method               VARCHAR(40) NOT NULL DEFAULT 'none',
  registration_source        VARCHAR(60) NOT NULL DEFAULT 'direct_signup',
  attribution_model          VARCHAR(20) NOT NULL DEFAULT 'last_touch',
  attribution_window_days    INT NOT NULL DEFAULT 30,
  first_touch_campaign_id    UUID REFERENCES crm_campaigns(id) ON DELETE SET NULL,
  first_touch_email_log_id   UUID REFERENCES crm_email_logs(id) ON DELETE SET NULL,
  first_touch_click_id       UUID REFERENCES crm_email_clicks(id) ON DELETE SET NULL,
  first_touch_clicked_at     TIMESTAMPTZ,
  last_touch_campaign_id     UUID REFERENCES crm_campaigns(id) ON DELETE SET NULL,
  last_touch_email_log_id    UUID REFERENCES crm_email_logs(id) ON DELETE SET NULL,
  last_touch_click_id        UUID REFERENCES crm_email_clicks(id) ON DELETE SET NULL,
  last_touch_clicked_at      TIMESTAMPTZ,
  attributed_campaign_id     UUID REFERENCES crm_campaigns(id) ON DELETE SET NULL,
  attributed_email_log_id    UUID REFERENCES crm_email_logs(id) ON DELETE SET NULL,
  attributed_click_id        UUID REFERENCES crm_email_clicks(id) ON DELETE SET NULL,
  attributed_clicked_at      TIMESTAMPTZ,
  coupon_code                VARCHAR(80),
  signup_at                  TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at                 TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX crm_signup_attributions_tenant_uq ON crm_signup_attributions(tenant_id)
  WHERE tenant_id IS NOT NULL;
CREATE INDEX crm_signup_attributions_lead_idx ON crm_signup_attributions(lead_id);
CREATE INDEX crm_signup_attributions_campaign_idx ON crm_signup_attributions(attributed_campaign_id);
CREATE INDEX crm_signup_attributions_status_idx ON crm_signup_attributions(status);

CREATE TABLE crm_campaign_conversions (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  attribution_id  UUID REFERENCES crm_signup_attributions(id) ON DELETE CASCADE,
  campaign_id     UUID REFERENCES crm_campaigns(id) ON DELETE SET NULL,
  email_log_id    UUID REFERENCES crm_email_logs(id) ON DELETE SET NULL,
  lead_id         UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  tenant_id       UUID REFERENCES tenants(id) ON DELETE CASCADE,
  conversion_type VARCHAR(24) NOT NULL CHECK (conversion_type IN ('signup','trial','payment')),
  revenue         NUMERIC(14,2) NOT NULL DEFAULT 0,
  coupon_code     VARCHAR(80),
  occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  metadata        JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (attribution_id, conversion_type)
);
CREATE INDEX crm_campaign_conversions_campaign_idx ON crm_campaign_conversions(campaign_id, conversion_type);
CREATE INDEX crm_campaign_conversions_tenant_idx ON crm_campaign_conversions(tenant_id);
CREATE INDEX crm_campaign_conversions_occurred_idx ON crm_campaign_conversions(occurred_at DESC);

-- ---------------------------------------------------------------------------
-- Automation dedupe, internal notifications and webhook replay protection
-- ---------------------------------------------------------------------------
CREATE TABLE crm_automation_log (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  lead_id     UUID NOT NULL REFERENCES crm_leads(id) ON DELETE CASCADE,
  rule_key    VARCHAR(80) NOT NULL,
  ref_id      VARCHAR(160) NOT NULL DEFAULT '',
  details     JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (rule_key, lead_id, ref_id)
);

CREATE TABLE crm_internal_notifications (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  lead_id     UUID REFERENCES crm_leads(id) ON DELETE SET NULL,
  kind        VARCHAR(60) NOT NULL,
  title       VARCHAR(240) NOT NULL,
  body        TEXT,
  status      VARCHAR(20) NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','sent','failed','skipped')),
  error       TEXT,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  sent_at     TIMESTAMPTZ
);
CREATE INDEX crm_internal_notifications_queue_idx ON crm_internal_notifications(status, created_at);

CREATE TABLE crm_webhook_receipts (
  id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  provider          VARCHAR(40) NOT NULL DEFAULT 'email',
  event_key         TEXT NOT NULL UNIQUE,
  event_type        VARCHAR(60),
  provider_event_id VARCHAR(240),
  payload           JSONB NOT NULL DEFAULT '{}'::jsonb,
  received_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------------
-- OAuth signup attribution state and checkout coupon linkage
-- ---------------------------------------------------------------------------
ALTER TABLE oauth_states
  ADD COLUMN IF NOT EXISTS attribution_token TEXT,
  ADD COLUMN IF NOT EXISTS coupon_code VARCHAR(80);

ALTER TABLE subscription_checkouts
  ADD COLUMN IF NOT EXISTS crm_coupon_id UUID REFERENCES crm_coupons(id) ON DELETE SET NULL,
  ADD COLUMN IF NOT EXISTS crm_coupon_code VARCHAR(80),
  ADD COLUMN IF NOT EXISTS trial_extension_days INT NOT NULL DEFAULT 0;

-- ---------------------------------------------------------------------------
-- Extended lead activity event types (timeline integration)
-- ---------------------------------------------------------------------------
ALTER TABLE crm_lead_activities DROP CONSTRAINT IF EXISTS crm_lead_activities_activity_type_check;
ALTER TABLE crm_lead_activities ADD CONSTRAINT crm_lead_activities_activity_type_check
  CHECK (activity_type IN ('note','call','email','meeting','whatsapp','status_change','offer','task',
    'research','import','sequence','system','reply','conversion',
    'email_delivered','email_opened','email_clicked','email_bounced','email_deferred','email_complained',
    'coupon_assigned','coupon_emailed','coupon_viewed','coupon_applied','coupon_redeemed',
    'payment_completed','signup','email_unsubscribed'));

-- ---------------------------------------------------------------------------
-- CRM settings defaults for this extension
-- ---------------------------------------------------------------------------
INSERT INTO crm_settings (key, value) VALUES
  ('attribution_model', '"last_touch"'::jsonb),
  ('attribution_window_days', '30'::jsonb),
  ('signup_unmatched_action', '"record_unattributed"'::jsonb),
  ('tracking_link_ttl_days', '180'::jsonb),
  ('open_tracking_enabled', 'true'::jsonb),
  ('crm_event_retention_days', '180'::jsonb),
  ('crm_tracking_link_grace_days', '30'::jsonb),
  ('crm_webhook_receipt_retention_days', '30'::jsonb),
  ('crm_automation_log_retention_days', '365'::jsonb),
  ('crm_internal_notification_retention_days', '90'::jsonb),
  ('automation_rules', '{
    "no_engagement_followup_enabled": true,
    "no_engagement_followup_days": 3,
    "pricing_click_creates_task": true,
    "demo_click_notifies_rep": true,
    "signup_stops_emails": true,
    "coupon_redeemed_stops_promo": true,
    "payment_converts_lead": true
  }'::jsonb)
ON CONFLICT (key) DO NOTHING;
