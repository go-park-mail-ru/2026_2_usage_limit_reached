\set ON_ERROR_STOP on
\getenv app_database PGDATABASE
\getenv identity_app_password IDENTITY_APP_PASSWORD
\getenv content_app_password CONTENT_APP_PASSWORD
\getenv monetization_app_password MONETIZATION_APP_PASSWORD

\o /dev/null
SELECT 'CREATE ROLE identity_app WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS NOINHERIT'
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'identity_app')
\gexec
SELECT 'CREATE ROLE content_app WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS NOINHERIT'
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'content_app')
\gexec
SELECT 'CREATE ROLE monetization_app WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS NOINHERIT'
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'monetization_app')
\gexec
\o

ALTER ROLE identity_app WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS NOINHERIT PASSWORD :'identity_app_password';
ALTER ROLE content_app WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS NOINHERIT PASSWORD :'content_app_password';
ALTER ROLE monetization_app WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS NOINHERIT PASSWORD :'monetization_app_password';

ALTER ROLE identity_app SET statement_timeout = '2s';
ALTER ROLE content_app SET statement_timeout = '2s';
ALTER ROLE monetization_app SET statement_timeout = '2s';
ALTER ROLE identity_app SET lock_timeout = '500ms';
ALTER ROLE content_app SET lock_timeout = '500ms';
ALTER ROLE monetization_app SET lock_timeout = '500ms';

CREATE EXTENSION IF NOT EXISTS pg_stat_statements;

\o /dev/null
SELECT format('REVOKE %I FROM %I', granted.rolname, member.rolname)
FROM pg_auth_members memberships
JOIN pg_roles granted ON granted.oid = memberships.roleid
JOIN pg_roles member ON member.oid = memberships.member
WHERE member.rolname IN ('identity_app', 'content_app', 'monetization_app')
\gexec
\o

REVOKE ALL PRIVILEGES ON DATABASE :"app_database" FROM PUBLIC;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;

REVOKE ALL PRIVILEGES ON DATABASE :"app_database" FROM identity_app, content_app, monetization_app;
GRANT CONNECT ON DATABASE :"app_database" TO identity_app, content_app, monetization_app;

REVOKE ALL PRIVILEGES ON SCHEMA public FROM identity_app, content_app, monetization_app;
GRANT USAGE ON SCHEMA public TO identity_app, content_app, monetization_app;

REVOKE ALL PRIVILEGES ON ALL TABLES IN SCHEMA public FROM identity_app, content_app, monetization_app;

GRANT SELECT, INSERT ON TABLE "user" TO identity_app;
GRANT UPDATE (nickname, avatar_key) ON TABLE "user" TO identity_app;
GRANT SELECT, INSERT ON TABLE author TO identity_app;
GRANT UPDATE (bio, category) ON TABLE author TO identity_app;

GRANT SELECT, INSERT, DELETE ON TABLE post TO content_app;
GRANT UPDATE (title, body, search_text, status, cover_media_id, published_at, publication_ends_at, updated_at, likes_count) ON TABLE post TO content_app;
GRANT SELECT, INSERT, DELETE ON TABLE post_access TO content_app;
GRANT UPDATE (subscription_type_id) ON TABLE post_access TO content_app;
GRANT SELECT, INSERT, DELETE ON TABLE post_access_stage, post_like, post_block, media TO content_app;
GRANT INSERT ON TABLE notification TO content_app;
GRANT SELECT ON TABLE author TO content_app;

GRANT SELECT, INSERT ON TABLE payment_order TO monetization_app;
GRANT UPDATE (status, paid_at, credited_attempt_id, canceled_at) ON TABLE payment_order TO monetization_app;
GRANT SELECT, INSERT ON TABLE payment_attempt TO monetization_app;
GRANT UPDATE (status, external_transaction_id, charged_amount_minor, charged_currency, failure_reason, completed_at) ON TABLE payment_attempt TO monetization_app;
GRANT SELECT, INSERT ON TABLE donation, refund TO monetization_app;
GRANT SELECT, INSERT ON TABLE subscription_type TO monetization_app;
GRANT UPDATE (name, description, retired_at) ON TABLE subscription_type TO monetization_app;
GRANT SELECT, INSERT ON TABLE billing_plan TO monetization_app;
GRANT UPDATE (amount_minor) ON TABLE billing_plan TO monetization_app;
GRANT SELECT, INSERT ON TABLE subscription TO monetization_app;
GRANT UPDATE (billing_plan_id, status, cancellation_requested_at, ended_at) ON TABLE subscription TO monetization_app;
GRANT SELECT, INSERT ON TABLE subscription_period TO monetization_app;
GRANT UPDATE (revoked_at) ON TABLE subscription_period TO monetization_app;
GRANT SELECT ON TABLE subscription_period_with_end, post_access, post_access_stage TO monetization_app;
