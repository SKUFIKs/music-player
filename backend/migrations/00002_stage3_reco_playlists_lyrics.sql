-- +goose Up

-- 1. Расширение графа похожести треков (поддержка yt_related, deezer, cooccurrence и готовых videoId)
ALTER TABLE similar_tracks_cache
    ADD COLUMN IF NOT EXISTS target_external_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS target_duration_sec INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS target_cover_url TEXT NOT NULL DEFAULT '';

-- 2. Кэш похожих артистов (Deezer Public API, TTL 30 дней)
CREATE TABLE artist_relations_cache (
    source_artist_norm TEXT NOT NULL,
    target_artist      TEXT NOT NULL,
    target_artist_norm TEXT NOT NULL,
    deezer_artist_id   BIGINT NOT NULL DEFAULT 0,
    match_score        REAL NOT NULL DEFAULT 0.5,
    fetched_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (source_artist_norm, target_artist_norm)
);
CREATE INDEX idx_artist_relations_fetched ON artist_relations_cache(fetched_at);

-- 3. Показы рекомендаций (Impressions) для атрибуции и аналитики качества
CREATE TABLE recommendation_impressions (
    id              UUID PRIMARY KEY, -- UUIDv7
    batch_id        UUID NOT NULL,    -- UUIDv7 одной выдачи волны
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    track_id        UUID REFERENCES tracks(id) ON DELETE SET NULL,
    artist          TEXT NOT NULL,
    title           TEXT NOT NULL,
    source_bucket   TEXT NOT NULL CHECK (source_bucket IN ('graph_discovery', 'familiar', 'social', 'exploration', 'cold_start')),
    graph_provider  TEXT NOT NULL CHECK (graph_provider IN ('yt_related', 'deezer', 'cooccurrence', 'social', 'chart', 'none')),
    rank_position   SMALLINT NOT NULL,
    predicted_score REAL NOT NULL DEFAULT 0,
    shown_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_reco_impressions_user_time ON recommendation_impressions(user_id, shown_at DESC);
CREATE INDEX idx_reco_impressions_bucket_time ON recommendation_impressions(source_bucket, graph_provider, shown_at DESC);

-- 4. Привязка событий прослушивания к конкретному показу рекомендации
ALTER TABLE listening_events
    ADD COLUMN IF NOT EXISTS recommendation_id UUID REFERENCES recommendation_impressions(id) ON DELETE SET NULL;
CREATE INDEX idx_listening_events_reco_id ON listening_events(recommendation_id) WHERE recommendation_id IS NOT NULL;

-- 5. Кэш синхронизированных текстов песен (LRCLIB)
CREATE TABLE track_lyrics (
    track_id      UUID PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE,
    synced_lyrics TEXT NOT NULL DEFAULT '',
    plain_lyrics  TEXT NOT NULL DEFAULT '',
    instrumental  BOOLEAN NOT NULL DEFAULT false,
    provider      TEXT NOT NULL DEFAULT 'lrclib',
    fetched_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS track_lyrics;
DROP INDEX IF EXISTS idx_listening_events_reco_id;
ALTER TABLE listening_events DROP COLUMN IF EXISTS recommendation_id;
DROP TABLE IF EXISTS recommendation_impressions;
DROP TABLE IF EXISTS artist_relations_cache;
ALTER TABLE similar_tracks_cache
    DROP COLUMN IF EXISTS target_cover_url,
    DROP COLUMN IF EXISTS target_duration_sec,
    DROP COLUMN IF EXISTS target_external_id;
