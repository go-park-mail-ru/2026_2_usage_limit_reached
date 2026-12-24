--
-- PostgreSQL database dump
--

\restrict emy0IMlHTPeaaHS8oO5zbnfUG8MdtOkuN0kK5VEZdDZ0wgY5qfz40pkQnbkmkeW

-- Dumped from database version 16.16 (Debian 16.16-1.pgdg13+1)
-- Dumped by pg_dump version 16.16 (Debian 16.16-1.pgdg13+1)

SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Name: pg_trgm; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;


--
-- Name: EXTENSION pg_trgm; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION pg_trgm IS 'text similarity measurement and index searching based on trigrams';


--
-- Name: check_payment_order_subject(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.check_payment_order_subject() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    v_order_id        UUID;
    v_purpose         TEXT;
    v_donation_count  INTEGER;
    v_period_count    INTEGER;
BEGIN
    IF TG_TABLE_NAME = 'payment_order' THEN
        v_order_id := NEW.id;
    ELSE
        v_order_id := NEW.payment_order_id;
    END IF;

    SELECT purpose INTO v_purpose
      FROM payment_order
     WHERE id = v_order_id;

    IF NOT FOUND THEN
        RETURN NULL;
    END IF;

    SELECT count(*) INTO v_donation_count
      FROM donation
     WHERE payment_order_id = v_order_id;

    SELECT count(*) INTO v_period_count
      FROM subscription_period
     WHERE payment_order_id = v_order_id;

    IF (v_purpose = 'donation' AND v_donation_count = 1 AND v_period_count = 0)
       OR (v_purpose = 'subscription_period' AND v_period_count = 1 AND v_donation_count = 0)
    THEN
        RETURN NULL;
    END IF;

    RAISE EXCEPTION 'payment order % must have exactly one subject matching purpose %',
        v_order_id, v_purpose
        USING ERRCODE = 'check_violation',
              CONSTRAINT = 'payment_order_single_subject';
END;
$$;


--
-- Name: check_subscription_not_self(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.check_subscription_not_self() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    v_author_id UUID;
BEGIN
    SELECT st.author_id INTO v_author_id
      FROM billing_plan bp
      JOIN subscription_type st ON st.id = bp.subscription_type_id
     WHERE bp.id = NEW.billing_plan_id;

    IF v_author_id = NEW.user_id THEN
        RAISE EXCEPTION 'user % cannot subscribe to their own author profile',
            NEW.user_id
            USING ERRCODE = 'check_violation',
                  CONSTRAINT = 'subscription_not_self';
    END IF;

    RETURN NEW;
END;
$$;


--
-- Name: check_subscription_period_author_matches(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.check_subscription_period_author_matches() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    v_period_author_id   UUID;
    v_current_author_id  UUID;
BEGIN
    SELECT st.author_id INTO v_period_author_id
      FROM billing_plan bp
      JOIN subscription_type st ON st.id = bp.subscription_type_id
     WHERE bp.id = NEW.billing_plan_id;

    SELECT st.author_id INTO v_current_author_id
      FROM subscription s
      JOIN billing_plan bp ON bp.id = s.billing_plan_id
      JOIN subscription_type st ON st.id = bp.subscription_type_id
     WHERE s.id = NEW.subscription_id;

    IF v_period_author_id IS DISTINCT FROM v_current_author_id THEN
        RAISE EXCEPTION
            'subscription_period billing_plan author (%) does not match subscription current author (%)',
            v_period_author_id, v_current_author_id
            USING ERRCODE = 'check_violation',
                  CONSTRAINT = 'subscription_period_author_matches';
    END IF;

    RETURN NEW;
END;
$$;


--
-- Name: check_subscription_period_dates_immutable(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.check_subscription_period_dates_immutable() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    v_order_status TEXT;
BEGIN
    IF OLD.period_start IS NOT DISTINCT FROM NEW.period_start THEN
        RETURN NEW;
    END IF;

    SELECT status INTO v_order_status
      FROM payment_order
     WHERE id = NEW.payment_order_id;

    IF v_order_status = 'paid' THEN
        RAISE EXCEPTION 'cannot change period_start of an already paid period (order %)',
            NEW.payment_order_id
            USING ERRCODE = 'integrity_constraint_violation';
    END IF;

    RETURN NEW;
END;
$$;


--
-- Name: check_subscription_plan_change_same_author(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.check_subscription_plan_change_same_author() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    v_old_author_id UUID;
    v_new_author_id UUID;
BEGIN
    IF OLD.billing_plan_id = NEW.billing_plan_id THEN
        RETURN NEW;
    END IF;

    SELECT st.author_id INTO v_old_author_id
      FROM billing_plan bp
      JOIN subscription_type st ON st.id = bp.subscription_type_id
     WHERE bp.id = OLD.billing_plan_id;

    SELECT st.author_id INTO v_new_author_id
      FROM billing_plan bp
      JOIN subscription_type st ON st.id = bp.subscription_type_id
     WHERE bp.id = NEW.billing_plan_id;

    IF v_new_author_id IS DISTINCT FROM v_old_author_id THEN
        RAISE EXCEPTION
            'subscription %: changing billing_plan to a different author is not allowed',
            NEW.id
            USING ERRCODE = 'check_violation',
                  CONSTRAINT = 'subscription_plan_change_same_author';
    END IF;

    RETURN NEW;
END;
$$;


--
-- Name: compute_subscription_period_end(timestamp with time zone, text, smallint); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.compute_subscription_period_end(p_period_start timestamp with time zone, p_interval_unit text, p_interval_count smallint) RETURNS timestamp with time zone
    LANGUAGE plpgsql IMMUTABLE
    AS $$
BEGIN
    RETURN (
        (p_period_start AT TIME ZONE 'UTC')
        + CASE p_interval_unit
            WHEN 'day'   THEN make_interval(days  => p_interval_count)
            WHEN 'month' THEN make_interval(months => p_interval_count)
            WHEN 'year'  THEN make_interval(years  => p_interval_count)
          END
    ) AT TIME ZONE 'UTC';
END;
$$;


--
-- Name: enforce_unique_external_refund_id(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.enforce_unique_external_refund_id() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    v_provider TEXT;
BEGIN
    SELECT provider INTO v_provider
      FROM payment_order
     WHERE id = NEW.payment_order_id;

    IF v_provider IS NULL THEN
        RETURN NEW; -- несуществующий заказ отклонит FK
    END IF;

    PERFORM pg_advisory_xact_lock(
        hashtextextended('refund:' || v_provider || ':' || NEW.external_refund_id, 0)
    );

    IF EXISTS (
        SELECT 1
          FROM refund r
          JOIN payment_order po ON po.id = r.payment_order_id
         WHERE po.provider = v_provider
           AND r.external_refund_id = NEW.external_refund_id
           AND r.id <> NEW.id
    ) THEN
        RAISE EXCEPTION 'external_refund_id % is already registered for provider %',
            NEW.external_refund_id, v_provider
            USING ERRCODE = 'unique_violation',
                  CONSTRAINT = 'uk_refund_provider_external_refund_id';
    END IF;

    RETURN NEW;
END;
$$;


--
-- Name: enforce_unique_non_terminal_subscription(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.enforce_unique_non_terminal_subscription() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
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
$$;


--
-- Name: reject_delete(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.reject_delete() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    RAISE EXCEPTION 'table "%": physical delete of financial records is not allowed',
        TG_TABLE_NAME
        USING ERRCODE = 'restrict_violation';
    RETURN NULL;
END;
$$;


--
-- Name: reject_update(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.reject_update() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    RAISE EXCEPTION 'table "%": update of immutable data is not allowed',
        TG_TABLE_NAME
        USING ERRCODE = 'integrity_constraint_violation';
    RETURN NULL;
END;
$$;


--
-- Name: set_updated_at(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.set_updated_at() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF current_setting('app.skip_updated_at', true) = 'on' THEN
        RETURN NEW;
    END IF;

    NEW.updated_at = now();
    RETURN NEW;
END;
$$;


--
-- Name: update_comment_likes_count(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.update_comment_likes_count() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        UPDATE comments SET likes_count = likes_count + 1 WHERE id = NEW.comment_id;
        RETURN NEW;
    END IF;

    UPDATE comments SET likes_count = likes_count - 1 WHERE id = OLD.comment_id;
    RETURN OLD;
END;
$$;


--
-- Name: update_post_likes_count(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.update_post_likes_count() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        UPDATE post SET likes_count = likes_count + 1 WHERE id = NEW.post_id;
        RETURN NEW;
    ELSIF TG_OP = 'DELETE' THEN
        UPDATE post SET likes_count = likes_count - 1 WHERE id = OLD.post_id;
        RETURN OLD;
    END IF;
    RETURN NULL;
END;
$$;


--
-- Name: validate_post_access_stage_before_end(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.validate_post_access_stage_before_end() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    v_post_id UUID;
    v_publication_ends_at TIMESTAMPTZ;
BEGIN
    IF TG_TABLE_NAME = 'post' THEN
        v_post_id := NEW.id;
    ELSIF TG_OP = 'DELETE' THEN
        v_post_id := OLD.post_id;
    ELSE
        v_post_id := NEW.post_id;
    END IF;

    SELECT publication_ends_at
      INTO v_publication_ends_at
      FROM post
     WHERE id = v_post_id
     FOR UPDATE;

    IF NOT FOUND THEN
        RETURN NULL;
    END IF;

    IF v_publication_ends_at IS NOT NULL
       AND EXISTS (
            SELECT 1
              FROM post_access_stage pas
             WHERE pas.post_id = v_post_id
               AND pas.starts_at >= v_publication_ends_at
       )
    THEN
        RAISE EXCEPTION
            'post % has an access stage at or after publication_ends_at',
            v_post_id
            USING ERRCODE = 'check_violation',
                  CONSTRAINT = 'post_access_stage_before_publication_end';
    END IF;

    RETURN NULL;
END;
$$;


SET default_tablespace = '';

SET default_table_access_method = heap;

--
-- Name: author; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.author (
    id uuid NOT NULL,
    bio text DEFAULT ''::text NOT NULL,
    category text DEFAULT 'Другое'::text NOT NULL,
    payout_provider text,
    payout_account_id text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    payout_gateway_id text,
    payout_card_last4 text,
    payout_card_type text,
    payout_consent_at timestamp with time zone,
    CONSTRAINT author_payout_card_last4_check CHECK (((payout_card_last4 IS NULL) OR (payout_card_last4 ~ '^[0-9]{4}$'::text))),
    CONSTRAINT chk_author_payout_consent CHECK (((payout_consent_at IS NULL) OR ((payout_provider = 'yookassa'::text) AND (payout_account_id IS NOT NULL) AND (payout_gateway_id IS NOT NULL) AND (payout_card_last4 IS NOT NULL)))),
    CONSTRAINT chk_author_payout_pair CHECK (((payout_provider IS NULL) = (payout_account_id IS NULL)))
);


--
-- Name: author_balance_entry; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.author_balance_entry (
    id bigint NOT NULL,
    author_id uuid NOT NULL,
    payment_order_id uuid NOT NULL,
    refund_id uuid,
    kind text NOT NULL,
    amount_minor bigint NOT NULL,
    platform_covered_minor bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT author_balance_entry_check CHECK ((((kind = 'income'::text) AND (refund_id IS NULL) AND (amount_minor >= 0) AND (platform_covered_minor = 0)) OR ((kind = 'refund'::text) AND (refund_id IS NOT NULL) AND (amount_minor <= 0)) OR ((kind = 'refund_reversal'::text) AND (refund_id IS NOT NULL) AND (amount_minor >= 0) AND (platform_covered_minor = 0)))),
    CONSTRAINT author_balance_entry_kind_check CHECK ((kind = ANY (ARRAY['income'::text, 'refund'::text, 'refund_reversal'::text]))),
    CONSTRAINT author_balance_entry_platform_covered_minor_check CHECK ((platform_covered_minor >= 0))
);


--
-- Name: author_balance_entry_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.author_balance_entry ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.author_balance_entry_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: author_post; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.author_post (
    post_id uuid NOT NULL,
    author_id uuid NOT NULL
);


--
-- Name: billing_plan; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.billing_plan (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    subscription_type_id uuid NOT NULL,
    interval_unit text NOT NULL,
    interval_count smallint NOT NULL,
    amount_minor bigint NOT NULL,
    currency text NOT NULL,
    retired_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT chk_billing_plan_amount CHECK ((amount_minor > 0)),
    CONSTRAINT chk_billing_plan_currency CHECK ((length(currency) = 3)),
    CONSTRAINT chk_billing_plan_interval CHECK ((interval_count > 0)),
    CONSTRAINT chk_billing_plan_interval_unit CHECK ((interval_unit = ANY (ARRAY['day'::text, 'month'::text, 'year'::text])))
);


--
-- Name: comment; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.comment (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    post_id uuid NOT NULL,
    user_id uuid NOT NULL,
    text text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT chk_comment_text_not_blank CHECK ((length(TRIM(BOTH FROM text)) > 0))
);


--
-- Name: comment_like; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.comment_like (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    comment_id uuid NOT NULL,
    user_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: comment_like_notification_fact; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.comment_like_notification_fact (
    comment_id uuid NOT NULL,
    user_id uuid NOT NULL,
    like_id uuid NOT NULL
);


--
-- Name: comment_likes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.comment_likes (
    comment_id uuid NOT NULL,
    user_id uuid NOT NULL,
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    created_at timestamp with time zone DEFAULT statement_timestamp() NOT NULL
);


--
-- Name: comments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.comments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    post_id uuid NOT NULL,
    user_id uuid NOT NULL,
    parent_id uuid,
    text text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    likes_count bigint DEFAULT 0 NOT NULL,
    CONSTRAINT chk_comments_text_not_blank CHECK ((length(TRIM(BOTH FROM text)) > 0)),
    CONSTRAINT comments_likes_count_check CHECK ((likes_count >= 0)),
    CONSTRAINT comments_no_self_reply CHECK ((parent_id <> id))
);


--
-- Name: content_event_outbox; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.content_event_outbox (
    event_id uuid NOT NULL,
    type text NOT NULL,
    occurred_at timestamp with time zone NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    published_at timestamp with time zone,
    next_attempt_at timestamp with time zone DEFAULT now() NOT NULL,
    attempt_count integer DEFAULT 0 NOT NULL,
    last_error text,
    failed_at timestamp with time zone,
    audience_completed_at timestamp with time zone,
    CONSTRAINT content_event_outbox_payload_check CHECK ((jsonb_typeof(payload) = 'object'::text)),
    CONSTRAINT content_event_outbox_type_check CHECK ((type ~ '^[a-z][a-z0-9_]*$'::text))
);


--
-- Name: donation; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.donation (
    payment_order_id uuid NOT NULL,
    author_id uuid NOT NULL,
    message text,
    is_anonymous boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    donor_id uuid NOT NULL,
    post_id uuid
);


--
-- Name: media; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.media (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    author_id uuid NOT NULL,
    media_type text NOT NULL,
    mime_type text NOT NULL,
    media_key text NOT NULL,
    filename text NOT NULL,
    size_bytes bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT chk_media_filename CHECK ((length(TRIM(BOTH FROM filename)) > 0)),
    CONSTRAINT chk_media_mime_type CHECK ((length(TRIM(BOTH FROM mime_type)) > 0)),
    CONSTRAINT chk_media_size CHECK ((size_bytes > 0)),
    CONSTRAINT chk_media_type CHECK ((media_type = ANY (ARRAY['image'::text, 'video'::text, 'audio'::text, 'file'::text])))
);


--
-- Name: monetization_event_outbox; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.monetization_event_outbox (
    event_id uuid NOT NULL,
    type text NOT NULL,
    occurred_at timestamp with time zone NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    published_at timestamp with time zone,
    next_attempt_at timestamp with time zone DEFAULT now() NOT NULL,
    attempt_count integer DEFAULT 0 NOT NULL,
    last_error text,
    failed_at timestamp with time zone,
    CONSTRAINT content_event_outbox_payload_check CHECK ((jsonb_typeof(payload) = 'object'::text)),
    CONSTRAINT content_event_outbox_type_check CHECK ((type ~ '^[a-z][a-z0-9_]*$'::text))
);


--
-- Name: notification; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.notification (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    event_id uuid NOT NULL,
    recipient_id uuid NOT NULL,
    type text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    read_at timestamp with time zone,
    like_post_id uuid,
    like_comment_id uuid,
    like_actor_id uuid,
    likes_count integer,
    CONSTRAINT notification_like_group_check CHECK ((((likes_count IS NULL) AND (like_post_id IS NULL) AND (like_comment_id IS NULL) AND (like_actor_id IS NULL)) OR ((likes_count IS NOT NULL) AND (likes_count > 0) AND (like_post_id IS NOT NULL) AND (like_actor_id IS NOT NULL) AND (((type = 'post_liked'::text) AND (like_comment_id IS NULL)) OR ((type = 'comment_liked'::text) AND (like_comment_id IS NOT NULL))))))
);


--
-- Name: notification_event; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.notification_event (
    event_id uuid NOT NULL,
    type text NOT NULL,
    occurred_at timestamp with time zone NOT NULL,
    processed_at timestamp with time zone DEFAULT now() NOT NULL,
    audience_cleanup_pending boolean DEFAULT false NOT NULL,
    actor_id uuid,
    is_anonymous boolean DEFAULT false NOT NULL,
    post_id uuid,
    comment_id uuid,
    tier_name text,
    amount_minor bigint,
    currency text,
    audience_cleanup_retry_at timestamp with time zone DEFAULT now() NOT NULL,
    audience_cleanup_failure_count integer DEFAULT 0 NOT NULL,
    publication_cursor uuid,
    publication_completed boolean DEFAULT false NOT NULL,
    CONSTRAINT notification_event_amount_minor_check CHECK (((amount_minor IS NULL) OR (amount_minor > 0))),
    CONSTRAINT notification_event_audience_cleanup_failure_count_check CHECK ((audience_cleanup_failure_count >= 0)),
    CONSTRAINT notification_event_check CHECK (((NOT audience_cleanup_pending) OR (type = 'post_published'::text))),
    CONSTRAINT notification_event_check1 CHECK (((NOT is_anonymous) OR (type = 'donation_received'::text))),
    CONSTRAINT notification_event_check2 CHECK (((actor_id IS NULL) = is_anonymous)),
    CONSTRAINT notification_event_check3 CHECK (((post_id IS NOT NULL) = (type = ANY (ARRAY['post_published'::text, 'comment_created'::text, 'comment_replied'::text, 'post_liked'::text, 'comment_liked'::text])))),
    CONSTRAINT notification_event_check4 CHECK (((comment_id IS NOT NULL) = (type = ANY (ARRAY['comment_created'::text, 'comment_replied'::text, 'comment_liked'::text])))),
    CONSTRAINT notification_event_check5 CHECK (((tier_name IS NOT NULL) = (type = 'subscriber_joined'::text))),
    CONSTRAINT notification_event_check6 CHECK (((amount_minor IS NOT NULL) = (type = 'donation_received'::text))),
    CONSTRAINT notification_event_check7 CHECK (((currency IS NOT NULL) = (type = 'donation_received'::text))),
    CONSTRAINT notification_event_currency_check CHECK (((currency IS NULL) OR (currency ~ '^[A-Z]{3}$'::text))),
    CONSTRAINT notification_event_tier_name_check CHECK (((tier_name IS NULL) OR (length(btrim(tier_name)) > 0))),
    CONSTRAINT notification_event_type_check CHECK ((type = ANY (ARRAY['post_published'::text, 'comment_created'::text, 'comment_replied'::text, 'post_liked'::text, 'comment_liked'::text, 'subscriber_joined'::text, 'donation_received'::text])))
);


--
-- Name: notification_like_contribution; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.notification_like_contribution (
    target_type text NOT NULL,
    like_id uuid NOT NULL,
    recipient_id uuid NOT NULL,
    actor_id uuid NOT NULL,
    post_id uuid NOT NULL,
    comment_id uuid,
    liked_at timestamp with time zone,
    notification_id uuid,
    state text NOT NULL,
    CONSTRAINT notification_like_contribution_check CHECK ((((target_type = 'post'::text) AND (comment_id IS NULL)) OR ((target_type = 'comment'::text) AND (comment_id IS NOT NULL)))),
    CONSTRAINT notification_like_contribution_check1 CHECK (((state = 'included'::text) = (notification_id IS NOT NULL))),
    CONSTRAINT notification_like_contribution_check2 CHECK (((state = 'removed'::text) OR (liked_at IS NOT NULL))),
    CONSTRAINT notification_like_contribution_state_check CHECK ((state = ANY (ARRAY['included'::text, 'ignored'::text, 'removed'::text])))
);


--
-- Name: notification_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.notification_settings (
    recipient_id uuid NOT NULL,
    new_posts_enabled boolean DEFAULT true NOT NULL,
    new_posts_scope text DEFAULT 'accessible'::text NOT NULL,
    comments_enabled boolean DEFAULT true NOT NULL,
    comments_on_my_posts boolean DEFAULT true NOT NULL,
    comments_replies_to_me boolean DEFAULT true NOT NULL,
    likes_on_my_posts boolean DEFAULT true NOT NULL,
    likes_on_my_comments boolean DEFAULT true NOT NULL,
    new_subscribers_enabled boolean DEFAULT true NOT NULL,
    donations_enabled boolean DEFAULT true NOT NULL,
    CONSTRAINT notification_settings_new_posts_scope_check CHECK ((new_posts_scope = ANY (ARRAY['accessible'::text, 'all'::text])))
);


--
-- Name: payment_method; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.payment_method (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id uuid NOT NULL,
    provider text NOT NULL,
    provider_method_id text NOT NULL,
    method_type text NOT NULL,
    disabled_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT chk_payment_method_provider CHECK ((length(TRIM(BOTH FROM provider)) > 0)),
    CONSTRAINT chk_payment_method_type CHECK ((length(TRIM(BOTH FROM method_type)) > 0))
);


--
-- Name: payment_order; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.payment_order (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    payer_id uuid NOT NULL,
    request_key text NOT NULL,
    purpose text NOT NULL,
    origin text NOT NULL,
    expected_amount_minor bigint NOT NULL,
    currency text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    expires_at timestamp with time zone,
    paid_at timestamp with time zone,
    canceled_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    provider text DEFAULT 'mock'::text NOT NULL,
    provider_payment_id text,
    provider_status text DEFAULT 'created'::text NOT NULL,
    charged_amount_minor bigint,
    charged_currency text,
    failure_reason text,
    completed_at timestamp with time zone,
    confirmation_url text,
    payment_method_id uuid,
    save_payment_method boolean DEFAULT false NOT NULL,
    saved_payment_method_id uuid,
    reconcile_after timestamp with time zone DEFAULT now() NOT NULL,
    commission_bps integer DEFAULT 300 NOT NULL,
    platform_fee_minor bigint GENERATED ALWAYS AS ((((expected_amount_minor / 10000) * commission_bps) + ((((expected_amount_minor % (10000)::bigint) * commission_bps) + 5000) / 10000))) STORED,
    author_amount_minor bigint GENERATED ALWAYS AS ((expected_amount_minor - (((expected_amount_minor / 10000) * commission_bps) + ((((expected_amount_minor % (10000)::bigint) * commission_bps) + 5000) / 10000)))) STORED,
    search_cursor jsonb,
    CONSTRAINT chk_payment_order_amount CHECK ((expected_amount_minor > 0)),
    CONSTRAINT chk_payment_order_canceled_at CHECK (((status = 'canceled'::text) = (canceled_at IS NOT NULL))),
    CONSTRAINT chk_payment_order_charged_amount_currency_pair CHECK (((charged_amount_minor IS NULL) = (charged_currency IS NULL))),
    CONSTRAINT chk_payment_order_charged_amount_positive CHECK (((charged_amount_minor IS NULL) OR (charged_amount_minor > 0))),
    CONSTRAINT chk_payment_order_charged_currency_len CHECK (((charged_currency IS NULL) OR (length(charged_currency) = 3))),
    CONSTRAINT chk_payment_order_currency CHECK ((length(currency) = 3)),
    CONSTRAINT chk_payment_order_origin CHECK ((origin = ANY (ARRAY['manual'::text, 'auto_renewal'::text]))),
    CONSTRAINT chk_payment_order_paid_at CHECK (((status = 'paid'::text) = (paid_at IS NOT NULL))),
    CONSTRAINT chk_payment_order_paid_charge CHECK (((status <> 'paid'::text) OR ((provider_status = 'succeeded'::text) AND (provider_payment_id IS NOT NULL) AND (completed_at IS NOT NULL) AND (charged_amount_minor IS NOT NULL) AND (charged_currency IS NOT NULL) AND (charged_amount_minor = expected_amount_minor) AND (charged_currency = currency)))),
    CONSTRAINT chk_payment_order_purpose CHECK ((purpose = ANY (ARRAY['subscription_period'::text, 'donation'::text]))),
    CONSTRAINT chk_payment_order_saved_payment_method_consent CHECK (((saved_payment_method_id IS NULL) OR save_payment_method)),
    CONSTRAINT chk_payment_order_status CHECK ((status = ANY (ARRAY['pending'::text, 'processing'::text, 'paid'::text, 'failed'::text, 'canceled'::text]))),
    CONSTRAINT chk_payment_order_succeeded_fields CHECK (((provider_status <> 'succeeded'::text) OR ((provider_payment_id IS NOT NULL) AND (completed_at IS NOT NULL) AND (charged_amount_minor IS NOT NULL) AND (charged_currency IS NOT NULL)))),
    CONSTRAINT payment_order_commission_bps_check CHECK (((commission_bps >= 0) AND (commission_bps <= 9999)))
);


--
-- Name: payout_order; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.payout_order (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    request_key uuid NOT NULL,
    search_cursor jsonb,
    author_id uuid NOT NULL,
    provider text DEFAULT 'yookassa'::text NOT NULL,
    gateway_id text NOT NULL,
    payout_token text NOT NULL,
    card_last4 text,
    card_type text,
    amount_minor bigint NOT NULL,
    currency text DEFAULT 'RUB'::text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    provider_status text DEFAULT 'created'::text NOT NULL,
    provider_payout_id text,
    processing_started_at timestamp with time zone,
    completed_at timestamp with time zone,
    failure_reason text,
    reconcile_after timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT payout_order_amount_minor_check CHECK (((amount_minor >= 500) AND (amount_minor <= 50000000))),
    CONSTRAINT payout_order_check CHECK (((status = 'succeeded'::text) = (completed_at IS NOT NULL))),
    CONSTRAINT payout_order_check1 CHECK (((status <> 'succeeded'::text) OR (provider_payout_id IS NOT NULL))),
    CONSTRAINT payout_order_check2 CHECK (((status <> ALL (ARRAY['processing'::text, 'succeeded'::text])) OR ((payout_token IS NOT NULL) AND (processing_started_at IS NOT NULL)))),
    CONSTRAINT payout_order_currency_check CHECK ((currency = 'RUB'::text)),
    CONSTRAINT payout_order_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'processing'::text, 'succeeded'::text, 'canceled'::text])))
);


--
-- Name: post; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.post (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    author_id uuid NOT NULL,
    title text NOT NULL,
    body text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'draft'::text NOT NULL,
    published_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    likes_count bigint DEFAULT 0,
    publication_ends_at timestamp with time zone,
    search_text text DEFAULT ''::text NOT NULL,
    cover_media_id uuid,
    CONSTRAINT chk_post_published_requirements CHECK (((status <> 'published'::text) OR ((published_at IS NOT NULL) AND (length(TRIM(BOTH FROM title)) > 0)))),
    CONSTRAINT chk_post_status CHECK ((status = ANY (ARRAY['draft'::text, 'published'::text, 'archived'::text])))
);


--
-- Name: post_access; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.post_access (
    post_id uuid NOT NULL,
    subscription_type_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: post_access_stage; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.post_access_stage (
    post_id uuid NOT NULL,
    starts_at timestamp with time zone NOT NULL,
    subscription_type_id uuid
);


--
-- Name: post_block; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.post_block (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    post_id uuid NOT NULL,
    media_id uuid NOT NULL,
    "position" integer NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT chk_post_block_position CHECK (("position" >= 0))
);


--
-- Name: post_like; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.post_like (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    post_id uuid NOT NULL,
    user_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: post_like_notification_fact; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.post_like_notification_fact (
    post_id uuid NOT NULL,
    user_id uuid NOT NULL,
    like_id uuid
);


--
-- Name: post_publication_audience; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.post_publication_audience (
    event_id uuid NOT NULL,
    recipient_id uuid NOT NULL,
    accessible_at_publication boolean NOT NULL
);


--
-- Name: post_view; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.post_view (
    post_id uuid NOT NULL,
    user_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: provider_webhook_event; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.provider_webhook_event (
    provider text NOT NULL,
    external_event_id text NOT NULL,
    event_kind text NOT NULL,
    processed_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT chk_provider_webhook_event_kind_not_blank CHECK ((length(TRIM(BOTH FROM event_kind)) > 0))
);


--
-- Name: refund; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.refund (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    payment_order_id uuid NOT NULL,
    external_refund_id text,
    amount_minor bigint NOT NULL,
    kind text NOT NULL,
    reason text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    completed_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    provider_status text DEFAULT 'created'::text NOT NULL,
    processing_started_at timestamp with time zone,
    reconcile_after timestamp with time zone DEFAULT now() NOT NULL,
    failure_reason text,
    search_cursor jsonb,
    CONSTRAINT chk_refund_amount_positive CHECK ((amount_minor > 0)),
    CONSTRAINT chk_refund_kind CHECK ((kind = ANY (ARRAY['customer_request'::text, 'excess_charge'::text]))),
    CONSTRAINT chk_refund_status CHECK ((status = ANY (ARRAY['pending'::text, 'processing'::text, 'succeeded'::text, 'failed'::text]))),
    CONSTRAINT chk_refund_succeeded_completed_at CHECK (((status = 'succeeded'::text) = (completed_at IS NOT NULL))),
    CONSTRAINT chk_refund_succeeded_external_id CHECK (((status <> 'succeeded'::text) OR (external_refund_id IS NOT NULL)))
);


--
-- Name: schema_migrations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.schema_migrations (
    version bigint NOT NULL,
    dirty boolean NOT NULL
);


--
-- Name: subscriber_notification_fact; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.subscriber_notification_fact (
    reader_id uuid NOT NULL,
    author_id uuid NOT NULL
);


--
-- Name: subscriber_profile; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.subscriber_profile (
    user_id uuid NOT NULL,
    username text NOT NULL,
    nickname text NOT NULL
);


--
-- Name: subscription; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.subscription (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id uuid NOT NULL,
    billing_plan_id uuid NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    started_at timestamp with time zone DEFAULT now() NOT NULL,
    cancellation_requested_at timestamp with time zone,
    ended_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    payment_method_id uuid,
    CONSTRAINT chk_subscription_ended_after_started CHECK (((ended_at IS NULL) OR (ended_at >= started_at))),
    CONSTRAINT chk_subscription_ended_at_matches_status CHECK (((status = ANY (ARRAY['canceled'::text, 'expired'::text])) = (ended_at IS NOT NULL))),
    CONSTRAINT chk_subscription_expired_no_cancellation CHECK (((status <> 'expired'::text) OR (cancellation_requested_at IS NULL))),
    CONSTRAINT chk_subscription_status CHECK ((status = ANY (ARRAY['pending'::text, 'active'::text, 'paused'::text, 'canceled'::text, 'expired'::text])))
);


--
-- Name: subscription_period; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.subscription_period (
    payment_order_id uuid NOT NULL,
    subscription_id uuid NOT NULL,
    billing_plan_id uuid NOT NULL,
    period_start timestamp with time zone NOT NULL,
    revoked_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    request_action text,
    expected_current_tier_id uuid,
    post_id uuid,
    activation_processed_at timestamp with time zone,
    CONSTRAINT chk_subscription_period_request_metadata CHECK ((((request_action IS NULL) AND (expected_current_tier_id IS NULL) AND (post_id IS NULL)) OR ((request_action IS NOT NULL) AND (request_action = 'subscribe'::text) AND (expected_current_tier_id IS NULL)) OR ((request_action IS NOT NULL) AND (request_action = 'upgrade'::text) AND (expected_current_tier_id IS NOT NULL))))
);


--
-- Name: subscription_period_with_end; Type: VIEW; Schema: public; Owner: -
--

CREATE VIEW public.subscription_period_with_end AS
 SELECT sp.payment_order_id,
    sp.subscription_id,
    sp.billing_plan_id,
    sp.period_start,
    public.compute_subscription_period_end(sp.period_start, bp.interval_unit, bp.interval_count) AS period_end,
    sp.revoked_at,
    sp.created_at,
    sp.updated_at
   FROM (public.subscription_period sp
     JOIN public.billing_plan bp ON ((bp.id = sp.billing_plan_id)));


--
-- Name: subscription_type; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.subscription_type (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    author_id uuid NOT NULL,
    name text NOT NULL,
    description text NOT NULL,
    retired_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public."user" (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    username text NOT NULL,
    nickname text NOT NULL,
    email text NOT NULL,
    password_hash text NOT NULL,
    avatar_key text,
    status text DEFAULT 'active'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    role text DEFAULT 'user'::text NOT NULL,
    CONSTRAINT chk_user_role CHECK ((role = ANY (ARRAY['user'::text, 'admin'::text, 'support'::text]))),
    CONSTRAINT chk_user_status CHECK ((status = ANY (ARRAY['active'::text, 'blocked'::text, 'deleted'::text])))
);


--
-- Name: author_balance_entry author_balance_entry_payment_order_id_kind_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.author_balance_entry
    ADD CONSTRAINT author_balance_entry_payment_order_id_kind_key UNIQUE (payment_order_id, kind);


--
-- Name: author_balance_entry author_balance_entry_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.author_balance_entry
    ADD CONSTRAINT author_balance_entry_pkey PRIMARY KEY (id);


--
-- Name: author author_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.author
    ADD CONSTRAINT author_pkey PRIMARY KEY (id);


--
-- Name: author_post author_post_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.author_post
    ADD CONSTRAINT author_post_pkey PRIMARY KEY (post_id);


--
-- Name: billing_plan billing_plan_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.billing_plan
    ADD CONSTRAINT billing_plan_pkey PRIMARY KEY (id);


--
-- Name: comment_like_notification_fact comment_like_notification_fact_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comment_like_notification_fact
    ADD CONSTRAINT comment_like_notification_fact_pkey PRIMARY KEY (comment_id, user_id);


--
-- Name: comment_like comment_like_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comment_like
    ADD CONSTRAINT comment_like_pkey PRIMARY KEY (id);


--
-- Name: comment_likes comment_likes_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comment_likes
    ADD CONSTRAINT comment_likes_id_key UNIQUE (id);


--
-- Name: comment_likes comment_likes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comment_likes
    ADD CONSTRAINT comment_likes_pkey PRIMARY KEY (comment_id, user_id);


--
-- Name: comment comment_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comment
    ADD CONSTRAINT comment_pkey PRIMARY KEY (id);


--
-- Name: comments comments_id_post_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comments
    ADD CONSTRAINT comments_id_post_unique UNIQUE (id, post_id);


--
-- Name: comments comments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comments
    ADD CONSTRAINT comments_pkey PRIMARY KEY (id);


--
-- Name: content_event_outbox content_event_outbox_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.content_event_outbox
    ADD CONSTRAINT content_event_outbox_pkey PRIMARY KEY (event_id);


--
-- Name: donation donation_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.donation
    ADD CONSTRAINT donation_pkey PRIMARY KEY (payment_order_id);


--
-- Name: media media_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.media
    ADD CONSTRAINT media_pkey PRIMARY KEY (id);


--
-- Name: monetization_event_outbox monetization_event_outbox_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.monetization_event_outbox
    ADD CONSTRAINT monetization_event_outbox_pkey PRIMARY KEY (event_id);


--
-- Name: notification_event notification_event_event_id_type_occurred_at_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notification_event
    ADD CONSTRAINT notification_event_event_id_type_occurred_at_key UNIQUE (event_id, type, occurred_at);


--
-- Name: notification_event notification_event_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notification_event
    ADD CONSTRAINT notification_event_pkey PRIMARY KEY (event_id);


--
-- Name: notification_like_contribution notification_like_contribution_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notification_like_contribution
    ADD CONSTRAINT notification_like_contribution_pkey PRIMARY KEY (target_type, like_id);


--
-- Name: notification notification_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notification
    ADD CONSTRAINT notification_pkey PRIMARY KEY (id);


--
-- Name: notification notification_recipient_id_event_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notification
    ADD CONSTRAINT notification_recipient_id_event_id_key UNIQUE (recipient_id, event_id);


--
-- Name: notification_settings notification_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notification_settings
    ADD CONSTRAINT notification_settings_pkey PRIMARY KEY (recipient_id);


--
-- Name: payment_method payment_method_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payment_method
    ADD CONSTRAINT payment_method_pkey PRIMARY KEY (id);


--
-- Name: payment_order payment_order_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payment_order
    ADD CONSTRAINT payment_order_pkey PRIMARY KEY (id);


--
-- Name: payout_order payout_order_author_id_request_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payout_order
    ADD CONSTRAINT payout_order_author_id_request_key_key UNIQUE (author_id, request_key);


--
-- Name: payout_order payout_order_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payout_order
    ADD CONSTRAINT payout_order_pkey PRIMARY KEY (id);


--
-- Name: payout_order payout_order_provider_gateway_id_provider_payout_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payout_order
    ADD CONSTRAINT payout_order_provider_gateway_id_provider_payout_id_key UNIQUE (provider, gateway_id, provider_payout_id);


--
-- Name: post_access_stage pk_post_access_stage; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_access_stage
    ADD CONSTRAINT pk_post_access_stage PRIMARY KEY (post_id, starts_at);


--
-- Name: post_view pk_post_view; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_view
    ADD CONSTRAINT pk_post_view PRIMARY KEY (post_id, user_id);


--
-- Name: provider_webhook_event pk_provider_webhook_event; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.provider_webhook_event
    ADD CONSTRAINT pk_provider_webhook_event PRIMARY KEY (provider, external_event_id);


--
-- Name: post_access post_access_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_access
    ADD CONSTRAINT post_access_pkey PRIMARY KEY (post_id);


--
-- Name: post_block post_block_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_block
    ADD CONSTRAINT post_block_pkey PRIMARY KEY (id);


--
-- Name: post_like_notification_fact post_like_notification_fact_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_like_notification_fact
    ADD CONSTRAINT post_like_notification_fact_pkey PRIMARY KEY (post_id, user_id);


--
-- Name: post_like post_like_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_like
    ADD CONSTRAINT post_like_pkey PRIMARY KEY (id);


--
-- Name: post post_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post
    ADD CONSTRAINT post_pkey PRIMARY KEY (id);


--
-- Name: post_publication_audience post_publication_audience_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_publication_audience
    ADD CONSTRAINT post_publication_audience_pkey PRIMARY KEY (event_id, recipient_id);


--
-- Name: refund refund_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.refund
    ADD CONSTRAINT refund_pkey PRIMARY KEY (id);


--
-- Name: schema_migrations schema_migrations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.schema_migrations
    ADD CONSTRAINT schema_migrations_pkey PRIMARY KEY (version);


--
-- Name: subscriber_notification_fact subscriber_notification_fact_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.subscriber_notification_fact
    ADD CONSTRAINT subscriber_notification_fact_pkey PRIMARY KEY (reader_id, author_id);


--
-- Name: subscriber_profile subscriber_profile_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.subscriber_profile
    ADD CONSTRAINT subscriber_profile_pkey PRIMARY KEY (user_id);


--
-- Name: subscription_period subscription_period_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.subscription_period
    ADD CONSTRAINT subscription_period_pkey PRIMARY KEY (payment_order_id);


--
-- Name: subscription subscription_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.subscription
    ADD CONSTRAINT subscription_pkey PRIMARY KEY (id);


--
-- Name: subscription_type subscription_type_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.subscription_type
    ADD CONSTRAINT subscription_type_pkey PRIMARY KEY (id);


--
-- Name: author uk_author_payout_provider_payout_account_id; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.author
    ADD CONSTRAINT uk_author_payout_provider_payout_account_id UNIQUE (payout_provider, payout_account_id);


--
-- Name: comment_like uk_comment_like_user; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comment_like
    ADD CONSTRAINT uk_comment_like_user UNIQUE (comment_id, user_id);


--
-- Name: media uk_media_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.media
    ADD CONSTRAINT uk_media_key UNIQUE (media_key);


--
-- Name: payment_method uk_payment_method_provider_id; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payment_method
    ADD CONSTRAINT uk_payment_method_provider_id UNIQUE (provider, provider_method_id);


--
-- Name: payment_order uk_payment_order_id_charged_amount; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payment_order
    ADD CONSTRAINT uk_payment_order_id_charged_amount UNIQUE (id, charged_amount_minor);


--
-- Name: payment_order uk_payment_order_payer_request_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payment_order
    ADD CONSTRAINT uk_payment_order_payer_request_key UNIQUE (payer_id, request_key);


--
-- Name: post_block uk_post_block_position; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_block
    ADD CONSTRAINT uk_post_block_position UNIQUE (post_id, "position");


--
-- Name: post_like uk_post_like_user_post; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_like
    ADD CONSTRAINT uk_post_like_user_post UNIQUE (post_id, user_id);


--
-- Name: refund uk_refund_payment_order; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.refund
    ADD CONSTRAINT uk_refund_payment_order UNIQUE (payment_order_id);


--
-- Name: user uk_user_email; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public."user"
    ADD CONSTRAINT uk_user_email UNIQUE (email);


--
-- Name: user uk_user_username; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public."user"
    ADD CONSTRAINT uk_user_username UNIQUE (username);


--
-- Name: user user_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public."user"
    ADD CONSTRAINT user_pkey PRIMARY KEY (id);


--
-- Name: author_balance_entry_author_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX author_balance_entry_author_idx ON public.author_balance_entry USING btree (author_id);


--
-- Name: author_category_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX author_category_idx ON public.author USING btree (category);


--
-- Name: billing_plan_subscription_type_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX billing_plan_subscription_type_id_idx ON public.billing_plan USING btree (subscription_type_id);


--
-- Name: comment_like_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX comment_like_user_id_idx ON public.comment_like USING btree (user_id);


--
-- Name: comment_likes_page_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX comment_likes_page_idx ON public.comment_likes USING btree (comment_id, created_at DESC, id DESC);


--
-- Name: comment_likes_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX comment_likes_user_id_idx ON public.comment_likes USING btree (user_id);


--
-- Name: comment_post_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX comment_post_id_idx ON public.comment USING btree (post_id);


--
-- Name: comment_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX comment_user_id_idx ON public.comment USING btree (user_id);


--
-- Name: comments_live_post_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX comments_live_post_idx ON public.comments USING btree (post_id) WHERE (deleted_at IS NULL);


--
-- Name: comments_replies_cursor_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX comments_replies_cursor_idx ON public.comments USING btree (post_id, parent_id, created_at, id) WHERE (parent_id IS NOT NULL);


--
-- Name: comments_replies_popular_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX comments_replies_popular_idx ON public.comments USING btree (post_id, parent_id, (
CASE
    WHEN (deleted_at IS NULL) THEN likes_count
    ELSE (0)::bigint
END) DESC, created_at DESC, id DESC) WHERE (parent_id IS NOT NULL);


--
-- Name: comments_roots_cursor_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX comments_roots_cursor_idx ON public.comments USING btree (post_id, created_at DESC, id DESC) WHERE (parent_id IS NULL);


--
-- Name: comments_roots_popular_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX comments_roots_popular_idx ON public.comments USING btree (post_id, (
CASE
    WHEN (deleted_at IS NULL) THEN likes_count
    ELSE (0)::bigint
END) DESC, created_at DESC, id DESC) WHERE (parent_id IS NULL);


--
-- Name: content_event_outbox_pending_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX content_event_outbox_pending_idx ON public.content_event_outbox USING btree (next_attempt_at, event_id) WHERE ((published_at IS NULL) AND (failed_at IS NULL));


--
-- Name: donation_author_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX donation_author_id_idx ON public.donation USING btree (author_id);


--
-- Name: idx_author_post_author_id_post_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_author_post_author_id_post_id ON public.author_post USING btree (author_id, post_id DESC);


--
-- Name: idx_donation_feed; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_donation_feed ON public.donation USING btree (donor_id, created_at DESC, payment_order_id DESC);


--
-- Name: idx_payment_order_expires_at_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_payment_order_expires_at_active ON public.payment_order USING btree (expires_at, id) WHERE ((status = ANY (ARRAY['pending'::text, 'processing'::text])) AND (expires_at IS NOT NULL));


--
-- Name: idx_post_popular_feed; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_post_popular_feed ON public.post USING btree (likes_count DESC, published_at DESC, id DESC) WHERE (status = 'published'::text);


--
-- Name: media_author_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX media_author_id_idx ON public.media USING btree (author_id);


--
-- Name: monetization_event_outbox_pending_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX monetization_event_outbox_pending_idx ON public.monetization_event_outbox USING btree (next_attempt_at, event_id) WHERE ((published_at IS NULL) AND (failed_at IS NULL));


--
-- Name: notification_event_pending_audience_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX notification_event_pending_audience_idx ON public.notification_event USING btree (audience_cleanup_retry_at, event_id) WHERE audience_cleanup_pending;


--
-- Name: notification_like_contribution_group_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX notification_like_contribution_group_idx ON public.notification_like_contribution USING btree (notification_id, liked_at DESC, like_id DESC) WHERE (state = 'included'::text);


--
-- Name: notification_open_comment_likes_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX notification_open_comment_likes_idx ON public.notification USING btree (recipient_id, like_comment_id) WHERE ((read_at IS NULL) AND (type = 'comment_liked'::text) AND (like_comment_id IS NOT NULL));


--
-- Name: notification_open_post_likes_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX notification_open_post_likes_idx ON public.notification USING btree (recipient_id, like_post_id) WHERE ((read_at IS NULL) AND (type = 'post_liked'::text) AND (like_post_id IS NOT NULL));


--
-- Name: notification_recipient_created_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX notification_recipient_created_idx ON public.notification USING btree (recipient_id, created_at DESC, id DESC);


--
-- Name: notification_recipient_unread_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX notification_recipient_unread_idx ON public.notification USING btree (recipient_id, created_at DESC, id DESC) WHERE (read_at IS NULL);


--
-- Name: payment_method_user_provider_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX payment_method_user_provider_idx ON public.payment_method USING btree (user_id, provider) WHERE (disabled_at IS NULL);


--
-- Name: payment_order_payer_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX payment_order_payer_id_idx ON public.payment_order USING btree (payer_id);


--
-- Name: payment_order_reconcile_after_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX payment_order_reconcile_after_idx ON public.payment_order USING btree (reconcile_after, id) WHERE ((status = 'processing'::text) OR ((status = 'paid'::text) AND (purpose = 'subscription_period'::text)));


--
-- Name: payout_order_author_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX payout_order_author_idx ON public.payout_order USING btree (author_id, created_at DESC, id DESC);


--
-- Name: payout_order_reconcile_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX payout_order_reconcile_idx ON public.payout_order USING btree (gateway_id, reconcile_after, id) WHERE (status = ANY (ARRAY['pending'::text, 'processing'::text]));


--
-- Name: post_access_stage_subscription_type_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX post_access_stage_subscription_type_id_idx ON public.post_access_stage USING btree (subscription_type_id);


--
-- Name: post_access_subscription_type_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX post_access_subscription_type_id_idx ON public.post_access USING btree (subscription_type_id);


--
-- Name: post_author_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX post_author_id_idx ON public.post USING btree (author_id);


--
-- Name: post_block_media_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX post_block_media_id_idx ON public.post_block USING btree (media_id);


--
-- Name: post_cover_media_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX post_cover_media_id_idx ON public.post USING btree (cover_media_id);


--
-- Name: post_like_page_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX post_like_page_idx ON public.post_like USING btree (post_id, created_at DESC, id DESC);


--
-- Name: post_like_post_id_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX post_like_post_id_user_id_idx ON public.post_like USING btree (post_id, user_id);


--
-- Name: post_like_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX post_like_user_id_idx ON public.post_like USING btree (user_id);


--
-- Name: post_search_text_trgm_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX post_search_text_trgm_idx ON public.post USING gin (search_text public.gin_trgm_ops);


--
-- Name: post_title_trgm_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX post_title_trgm_idx ON public.post USING gin (title public.gin_trgm_ops);


--
-- Name: refund_external_refund_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX refund_external_refund_id_idx ON public.refund USING btree (external_refund_id) WHERE (external_refund_id IS NOT NULL);


--
-- Name: refund_reconcile_after_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX refund_reconcile_after_idx ON public.refund USING btree (reconcile_after, id) WHERE (status = ANY (ARRAY['pending'::text, 'processing'::text]));


--
-- Name: subscriber_profile_nickname_trgm_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX subscriber_profile_nickname_trgm_idx ON public.subscriber_profile USING gin (nickname public.gin_trgm_ops);


--
-- Name: subscriber_profile_username_trgm_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX subscriber_profile_username_trgm_idx ON public.subscriber_profile USING gin (username public.gin_trgm_ops);


--
-- Name: subscription_billing_plan_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX subscription_billing_plan_id_idx ON public.subscription USING btree (billing_plan_id);


--
-- Name: subscription_period_billing_plan_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX subscription_period_billing_plan_id_idx ON public.subscription_period USING btree (billing_plan_id);


--
-- Name: subscription_period_subscription_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX subscription_period_subscription_id_idx ON public.subscription_period USING btree (subscription_id);


--
-- Name: subscription_type_author_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX subscription_type_author_id_idx ON public.subscription_type USING btree (author_id);


--
-- Name: subscription_user_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX subscription_user_id_idx ON public.subscription USING btree (user_id);


--
-- Name: uk_billing_plan_active_terms; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX uk_billing_plan_active_terms ON public.billing_plan USING btree (subscription_type_id, interval_unit, interval_count) WHERE (retired_at IS NULL);


--
-- Name: uk_payment_order_provider_payment_id; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX uk_payment_order_provider_payment_id ON public.payment_order USING btree (provider, provider_payment_id) WHERE (provider_payment_id IS NOT NULL);


--
-- Name: uk_subscription_type_active_name; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX uk_subscription_type_active_name ON public.subscription_type USING btree (author_id, name) WHERE (retired_at IS NULL);


--
-- Name: user_nickname_order_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_nickname_order_idx ON public."user" USING btree (lower(nickname), id);


--
-- Name: user_nickname_trgm_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_nickname_trgm_idx ON public."user" USING gin (nickname public.gin_trgm_ops);


--
-- Name: user_username_trgm_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX user_username_trgm_idx ON public."user" USING gin (username public.gin_trgm_ops);


--
-- Name: author_balance_entry trg_author_balance_entry_no_delete; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_author_balance_entry_no_delete BEFORE DELETE ON public.author_balance_entry FOR EACH ROW EXECUTE FUNCTION public.reject_delete();


--
-- Name: author_balance_entry trg_author_balance_entry_no_update; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_author_balance_entry_no_update BEFORE UPDATE ON public.author_balance_entry FOR EACH ROW EXECUTE FUNCTION public.reject_update();


--
-- Name: author trg_author_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_author_set_updated_at BEFORE UPDATE ON public.author FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: billing_plan trg_billing_plan_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_billing_plan_immutable BEFORE UPDATE ON public.billing_plan FOR EACH ROW WHEN (((old.subscription_type_id IS DISTINCT FROM new.subscription_type_id) OR (old.interval_unit IS DISTINCT FROM new.interval_unit) OR (old.interval_count IS DISTINCT FROM new.interval_count) OR (old.currency IS DISTINCT FROM new.currency))) EXECUTE FUNCTION public.reject_update();


--
-- Name: billing_plan trg_billing_plan_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_billing_plan_set_updated_at BEFORE UPDATE ON public.billing_plan FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: comment_likes trg_comment_like_delete; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_comment_like_delete AFTER DELETE ON public.comment_likes FOR EACH ROW EXECUTE FUNCTION public.update_comment_likes_count();


--
-- Name: comment_likes trg_comment_like_insert; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_comment_like_insert AFTER INSERT ON public.comment_likes FOR EACH ROW EXECUTE FUNCTION public.update_comment_likes_count();


--
-- Name: comment_like trg_comment_like_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_comment_like_set_updated_at BEFORE UPDATE ON public.comment_like FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: comment trg_comment_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_comment_set_updated_at BEFORE UPDATE ON public.comment FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: comments trg_comments_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_comments_set_updated_at BEFORE UPDATE OF text, deleted_at ON public.comments FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: donation trg_donation_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_donation_immutable BEFORE UPDATE ON public.donation FOR EACH ROW WHEN (((old.payment_order_id IS DISTINCT FROM new.payment_order_id) OR (old.author_id IS DISTINCT FROM new.author_id) OR (old.message IS DISTINCT FROM new.message) OR (old.is_anonymous IS DISTINCT FROM new.is_anonymous))) EXECUTE FUNCTION public.reject_update();


--
-- Name: donation trg_donation_no_delete; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_donation_no_delete BEFORE DELETE ON public.donation FOR EACH ROW EXECUTE FUNCTION public.reject_delete();


--
-- Name: donation trg_donation_post_id_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_donation_post_id_immutable BEFORE UPDATE OF post_id ON public.donation FOR EACH ROW WHEN ((old.post_id IS DISTINCT FROM new.post_id)) EXECUTE FUNCTION public.reject_update();


--
-- Name: donation trg_donation_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_donation_set_updated_at BEFORE UPDATE ON public.donation FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: donation trg_donation_subject_check; Type: TRIGGER; Schema: public; Owner: -
--

CREATE CONSTRAINT TRIGGER trg_donation_subject_check AFTER INSERT OR UPDATE OF payment_order_id ON public.donation DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.check_payment_order_subject();


--
-- Name: media trg_media_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_media_set_updated_at BEFORE UPDATE ON public.media FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: payment_method trg_payment_method_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_payment_method_set_updated_at BEFORE UPDATE ON public.payment_method FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: payment_order trg_payment_order_commission_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_payment_order_commission_immutable BEFORE UPDATE ON public.payment_order FOR EACH ROW WHEN ((old.commission_bps IS DISTINCT FROM new.commission_bps)) EXECUTE FUNCTION public.reject_update();


--
-- Name: payment_order trg_payment_order_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_payment_order_immutable BEFORE UPDATE ON public.payment_order FOR EACH ROW WHEN (((old.payer_id IS DISTINCT FROM new.payer_id) OR (old.request_key IS DISTINCT FROM new.request_key) OR (old.purpose IS DISTINCT FROM new.purpose) OR (old.origin IS DISTINCT FROM new.origin) OR (old.expected_amount_minor IS DISTINCT FROM new.expected_amount_minor) OR (old.currency IS DISTINCT FROM new.currency) OR (old.expires_at IS DISTINCT FROM new.expires_at) OR (old.provider IS DISTINCT FROM new.provider) OR (old.save_payment_method IS DISTINCT FROM new.save_payment_method) OR ((old.paid_at IS NOT NULL) AND (old.paid_at IS DISTINCT FROM new.paid_at)) OR ((old.canceled_at IS NOT NULL) AND (old.canceled_at IS DISTINCT FROM new.canceled_at)) OR ((old.provider_status = 'succeeded'::text) AND ((old.provider_status IS DISTINCT FROM new.provider_status) OR (old.provider_payment_id IS DISTINCT FROM new.provider_payment_id) OR (old.charged_amount_minor IS DISTINCT FROM new.charged_amount_minor) OR (old.charged_currency IS DISTINCT FROM new.charged_currency) OR (old.completed_at IS DISTINCT FROM new.completed_at))))) EXECUTE FUNCTION public.reject_update();


--
-- Name: payment_order trg_payment_order_method_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_payment_order_method_immutable BEFORE UPDATE ON public.payment_order FOR EACH ROW WHEN (((old.payment_method_id IS DISTINCT FROM new.payment_method_id) OR ((old.saved_payment_method_id IS NOT NULL) AND (old.saved_payment_method_id IS DISTINCT FROM new.saved_payment_method_id)))) EXECUTE FUNCTION public.reject_update();


--
-- Name: payment_order trg_payment_order_no_delete; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_payment_order_no_delete BEFORE DELETE ON public.payment_order FOR EACH ROW EXECUTE FUNCTION public.reject_delete();


--
-- Name: payment_order trg_payment_order_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_payment_order_set_updated_at BEFORE UPDATE ON public.payment_order FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: payment_order trg_payment_order_subject_check; Type: TRIGGER; Schema: public; Owner: -
--

CREATE CONSTRAINT TRIGGER trg_payment_order_subject_check AFTER INSERT OR UPDATE OF purpose ON public.payment_order DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.check_payment_order_subject();


--
-- Name: payout_order trg_payout_order_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_payout_order_immutable BEFORE UPDATE ON public.payout_order FOR EACH ROW WHEN (((old.request_key IS DISTINCT FROM new.request_key) OR (old.author_id IS DISTINCT FROM new.author_id) OR (old.provider IS DISTINCT FROM new.provider) OR (old.gateway_id IS DISTINCT FROM new.gateway_id) OR (old.amount_minor IS DISTINCT FROM new.amount_minor) OR (old.currency IS DISTINCT FROM new.currency) OR ((old.payout_token IS NOT NULL) AND (old.payout_token IS DISTINCT FROM new.payout_token)) OR ((old.provider_payout_id IS NOT NULL) AND (old.provider_payout_id IS DISTINCT FROM new.provider_payout_id)) OR ((old.processing_started_at IS NOT NULL) AND (old.processing_started_at IS DISTINCT FROM new.processing_started_at)) OR ((old.status = ANY (ARRAY['succeeded'::text, 'canceled'::text])) AND ((old.status IS DISTINCT FROM new.status) OR (old.provider_status IS DISTINCT FROM new.provider_status) OR (old.completed_at IS DISTINCT FROM new.completed_at))))) EXECUTE FUNCTION public.reject_update();


--
-- Name: payout_order trg_payout_order_no_delete; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_payout_order_no_delete BEFORE DELETE ON public.payout_order FOR EACH ROW EXECUTE FUNCTION public.reject_delete();


--
-- Name: payout_order trg_payout_order_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_payout_order_updated_at BEFORE UPDATE ON public.payout_order FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: post trg_post_access_post_validate; Type: TRIGGER; Schema: public; Owner: -
--

CREATE CONSTRAINT TRIGGER trg_post_access_post_validate AFTER UPDATE OF publication_ends_at ON public.post DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.validate_post_access_stage_before_end();


--
-- Name: post_access trg_post_access_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_post_access_set_updated_at BEFORE UPDATE ON public.post_access FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: post_access_stage trg_post_access_stage_validate; Type: TRIGGER; Schema: public; Owner: -
--

CREATE CONSTRAINT TRIGGER trg_post_access_stage_validate AFTER INSERT OR DELETE OR UPDATE ON public.post_access_stage DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.validate_post_access_stage_before_end();


--
-- Name: post_block trg_post_block_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_post_block_set_updated_at BEFORE UPDATE ON public.post_block FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: post_like trg_post_like_delete; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_post_like_delete AFTER DELETE ON public.post_like FOR EACH ROW EXECUTE FUNCTION public.update_post_likes_count();


--
-- Name: post_like trg_post_like_insert; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_post_like_insert AFTER INSERT ON public.post_like FOR EACH ROW EXECUTE FUNCTION public.update_post_likes_count();


--
-- Name: post_like trg_post_like_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_post_like_set_updated_at BEFORE UPDATE ON public.post_like FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: post trg_post_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_post_set_updated_at BEFORE UPDATE ON public.post FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: provider_webhook_event trg_provider_webhook_event_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_provider_webhook_event_immutable BEFORE UPDATE ON public.provider_webhook_event FOR EACH ROW WHEN (((old.provider IS DISTINCT FROM new.provider) OR (old.external_event_id IS DISTINCT FROM new.external_event_id) OR (old.event_kind IS DISTINCT FROM new.event_kind) OR ((old.processed_at IS NOT NULL) AND (old.processed_at IS DISTINCT FROM new.processed_at)))) EXECUTE FUNCTION public.reject_update();


--
-- Name: provider_webhook_event trg_provider_webhook_event_no_delete; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_provider_webhook_event_no_delete BEFORE DELETE ON public.provider_webhook_event FOR EACH ROW EXECUTE FUNCTION public.reject_delete();


--
-- Name: provider_webhook_event trg_provider_webhook_event_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_provider_webhook_event_set_updated_at BEFORE UPDATE ON public.provider_webhook_event FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: refund trg_refund_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_refund_immutable BEFORE UPDATE ON public.refund FOR EACH ROW WHEN (((old.payment_order_id IS DISTINCT FROM new.payment_order_id) OR (old.amount_minor IS DISTINCT FROM new.amount_minor) OR (old.kind IS DISTINCT FROM new.kind) OR (old.reason IS DISTINCT FROM new.reason) OR ((old.status = 'succeeded'::text) AND ((new.status IS DISTINCT FROM old.status) OR (old.external_refund_id IS DISTINCT FROM new.external_refund_id) OR (old.completed_at IS DISTINCT FROM new.completed_at))))) EXECUTE FUNCTION public.reject_update();


--
-- Name: refund trg_refund_no_delete; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_refund_no_delete BEFORE DELETE ON public.refund FOR EACH ROW EXECUTE FUNCTION public.reject_delete();


--
-- Name: refund trg_refund_provider_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_refund_provider_immutable BEFORE UPDATE ON public.refund FOR EACH ROW WHEN ((((old.external_refund_id IS NOT NULL) AND (old.external_refund_id IS DISTINCT FROM new.external_refund_id)) OR ((old.processing_started_at IS NOT NULL) AND (old.processing_started_at IS DISTINCT FROM new.processing_started_at)) OR ((old.status = 'succeeded'::text) AND (old.provider_status IS DISTINCT FROM new.provider_status)))) EXECUTE FUNCTION public.reject_update();


--
-- Name: refund trg_refund_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_refund_set_updated_at BEFORE UPDATE ON public.refund FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: refund trg_refund_unique_external_id; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_refund_unique_external_id BEFORE INSERT OR UPDATE OF external_refund_id, payment_order_id ON public.refund FOR EACH ROW WHEN ((new.external_refund_id IS NOT NULL)) EXECUTE FUNCTION public.enforce_unique_external_refund_id();


--
-- Name: subscription trg_subscription_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_subscription_immutable BEFORE UPDATE ON public.subscription FOR EACH ROW WHEN (((old.user_id IS DISTINCT FROM new.user_id) OR (old.started_at IS DISTINCT FROM new.started_at))) EXECUTE FUNCTION public.reject_update();


--
-- Name: subscription trg_subscription_no_delete; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_subscription_no_delete BEFORE DELETE ON public.subscription FOR EACH ROW EXECUTE FUNCTION public.reject_delete();


--
-- Name: subscription trg_subscription_not_self; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_subscription_not_self BEFORE INSERT OR UPDATE OF billing_plan_id ON public.subscription FOR EACH ROW EXECUTE FUNCTION public.check_subscription_not_self();


--
-- Name: subscription_period trg_subscription_period_author_matches; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_subscription_period_author_matches BEFORE INSERT ON public.subscription_period FOR EACH ROW EXECUTE FUNCTION public.check_subscription_period_author_matches();


--
-- Name: subscription_period trg_subscription_period_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_subscription_period_immutable BEFORE UPDATE ON public.subscription_period FOR EACH ROW WHEN (((old.payment_order_id IS DISTINCT FROM new.payment_order_id) OR (old.subscription_id IS DISTINCT FROM new.subscription_id) OR (old.billing_plan_id IS DISTINCT FROM new.billing_plan_id) OR (old.request_action IS DISTINCT FROM new.request_action) OR (old.expected_current_tier_id IS DISTINCT FROM new.expected_current_tier_id) OR (old.post_id IS DISTINCT FROM new.post_id))) EXECUTE FUNCTION public.reject_update();


--
-- Name: subscription_period trg_subscription_period_no_delete; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_subscription_period_no_delete BEFORE DELETE ON public.subscription_period FOR EACH ROW EXECUTE FUNCTION public.reject_delete();


--
-- Name: subscription_period trg_subscription_period_protect_dates; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_subscription_period_protect_dates BEFORE UPDATE OF period_start ON public.subscription_period FOR EACH ROW EXECUTE FUNCTION public.check_subscription_period_dates_immutable();


--
-- Name: subscription_period trg_subscription_period_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_subscription_period_set_updated_at BEFORE UPDATE ON public.subscription_period FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: subscription_period trg_subscription_period_subject_check; Type: TRIGGER; Schema: public; Owner: -
--

CREATE CONSTRAINT TRIGGER trg_subscription_period_subject_check AFTER INSERT OR UPDATE OF payment_order_id ON public.subscription_period DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.check_payment_order_subject();


--
-- Name: subscription trg_subscription_plan_change_same_author; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_subscription_plan_change_same_author BEFORE UPDATE OF billing_plan_id ON public.subscription FOR EACH ROW EXECUTE FUNCTION public.check_subscription_plan_change_same_author();


--
-- Name: subscription trg_subscription_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_subscription_set_updated_at BEFORE UPDATE ON public.subscription FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: subscription_type trg_subscription_type_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_subscription_type_immutable BEFORE UPDATE ON public.subscription_type FOR EACH ROW WHEN ((old.author_id IS DISTINCT FROM new.author_id)) EXECUTE FUNCTION public.reject_update();


--
-- Name: subscription_type trg_subscription_type_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_subscription_type_set_updated_at BEFORE UPDATE ON public.subscription_type FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: subscription trg_subscription_unique_non_terminal; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_subscription_unique_non_terminal BEFORE INSERT OR UPDATE OF billing_plan_id, status ON public.subscription FOR EACH ROW EXECUTE FUNCTION public.enforce_unique_non_terminal_subscription();


--
-- Name: user trg_user_set_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trg_user_set_updated_at BEFORE UPDATE ON public."user" FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: author_balance_entry author_balance_entry_author_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.author_balance_entry
    ADD CONSTRAINT author_balance_entry_author_id_fkey FOREIGN KEY (author_id) REFERENCES public.author(id) ON DELETE RESTRICT;


--
-- Name: author_balance_entry author_balance_entry_payment_order_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.author_balance_entry
    ADD CONSTRAINT author_balance_entry_payment_order_id_fkey FOREIGN KEY (payment_order_id) REFERENCES public.payment_order(id) ON DELETE RESTRICT;


--
-- Name: author_balance_entry author_balance_entry_refund_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.author_balance_entry
    ADD CONSTRAINT author_balance_entry_refund_id_fkey FOREIGN KEY (refund_id) REFERENCES public.refund(id) ON DELETE RESTRICT;


--
-- Name: comment_like_notification_fact comment_like_notification_fact_comment_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comment_like_notification_fact
    ADD CONSTRAINT comment_like_notification_fact_comment_id_fkey FOREIGN KEY (comment_id) REFERENCES public.comments(id) ON DELETE CASCADE;


--
-- Name: comment_likes comment_likes_comment_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comment_likes
    ADD CONSTRAINT comment_likes_comment_id_fkey FOREIGN KEY (comment_id) REFERENCES public.comments(id) ON DELETE CASCADE;


--
-- Name: comment_likes comment_likes_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comment_likes
    ADD CONSTRAINT comment_likes_user_id_fkey FOREIGN KEY (user_id) REFERENCES public."user"(id) ON DELETE CASCADE;


--
-- Name: comments comments_parent_same_post_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comments
    ADD CONSTRAINT comments_parent_same_post_fk FOREIGN KEY (parent_id, post_id) REFERENCES public.comments(id, post_id);


--
-- Name: comments comments_post_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comments
    ADD CONSTRAINT comments_post_id_fkey FOREIGN KEY (post_id) REFERENCES public.post(id) ON DELETE CASCADE;


--
-- Name: comments comments_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comments
    ADD CONSTRAINT comments_user_id_fkey FOREIGN KEY (user_id) REFERENCES public."user"(id) ON DELETE RESTRICT;


--
-- Name: author fk_author_user; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.author
    ADD CONSTRAINT fk_author_user FOREIGN KEY (id) REFERENCES public."user"(id) ON DELETE RESTRICT;


--
-- Name: billing_plan fk_billing_plan_type; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.billing_plan
    ADD CONSTRAINT fk_billing_plan_type FOREIGN KEY (subscription_type_id) REFERENCES public.subscription_type(id) ON DELETE RESTRICT;


--
-- Name: comment_like fk_comment_like_comment; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comment_like
    ADD CONSTRAINT fk_comment_like_comment FOREIGN KEY (comment_id) REFERENCES public.comment(id) ON DELETE CASCADE;


--
-- Name: comment_like fk_comment_like_user; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comment_like
    ADD CONSTRAINT fk_comment_like_user FOREIGN KEY (user_id) REFERENCES public."user"(id) ON DELETE CASCADE;


--
-- Name: comment fk_comment_post; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comment
    ADD CONSTRAINT fk_comment_post FOREIGN KEY (post_id) REFERENCES public.post(id) ON DELETE CASCADE;


--
-- Name: comment fk_comment_user; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.comment
    ADD CONSTRAINT fk_comment_user FOREIGN KEY (user_id) REFERENCES public."user"(id) ON DELETE RESTRICT;


--
-- Name: donation fk_donation_author; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.donation
    ADD CONSTRAINT fk_donation_author FOREIGN KEY (author_id) REFERENCES public.author(id) ON DELETE RESTRICT;


--
-- Name: donation fk_donation_order; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.donation
    ADD CONSTRAINT fk_donation_order FOREIGN KEY (payment_order_id) REFERENCES public.payment_order(id) ON DELETE RESTRICT;


--
-- Name: media fk_media_author; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.media
    ADD CONSTRAINT fk_media_author FOREIGN KEY (author_id) REFERENCES public.author(id) ON DELETE RESTRICT;


--
-- Name: payment_method fk_payment_method_user; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payment_method
    ADD CONSTRAINT fk_payment_method_user FOREIGN KEY (user_id) REFERENCES public."user"(id) ON DELETE RESTRICT;


--
-- Name: payment_order fk_payment_order_payer; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payment_order
    ADD CONSTRAINT fk_payment_order_payer FOREIGN KEY (payer_id) REFERENCES public."user"(id) ON DELETE RESTRICT;


--
-- Name: payment_order fk_payment_order_payment_method; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payment_order
    ADD CONSTRAINT fk_payment_order_payment_method FOREIGN KEY (payment_method_id) REFERENCES public.payment_method(id) ON DELETE RESTRICT;


--
-- Name: payment_order fk_payment_order_saved_payment_method; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payment_order
    ADD CONSTRAINT fk_payment_order_saved_payment_method FOREIGN KEY (saved_payment_method_id) REFERENCES public.payment_method(id) ON DELETE RESTRICT;


--
-- Name: post_access fk_post_access_post; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_access
    ADD CONSTRAINT fk_post_access_post FOREIGN KEY (post_id) REFERENCES public.post(id) ON DELETE CASCADE;


--
-- Name: post_access_stage fk_post_access_stage_post; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_access_stage
    ADD CONSTRAINT fk_post_access_stage_post FOREIGN KEY (post_id) REFERENCES public.post(id) ON DELETE CASCADE;


--
-- Name: post_access_stage fk_post_access_stage_type; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_access_stage
    ADD CONSTRAINT fk_post_access_stage_type FOREIGN KEY (subscription_type_id) REFERENCES public.subscription_type(id) ON DELETE RESTRICT;


--
-- Name: post_access fk_post_access_type; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_access
    ADD CONSTRAINT fk_post_access_type FOREIGN KEY (subscription_type_id) REFERENCES public.subscription_type(id) ON DELETE RESTRICT;


--
-- Name: post fk_post_author; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post
    ADD CONSTRAINT fk_post_author FOREIGN KEY (author_id) REFERENCES public.author(id) ON DELETE RESTRICT;


--
-- Name: post_block fk_post_block_media; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_block
    ADD CONSTRAINT fk_post_block_media FOREIGN KEY (media_id) REFERENCES public.media(id) ON DELETE CASCADE;


--
-- Name: post_block fk_post_block_post; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_block
    ADD CONSTRAINT fk_post_block_post FOREIGN KEY (post_id) REFERENCES public.post(id) ON DELETE CASCADE;


--
-- Name: post fk_post_cover_media; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post
    ADD CONSTRAINT fk_post_cover_media FOREIGN KEY (cover_media_id) REFERENCES public.media(id) ON DELETE SET NULL;


--
-- Name: post_like fk_post_like_post; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_like
    ADD CONSTRAINT fk_post_like_post FOREIGN KEY (post_id) REFERENCES public.post(id) ON DELETE CASCADE;


--
-- Name: post_like fk_post_like_user; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_like
    ADD CONSTRAINT fk_post_like_user FOREIGN KEY (user_id) REFERENCES public."user"(id) ON DELETE CASCADE;


--
-- Name: refund fk_refund_payment_order_amount; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.refund
    ADD CONSTRAINT fk_refund_payment_order_amount FOREIGN KEY (payment_order_id, amount_minor) REFERENCES public.payment_order(id, charged_amount_minor) ON DELETE RESTRICT;


--
-- Name: subscription fk_subscription_payment_method; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.subscription
    ADD CONSTRAINT fk_subscription_payment_method FOREIGN KEY (payment_method_id) REFERENCES public.payment_method(id) ON DELETE RESTRICT;


--
-- Name: subscription_period fk_subscription_period_expected_current_tier; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.subscription_period
    ADD CONSTRAINT fk_subscription_period_expected_current_tier FOREIGN KEY (expected_current_tier_id) REFERENCES public.subscription_type(id) ON DELETE RESTRICT;


--
-- Name: subscription_period fk_subscription_period_order; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.subscription_period
    ADD CONSTRAINT fk_subscription_period_order FOREIGN KEY (payment_order_id) REFERENCES public.payment_order(id) ON DELETE RESTRICT;


--
-- Name: subscription_period fk_subscription_period_plan; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.subscription_period
    ADD CONSTRAINT fk_subscription_period_plan FOREIGN KEY (billing_plan_id) REFERENCES public.billing_plan(id) ON DELETE RESTRICT;


--
-- Name: subscription_period fk_subscription_period_sub; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.subscription_period
    ADD CONSTRAINT fk_subscription_period_sub FOREIGN KEY (subscription_id) REFERENCES public.subscription(id) ON DELETE RESTRICT;


--
-- Name: subscription fk_subscription_plan; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.subscription
    ADD CONSTRAINT fk_subscription_plan FOREIGN KEY (billing_plan_id) REFERENCES public.billing_plan(id) ON DELETE RESTRICT;


--
-- Name: subscription_type fk_subscription_type_author; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.subscription_type
    ADD CONSTRAINT fk_subscription_type_author FOREIGN KEY (author_id) REFERENCES public.author(id) ON DELETE RESTRICT;


--
-- Name: subscription fk_subscription_user; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.subscription
    ADD CONSTRAINT fk_subscription_user FOREIGN KEY (user_id) REFERENCES public."user"(id) ON DELETE RESTRICT;


--
-- Name: notification notification_event_id_type_created_at_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notification
    ADD CONSTRAINT notification_event_id_type_created_at_fkey FOREIGN KEY (event_id, type, created_at) REFERENCES public.notification_event(event_id, type, occurred_at);


--
-- Name: notification_like_contribution notification_like_contribution_notification_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notification_like_contribution
    ADD CONSTRAINT notification_like_contribution_notification_id_fkey FOREIGN KEY (notification_id) REFERENCES public.notification(id);


--
-- Name: payout_order payout_order_author_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payout_order
    ADD CONSTRAINT payout_order_author_id_fkey FOREIGN KEY (author_id) REFERENCES public.author(id) ON DELETE RESTRICT;


--
-- Name: post_like_notification_fact post_like_notification_fact_post_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_like_notification_fact
    ADD CONSTRAINT post_like_notification_fact_post_id_fkey FOREIGN KEY (post_id) REFERENCES public.post(id) ON DELETE CASCADE;


--
-- Name: post_publication_audience post_publication_audience_event_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_publication_audience
    ADD CONSTRAINT post_publication_audience_event_id_fkey FOREIGN KEY (event_id) REFERENCES public.content_event_outbox(event_id);


--
-- Name: post_view post_view_post_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_view
    ADD CONSTRAINT post_view_post_id_fkey FOREIGN KEY (post_id) REFERENCES public.post(id) ON DELETE CASCADE;


--
-- Name: post_view post_view_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.post_view
    ADD CONSTRAINT post_view_user_id_fkey FOREIGN KEY (user_id) REFERENCES public."user"(id) ON DELETE RESTRICT;


--
-- PostgreSQL database dump complete
--

\unrestrict emy0IMlHTPeaaHS8oO5zbnfUG8MdtOkuN0kK5VEZdDZ0wgY5qfz40pkQnbkmkeW

