package openai

import (
	"apartbot/internal/service"
	"encoding/json"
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
	if err != nil || got["n0"] != "New apartment" {
		t.Fatal(got, err)
	}
}
