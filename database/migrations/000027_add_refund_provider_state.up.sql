ALTER TABLE refund
    ADD COLUMN provider_status TEXT NOT NULL DEFAULT 'created', -- внешний статус возврата
    ADD COLUMN processing_started_at TIMESTAMPTZ, -- момент, когда началась обработка возврата (используется для повторной обработки возвратов, которые не были проведены из-за проблем с провайдером)
    ADD COLUMN reconcile_after TIMESTAMPTZ NOT NULL DEFAULT now(), -- момент, после которого можно повторно попытаться провести сверку возврата
    ADD COLUMN failure_reason TEXT; -- причина, по которой возврат не был проведен

UPDATE refund SET processing_started_at = created_at WHERE status = 'processing';

UPDATE refund SET provider_status = 'succeeded' WHERE status = 'succeeded';

CREATE INDEX refund_reconcile_after_idx ON refund (reconcile_after, id)
    WHERE status IN ('pending', 'processing');

CREATE TRIGGER trg_refund_provider_immutable
    BEFORE UPDATE ON refund
    FOR EACH ROW
    WHEN (
        (OLD.external_refund_id IS NOT NULL AND OLD.external_refund_id IS DISTINCT FROM NEW.external_refund_id)
        OR (OLD.processing_started_at IS NOT NULL AND OLD.processing_started_at IS DISTINCT FROM NEW.processing_started_at)
        OR (OLD.status = 'succeeded' AND OLD.provider_status IS DISTINCT FROM NEW.provider_status)
    )
    EXECUTE FUNCTION reject_update();
