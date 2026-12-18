ALTER TABLE payment_order
    ADD COLUMN provider TEXT NOT NULL DEFAULT 'mock', -- провайдер оплаты (yookassa|mock)
    ADD COLUMN provider_payment_id TEXT, -- внешний id заказа у провайдера
    ADD COLUMN provider_status TEXT NOT NULL DEFAULT 'created', -- статус у провайдера
    ADD COLUMN charged_amount_minor BIGINT, -- сумма заказа
    ADD COLUMN charged_currency TEXT, -- валюта заказа (только RUB)
    ADD COLUMN failure_reason TEXT, -- причина отмены/возврата
    ADD COLUMN completed_at TIMESTAMPTZ, -- время выполнения
    ADD COLUMN confirmation_url TEXT; -- ссылка на страницу юкассы для оплаты (храним для продолжения оплаты, если ответ не пришел на фронт сразу)

WITH selected_attempt AS (
    SELECT DISTINCT ON (a.payment_order_id) a.*
    FROM payment_attempt a
    LEFT JOIN payment_order po ON po.id = a.payment_order_id
    LEFT JOIN refund r ON r.payment_attempt_id = a.id
    ORDER BY
        a.payment_order_id,
        (r.id IS NOT NULL) DESC,
        (a.id = po.credited_attempt_id) DESC,
        a.created_at DESC,
        a.id DESC
)
UPDATE payment_order po
SET provider = a.provider,
    provider_payment_id = a.external_transaction_id,
    provider_status = a.status,
    charged_amount_minor = a.charged_amount_minor,
    charged_currency = a.charged_currency,
    failure_reason = a.failure_reason,
    completed_at = a.completed_at
FROM selected_attempt a
WHERE a.payment_order_id = po.id;

ALTER TABLE payment_order
    ADD CONSTRAINT chk_payment_order_charged_amount_positive
        CHECK (charged_amount_minor IS NULL OR charged_amount_minor > 0),
    ADD CONSTRAINT chk_payment_order_charged_currency_len
        CHECK (charged_currency IS NULL OR length(charged_currency) = 3),
    ADD CONSTRAINT chk_payment_order_charged_amount_currency_pair
        CHECK ((charged_amount_minor IS NULL) = (charged_currency IS NULL)),
    ADD CONSTRAINT chk_payment_order_succeeded_fields
        CHECK (
            provider_status <> 'succeeded'
            OR (
                provider_payment_id IS NOT NULL
                AND completed_at IS NOT NULL
                AND charged_amount_minor IS NOT NULL
                AND charged_currency IS NOT NULL
            )
        ),
    ADD CONSTRAINT chk_payment_order_paid_charge
        CHECK (
            status <> 'paid'
            OR (
                provider_status = 'succeeded'
                AND provider_payment_id IS NOT NULL
                AND completed_at IS NOT NULL
                AND charged_amount_minor IS NOT NULL
                AND charged_currency IS NOT NULL
                AND charged_amount_minor = expected_amount_minor
                AND charged_currency = currency
            )
        ),
    ADD CONSTRAINT uk_payment_order_id_charged_amount
        UNIQUE (id, charged_amount_minor);

CREATE UNIQUE INDEX uk_payment_order_provider_payment_id
    ON payment_order (provider, provider_payment_id)
    WHERE provider_payment_id IS NOT NULL;

DROP TRIGGER trg_refund_immutable ON refund;
DROP TRIGGER trg_refund_unique_external_id ON refund;

ALTER TABLE refund
    DROP CONSTRAINT fk_refund_attempt_amount,
    DROP CONSTRAINT uk_refund_payment_attempt;

ALTER TABLE refund
    RENAME COLUMN payment_attempt_id TO payment_order_id;

UPDATE refund r
SET payment_order_id = a.payment_order_id
FROM payment_attempt a
WHERE a.id = r.payment_order_id;

ALTER TABLE refund
    ADD CONSTRAINT uk_refund_payment_order
        UNIQUE (payment_order_id),
    ADD CONSTRAINT fk_refund_payment_order_amount
        FOREIGN KEY (payment_order_id, amount_minor)
        REFERENCES payment_order (id, charged_amount_minor)
        ON DELETE RESTRICT;

CREATE TRIGGER trg_refund_immutable
    BEFORE UPDATE ON refund
    FOR EACH ROW
    WHEN (
        OLD.payment_order_id IS DISTINCT FROM NEW.payment_order_id
        OR OLD.amount_minor IS DISTINCT FROM NEW.amount_minor
        OR OLD.kind IS DISTINCT FROM NEW.kind
        OR OLD.reason IS DISTINCT FROM NEW.reason
        OR (
            OLD.status = 'succeeded'
            AND (
                NEW.status IS DISTINCT FROM OLD.status
                OR OLD.external_refund_id IS DISTINCT FROM NEW.external_refund_id
                OR OLD.completed_at IS DISTINCT FROM NEW.completed_at
            )
        )
    )
    EXECUTE FUNCTION reject_update();

CREATE OR REPLACE FUNCTION enforce_unique_external_refund_id() -- не даёт создать 2 возврата на 1 заказ
RETURNS TRIGGER AS $$
DECLARE
    v_provider TEXT;
BEGIN
    SELECT provider INTO v_provider
      FROM payment_order
     WHERE id = NEW.payment_order_id;

    IF v_provider IS NULL THEN
        RETURN NEW; -- несуществующий заказ отклонит FK
    END IF;

    PERFORM pg_advisory_xact_lock(
        hashtextextended('refund:' || v_provider || ':' || NEW.external_refund_id, 0)
    );

    IF EXISTS (
        SELECT 1
          FROM refund r
          JOIN payment_order po ON po.id = r.payment_order_id
         WHERE po.provider = v_provider
           AND r.external_refund_id = NEW.external_refund_id
           AND r.id <> NEW.id
    ) THEN
        RAISE EXCEPTION 'external_refund_id % is already registered for provider %',
            NEW.external_refund_id, v_provider
            USING ERRCODE = 'unique_violation',
                  CONSTRAINT = 'uk_refund_provider_external_refund_id';
    END IF;

    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_refund_unique_external_id
    BEFORE INSERT OR UPDATE OF external_refund_id, payment_order_id ON refund
    FOR EACH ROW
    WHEN (NEW.external_refund_id IS NOT NULL)
    EXECUTE FUNCTION enforce_unique_external_refund_id();

DROP TABLE chargeback;
DROP FUNCTION enforce_unique_external_dispute_id();

ALTER TABLE payment_order
    DROP CONSTRAINT fk_payment_order_credited_attempt,
    DROP CONSTRAINT chk_payment_order_credited_attempt;

DROP INDEX payment_order_credited_attempt_id_idx;
DROP TABLE payment_attempt;

DROP TRIGGER trg_payment_order_immutable ON payment_order;

ALTER TABLE payment_order
    DROP COLUMN credited_attempt_id;

CREATE TRIGGER trg_payment_order_immutable
    BEFORE UPDATE ON payment_order
    FOR EACH ROW
    WHEN (
        OLD.payer_id IS DISTINCT FROM NEW.payer_id
        OR OLD.request_key IS DISTINCT FROM NEW.request_key
        OR OLD.purpose IS DISTINCT FROM NEW.purpose
        OR OLD.origin IS DISTINCT FROM NEW.origin
        OR OLD.expected_amount_minor IS DISTINCT FROM NEW.expected_amount_minor
        OR OLD.currency IS DISTINCT FROM NEW.currency
        OR OLD.expires_at IS DISTINCT FROM NEW.expires_at
        OR OLD.provider IS DISTINCT FROM NEW.provider
        OR (
            OLD.paid_at IS NOT NULL
            AND OLD.paid_at IS DISTINCT FROM NEW.paid_at
        )
        OR (
            OLD.canceled_at IS NOT NULL
            AND OLD.canceled_at IS DISTINCT FROM NEW.canceled_at
        )
        OR (
            OLD.provider_status = 'succeeded'
            AND (
                OLD.provider_status IS DISTINCT FROM NEW.provider_status
                OR OLD.provider_payment_id IS DISTINCT FROM NEW.provider_payment_id
                OR OLD.charged_amount_minor IS DISTINCT FROM NEW.charged_amount_minor
                OR OLD.charged_currency IS DISTINCT FROM NEW.charged_currency
                OR OLD.completed_at IS DISTINCT FROM NEW.completed_at
            )
        )
    )
    EXECUTE FUNCTION reject_update();
