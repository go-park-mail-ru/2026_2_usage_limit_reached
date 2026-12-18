ALTER TABLE payment_order
    ADD COLUMN reconcile_after TIMESTAMPTZ NOT NULL DEFAULT now(); -- момент, после которого можно повторно попытаться провести сверку платежа (используется для повторной сверки платежей, которые не были проведены из-за проблем с провайдером)

CREATE INDEX payment_order_reconcile_after_idx
    ON payment_order (reconcile_after, id)
    WHERE status = 'processing' OR (status = 'paid' AND purpose = 'subscription_period');
