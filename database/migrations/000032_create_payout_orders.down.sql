DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM payout_order) OR EXISTS (SELECT 1 FROM author_balance_entry) THEN
        RAISE EXCEPTION 'Cannot remove author balance with financial records';
    END IF;
END;
$$;
DROP TABLE author_balance_entry;
DROP TABLE payout_order;
ALTER TABLE payment_order DROP COLUMN search_cursor;
ALTER TABLE refund DROP COLUMN search_cursor;
