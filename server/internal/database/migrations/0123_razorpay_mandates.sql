-- Razorpay recurring (autopay mandate) support for SaaS plans.
-- `razorpay_plan_id` caches the Razorpay plan created for a Sewio plan so that
-- subscription (mandate) checkouts reuse it. `mandate_status` tracks the
-- autopay authorization life cycle on the latest subscription.

ALTER TABLE plans ADD COLUMN IF NOT EXISTS razorpay_plan_id VARCHAR(200);

ALTER TABLE subscriptions ADD COLUMN IF NOT EXISTS mandate_status VARCHAR(24) NOT NULL DEFAULT 'none';
