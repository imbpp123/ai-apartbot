package app

import (
	"fmt"
	"strconv"
	"strings"

	"apartbot/internal/adapters/telegramaccount"
)

type AccountConfig struct {
	APIID          int
	APIHash        string
	SessionPath    string
	SourceChats    string
	AcceptanceChat string
}

func loadAccountConfig(getenv func(string) string) (AccountConfig, error) {
	id, err := strconv.Atoi(strings.TrimSpace(getenv("TELEGRAM_API_ID")))
	if err != nil || id <= 0 || int64(id) > 2147483647 {
		return AccountConfig{}, fmt.Errorf("TELEGRAM_API_ID must be a positive 32-bit integer")
	}

	hash := strings.TrimSpace(getenv("TELEGRAM_API_HASH"))
	if hash == "" {
		return AccountConfig{}, fmt.Errorf("set TELEGRAM_API_HASH from my.telegram.org/apps")
	}

	path := strings.TrimSpace(getenv("TELEGRAM_SESSION_PATH"))
	if path == "" {
		path = ".telegram/account.json"
	}

	sources := strings.TrimSpace(getenv("TELEGRAM_SOURCE_CHATS"))
	if sources == "" {
		sources = "BerlinFlatsBot"
	}
	config := AccountConfig{APIID: id, APIHash: hash, SessionPath: path, SourceChats: sources, AcceptanceChat: strings.TrimSpace(getenv("TELEGRAM_ACCEPTANCE_CHAT"))}
	if err := config.validate(); err != nil {
		return AccountConfig{}, err
	}
	return config, nil
}

func (c AccountConfig) validate() error {
	if c.APIID <= 0 || int64(c.APIID) > 2147483647 {
		return fmt.Errorf("TELEGRAM_API_ID must be a positive 32-bit integer")
	}
	if strings.TrimSpace(c.APIHash) == "" {
		return fmt.Errorf("set TELEGRAM_API_HASH from my.telegram.org/apps")
	}
	if strings.TrimSpace(c.SessionPath) == "" {
		return fmt.Errorf("TELEGRAM_SESSION_PATH must not be empty")
	}
	if _, err := telegramaccount.AcceptanceInviteHash(c.AcceptanceChat); err != nil {
		return err
	}
	for _, name := range strings.Split(c.SourceChats, ",") {
		name = strings.TrimPrefix(strings.TrimSpace(name), "@")
		if len(name) < 5 || len(name) > 32 || strings.ContainsFunc(name, func(r rune) bool {
			return r != '_' && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9')
		}) {
			return fmt.Errorf("TELEGRAM_SOURCE_CHATS must contain comma-separated Telegram usernames")
		}
	}
	return nil
}
