package domain

import "testing"

func TestRoleValidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		role  Role
		valid bool
	}{
		{"user", RoleUser, true},
		{"agent", RoleAgent, true},
		{"empty", "", false},
		{"unknown", "system", false},
		{"API role", "assistant", false},
		{"uppercase", "USER", false},
		{"whitespace", " user ", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if (tc.role.Validate() == nil) != tc.valid {
				t.Fatal("unexpected validation result")
			}
		})
	}
}

func TestMessageValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		message Message
		valid   bool
	}{
		{"user", Message{Role: RoleUser, Content: "  original text  "}, true},
		{"agent", Message{Role: RoleAgent, Content: "Answer"}, true},
		{"empty role", Message{Content: "Text"}, false},
		{"unknown role", Message{Role: "system", Content: "Text"}, false},
		{"API role", Message{Role: "assistant", Content: "Text"}, false},
		{"empty", Message{Role: RoleUser}, false},
		{"whitespace", Message{Role: RoleAgent, Content: " \n\t"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := tc.message
			if (tc.message.Validate() == nil) != tc.valid {
				t.Fatal("unexpected validation result")
			}

			if tc.message != original {
				t.Fatal("validation changed the message")
			}
		})
	}
}
