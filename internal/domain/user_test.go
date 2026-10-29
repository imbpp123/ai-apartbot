package domain

import (
	"testing"

	"github.com/google/uuid"
)

func TestUserValidate(t *testing.T) {
	for _, tc := range []struct {
		name  string
		id    uuid.UUID
		valid bool
	}{
		{"valid", uuid.MustParse("00000000-0000-4000-8000-000000000001"), true},
		{"nil UUID", uuid.Nil, false},
		{"version", uuid.MustParse("00000000-0000-1000-8000-000000000001"), false},
		{"variant", uuid.MustParse("00000000-0000-4000-c000-000000000001"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := User{ID: tc.id}
			if err := user.Validate(); (err == nil) != tc.valid {
				t.Fatalf("valid = %v, error = %v", tc.valid, err)
			}
		})
	}
}
