-- +goose Up

-- 1. Расширяем канонический каталог метаданными, нужными для контентного
-- подбора и exploration (жанры, популярность, год релиза).
ALTER TABLE tracks
    ADD COLUMN IF NOT EXISTS artist_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS genres JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS release_year INT,
    ADD COLUMN IF NOT EXISTS popularity REAL NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now();

UPDATE tracks
SET artist_id = lower(btrim(artist))
WHERE artist_id = '';

CREATE INDEX IF NOT EXISTS idx_tracks_artist_id ON tracks(artist_id);
CREATE INDEX IF NOT EXISTS idx_tracks_genres_gin ON tracks USING GIN(genres);
CREATE INDEX IF NOT EXISTS idx_tracks_popularity ON tracks(popularity DESC);
CREATE INDEX IF NOT EXISTS idx_tracks_release_year ON tracks(release_year DESC) WHERE release_year IS NOT NULL;

-- 2. listening_events остаётся единым журналом user_events: добавляем
-- длительности, session_id и событие add_to_playlist. Значение complete
-- нормализуется API в play_complete для обратной совместимости.
ALTER TABLE listening_events
    ADD COLUMN IF NOT EXISTS listened_ms INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS duration_ms INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS session_id UUID;

ALTER TABLE listening_events
    DROP CONSTRAINT IF EXISTS listening_events_event_type_check;
ALTER TABLE listening_events
    ADD CONSTRAINT listening_events_event_type_check
    CHECK (event_type IN ('play_complete', 'skip', 'repeat', 'like', 'dislike', 'add_to_playlist'));

CREATE INDEX IF NOT EXISTS idx_listening_events_user_type_time
    ON listening_events(user_id, event_type, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_listening_events_session
    ON listening_events(session_id, created_at DESC) WHERE session_id IS NOT NULL;

-- 3. Жёсткий чёрный список треков и артистов.
CREATE TABLE IF NOT EXISTS user_dislikes (
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    track_id   UUID REFERENCES tracks(id) ON DELETE CASCADE,
    artist_id  TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        track_id IS NOT NULL
        OR (artist_id IS NOT NULL AND btrim(artist_id) <> '')
    )
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_user_dislikes_user_track
    ON user_dislikes(user_id, track_id) WHERE track_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_user_dislikes_user_artist
    ON user_dislikes(user_id, artist_id) WHERE artist_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_user_dislikes_user_time
    ON user_dislikes(user_id, created_at DESC);

-- 4. Агрегированный профиль вкуса пользователя.
CREATE TABLE IF NOT EXISTS user_profiles (
    user_id      UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    top_genres   JSONB NOT NULL DEFAULT '{}'::jsonb,
    top_artists  JSONB NOT NULL DEFAULT '{}'::jsonb,
    recent_seeds JSONB NOT NULL DEFAULT '[]'::jsonb,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_user_profiles_updated_at ON user_profiles(updated_at DESC);

-- 5. Индекс для выборки свежего графа похожести.
CREATE INDEX IF NOT EXISTS idx_similar_tracks_source_fetched
    ON similar_tracks_cache(source_track_id, fetched_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_similar_tracks_source_fetched;
DROP TABLE IF EXISTS user_profiles;
DROP TABLE IF EXISTS user_dislikes;

DROP INDEX IF EXISTS idx_listening_events_session;
DROP INDEX IF EXISTS idx_listening_events_user_type_time;
ALTER TABLE listening_events
    DROP CONSTRAINT IF EXISTS listening_events_event_type_check;
DELETE FROM listening_events WHERE event_type = 'add_to_playlist';
ALTER TABLE listening_events
    ADD CONSTRAINT listening_events_event_type_check
    CHECK (event_type IN ('play_complete', 'skip', 'repeat', 'like', 'dislike'));
ALTER TABLE listening_events
    DROP COLUMN IF EXISTS session_id,
    DROP COLUMN IF EXISTS duration_ms,
    DROP COLUMN IF EXISTS listened_ms;

DROP INDEX IF EXISTS idx_tracks_release_year;
DROP INDEX IF EXISTS idx_tracks_popularity;
DROP INDEX IF EXISTS idx_tracks_genres_gin;
DROP INDEX IF EXISTS idx_tracks_artist_id;
ALTER TABLE tracks
    DROP COLUMN IF EXISTS updated_at,
    DROP COLUMN IF EXISTS popularity,
    DROP COLUMN IF EXISTS release_year,
    DROP COLUMN IF EXISTS genres,
    DROP COLUMN IF EXISTS artist_id;
