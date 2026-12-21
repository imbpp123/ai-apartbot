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

	if !strings.Contains(defaultPrompt, "You are Wohnzilla") {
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
		`"2 комнаты" and "ровно 2 комнаты" mean rooms={"exact":2}`,
		`"2,5 комнаты" means rooms={"exact":2.5}`,
		`Save it directly without asking for bounds`,
		`Both price bounds are inclusive: "до 1500" and "up to 1500" mean price={"max":1500}`,
	} {
		if !strings.Contains(defaultPrompt, rule) {
			t.Fatalf("embedded prompt is missing a room rule: %s", rule)
		}
	}
}

func TestPromptsDisableAreaFiltering(t *testing.T) {
	for _, rule := range []string{"Apartment area is not supported", "Ignore old area conditions", "Do not claim that an area condition was saved or applied"} {
		if !strings.Contains(defaultPrompt, rule) {
			t.Fatalf("missing area rule: %s", rule)
		}
	}
	if !strings.Contains(introductionPrompt, "Do not mention apartment area or size") || strings.Contains(introductionPrompt, "rooms, size") {
		t.Fatal("introduction still asks for area")
	}
	if strings.Contains(introductionPrompt, "not implemented") {
		t.Fatal("introduction denies notifications")
	}
}
