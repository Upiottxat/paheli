package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const (
	defaultTimeoutSec = 90
	defaultMaxRetries = 3
	defaultNewsTZ     = "Asia/Kolkata"
)

// Config holds runtime configuration loaded from a .env file and OS environment.
// OS environment variables always take precedence over values in the .env file.
type Config struct {
	LLMBaseURL     string
	LLMAPIKey      string
	LLMModel       string
	CreatorModel   string
	ReflectorModel string
	PlayerModel    string
	TimeoutSec     int
	MaxRetries     int
	NewsTZ         string
	GuardianAPIKey string
}

// Load reads optional key=value pairs from envPath (missing file is ignored),
// then builds a Config giving OS environment variables priority.
func Load(envPath string) (Config, error) {
	fileVals, err := parseDotEnv(envPath)
	if err != nil {
		return Config{}, err
	}

	get := func(key string) string {
		if v, ok := os.LookupEnv(key); ok {
			return strings.TrimSpace(v)
		}
		return strings.TrimSpace(fileVals[key])
	}

	timeoutSec, err := parseIntOrDefault(get("LLM_TIMEOUT_SEC"), defaultTimeoutSec, "LLM_TIMEOUT_SEC")
	if err != nil {
		return Config{}, err
	}
	maxRetries, err := parseIntOrDefault(get("LLM_MAX_RETRIES"), defaultMaxRetries, "LLM_MAX_RETRIES")
	if err != nil {
		return Config{}, err
	}

	baseModel := get("LLM_MODEL")
	cfg := Config{
		LLMBaseURL:     strings.TrimRight(get("LLM_BASE_URL"), "/"),
		LLMAPIKey:      get("LLM_API_KEY"),
		LLMModel:       baseModel,
		CreatorModel:   firstNonEmpty(get("LLM_CREATOR_MODEL"), baseModel),
		ReflectorModel: firstNonEmpty(get("LLM_REFLECTOR_MODEL"), baseModel),
		PlayerModel:    firstNonEmpty(get("LLM_PLAYER_MODEL"), baseModel),
		TimeoutSec:     timeoutSec,
		MaxRetries:     maxRetries,
		NewsTZ:         firstNonEmpty(get("NEWS_TZ"), defaultNewsTZ),
		GuardianAPIKey: get("GUARDIAN_API_KEY"),
	}
	return cfg, nil
}

// ValidateLLM ensures the required OpenAI-compatible LLM credentials are present.
func (c Config) ValidateLLM() error {
	if c.LLMBaseURL == "" {
		return errors.New("LLM_BASE_URL is required")
	}
	if c.LLMAPIKey == "" {
		return errors.New("LLM_API_KEY is required")
	}
	if c.LLMModel == "" && (c.CreatorModel == "" || c.ReflectorModel == "" || c.PlayerModel == "") {
		return errors.New("LLM_MODEL (or all role-specific model vars) is required")
	}
	return nil
}

func parseDotEnv(path string) (map[string]string, error) {
	vals := map[string]string{}
	if path == "" {
		return vals, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return vals, nil
		}
		return nil, fmt.Errorf("open env file %q: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			return nil, fmt.Errorf("%s:%d: invalid env line", path, lineNo)
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		vals[key] = val
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read env file %q: %w", path, err)
	}
	return vals, nil
}

func parseIntOrDefault(raw string, def int, name string) (int, error) {
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer, got %q", name, raw)
	}
	return n, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
