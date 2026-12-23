ALTER TABLE subscription_period
    ADD COLUMN activation_processed_at TIMESTAMPTZ; -- применён ли результат оплаченного заказа к состоянию подписки
