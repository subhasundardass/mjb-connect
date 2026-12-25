package config

import (
	"testing"
)

func setBaseEnvironment(t *testing.T) {
	t.Helper()
	keys := []string{
		"DATABASE_URL",
		"REDIS_URL",
		"OPENWA_BASE_URL",
		"OPENWA_API_KEY",
		"OPENWA_WEBHOOK_URL",
		"OPENWA_WEBHOOK_SECRET",
	}
	for _, key := range keys {
		t.Setenv(key, "")
	}
	t.Setenv("DATABASE_URL", "postgres://localhost/test")
	t.Setenv("REDIS_URL", "redis://localhost:6379/0")
}

func TestLoadAllowsWebhookSecretWithoutOpenWAConnection(t *testing.T) {
	setBaseEnvironment(t)
	t.Setenv("OPENWA_WEBHOOK_SECRET", "dev-simulator-secret-2026")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() returned unexpected error: %v", err)
	}
	if cfg.OpenWAWebhookSecret != "dev-simulator-secret-2026" {
		t.Fatalf("unexpected webhook secret: %q", cfg.OpenWAWebhookSecret)
	}
}

func TestLoadAllowsNoOpenWAConfiguration(t *testing.T) {
	setBaseEnvironment(t)

	if _, err := Load(); err != nil {
		t.Fatalf("Load() returned unexpected error: %v", err)
	}
}

func TestLoadRequiresCompleteOpenWAConnectionConfiguration(t *testing.T) {
	setBaseEnvironment(t)
	t.Setenv("OPENWA_BASE_URL", "http://localhost:3001")
	t.Setenv("OPENWA_WEBHOOK_SECRET", "dev-simulator-secret-2026")

	if _, err := Load(); err == nil {
		t.Fatal("Load() expected an error for partial OpenWA connection configuration")
	}
}

func TestLoadRequiresWebhookSecretWhenOpenWAIsEnabled(t *testing.T) {
	setBaseEnvironment(t)
	t.Setenv("OPENWA_BASE_URL", "http://localhost:3001")
	t.Setenv("OPENWA_API_KEY", "test-api-key")
	t.Setenv("OPENWA_WEBHOOK_URL", "https://example.test/webhooks/openwa")

	if _, err := Load(); err == nil {
		t.Fatal("Load() expected an error when the enabled OpenWA integration has no webhook secret")
	}
}

func TestLoadRejectsShortWebhookSecret(t *testing.T) {
	setBaseEnvironment(t)
	t.Setenv("OPENWA_WEBHOOK_SECRET", "too-short")

	if _, err := Load(); err == nil {
		t.Fatal("Load() expected an error for a short webhook secret")
	}
}
