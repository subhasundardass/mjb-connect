package config

import (
	"errors"
	"os"

	"github.com/joho/godotenv"
)

type Config struct {
	AppEnv              string
	Port                string
	LogLevel            string
	DatabaseURL         string
	RedisURL            string
	OpenWABaseURL       string
	OpenWAAPIKey        string
	OpenWAWebhookURL    string
	OpenWAWebhookSecret string
}

func Load() (Config, error) {
	_ = godotenv.Load()

	cfg := Config{
		AppEnv:              getEnv("APP_ENV", "development"),
		Port:                getEnv("API_PORT", "8080"),
		LogLevel:            getEnv("LOG_LEVEL", "info"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		RedisURL:            os.Getenv("REDIS_URL"),
		OpenWABaseURL:       os.Getenv("OPENWA_BASE_URL"),
		OpenWAAPIKey:        os.Getenv("OPENWA_API_KEY"),
		OpenWAWebhookURL:    os.Getenv("OPENWA_WEBHOOK_URL"),
		OpenWAWebhookSecret: os.Getenv("OPENWA_WEBHOOK_SECRET"),
	}

	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	if cfg.RedisURL == "" {
		return Config{}, errors.New("REDIS_URL is required")
	}

	// The webhook secret is also used by the local inbound-message simulator,
	// so it may be configured without enabling the real OpenWA client.
	openWAConnectionValues := []string{
		cfg.OpenWABaseURL,
		cfg.OpenWAAPIKey,
		cfg.OpenWAWebhookURL,
	}
	configured := 0
	for _, value := range openWAConnectionValues {
		if value != "" {
			configured++
		}
	}
	if configured != 0 && configured != len(openWAConnectionValues) {
		return Config{}, errors.New("OPENWA_BASE_URL, OPENWA_API_KEY and OPENWA_WEBHOOK_URL must be configured together")
	}
	if cfg.OpenWAWebhookSecret != "" && len(cfg.OpenWAWebhookSecret) < 16 {
		return Config{}, errors.New("OPENWA_WEBHOOK_SECRET must contain at least 16 characters")
	}
	if configured == len(openWAConnectionValues) && cfg.OpenWAWebhookSecret == "" {
		return Config{}, errors.New("OPENWA_WEBHOOK_SECRET is required when the OpenWA integration is enabled")
	}

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
