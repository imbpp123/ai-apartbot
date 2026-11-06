package openai

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
	"slices"

	"apartbot/internal/domain"
	"apartbot/internal/service"
)

//go:embed prompts/translation.txt
var translationPrompt string

func TranslationVersion() string {
	source, _ := json.Marshal(service.EnglishCatalog())
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte(translationPrompt), source...)))
}

func (m *ModelClient) Generate(ctx context.Context, language string) (map[string]string, error) {
	source, _ := json.Marshal(struct {
		Language string              `json:"language"`
		Texts    service.TextCatalog `json:"texts"`
	}{language, service.EnglishCatalog()})
	properties := make(map[string]any)
	required := make([]string, 0)
	for key := range service.EnglishCatalog() {
		properties[key] = map[string]any{"type": "string"}
		required = append(required, key)
	}
	slices.Sort(required)
	format := responses.ResponseTextConfigParam{Format: responses.ResponseFormatTextConfigUnionParam{OfJSONSchema: &responses.ResponseFormatTextJSONSchemaConfigParam{Name: "translation_catalog", Strict: openai.Bool(true), Schema: map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}}}}
	reply, err := m.respond(ctx, []domain.Message{{Role: domain.RoleUser, Content: string(source)}}, nil, translationPrompt, false, format)
	if err != nil {
		return nil, err
	}
	if len(reply.Calls) != 0 {
		return nil, fmt.Errorf("unexpected translation tool call")
	}
	var texts map[string]string
	if err := json.Unmarshal([]byte(reply.Text), &texts); err != nil {
		return nil, fmt.Errorf("invalid translation JSON")
	}
	return texts, nil
}
