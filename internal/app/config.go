package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type Config struct {
	Telegram           bool
	TelegramToken      string
	MaxConcurrentTurns int
	UserQueueSize      int
	UserID             uuid.UUID
	DatabaseURL        string
	APIKey             string
	Model              string
	RequestTimeout     time.Duration
	MaxRetries         int
	MaxOutputTokens    int
	MaxToolCalls       int
	MaxModelRounds     int
}

func LoadConfig(getenv func(string) string) (Config, error) {
	config := Config{
		TelegramToken:      strings.TrimSpace(getenv("TELEGRAM_BOT_TOKEN")),
		MaxConcurrentTurns: 4,
		UserQueueSize:      16,
		DatabaseURL:        strings.TrimSpace(getenv("DATABASE_URL")),
		APIKey:             strings.TrimSpace(getenv("OPENAI_API_KEY")),
		Model:              strings.TrimSpace(getenv("OPENAI_MODEL")),
		RequestTimeout:     30 * time.Second,
		MaxRetries:         0,
		MaxOutputTokens:    4096,
		MaxToolCalls:       6,
		MaxModelRounds:     8,
	}

	for _, setting := range []struct {
		name  string
		value *int
	}{
		{"OPENAI_MAX_RETRIES", &config.MaxRetries},
		{"APARTBOT_MAX_CONCURRENT_TURNS", &config.MaxConcurrentTurns},
		{"APARTBOT_USER_QUEUE_SIZE", &config.UserQueueSize},
		{"OPENAI_MAX_OUTPUT_TOKENS", &config.MaxOutputTokens},
		{"APARTBOT_MAX_TOOL_CALLS", &config.MaxToolCalls},
		{"APARTBOT_MAX_MODEL_ROUNDS", &config.MaxModelRounds},
	} {
		if raw := strings.TrimSpace(getenv(setting.name)); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil {
				return Config{}, fmt.Errorf("%s must be an integer", setting.name)
			}

			*setting.value = value
		}
	}

	if raw := strings.TrimSpace(getenv("OPENAI_REQUEST_TIMEOUT")); raw != "" {
		value, err := time.ParseDuration(raw)
		if err != nil {
			return Config{}, fmt.Errorf("OPENAI_REQUEST_TIMEOUT must be a duration, for example 30s")
		}

		config.RequestTimeout = value
	}

	if err := config.validate(); err != nil {
		return Config{}, err
	}

	return config, nil
}

func LoadTelegramConfig(getenv func(string) string) (Config, error) {
	config, err := LoadConfig(getenv)
	if err != nil {
		return Config{}, err
	}

	config.Telegram = true
	if err := config.validate(); err != nil {
		return Config{}, err
	}

	return config, nil
}

func (c Config) validate() error {
	if c.Telegram {
		if c.UserID != uuid.Nil {
			return fmt.Errorf("--user-id is only supported in console mode")
		}
		if strings.TrimSpace(c.TelegramToken) == "" {
			return fmt.Errorf("set TELEGRAM_BOT_TOKEN before starting the bot")
		}
		if c.MaxConcurrentTurns < 1 || c.UserQueueSize < 1 {
			return fmt.Errorf("APARTBOT_MAX_CONCURRENT_TURNS and APARTBOT_USER_QUEUE_SIZE must be positive")
		}
	}

	if c.UserID != uuid.Nil {
		if err := (domain.User{ID: c.UserID}).Validate(); err != nil {
			return fmt.Errorf("invalid user ID: %w", err)
		}
	}

	if strings.TrimSpace(c.APIKey) == "" {
		return fmt.Errorf("set OPENAI_API_KEY before starting Apartbot")
	}

	if strings.TrimSpace(c.Model) == "" {
		return fmt.Errorf("set OPENAI_MODEL before starting Apartbot")
	}

	if strings.TrimSpace(c.DatabaseURL) == "" {
		return fmt.Errorf("set DATABASE_URL before starting Apartbot")
	}

	if c.RequestTimeout <= 0 {
		return fmt.Errorf("OPENAI_REQUEST_TIMEOUT must be positive")
	}

	if c.MaxRetries < 0 {
		return fmt.Errorf("OPENAI_MAX_RETRIES must not be negative")
	}

	for _, setting := range []struct {
		name  string
		value int
	}{
		{"OPENAI_MAX_OUTPUT_TOKENS", c.MaxOutputTokens},
		{"APARTBOT_MAX_TOOL_CALLS", c.MaxToolCalls},
		{"APARTBOT_MAX_MODEL_ROUNDS", c.MaxModelRounds},
	} {
		if setting.value < 1 {
			return fmt.Errorf("%s must be positive", setting.name)
		}
	}

	return nil
}
