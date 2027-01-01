-- +goose Up

-- 1. Пользователи и закрытая регистрация по инвайтам
CREATE TABLE users (
    id            UUID PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('admin', 'user')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE invite_codes (
    code       TEXT PRIMARY KEY,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    used_by    UUID REFERENCES users(id) ON DELETE SET NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE refresh_tokens (
    id          UUID PRIMARY KEY,
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash  TEXT NOT NULL UNIQUE,
    device_name TEXT NOT NULL DEFAULT 'unknown',
    expires_at  TIMESTAMPTZ NOT NULL,
    revoked_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_refresh_tokens_user_id ON refresh_tokens(user_id);

-- 2. Канонический каталог треков и краудсорсинг источников
CREATE TABLE tracks (
    id           UUID PRIMARY KEY,
    artist       TEXT NOT NULL,
    title        TEXT NOT NULL,
    album        TEXT NOT NULL DEFAULT '',
    duration_sec INT NOT NULL CHECK (duration_sec > 0),
    cover_url    TEXT NOT NULL DEFAULT '',
    tags         JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_tracks_artist_title ON tracks (lower(artist), lower(title));
CREATE INDEX idx_tracks_tags_gin ON tracks USING GIN (tags);

CREATE TABLE track_sources (
    id                   UUID PRIMARY KEY,
    track_id             UUID NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    provider             TEXT NOT NULL CHECK (provider IN ('yt_music', 'soundcloud')),
    external_id          TEXT NOT NULL,
    is_verified          BOOLEAN NOT NULL DEFAULT false,
    broken_reports_count INT NOT NULL DEFAULT 0,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (provider, external_id)
);
CREATE INDEX idx_track_sources_track_id ON track_sources(track_id);

-- 3. Плейлисты (личные и совместные)
CREATE TABLE playlists (
    id               UUID PRIMARY KEY,
    owner_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title            TEXT NOT NULL,
    is_collaborative BOOLEAN NOT NULL DEFAULT false,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE playlist_tracks (
    playlist_id UUID NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
    track_id    UUID NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    added_by    UUID REFERENCES users(id) ON DELETE SET NULL,
    position    INT NOT NULL,
    added_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (playlist_id, track_id)
);

-- 4. Реакции (лайк/дизлайк) и лог событий для рекомендаций
CREATE TABLE user_track_reactions (
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    track_id   UUID NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    reaction   SMALLINT NOT NULL CHECK (reaction IN (-1, 1)),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, track_id)
);

CREATE TABLE listening_events (
    id             BIGSERIAL PRIMARY KEY,
    user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    track_id       UUID NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    event_type     TEXT NOT NULL CHECK (event_type IN ('play_complete', 'skip', 'repeat', 'like', 'dislike')),
    listen_percent SMALLINT NOT NULL DEFAULT 0 CHECK (listen_percent BETWEEN 0 AND 100),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_listening_events_user_time ON listening_events(user_id, created_at DESC);
CREATE INDEX idx_listening_events_track_time ON listening_events(track_id, created_at DESC);

-- 5. Кэш графа похожести (Last.fm / внешний API)
CREATE TABLE similar_tracks_cache (
    source_track_id UUID NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    target_artist   TEXT NOT NULL,
    target_title    TEXT NOT NULL,
    match_score     REAL NOT NULL,
    provider        TEXT NOT NULL DEFAULT 'lastfm',
    fetched_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (source_track_id, target_artist, target_title, provider)
);

-- +goose Down
DROP TABLE IF EXISTS similar_tracks_cache;
DROP TABLE IF EXISTS listening_events;
DROP TABLE IF EXISTS user_track_reactions;
DROP TABLE IF EXISTS playlist_tracks;
DROP TABLE IF EXISTS playlists;
DROP TABLE IF EXISTS track_sources;
DROP TABLE IF EXISTS tracks;
DROP TABLE IF EXISTS refresh_tokens;
DROP TABLE IF EXISTS invite_codes;
DROP TABLE IF EXISTS users;
