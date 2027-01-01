-- +goose Up
CREATE INDEX IF NOT EXISTS idx_listening_events_created_at ON listening_events(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_invite_codes_created_at ON invite_codes(created_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_invite_codes_created_at;
DROP INDEX IF EXISTS idx_listening_events_created_at;
