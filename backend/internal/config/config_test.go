package config

import (
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func lookup(env map[string]string) func(string) string {
	return func(key string) string {
		return env[key]
	}
}

func validEnv() map[string]string {
	return map[string]string{
		"DATABASE_URL": "postgres://music:music@localhost:5432/music?sslmode=disable",
		"JWT_SECRET":   strings.Repeat("s", MinJWTSecretLength),
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := load(lookup(validEnv()))
	if err != nil {
		t.Fatalf("load() returned unexpected error: %v", err)
	}

	if cfg.HTTPAddr != DefaultHTTPAddr {
		t.Errorf("HTTPAddr = %q, want %q", cfg.HTTPAddr, DefaultHTTPAddr)
	}
	if cfg.MetricsAddr != DefaultMetricsAddr {
		t.Errorf("MetricsAddr = %q, want %q", cfg.MetricsAddr, DefaultMetricsAddr)
	}
	if cfg.JWTAccessTTL != DefaultJWTAccessTTL {
		t.Errorf("JWTAccessTTL = %s, want %s", cfg.JWTAccessTTL, DefaultJWTAccessTTL)
	}
	if cfg.JWTRefreshTTL != DefaultJWTRefreshTTL {
		t.Errorf("JWTRefreshTTL = %s, want %s", cfg.JWTRefreshTTL, DefaultJWTRefreshTTL)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %s, want info", cfg.LogLevel)
	}
	if cfg.ExternalAPIProxy != "" {
		t.Errorf("ExternalAPIProxy = %q, want empty", cfg.ExternalAPIProxy)
	}
	if cfg.YouTubeProxyURL != "" {
		t.Errorf("YouTubeProxyURL = %q, want empty", cfg.YouTubeProxyURL)
	}
	if !cfg.RecoDeezerEnabled {
		t.Error("RecoDeezerEnabled = false, want true")
	}
	if cfg.RecoCacheTTLDays != DefaultRecoCacheTTLDays {
		t.Errorf("RecoCacheTTLDays = %d, want %d", cfg.RecoCacheTTLDays, DefaultRecoCacheTTLDays)
	}
}

func TestLoadCustomValues(t *testing.T) {
	env := validEnv()
	env["HTTP_ADDR"] = ":18080"
	env["METRICS_ADDR"] = ":19090"
	env["JWT_ACCESS_TTL"] = "5m"
	env["JWT_REFRESH_TTL"] = "24h"
	env["LOG_LEVEL"] = "DEBUG"
	env["BOOTSTRAP_ADMIN_INVITE"] = "INV-123"
	env["EXTERNAL_API_PROXY"] = "http://musicuser:secret@127.0.0.1:8888"
	env["YOUTUBE_PROXY_URL"] = "http://127.0.0.1:10809"
	env["RECO_DEEZER_ENABLED"] = "false"
	env["RECO_CACHE_TTL_DAYS"] = "30"

	cfg, err := load(lookup(env))
	if err != nil {
		t.Fatalf("load() returned unexpected error: %v", err)
	}

	if cfg.HTTPAddr != ":18080" {
		t.Errorf("HTTPAddr = %q, want :18080", cfg.HTTPAddr)
	}
	if cfg.MetricsAddr != ":19090" {
		t.Errorf("MetricsAddr = %q, want :19090", cfg.MetricsAddr)
	}
	if cfg.JWTAccessTTL != 5*time.Minute {
		t.Errorf("JWTAccessTTL = %s, want 5m", cfg.JWTAccessTTL)
	}
	if cfg.JWTRefreshTTL != 24*time.Hour {
		t.Errorf("JWTRefreshTTL = %s, want 24h", cfg.JWTRefreshTTL)
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Errorf("LogLevel = %s, want debug", cfg.LogLevel)
	}
	if cfg.BootstrapAdminInvite != "INV-123" {
		t.Errorf("BootstrapAdminInvite = %q, want INV-123", cfg.BootstrapAdminInvite)
	}
	if cfg.ExternalAPIProxy != "http://musicuser:secret@127.0.0.1:8888" {
		t.Errorf("ExternalAPIProxy = %q", cfg.ExternalAPIProxy)
	}
	if cfg.YouTubeProxyURL != "http://127.0.0.1:10809" {
		t.Errorf("YouTubeProxyURL = %q", cfg.YouTubeProxyURL)
	}
	if cfg.RecoDeezerEnabled {
		t.Error("RecoDeezerEnabled = true, want false")
	}
	if cfg.RecoCacheTTLDays != 30 {
		t.Errorf("RecoCacheTTLDays = %d, want 30", cfg.RecoCacheTTLDays)
	}
}

func TestLoadRequiresDatabaseURLAndJWTSecret(t *testing.T) {
	_, err := load(lookup(map[string]string{}))
	if err == nil {
		t.Fatal("load() returned nil error")
	}
	for _, want := range []error{ErrDatabaseURLRequired, ErrJWTSecretRequired} {
		if !errors.Is(err, want) {
			t.Errorf("error %q does not wrap %q", err, want)
		}
	}
}

func TestLoadRejectsShortJWTSecret(t *testing.T) {
	env := validEnv()
	env["JWT_SECRET"] = "too-short"

	_, err := load(lookup(env))
	if !errors.Is(err, ErrJWTSecretTooShort) {
		t.Fatalf("load() error = %v, want ErrJWTSecretTooShort", err)
	}
}

func TestLoadRejectsInvalidDurationsAndLogLevel(t *testing.T) {
	env := validEnv()
	env["JWT_ACCESS_TTL"] = "0s"
	env["JWT_REFRESH_TTL"] = "later"
	env["LOG_LEVEL"] = "trace"

	_, err := load(lookup(env))
	if err == nil {
		t.Fatal("load() returned nil error")
	}
	if !errors.Is(err, ErrInvalidLogLevel) {
		t.Errorf("error %q does not wrap ErrInvalidLogLevel", err)
	}
	for _, want := range []string{"JWT_ACCESS_TTL", "JWT_REFRESH_TTL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestLoadRejectsInvalidStage3Settings(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		value   string
		wantErr error
	}{
		{
			name:    "proxy wrong scheme",
			key:     "EXTERNAL_API_PROXY",
			value:   "socks5://127.0.0.1:1080",
			wantErr: ErrInvalidExternalAPIProxy,
		},
		{
			name:    "proxy without host",
			key:     "EXTERNAL_API_PROXY",
			value:   "http://",
			wantErr: ErrInvalidExternalAPIProxy,
		},
		{
			name:    "proxy malformed",
			key:     "EXTERNAL_API_PROXY",
			value:   "http://[::1",
			wantErr: ErrInvalidExternalAPIProxy,
		},
		{
			name:    "youtube proxy wrong scheme",
			key:     "YOUTUBE_PROXY_URL",
			value:   "socks5://127.0.0.1:1080",
			wantErr: ErrInvalidYouTubeProxyURL,
		},
		{
			name:    "youtube proxy malformed",
			key:     "YOUTUBE_PROXY_URL",
			value:   "http://[::1",
			wantErr: ErrInvalidYouTubeProxyURL,
		},
		{
			name:    "deezer flag invalid",
			key:     "RECO_DEEZER_ENABLED",
			value:   "sometimes",
			wantErr: ErrInvalidRecoDeezerEnabled,
		},
		{
			name:    "cache ttl zero",
			key:     "RECO_CACHE_TTL_DAYS",
			value:   "0",
			wantErr: ErrInvalidRecoCacheTTLDays,
		},
		{
			name:    "cache ttl negative",
			key:     "RECO_CACHE_TTL_DAYS",
			value:   "-3",
			wantErr: ErrInvalidRecoCacheTTLDays,
		},
		{
			name:    "cache ttl non numeric",
			key:     "RECO_CACHE_TTL_DAYS",
			value:   "two weeks",
			wantErr: ErrInvalidRecoCacheTTLDays,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := validEnv()
			env[tc.key] = tc.value
			_, err := load(lookup(env))
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("load() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestLoadAllowsEmptyProxyAndStandardBooleanSpellings(t *testing.T) {
	env := validEnv()
	env["EXTERNAL_API_PROXY"] = "   "
	env["YOUTUBE_PROXY_URL"] = "   "
	env["RECO_DEEZER_ENABLED"] = "TRUE"
	env["RECO_CACHE_TTL_DAYS"] = "1"

	cfg, err := load(lookup(env))
	if err != nil {
		t.Fatalf("load() error = %v", err)
	}
	if cfg.ExternalAPIProxy != "" {
		t.Errorf("ExternalAPIProxy = %q, want empty", cfg.ExternalAPIProxy)
	}
	if cfg.YouTubeProxyURL != "" {
		t.Errorf("YouTubeProxyURL = %q, want empty", cfg.YouTubeProxyURL)
	}
	if !cfg.RecoDeezerEnabled {
		t.Error("RecoDeezerEnabled = false, want true")
	}
	if cfg.RecoCacheTTLDays != 1 {
		t.Errorf("RecoCacheTTLDays = %d, want 1", cfg.RecoCacheTTLDays)
	}
}
