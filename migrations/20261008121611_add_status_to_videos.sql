-- +goose Up
ALTER TABLE videos ADD COLUMN status TEXT NOT NULL DEFAULT 'ready';

-- +goose Down
ALTER TABLE videos DROP COLUMN status;
