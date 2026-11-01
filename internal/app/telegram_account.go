package app

import (
	"fmt"
	"strconv"
	"strings"
)

type AccountConfig struct {
	APIID       int
	APIHash     string
	SessionPath string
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

	return AccountConfig{APIID: id, APIHash: hash, SessionPath: path}, nil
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
	return nil
}
