package domain

import "github.com/google/uuid"

type Translation struct {
	ID       uuid.UUID
	Language string
	Version  string
	Texts    map[string]string
}
