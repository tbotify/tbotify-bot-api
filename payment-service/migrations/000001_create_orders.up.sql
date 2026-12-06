CREATE TABLE orders (
    id              BIGSERIAL PRIMARY KEY,
    merchant_id     BIGINT      NOT NULL,
    telegram_id     BIGINT      NOT NULL,
    item_id         TEXT        NOT NULL,
    item_title      TEXT        NOT NULL,
    amount_minor    BIGINT      NOT NULL CHECK (amount_minor > 0),
    currency        TEXT        NOT NULL DEFAULT 'RUB',
    attributes      JSONB       NOT NULL DEFAULT '[]'::jsonb,
    status          TEXT        NOT NULL DEFAULT 'PENDING'
                    CHECK (status IN ('PENDING','PAID','CANCELLED','EXPIRED')),
    provider        TEXT        NOT NULL,
    idempotency_key TEXT        NOT NULL,
    expires_at      TIMESTAMPTZ NOT NULL,
    paid_at         TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (merchant_id, telegram_id, idempotency_key)
);
CREATE INDEX orders_user_idx    ON orders (telegram_id, created_at DESC);
CREATE INDEX orders_expiry_idx  ON orders (expires_at) WHERE status = 'PENDING';

CREATE TABLE outbox (
    id           BIGSERIAL PRIMARY KEY,
    topic        TEXT        NOT NULL,
    key          TEXT        NOT NULL,
    payload      JSONB       NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at TIMESTAMPTZ
);