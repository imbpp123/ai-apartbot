package domain

import (
	"fmt"
	"strings"
)

type Message struct {
	Role    string
	Content string
}

func (m Message) Validate() error {
	if m.Role != "user" && m.Role != "agent" {
		return fmt.Errorf("role must be user or agent")
	}
	if strings.TrimSpace(m.Content) == "" {
		return fmt.Errorf("message must not be empty")
	}
	return nil
}
