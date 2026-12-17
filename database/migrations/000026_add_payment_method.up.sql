CREATE TABLE payment_method ( -- метод оплаты юзера, используется для автопродления подписок
    id                           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id                      UUID NOT NULL,
    provider                     TEXT NOT NULL,
    provider_method_id           TEXT NOT NULL, -- внешний id метода у провайдера
    method_type                  TEXT NOT NULL, -- карта или кошелек Юmoney
    title                        TEXT,
    card_first6                  TEXT, -- первые цифры карты (возвращает Юкасса)
    card_last4                   TEXT, -- последние цифры карты (возвращает Юкасса)
    card_type                    TEXT, -- Mastercard|Visa
    card_expiry_month            SMALLINT,
    card_expiry_year             SMALLINT,
    is_default                   BOOLEAN NOT NULL DEFAULT false, -- является ли методом по умолчанию
    disabled_at                  TIMESTAMPTZ, -- момент отключения метода
    created_at                   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at                   TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT fk_payment_method_user
        FOREIGN KEY (user_id)
        REFERENCES "user" (id)
        ON DELETE RESTRICT,

    CONSTRAINT uk_payment_method_provider_id
        UNIQUE (provider, provider_method_id),

    CONSTRAINT chk_payment_method_provider
        CHECK (length(trim(provider)) > 0),

    CONSTRAINT chk_payment_method_type
        CHECK (length(trim(method_type)) > 0),

    CONSTRAINT chk_payment_method_card_first6
        CHECK (card_first6 IS NULL OR length(card_first6) = 6),

    CONSTRAINT chk_payment_method_card_last4
        CHECK (card_last4 IS NULL OR length(card_last4) = 4),

    CONSTRAINT chk_payment_method_expiry_month
        CHECK (
            card_expiry_month IS NULL
            OR card_expiry_month BETWEEN 1 AND 12
        )
);

CREATE TRIGGER trg_payment_method_set_updated_at
    BEFORE UPDATE ON payment_method
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

CREATE INDEX payment_method_user_id_idx
    ON payment_method (user_id);

CREATE UNIQUE INDEX uk_payment_method_user_default
    ON payment_method (user_id, provider)
    WHERE is_default = true AND disabled_at IS NULL;

ALTER TABLE payment_order
    ADD COLUMN payment_method_id UUID,
    ADD CONSTRAINT fk_payment_order_payment_method
        FOREIGN KEY (payment_method_id)
        REFERENCES payment_method (id)
        ON DELETE RESTRICT;

ALTER TABLE subscription
    ADD COLUMN payment_method_id UUID,
    ADD CONSTRAINT fk_subscription_payment_method
        FOREIGN KEY (payment_method_id)
        REFERENCES payment_method (id)
        ON DELETE RESTRICT;