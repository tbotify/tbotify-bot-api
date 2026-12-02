CREATE TABLE merchants (
    id         BIGSERIAL PRIMARY KEY,
    alias      VARCHAR(128) NOT NULL UNIQUE,
    config     JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ  NOT NULL DEFAULT now()
);