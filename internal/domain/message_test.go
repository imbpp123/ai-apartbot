package domain

import "testing"

func TestMessageValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		message Message
		valid   bool
	}{
		{"user", Message{Role: "user", Content: "  original text  "}, true},
		{"agent", Message{Role: "agent", Content: "Answer"}, true},
		{"unknown role", Message{Role: "system", Content: "Text"}, false},
		{"empty", Message{Role: "user"}, false},
		{"whitespace", Message{Role: "agent", Content: " \n\t"}, false},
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
