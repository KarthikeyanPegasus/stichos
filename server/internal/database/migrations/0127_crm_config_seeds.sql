-- Platform CRM configuration tables hold no foreign key to users so that
-- seeded templates, scoring weights and settings survive user maintenance and
-- test database truncation. Audit logs record who changed them.
DO $$
DECLARE c record;
BEGIN
  FOR c IN
    SELECT conname, conrelid::regclass AS tbl
    FROM pg_constraint
    WHERE contype='f'
      AND conrelid::regclass::text IN ('crm_email_templates','crm_scoring_weights','crm_settings')
      AND confrelid = 'users'::regclass
  LOOP
    EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', c.tbl, c.conname);
  END LOOP;
END $$;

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
