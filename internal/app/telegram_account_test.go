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
