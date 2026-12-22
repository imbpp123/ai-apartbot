package app

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func testConfig(t *testing.T) Config {
	t.Helper()
	env := map[string]string{"TELEGRAM_API_ID": "123", "TELEGRAM_API_HASH": "hash", "TELEGRAM_BOT_TOKEN": "test-token", "OPENAI_API_KEY": "test-key", "OPENAI_MODEL": "test-model", "DATABASE_URL": "postgresql://user:password@localhost/test"}
	config, err := LoadConfig(func(name string) string { return env[name] })
	if err != nil {
		t.Fatal(err)
	}

	return config
}

func TestLoadConfigDefaults(t *testing.T) {
	config, err := LoadConfig(func(name string) string {
		switch name {
		case "TELEGRAM_API_ID":
			return " 123 "
		case "TELEGRAM_API_HASH":
			return " hash "
		case "TELEGRAM_BOT_TOKEN":
			return " test-token "
		case "OPENAI_API_KEY":
			return " test-key\n"
		case "DATABASE_URL":
			return " postgresql://user:password@localhost/test "
		case "OPENAI_MODEL":
			return "\ttest-model "
		default:
			return " \t"
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	want := Config{
		TelegramToken:   "test-token",
		TelegramAccount: AccountConfig{APIID: 123, APIHash: "hash", SessionPath: ".telegram/account.json", SourceChats: "BerlinFlatsBot"},
		DatabaseURL:     "postgresql://user:password@localhost/test", APIKey: "test-key", Model: "test-model", RequestTimeout: 30 * time.Second,
		MaxConcurrentTurns: 4, UserQueueSize: 16,
		MaxRetries: 0, MaxOutputTokens: 4096, MaxToolCalls: 6, MaxModelRounds: 8, StadtUndLand: true, Covivio: true, Vonovia: true, DeutscheWohnen: true, InBerlinWohnen: true, Gewobag: true,
		DailyMessageLimit: 20, GlobalDailyMessageLimit: 300,
	}
	if !reflect.DeepEqual(config, want) {
		t.Fatal("default configuration does not match")
	}
}

func TestLoadConfigOverrides(t *testing.T) {
	env := map[string]string{
		"TELEGRAM_API_ID": "123", "TELEGRAM_API_HASH": "hash", "TELEGRAM_BOT_TOKEN": "test-token", "OPENAI_API_KEY": " test-key ", "OPENAI_MODEL": " test-model ", "DATABASE_URL": " postgresql://user:password@localhost/test ",
		"OPENAI_REQUEST_TIMEOUT": " 1m30s ", "OPENAI_MAX_RETRIES": " 2 ",
		"OPENAI_MAX_OUTPUT_TOKENS": " 2048 ", "APARTBOT_MAX_TOOL_CALLS": " 3 ",
		"APARTBOT_MAX_MODEL_ROUNDS": " 4 ", "STADTUNDLAND_ENABLED": " false ", "COVIVIO_ENABLED": " false ", "VONOVIA_ENABLED": "false", "DEUTSCHEWOHNEN_ENABLED": "false", "INBERLINWOHNEN_ENABLED": " false ", "GEWOBAG_ENABLED": "false",
		"HOWOGE_ENABLED": " true ", "BERLINOVO_ENABLED": " true ", "DEGEWO_ENABLED": " true ", "GESOBAU_ENABLED": " true ", "WBM_ENABLED": " true ",
		"APARTBOT_DAILY_MESSAGE_LIMIT": " 5 ", "APARTBOT_GLOBAL_DAILY_MESSAGE_LIMIT": " 50 ", "APARTBOT_ADMIN_TELEGRAM_IDS": " 11, 22 ",
	}
	config, err := LoadConfig(func(name string) string { return env[name] })
	if err != nil {
		t.Fatal(err)
	}

	want := Config{
		TelegramToken:   "test-token",
		TelegramAccount: AccountConfig{APIID: 123, APIHash: "hash", SessionPath: ".telegram/account.json", SourceChats: "BerlinFlatsBot"},
		DatabaseURL:     "postgresql://user:password@localhost/test", APIKey: "test-key", Model: "test-model", RequestTimeout: 90 * time.Second,
		MaxConcurrentTurns: 4, UserQueueSize: 16,
		MaxRetries: 2, MaxOutputTokens: 2048, MaxToolCalls: 3, MaxModelRounds: 4,
		Howoge: true, Berlinovo: true, Degewo: true, Gesobau: true, WBM: true,
		DailyMessageLimit: 5, GlobalDailyMessageLimit: 50, AdminTelegramIDs: map[string]struct{}{"11": {}, "22": {}},
	}
	if !reflect.DeepEqual(config, want) {
		t.Fatal("environment overrides were not applied")
	}
}

func TestLoadConfigInvalidSettings(t *testing.T) {
	for _, setting := range []struct {
		name   string
		values []string
	}{
		{"OPENAI_API_KEY", []string{"", " \t"}},
		{"OPENAI_MODEL", []string{"", " \t"}},
		{"DATABASE_URL", []string{"", " \t"}},
		{"OPENAI_REQUEST_TIMEOUT", []string{"30", "bad-value", "0s", "-1s", "999999999999999999999h"}},
		{"OPENAI_MAX_RETRIES", []string{"-1", "bad-value", "1.5", "999999999999999999999"}},
		{"OPENAI_MAX_OUTPUT_TOKENS", []string{"0", "-1", "bad-value", "1.5", "999999999999999999999"}},
		{"APARTBOT_MAX_TOOL_CALLS", []string{"0", "-1", "bad-value", "1.5", "999999999999999999999"}},
		{"APARTBOT_MAX_MODEL_ROUNDS", []string{"0", "-1", "bad-value", "1.5", "999999999999999999999"}},
		{"APARTBOT_DAILY_MESSAGE_LIMIT", []string{"0", "-1", "bad-value", "1.5", "999999999999999999999"}},
		{"APARTBOT_GLOBAL_DAILY_MESSAGE_LIMIT", []string{"0", "-1", "bad-value", "1.5", "999999999999999999999"}},
		{"APARTBOT_ADMIN_TELEGRAM_IDS", []string{"bad-value", "-1", "0", "1,bad-value", "1.5", "999999999999999999999"}},
	} {
		for _, value := range setting.values {
			t.Run(setting.name+"/"+value, func(t *testing.T) {
				env := map[string]string{"TELEGRAM_API_ID": "123", "TELEGRAM_API_HASH": "hash", "TELEGRAM_BOT_TOKEN": "test-token", "OPENAI_API_KEY": "test-key", "OPENAI_MODEL": "test-model", "DATABASE_URL": "postgresql://user:password@localhost/test", setting.name: value}
				config, err := LoadConfig(func(name string) string { return env[name] })
				if err == nil || !strings.Contains(err.Error(), setting.name) {
					t.Fatal("invalid setting was not reported", err)
				}

				if !reflect.DeepEqual(config, Config{}) || strings.Contains(err.Error(), "bad-value") || strings.Contains(err.Error(), "test-key") {
					t.Fatal("failed configuration exposed its values")
				}
			})
		}
	}
}

func TestLoadConfigMinimumValues(t *testing.T) {
	env := map[string]string{
		"TELEGRAM_API_ID": "123", "TELEGRAM_API_HASH": "hash", "TELEGRAM_BOT_TOKEN": "test-token", "OPENAI_API_KEY": "test-key", "OPENAI_MODEL": "test-model", "DATABASE_URL": "postgresql://user:password@localhost/test",
		"OPENAI_REQUEST_TIMEOUT": "1ns", "OPENAI_MAX_RETRIES": "0",
		"OPENAI_MAX_OUTPUT_TOKENS": "1", "APARTBOT_MAX_TOOL_CALLS": "1",
		"APARTBOT_MAX_MODEL_ROUNDS": "1",
	}
	config, err := LoadConfig(func(name string) string { return env[name] })
	if err != nil {
		t.Fatal(err)
	}

	if config.RequestTimeout != time.Nanosecond || config.MaxRetries != 0 || config.MaxOutputTokens != 1 || config.MaxToolCalls != 1 || config.MaxModelRounds != 1 {
		t.Fatal("minimum valid settings were not applied")
	}
}

func TestTelegramConfig(t *testing.T) {
	env := map[string]string{"OPENAI_API_KEY": "test-key", "OPENAI_MODEL": "test-model", "DATABASE_URL": "test-db", "TELEGRAM_API_ID": "123", "TELEGRAM_API_HASH": "hash", "TELEGRAM_BOT_TOKEN": " token ", "APARTBOT_MAX_CONCURRENT_TURNS": "2", "APARTBOT_USER_QUEUE_SIZE": "3"}
	getenv := func(key string) string { return env[key] }
	config, err := LoadConfig(getenv)
	if err != nil || config.TelegramToken != "token" || config.MaxConcurrentTurns != 2 || config.UserQueueSize != 3 {
		t.Fatal(config, err)
	}

	for _, key := range []string{"TELEGRAM_BOT_TOKEN", "APARTBOT_MAX_CONCURRENT_TURNS", "APARTBOT_USER_QUEUE_SIZE"} {
		previous := env[key]
		for _, value := range []string{"0", "-1", "bad"} {
			if key == "TELEGRAM_BOT_TOKEN" {
				value = " "
			}
			env[key] = value
			if _, err := LoadConfig(getenv); err == nil || !strings.Contains(err.Error(), key) {
				t.Fatal("invalid Telegram setting accepted", key, err)
			}
		}
		env[key] = previous
	}

	env["TELEGRAM_BOT_TOKEN"] = ""
	if _, err := LoadConfig(getenv); err == nil {
		t.Fatal("missing Telegram token was accepted")
	}
}

func TestWebSourceSettings(t *testing.T) {
	needsPermission := map[string]bool{"HOWOGE_ENABLED": true, "BERLINOVO_ENABLED": true, "DEGEWO_ENABLED": true, "GESOBAU_ENABLED": true, "WBM_ENABLED": true}
	for name, value := range map[string]func(Config) bool{
		"STADTUNDLAND_ENABLED":   func(config Config) bool { return config.StadtUndLand },
		"COVIVIO_ENABLED":        func(config Config) bool { return config.Covivio },
		"VONOVIA_ENABLED":        func(config Config) bool { return config.Vonovia },
		"DEUTSCHEWOHNEN_ENABLED": func(config Config) bool { return config.DeutscheWohnen },
		"INBERLINWOHNEN_ENABLED": func(config Config) bool { return config.InBerlinWohnen },
		"GEWOBAG_ENABLED":        func(config Config) bool { return config.Gewobag },
		"HOWOGE_ENABLED":         func(config Config) bool { return config.Howoge },
		"BERLINOVO_ENABLED":      func(config Config) bool { return config.Berlinovo },
		"DEGEWO_ENABLED":         func(config Config) bool { return config.Degewo },
		"GESOBAU_ENABLED":        func(config Config) bool { return config.Gesobau },
		"WBM_ENABLED":            func(config Config) bool { return config.WBM },
	} {
		for raw, want := range map[string]bool{"": !needsPermission[name], "true": true, " false ": false} {
			env := map[string]string{"TELEGRAM_API_ID": "123", "TELEGRAM_API_HASH": "hash", "TELEGRAM_BOT_TOKEN": "test-token", "OPENAI_API_KEY": "test-key",
				"OPENAI_MODEL": "test-model", "DATABASE_URL": "postgresql://user:password@localhost/test", name: raw}
			config, err := LoadConfig(func(key string) string { return env[key] })
			if err != nil || value(config) != want {
				t.Fatalf("%s=%q: got %v, %v", name, raw, value(config), err)
			}
		}

		for _, raw := range []string{"yes", "1", "TRUE", "off"} {
			env := map[string]string{"TELEGRAM_API_ID": "123", "TELEGRAM_API_HASH": "hash", "TELEGRAM_BOT_TOKEN": "test-token", "OPENAI_API_KEY": "test-key",
				"OPENAI_MODEL": "test-model", "DATABASE_URL": "postgresql://user:password@localhost/test", name: raw}
			if _, err := LoadConfig(func(key string) string { return env[key] }); err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("%s=%q accepted: %v", name, raw, err)
			}
		}
	}
}

func TestAdminTelegramIDs(t *testing.T) {
	for raw, want := range map[string]map[string]struct{}{
		"":         nil,
		" , ":      nil,
		"1,,2":     {"1": {}, "2": {}},
		" 7 , 7 ,": {"7": {}},
	} {
		got, err := parseAdminTelegramIDs(raw)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: got %v, %v", raw, got, err)
		}
	}

	for _, raw := range []string{"abc", "-1", "1;2", "1 2"} {
		if _, err := parseAdminTelegramIDs(raw); err == nil || strings.Contains(err.Error(), raw) {
			t.Fatalf("%q: bad admin list accepted or exposed: %v", raw, err)
		}
	}
}
