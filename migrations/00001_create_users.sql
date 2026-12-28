-- +goose Up
CREATE TABLE users (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    email      TEXT        NOT NULL CHECK (email <> ''),
    full_name  TEXT        NOT NULL CHECK (full_name <> ''),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Unique regardless of case, and used to look users up by email.
CREATE UNIQUE INDEX users_email_unique ON users (lower(email));

-- +goose Down
DROP TABLE users;
