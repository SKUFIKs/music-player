package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"music-player-backend/internal/admin"
	"music-player-backend/internal/auth"
	"music-player-backend/internal/config"
	"music-player-backend/internal/lyrics"
	"music-player-backend/internal/recommendation"
	"music-player-backend/internal/storage/postgres"
	"music-player-backend/internal/telemetry"
	httpapi "music-player-backend/internal/transport/http"
	"music-player-backend/internal/youtube"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}))
	slog.SetDefault(logger)

	if err := postgres.RunMigrations(ctx, cfg.DatabaseURL); err != nil {
		return fmt.Errorf("run database migrations: %w", err)
	}

	pool, err := postgres.OpenPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	defer pool.Close()

	if err := postgres.BootstrapAdminInvite(ctx, pool, cfg.BootstrapAdminInvite, time.Now().UTC()); err != nil {
		return fmt.Errorf("bootstrap admin invite: %w", err)
	}

	store := postgres.New(pool)
	store.SetImpressionCooldown(time.Duration(cfg.RecoImpressionCooldownHours) * time.Hour)
	authService, err := auth.NewService(store, cfg.JWTSecret, cfg.JWTAccessTTL, cfg.JWTRefreshTTL)
	if err != nil {
		return fmt.Errorf("initialize auth service: %w", err)
	}

	adminService, err := admin.NewService(store)
	if err != nil {
		return fmt.Errorf("initialize admin service: %w", err)
	}

	metrics := telemetry.New(pool)

	recoService, err := recommendation.NewService(store, recommendation.ServiceConfig{
		Metrics:          metrics,
		Logger:           logger,
		CacheTTL:         time.Duration(cfg.RecoCacheTTLDays) * 24 * time.Hour,
		DeezerEnabled:    cfg.RecoDeezerEnabled,
		ExternalAPIProxy: cfg.ExternalAPIProxy,
		Stage4: recommendation.Stage4Config{
			ProfileConfig: recommendation.Stage4ProfileConfig{
				DecayLambda: cfg.RecoDecayLambda,
			},
			PoolSize:         cfg.RecoWavePoolSize,
			GraphTTL:         7 * 24 * time.Hour,
			GenreWeight:      cfg.RecoGenreWeight,
			ArtistWeight:     cfg.RecoArtistWeight,
			SimilarityWeight: cfg.RecoSimilarityWeight,
			JitterFraction:   cfg.RecoJitterFraction,
			SessionTTL:       cfg.RecoSessionTTL,
		},
	})
	if err != nil {
		return fmt.Errorf("initialize recommendation service: %w", err)
	}
	go recoService.RunProfileWorker(ctx, cfg.RecoProfileRefreshInterval)

	lrclibClient, err := lyrics.NewClient(lyrics.ClientOptions{
		BaseURL:  lyrics.DefaultBaseURL,
		ProxyURL: cfg.ExternalAPIProxy,
		Metrics:  metrics,
	})
	if err != nil {
		return fmt.Errorf("initialize LRCLIB client: %w", err)
	}
	lyricsService, err := lyrics.NewService(store, lrclibClient, metrics)
	if err != nil {
		return fmt.Errorf("initialize lyrics service: %w", err)
	}

	youtubeClient, err := youtube.NewClient(youtube.Config{
		ProxyURL: cfg.YouTubeProxyURL,
		Metrics:  metrics,
		Logger:   logger,
	})
	if err != nil {
		return fmt.Errorf("initialize YouTube client: %w", err)
	}

	apiHandler := httpapi.NewRouter(httpapi.Dependencies{
		Logger:          logger,
		Metrics:         metrics,
		Auth:            authService,
		Tokens:          authService,
		Store:           store,
		DB:              pool,
		Recommendations: recoService,
		Playlists:       store,
		Lyrics:          lyricsService,
		Admin:           adminService,
		YouTube:         youtubeClient,
	})

	metricsMux := http.NewServeMux()
	metricsMux.Handle("GET /metrics", metrics.Handler())

	apiServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           apiHandler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	metricsServer := &http.Server{
		Addr:              cfg.MetricsAddr,
		Handler:           metricsMux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}

	return serveServers(ctx, logger,
		serverSpec{name: "api", server: apiServer},
		serverSpec{name: "metrics", server: metricsServer},
	)
}
