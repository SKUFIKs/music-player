-- +goose Up

-- 1. Расширяем жёсткий чёрный список: дизлайк можно хранить не только по
-- внутреннему UUID трека/артисту, но и по нормализованному song_key и
-- внешнему provider id.
ALTER TABLE user_dislikes
    ADD COLUMN IF NOT EXISTS song_key TEXT,
    ADD COLUMN IF NOT EXISTS external_id TEXT;

ALTER TABLE user_dislikes
    DROP CONSTRAINT IF EXISTS user_dislikes_check;
ALTER TABLE user_dislikes
    ADD CONSTRAINT user_dislikes_check
    CHECK (
        track_id IS NOT NULL
        OR (artist_id IS NOT NULL AND btrim(artist_id) <> '')
        OR (song_key IS NOT NULL AND btrim(song_key) <> '')
        OR (external_id IS NOT NULL AND btrim(external_id) <> '')
    );

CREATE UNIQUE INDEX IF NOT EXISTS idx_user_dislikes_user_song_key
    ON user_dislikes(user_id, song_key) WHERE song_key IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_user_dislikes_user_external_id
    ON user_dislikes(user_id, external_id) WHERE external_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_user_dislikes_song_key
    ON user_dislikes(song_key);
CREATE INDEX IF NOT EXISTS idx_user_dislikes_external_id
    ON user_dislikes(external_id);

-- 2. live-сессия принимает мягкие скипы как отдельный тип события.
ALTER TABLE listening_events
    DROP CONSTRAINT IF EXISTS listening_events_event_type_check;
ALTER TABLE listening_events
    ADD CONSTRAINT listening_events_event_type_check
    CHECK (event_type IN (
        'play_complete', 'skip', 'soft_skip', 'repeat',
        'like', 'dislike', 'add_to_playlist'
    ));

-- +goose Down
DROP INDEX IF EXISTS idx_user_dislikes_external_id;
DROP INDEX IF EXISTS idx_user_dislikes_song_key;
DROP INDEX IF EXISTS idx_user_dislikes_user_external_id;
DROP INDEX IF EXISTS idx_user_dislikes_user_song_key;

DELETE FROM user_dislikes
WHERE track_id IS NULL
  AND (artist_id IS NULL OR btrim(artist_id) = '');

ALTER TABLE user_dislikes
    DROP CONSTRAINT IF EXISTS user_dislikes_check;
ALTER TABLE user_dislikes
    ADD CONSTRAINT user_dislikes_check
    CHECK (
        track_id IS NOT NULL
        OR (artist_id IS NOT NULL AND btrim(artist_id) <> '')
    );
ALTER TABLE user_dislikes
    DROP COLUMN IF EXISTS external_id,
    DROP COLUMN IF EXISTS song_key;

ALTER TABLE listening_events
    DROP CONSTRAINT IF EXISTS listening_events_event_type_check;
DELETE FROM listening_events WHERE event_type = 'soft_skip';
ALTER TABLE listening_events
    ADD CONSTRAINT listening_events_event_type_check
    CHECK (event_type IN (
        'play_complete', 'skip', 'repeat', 'like', 'dislike', 'add_to_playlist'
    ));
