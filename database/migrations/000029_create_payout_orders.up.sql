CREATE TABLE payout_order (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    request_key UUID NOT NULL,
    search_cursor JSONB,
    author_id UUID NOT NULL REFERENCES author(id) ON DELETE RESTRICT,
    provider TEXT NOT NULL DEFAULT 'yookassa',
    gateway_id TEXT NOT NULL,
    payout_token TEXT NOT NULL,
    card_last4 TEXT,
    card_type TEXT,
    amount_minor BIGINT NOT NULL CHECK (amount_minor BETWEEN 500 AND 50000000),
    currency TEXT NOT NULL DEFAULT 'RUB' CHECK (currency = 'RUB'),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processing', 'succeeded', 'canceled')),
    provider_status TEXT NOT NULL DEFAULT 'created',
    provider_payout_id TEXT,
    processing_started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    failure_reason TEXT,
    reconcile_after TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (author_id, request_key),
    UNIQUE (provider, gateway_id, provider_payout_id),
    CHECK ((status = 'succeeded') = (completed_at IS NOT NULL)),
    CHECK (status <> 'succeeded' OR provider_payout_id IS NOT NULL),
    CHECK (status NOT IN ('processing', 'succeeded') OR (payout_token IS NOT NULL AND processing_started_at IS NOT NULL))
);

CREATE INDEX payout_order_reconcile_idx ON payout_order(gateway_id, reconcile_after, id)
    WHERE status IN ('pending', 'processing');
CREATE INDEX payout_order_author_idx ON payout_order(author_id, created_at DESC, id DESC);

CREATE TRIGGER trg_payout_order_immutable
    BEFORE UPDATE ON payout_order FOR EACH ROW
    WHEN (
        OLD.request_key IS DISTINCT FROM NEW.request_key
        OR OLD.author_id IS DISTINCT FROM NEW.author_id
        OR OLD.provider IS DISTINCT FROM NEW.provider
        OR OLD.gateway_id IS DISTINCT FROM NEW.gateway_id
        OR OLD.amount_minor IS DISTINCT FROM NEW.amount_minor
        OR OLD.currency IS DISTINCT FROM NEW.currency
        OR (OLD.payout_token IS NOT NULL AND OLD.payout_token IS DISTINCT FROM NEW.payout_token)
        OR (OLD.provider_payout_id IS NOT NULL AND OLD.provider_payout_id IS DISTINCT FROM NEW.provider_payout_id)
        OR (OLD.processing_started_at IS NOT NULL AND OLD.processing_started_at IS DISTINCT FROM NEW.processing_started_at)
        OR (OLD.status IN ('succeeded', 'canceled') AND (
            OLD.status IS DISTINCT FROM NEW.status
            OR OLD.provider_status IS DISTINCT FROM NEW.provider_status
            OR OLD.completed_at IS DISTINCT FROM NEW.completed_at
        ))
    ) EXECUTE FUNCTION reject_update();
CREATE TRIGGER trg_payout_order_updated_at BEFORE UPDATE ON payout_order FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_payout_order_no_delete BEFORE DELETE ON payout_order FOR EACH ROW EXECUTE FUNCTION reject_delete();

CREATE TABLE author_balance_entry (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id UUID NOT NULL REFERENCES author(id) ON DELETE RESTRICT,
    payment_order_id UUID NOT NULL REFERENCES payment_order(id) ON DELETE RESTRICT,
    refund_id UUID REFERENCES refund(id) ON DELETE RESTRICT,
    kind TEXT NOT NULL CHECK (kind IN ('income', 'refund', 'refund_reversal')),
    amount_minor BIGINT NOT NULL,
    platform_covered_minor BIGINT NOT NULL DEFAULT 0 CHECK (platform_covered_minor >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (payment_order_id, kind),
    CHECK ((kind = 'income' AND refund_id IS NULL AND amount_minor >= 0 AND platform_covered_minor = 0)
        OR (kind = 'refund' AND refund_id IS NOT NULL AND amount_minor <= 0)
        OR (kind = 'refund_reversal' AND refund_id IS NOT NULL AND amount_minor >= 0 AND platform_covered_minor = 0))
);
CREATE INDEX author_balance_entry_author_idx ON author_balance_entry(author_id);
CREATE TRIGGER trg_author_balance_entry_no_update BEFORE UPDATE ON author_balance_entry FOR EACH ROW EXECUTE FUNCTION reject_update();
CREATE TRIGGER trg_author_balance_entry_no_delete BEFORE DELETE ON author_balance_entry FOR EACH ROW EXECUTE FUNCTION reject_delete();

ALTER TABLE payment_order ADD COLUMN search_cursor JSONB;
ALTER TABLE refund ADD COLUMN search_cursor JSONB;
