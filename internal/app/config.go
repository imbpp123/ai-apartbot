package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	TelegramToken      string
	TelegramAccount    AccountConfig
	MaxConcurrentTurns int
	UserQueueSize      int
	DatabaseURL        string
	APIKey             string
	Model              string
	RequestTimeout     time.Duration
	MaxRetries         int
	MaxOutputTokens    int
	MaxToolCalls       int
	MaxModelRounds     int
	StadtUndLand       bool
	Covivio            bool
	Vonovia            bool
	DeutscheWohnen     bool
	InBerlinWohnen     bool
	Gewobag            bool
	Howoge             bool
	Berlinovo          bool
	Degewo             bool
	Gesobau            bool
	WBM                bool
	// DailyMessageLimit is the number of model turns for one user per day.
	DailyMessageLimit int
	// GlobalDailyMessageLimit is the number of model turns for all users per day.
	GlobalDailyMessageLimit int
	// AdminTelegramIDs are users without limits. Never log them.
	AdminTelegramIDs map[string]struct{}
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
		StadtUndLand:       true,
		Covivio:            true,
		Vonovia:            true,
		DeutscheWohnen:     true,
		InBerlinWohnen:     true,
		Gewobag:            true,

		DailyMessageLimit:       20,
		GlobalDailyMessageLimit: 300,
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
		{"APARTBOT_DAILY_MESSAGE_LIMIT", &config.DailyMessageLimit},
		{"APARTBOT_GLOBAL_DAILY_MESSAGE_LIMIT", &config.GlobalDailyMessageLimit},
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

	admins, err := parseAdminTelegramIDs(getenv("APARTBOT_ADMIN_TELEGRAM_IDS"))
	if err != nil {
		return Config{}, err
	}

	config.AdminTelegramIDs = admins

	for _, setting := range []struct {
		name  string
		value *bool
	}{
		{"STADTUNDLAND_ENABLED", &config.StadtUndLand},
		{"COVIVIO_ENABLED", &config.Covivio},
		{"VONOVIA_ENABLED", &config.Vonovia},
		{"DEUTSCHEWOHNEN_ENABLED", &config.DeutscheWohnen},
		{"INBERLINWOHNEN_ENABLED", &config.InBerlinWohnen},
		{"GEWOBAG_ENABLED", &config.Gewobag},
		// These sites do not allow bots without permission, so they are off by default.
		{"HOWOGE_ENABLED", &config.Howoge},
		{"BERLINOVO_ENABLED", &config.Berlinovo},
		{"DEGEWO_ENABLED", &config.Degewo},
		{"GESOBAU_ENABLED", &config.Gesobau},
		{"WBM_ENABLED", &config.WBM},
	} {
		switch raw := strings.TrimSpace(getenv(setting.name)); raw {
		case "":
		case "true":
			*setting.value = true
		case "false":
			*setting.value = false
		default:
			return Config{}, fmt.Errorf("%s must be true or false", setting.name)
		}
	}

	if err := config.validate(); err != nil {
		return Config{}, err
	}

	account, err := loadAccountConfig(getenv)
	if err != nil {
		return Config{}, err
	}
	config.TelegramAccount = account
	return config, nil
}

func (c Config) validate() error {
	if strings.TrimSpace(c.TelegramToken) == "" {
		return fmt.Errorf("set TELEGRAM_BOT_TOKEN before starting the bot")
	}
	if c.MaxConcurrentTurns < 1 || c.UserQueueSize < 1 {
		return fmt.Errorf("APARTBOT_MAX_CONCURRENT_TURNS and APARTBOT_USER_QUEUE_SIZE must be positive")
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
		{"APARTBOT_DAILY_MESSAGE_LIMIT", c.DailyMessageLimit},
		{"APARTBOT_GLOBAL_DAILY_MESSAGE_LIMIT", c.GlobalDailyMessageLimit},
	} {
		if setting.value < 1 {
			return fmt.Errorf("%s must be positive", setting.name)
		}
	}

	return nil
}

// parseAdminTelegramIDs reads a comma list of positive integers. Empty items
// are ignored. The error never contains the value.
func parseAdminTelegramIDs(raw string) (map[string]struct{}, error) {
	var ids map[string]struct{}
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}

		value, err := strconv.ParseInt(item, 10, 64)
		if err != nil || value < 1 {
			return nil, fmt.Errorf("APARTBOT_ADMIN_TELEGRAM_IDS must be a comma list of positive integers")
		}

		if ids == nil {
			ids = map[string]struct{}{}
		}

		ids[strconv.FormatInt(value, 10)] = struct{}{}
	}

	return ids, nil
}
