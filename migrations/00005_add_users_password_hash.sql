-- +goose Up
-- Fails if users already exist, because they would have no password.
ALTER TABLE users ADD COLUMN password_hash TEXT NOT NULL CHECK (password_hash <> '');

-- +goose Down
ALTER TABLE users DROP COLUMN password_hash;
