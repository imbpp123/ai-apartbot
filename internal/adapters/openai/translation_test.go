package openai

import (
	"apartbot/internal/service"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

func TestTranslationRequestUsesSchemaAndNoTools(t *testing.T) {
	m := fakeClient(t, func(r *http.Request) (*http.Response, error) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		text := body["text"].(map[string]any)
		format := text["format"].(map[string]any)
		if format["type"] != "json_schema" || format["strict"] != true || body["store"] != false {
			t.Fatal(body)
		}
		if tools, ok := body["tools"].([]any); ok && len(tools) != 0 {
			t.Fatal("translation has dialogue tools")
		}
		catalog, _ := json.Marshal(service.EnglishCatalog())
		raw, _ := json.Marshal(map[string]any{"status": "completed", "output": []any{map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": string(catalog)}}}}})
		return httpReply(string(raw)), nil
	})
	got, err := m.Generate(t.Context(), "fr")
	if err != nil || got["nSource"] != "Source" {
		t.Fatal(got, err)
	}
}

func TestTranslationVersionCoversLimitNotices(t *testing.T) {
	catalog := service.EnglishCatalog()
	if catalog["userLimit"] == "" || catalog["globalLimit"] == "" {
		t.Fatal("limit notices are missing from the catalog")
	}

	delete(catalog, "userLimit")
	delete(catalog, "globalLimit")
	source, _ := json.Marshal(catalog)
	if TranslationVersion() == fmt.Sprintf("%x", sha256.Sum256(append([]byte(translationPrompt), source...))) {
		t.Fatal("translation version does not change with the limit notices")
	}
}

func TestTranslationVersionCoversNotificationCard(t *testing.T) {
	catalog := service.EnglishCatalog()
	for _, key := range []string{"nRooms", "nArea", "nShort", "nSource", "openMap"} {
		if catalog[key] == "" {
			t.Fatal("notification card key is missing from the catalog", key)
		}
		delete(catalog, key)
	}

	source, _ := json.Marshal(catalog)
	if TranslationVersion() == fmt.Sprintf("%x", sha256.Sum256(append([]byte(translationPrompt), source...))) {
		t.Fatal("translation version does not change with the notification card")
	}
}
