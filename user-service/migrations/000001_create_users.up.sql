CREATE TABLE users (
    id          BIGSERIAL PRIMARY KEY,
    role        TEXT        NOT NULL DEFAULT 'ROLE_USER'
                CHECK (role IN ('ROLE_USER','ROLE_MANAGER','ROLE_ADMIN')),
    telegram_id BIGINT      NOT NULL UNIQUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);