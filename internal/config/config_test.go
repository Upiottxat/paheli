package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingFileUsesDefaults(t *testing.T) {
	t.Setenv("LLM_BASE_URL", "")
	t.Setenv("LLM_API_KEY", "")
	t.Setenv("LLM_MODEL", "")
	t.Setenv("LLM_TIMEOUT_SEC", "")
	t.Setenv("LLM_MAX_RETRIES", "")
	t.Setenv("NEWS_TZ", "")

	cfg, err := Load(filepath.Join(t.TempDir(), "does-not-exist.env"))
	if err != nil {
		t.Fatalf("Load returned unexpected error: %v", err)
	}
	if cfg.TimeoutSec != 90 || cfg.MaxRetries != 3 || cfg.NewsTZ != "Asia/Kolkata" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadEmptyPathUsesEnvOnly(t *testing.T) {
	t.Setenv("LLM_BASE_URL", "https://example.com/v1/")
	t.Setenv("LLM_API_KEY", "secret")
	t.Setenv("LLM_MODEL", "model-a")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.LLMBaseURL != "https://example.com/v1" {
		t.Fatalf("expected trimmed trailing slash, got %q", cfg.LLMBaseURL)
	}
	if cfg.CreatorModel != "model-a" || cfg.ReflectorModel != "model-a" || cfg.PlayerModel != "model-a" {
		t.Fatalf("expected role models to fall back to LLM_MODEL, got %+v", cfg)
	}
}

func TestLoadDotEnvParsingAndPrecedence(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	content := `
# comment line
LLM_BASE_URL="https://from-file.example/v1/"
export LLM_API_KEY='file-key'
LLM_MODEL=base-model
LLM_CREATOR_MODEL=creator-model
LLM_TIMEOUT_SEC=45
LLM_MAX_RETRIES=5
NEWS_TZ=UTC
GUARDIAN_API_KEY=g-key
`
	if err := os.WriteFile(envFile, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	// OS env must override file value.
	t.Setenv("LLM_API_KEY", "os-key")

	cfg, err := Load(envFile)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.LLMBaseURL != "https://from-file.example/v1" {
		t.Fatalf("bad base URL: %q", cfg.LLMBaseURL)
	}
	if cfg.LLMAPIKey != "os-key" {
		t.Fatalf("expected OS env override, got %q", cfg.LLMAPIKey)
	}
	if cfg.CreatorModel != "creator-model" || cfg.ReflectorModel != "base-model" || cfg.PlayerModel != "base-model" {
		t.Fatalf("unexpected model resolution: %+v", cfg)
	}
	if cfg.TimeoutSec != 45 || cfg.MaxRetries != 5 || cfg.NewsTZ != "UTC" || cfg.GuardianAPIKey != "g-key" {
		t.Fatalf("unexpected parsed fields: %+v", cfg)
	}
}

func TestLoadInvalidFileAndNumbers(t *testing.T) {
	dir := t.TempDir()

	badLine := filepath.Join(dir, "bad.env")
	if err := os.WriteFile(badLine, []byte("NO_EQUALS_SIGN\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(badLine); err == nil {
		t.Fatal("expected error for invalid env line")
	}

	badTimeout := filepath.Join(dir, "timeout.env")
	if err := os.WriteFile(badTimeout, []byte("LLM_TIMEOUT_SEC=abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(badTimeout); err == nil {
		t.Fatal("expected error for non-integer LLM_TIMEOUT_SEC")
	}

	badRetries := filepath.Join(dir, "retries.env")
	if err := os.WriteFile(badRetries, []byte("LLM_MAX_RETRIES=-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(badRetries); err == nil {
		t.Fatal("expected error for negative LLM_MAX_RETRIES")
	}
}

func TestValidateLLM(t *testing.T) {
	valid := Config{
		LLMBaseURL: "https://api.example.com/v1",
		LLMAPIKey:  "k",
		LLMModel:   "m",
	}
	if err := valid.ValidateLLM(); err != nil {
		t.Fatalf("expected valid config, got %v", err)
	}

	cases := []struct {
		name string
		cfg  Config
	}{
		{"missing base url", Config{LLMAPIKey: "k", LLMModel: "m"}},
		{"missing api key", Config{LLMBaseURL: "https://x", LLMModel: "m"}},
		{"missing model", Config{LLMBaseURL: "https://x", LLMAPIKey: "k"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.cfg.ValidateLLM(); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}
