DROP TABLE IF EXISTS subscription_payments;
ALTER TABLE subscriptions
    DROP COLUMN IF EXISTS pending_change_at,
    DROP COLUMN IF EXISTS pending_billing_cycle,
    DROP COLUMN IF EXISTS pending_package_id,
    DROP COLUMN IF EXISTS current_period_paid_cents,
    DROP COLUMN IF EXISTS current_period_start;
DROP TABLE IF EXISTS email_change_requests;
