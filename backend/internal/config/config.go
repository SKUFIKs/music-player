// Package config loads and validates application configuration from the
// environment.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultHTTPAddr         = ":8080"
	DefaultMetricsAddr      = ":9090"
	DefaultJWTAccessTTL     = 15 * time.Minute
	DefaultJWTRefreshTTL    = 30 * 24 * time.Hour
	MinJWTSecretLength      = 32
	DefaultRecoCacheTTLDays = 14
)

var (
	ErrDatabaseURLRequired      = errors.New("DATABASE_URL is required")
	ErrJWTSecretRequired        = errors.New("JWT_SECRET is required")
	ErrJWTSecretTooShort        = errors.New("JWT_SECRET must be at least 32 characters")
	ErrInvalidLogLevel          = errors.New("LOG_LEVEL must be one of: debug, info, warn, error")
	ErrInvalidExternalAPIProxy  = errors.New("EXTERNAL_API_PROXY must be a valid http or https URL")
	ErrInvalidYouTubeProxyURL   = errors.New("YOUTUBE_PROXY_URL must be a valid http or https URL")
	ErrInvalidRecoDeezerEnabled = errors.New("RECO_DEEZER_ENABLED must be a valid boolean")
	ErrInvalidRecoCacheTTLDays  = errors.New("RECO_CACHE_TTL_DAYS must be a positive integer")
)

// Config contains the validated runtime configuration.
type Config struct {
	HTTPAddr             string
	MetricsAddr          string
	DatabaseURL          string
	JWTSecret            string
	JWTAccessTTL         time.Duration
	JWTRefreshTTL        time.Duration
	LogLevel             slog.Level
	BootstrapAdminInvite string
	ExternalAPIProxy     string
	YouTubeProxyURL      string
	RecoDeezerEnabled    bool
	RecoCacheTTLDays     int
}

// Load reads configuration from process environment variables.
func Load() (Config, error) {
	return load(os.Getenv)
}

func load(getenv func(string) string) (Config, error) {
	cfg := Config{
		HTTPAddr:             valueOrDefault(getenv, "HTTP_ADDR", DefaultHTTPAddr),
		MetricsAddr:          valueOrDefault(getenv, "METRICS_ADDR", DefaultMetricsAddr),
		DatabaseURL:          strings.TrimSpace(getenv("DATABASE_URL")),
		JWTSecret:            strings.TrimSpace(getenv("JWT_SECRET")),
		BootstrapAdminInvite: strings.TrimSpace(getenv("BOOTSTRAP_ADMIN_INVITE")),
		ExternalAPIProxy:     strings.TrimSpace(getenv("EXTERNAL_API_PROXY")),
		YouTubeProxyURL:      strings.TrimSpace(getenv("YOUTUBE_PROXY_URL")),
	}

	var errs []error

	if cfg.DatabaseURL == "" {
		errs = append(errs, ErrDatabaseURLRequired)
	}
	switch {
	case cfg.JWTSecret == "":
		errs = append(errs, ErrJWTSecretRequired)
	case len(cfg.JWTSecret) < MinJWTSecretLength:
		errs = append(errs, ErrJWTSecretTooShort)
	}

	accessTTL, err := durationOrDefault(getenv, "JWT_ACCESS_TTL", DefaultJWTAccessTTL)
	if err != nil {
		errs = append(errs, err)
	} else {
		cfg.JWTAccessTTL = accessTTL
	}

	refreshTTL, err := durationOrDefault(getenv, "JWT_REFRESH_TTL", DefaultJWTRefreshTTL)
	if err != nil {
		errs = append(errs, err)
	} else {
		cfg.JWTRefreshTTL = refreshTTL
	}

	level, err := parseLogLevel(valueOrDefault(getenv, "LOG_LEVEL", "info"))
	if err != nil {
		errs = append(errs, err)
	} else {
		cfg.LogLevel = level
	}

	if len(errs) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %w", errors.Join(errs...))
	}

	if cfg.ExternalAPIProxy != "" && !validHTTPProxyURL(cfg.ExternalAPIProxy) {
		errs = append(errs, ErrInvalidExternalAPIProxy)
	}
	if cfg.YouTubeProxyURL != "" && !validHTTPProxyURL(cfg.YouTubeProxyURL) {
		errs = append(errs, ErrInvalidYouTubeProxyURL)
	}

	deezerEnabled, err := boolOrDefault(getenv, "RECO_DEEZER_ENABLED", true)
	if err != nil {
		errs = append(errs, fmt.Errorf("%w: RECO_DEEZER_ENABLED", ErrInvalidRecoDeezerEnabled))
	} else {
		cfg.RecoDeezerEnabled = deezerEnabled
	}

	cacheTTLDays, err := positiveIntOrDefault(getenv, "RECO_CACHE_TTL_DAYS", DefaultRecoCacheTTLDays)
	if err != nil {
		errs = append(errs, fmt.Errorf("%w: RECO_CACHE_TTL_DAYS", ErrInvalidRecoCacheTTLDays))
	} else {
		cfg.RecoCacheTTLDays = cacheTTLDays
	}

	if len(errs) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %w", errors.Join(errs...))
	}
	return cfg, nil
}

func valueOrDefault(getenv func(string) string, key, fallback string) string {
	if value := strings.TrimSpace(getenv(key)); value != "" {
		return value
	}
	return fallback
}

func durationOrDefault(getenv func(string) string, key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return fallback, nil
	}

	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", key)
	}
	return value, nil
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(raw) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, ErrInvalidLogLevel
	}
}

func validHTTPProxyURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(parsed.Scheme)
	return (scheme == "http" || scheme == "https") && parsed.Host != "" && parsed.Hostname() != ""
}

func boolOrDefault(getenv func(string) string, key string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return fallback, nil
	}
	return strconv.ParseBool(raw)
}

func positiveIntOrDefault(getenv func(string) string, key string, fallback int) (int, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return 0, errors.New("value must be a positive integer")
	}
	return value, nil
}
