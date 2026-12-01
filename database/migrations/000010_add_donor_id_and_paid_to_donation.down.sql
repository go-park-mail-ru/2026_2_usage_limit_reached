DROP INDEX IF EXISTS idx_donation_feed;

ALTER TABLE donation
    DROP COLUMN IF EXISTS donor_id;