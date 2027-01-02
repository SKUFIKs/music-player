-- +goose Up
CREATE TABLE IF NOT EXISTS recommendation_settings (
    id                      SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    graph_discovery_weight  INT NOT NULL DEFAULT 4 CHECK (graph_discovery_weight BETWEEN 0 AND 100),
    familiar_weight         INT NOT NULL DEFAULT 3 CHECK (familiar_weight BETWEEN 0 AND 100),
    social_weight           INT NOT NULL DEFAULT 2 CHECK (social_weight BETWEEN 0 AND 100),
    exploration_weight      INT NOT NULL DEFAULT 1 CHECK (exploration_weight BETWEEN 0 AND 100),
    decay_lambda            DOUBLE PRECISION NOT NULL DEFAULT 0.03 CHECK (decay_lambda >= 0 AND decay_lambda <= 1),
    profile_horizon_days    INT NOT NULL DEFAULT 90 CHECK (profile_horizon_days BETWEEN 1 AND 365),
    recent_played_hours     INT NOT NULL DEFAULT 48 CHECK (recent_played_hours BETWEEN 1 AND 720),
    familiar_unplayed_hours INT NOT NULL DEFAULT 168 CHECK (familiar_unplayed_hours BETWEEN 1 AND 2160),
    skip_window_minutes     INT NOT NULL DEFAULT 15 CHECK (skip_window_minutes BETWEEN 1 AND 1440),
    skip_penalty_multiplier DOUBLE PRECISION NOT NULL DEFAULT 0.2 CHECK (skip_penalty_multiplier >= 0 AND skip_penalty_multiplier <= 1),
    cold_start_min_positive INT NOT NULL DEFAULT 3 CHECK (cold_start_min_positive BETWEEN 0 AND 100),
    anti_clump_window       INT NOT NULL DEFAULT 4 CHECK (anti_clump_window BETWEEN 0 AND 20),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by              UUID REFERENCES users(id) ON DELETE SET NULL,
    CHECK (
        graph_discovery_weight + familiar_weight + social_weight + exploration_weight > 0
    )
);

INSERT INTO recommendation_settings (id)
VALUES (1)
ON CONFLICT (id) DO NOTHING;

CREATE INDEX IF NOT EXISTS idx_reco_impressions_shown_at
    ON recommendation_impressions(shown_at DESC);
CREATE INDEX IF NOT EXISTS idx_listening_events_type_created
    ON listening_events(event_type, created_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_listening_events_type_created;
DROP INDEX IF EXISTS idx_reco_impressions_shown_at;
DROP TABLE IF EXISTS recommendation_settings;
