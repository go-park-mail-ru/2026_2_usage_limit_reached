ALTER TABLE payment_order
    ADD COLUMN commission_bps INTEGER NOT NULL DEFAULT 300 CHECK (commission_bps BETWEEN 0 AND 9999), -- комиссия платформы в базисных пунктах (1/100 процента)
    ADD COLUMN platform_fee_minor BIGINT GENERATED ALWAYS AS (
        (expected_amount_minor / 10000) * commission_bps
        + ((expected_amount_minor % 10000) * commission_bps + 5000) / 10000
    ) STORED, -- комиссия платформы в минорных единицах валюты (например, копейки для RUB)
    ADD COLUMN author_amount_minor BIGINT GENERATED ALWAYS AS (
        expected_amount_minor - (
            (expected_amount_minor / 10000) * commission_bps
            + ((expected_amount_minor % 10000) * commission_bps + 5000) / 10000
        )
    ) STORED; -- сумма, которая достанется автору в минорных единицах валюты (например, копейки для RUB)


CREATE TRIGGER trg_payment_order_commission_immutable
    BEFORE UPDATE ON payment_order FOR EACH ROW
    WHEN (OLD.commission_bps IS DISTINCT FROM NEW.commission_bps)
    EXECUTE FUNCTION reject_update();

ALTER TABLE author
    ADD COLUMN payout_gateway_id TEXT, -- идентификатор автора в платежном шлюзе
    ADD COLUMN payout_card_last4 TEXT CHECK (payout_card_last4 IS NULL OR payout_card_last4 ~ '^[0-9]{4}$'), -- последние 4 цифры карты автора
    ADD COLUMN payout_card_type TEXT, -- тип карты автора (например, "Visa", "MasterCard")
    ADD COLUMN payout_consent_at TIMESTAMPTZ, -- момент, когда автор дал согласие на вывод средств (используется для проверки, что автор дал согласие на вывод средств перед проведением выплаты)
    ADD CONSTRAINT chk_author_payout_consent CHECK (
        payout_consent_at IS NULL OR (
            payout_provider = 'yookassa' AND payout_account_id IS NOT NULL
            AND payout_gateway_id IS NOT NULL AND payout_card_last4 IS NOT NULL
        )
    );
