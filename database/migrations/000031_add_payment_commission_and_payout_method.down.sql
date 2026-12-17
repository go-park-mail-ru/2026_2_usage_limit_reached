ALTER TABLE author
    DROP CONSTRAINT chk_author_payout_consent,
    DROP COLUMN payout_consent_at,
    DROP COLUMN payout_card_type,
    DROP COLUMN payout_card_last4,
    DROP COLUMN payout_gateway_id;
DROP TRIGGER trg_payment_order_commission_immutable ON payment_order;
ALTER TABLE payment_order
    DROP COLUMN author_amount_minor,
    DROP COLUMN platform_fee_minor,
    DROP COLUMN commission_bps;
