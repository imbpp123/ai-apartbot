package openai

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestEmbeddedPrompt(t *testing.T) {
	if !utf8.ValidString(defaultPrompt) {
		t.Fatal("embedded prompt must be valid UTF-8")
	}

	if strings.TrimSpace(defaultPrompt) == "" {
		t.Fatal("embedded prompt must not be empty")
	}

	if !strings.Contains(defaultPrompt, "You are Apartbot") {
		t.Fatal("embedded prompt is missing the assistant identity")
	}
}

func TestEmbeddedPromptRoomRequirements(t *testing.T) {
	for _, rule := range []string{
		`"двухкомнатную", "2 комнаты", "с 2 комнатами", "two rooms", "2 Zimmer" and "exactly 2 rooms" all mean rooms={"min":2,"max":2}`,
		`Save both bounds without asking whether the user means "from" or "up to"`,
		`Never claim that exact room counts are unsupported`,
		`"от 2 комнат" means rooms={"min":2}`,
		`"до 2 комнат" means rooms={"max":2}`,
		`"2–3 комнаты" means rooms={"min":2,"max":3}`,
		`an exact count replaces both old bounds`,
	} {
		if !strings.Contains(defaultPrompt, rule) {
			t.Fatalf("embedded prompt is missing a room rule: %s", rule)
		}
	}
}
