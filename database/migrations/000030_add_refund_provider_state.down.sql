DROP TRIGGER IF EXISTS trg_refund_provider_immutable ON refund;
DROP INDEX IF EXISTS refund_reconcile_after_idx;
ALTER TABLE refund
    DROP COLUMN failure_reason,
    DROP COLUMN reconcile_after,
    DROP COLUMN processing_started_at,
    DROP COLUMN provider_status;
