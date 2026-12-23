ALTER TABLE donation ADD COLUMN post_id UUID;

CREATE TRIGGER trg_donation_post_id_immutable
    BEFORE UPDATE OF post_id ON donation
    FOR EACH ROW
    WHEN (OLD.post_id IS DISTINCT FROM NEW.post_id)
    EXECUTE FUNCTION reject_update();
