package domain

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

type Role string

const (
	RoleUser  Role = "user"
	RoleAgent Role = "agent"
)

func (r Role) Validate() error {
	if r != RoleUser && r != RoleAgent {
		return fmt.Errorf("role must be user or agent")
	}

	return nil
}

type Message struct {
	ID      uuid.UUID
	Role    Role
	Content string
}

func (m Message) Validate() error {
	if err := m.Role.Validate(); err != nil {
		return err
	}

	if strings.TrimSpace(m.Content) == "" {
		return fmt.Errorf("message must not be empty")
	}

	return nil
}
