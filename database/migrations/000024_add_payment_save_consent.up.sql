ALTER TABLE payment_order
    ADD COLUMN save_payment_method BOOLEAN NOT NULL DEFAULT FALSE; -- согласие юзера на сохранение способа оплаты для будущих платежей (используется для автопродления подписки)

DROP TRIGGER trg_payment_order_immutable ON payment_order;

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
        OR OLD.save_payment_method IS DISTINCT FROM NEW.save_payment_method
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

ALTER TABLE payment_order
    ADD COLUMN saved_payment_method_id UUID, -- FK на сохраненный способ оплаты
    ADD CONSTRAINT fk_payment_order_saved_payment_method
        FOREIGN KEY (saved_payment_method_id) REFERENCES payment_method (id) ON DELETE RESTRICT,
    ADD CONSTRAINT chk_payment_order_saved_payment_method_consent
        CHECK (saved_payment_method_id IS NULL OR save_payment_method);

CREATE TRIGGER trg_payment_order_method_immutable
    BEFORE UPDATE ON payment_order
    FOR EACH ROW
    WHEN (
        OLD.payment_method_id IS DISTINCT FROM NEW.payment_method_id
        OR (
            OLD.saved_payment_method_id IS NOT NULL
            AND OLD.saved_payment_method_id IS DISTINCT FROM NEW.saved_payment_method_id
        )
    )
    EXECUTE FUNCTION reject_update();
