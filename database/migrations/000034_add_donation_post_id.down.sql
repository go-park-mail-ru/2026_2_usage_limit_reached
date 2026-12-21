DROP TRIGGER trg_donation_post_id_immutable ON donation;
ALTER TABLE donation DROP COLUMN post_id;
