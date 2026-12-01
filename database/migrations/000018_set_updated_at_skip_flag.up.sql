-- Бэкфилл search_text не должен менять updated_at постов,
-- поэтому бэкфилл выставляет app.skip_updated_at в своей транзакции.
CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    IF current_setting('app.skip_updated_at', true) = 'on' THEN
        RETURN NEW;
    END IF;

    NEW.updated_at = now();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
