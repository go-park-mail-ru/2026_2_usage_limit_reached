ALTER TABLE subscription
    DROP CONSTRAINT fk_subscription_payment_method,
    DROP COLUMN payment_method_id;

ALTER TABLE payment_order
    DROP CONSTRAINT fk_payment_order_payment_method,
    DROP COLUMN payment_method_id;

DROP TABLE payment_method CASCADE;
