CREATE OR REPLACE FUNCTION enforce_unique_non_terminal_subscription()
RETURNS TRIGGER AS $$
DECLARE
    v_author_id       UUID;
    v_conflict_count  INTEGER;
BEGIN
    IF NEW.status NOT IN ('pending', 'active', 'paused') THEN
        RETURN NEW;
    END IF;

    SELECT st.author_id INTO v_author_id
      FROM billing_plan bp
      JOIN subscription_type st ON st.id = bp.subscription_type_id
     WHERE bp.id = NEW.billing_plan_id;

    PERFORM 1 FROM "user" WHERE id = NEW.user_id FOR UPDATE;

    SELECT count(*) INTO v_conflict_count
      FROM subscription s
      JOIN billing_plan bp ON bp.id = s.billing_plan_id
      JOIN subscription_type st ON st.id = bp.subscription_type_id
     WHERE s.user_id = NEW.user_id
       AND st.author_id = v_author_id
       AND s.status IN ('pending', 'active', 'paused')
       AND s.id <> NEW.id;

    IF v_conflict_count > 0 THEN
        RAISE EXCEPTION
            'user % already has a non-terminal subscription to author %',
            NEW.user_id, v_author_id
            USING ERRCODE = 'unique_violation',
                  CONSTRAINT = 'subscription_unique_non_terminal_user_author';
    END IF;

    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_subscription_unique_non_terminal
    BEFORE INSERT OR UPDATE OF billing_plan_id, status ON subscription
    FOR EACH ROW
    EXECUTE FUNCTION enforce_unique_non_terminal_subscription();
