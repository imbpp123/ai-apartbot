package app

import (
	"strings"
	"testing"
)

func TestLoadAccountConfig(t *testing.T) {
	for _, tc := range []struct {
		name, id, hash, path, wantError string
	}{
		{"defaults", " 123 ", " hash ", "", ""},
		{"custom path", "123", "hash", " /tmp/account.json ", ""},
		{"missing id", "", "hash", "", "TELEGRAM_API_ID"},
		{"invalid id", "bad", "hash", "", "TELEGRAM_API_ID"},
		{"zero id", "0", "hash", "", "TELEGRAM_API_ID"},
		{"negative id", "-1", "hash", "", "TELEGRAM_API_ID"},
		{"large id", "2147483648", "hash", "", "TELEGRAM_API_ID"},
		{"missing hash", "123", " ", "", "TELEGRAM_API_HASH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config, err := loadAccountConfig(func(key string) string {
				return map[string]string{"TELEGRAM_API_ID": tc.id, "TELEGRAM_API_HASH": tc.hash, "TELEGRAM_SESSION_PATH": tc.path}[key]
			})
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatal("wrong configuration error", err)
				}
				return
			}
			path := strings.TrimSpace(tc.path)
			if path == "" {
				path = ".telegram/account.json"
			}
			if err != nil || config.APIID != 123 || config.APIHash != "hash" || config.SessionPath != path {
				t.Fatal("wrong account configuration", config, err)
			}
		})
	}
}

func TestSourceChatConfig(t *testing.T) {
	for _, tc := range []struct {
		raw, want string
		valid     bool
	}{
		{"", "BerlinFlatsBot", true},
		{" @BerlinFlatsBot, OtherBot ", "@BerlinFlatsBot, OtherBot", true},
		{"BerlinFlatsBot,", "", false},
		{"a", "", false},
		{"https://t.me/BerlinFlatsBot", "", false},
		{"BerlinFlatsBot;other", "", false},
	} {
		config, err := loadAccountConfig(func(key string) string {
			return map[string]string{"TELEGRAM_API_ID": "123", "TELEGRAM_API_HASH": "hash", "TELEGRAM_SOURCE_CHATS": tc.raw}[key]
		})
		if (err == nil) != tc.valid || err == nil && config.SourceChats != tc.want {
			t.Fatal("wrong source chat configuration", config, err)
		}
	}
}

func TestAcceptanceChatConfig(t *testing.T) {
	for _, raw := range []string{"", "https://t.me/+test_hash_123456789", "not-a-private-invite"} {
		config, err := loadAccountConfig(func(key string) string {
			return map[string]string{"TELEGRAM_API_ID": "123", "TELEGRAM_API_HASH": "hash", "TELEGRAM_ACCEPTANCE_CHAT": raw}[key]
		})
		if raw == "not-a-private-invite" {
			if err == nil {
				t.Fatal("invalid test source was accepted")
			}
		} else if err != nil || config.AcceptanceChat != raw {
			t.Fatal("acceptance configuration was lost", err)
		}
	}
}
