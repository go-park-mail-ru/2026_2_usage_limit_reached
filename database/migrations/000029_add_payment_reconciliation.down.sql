DROP INDEX IF EXISTS payment_order_reconcile_after_idx;
ALTER TABLE payment_order DROP COLUMN reconcile_after;
