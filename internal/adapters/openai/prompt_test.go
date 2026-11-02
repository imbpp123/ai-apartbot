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
		`min is inclusive and max is exclusive`,
		`Equal bounds are invalid`,
		`"от 2 комнат" means rooms={"min":2}`,
		`"меньше 3 комнат" means rooms={"max":3}`,
		`"2–3 комнаты" means rooms={"min":2,"max":3}`,
		`Do not silently include half rooms or save equal bounds`,
	} {
		if !strings.Contains(defaultPrompt, rule) {
			t.Fatalf("embedded prompt is missing a room rule: %s", rule)
		}
	}
}
