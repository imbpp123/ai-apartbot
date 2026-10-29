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
