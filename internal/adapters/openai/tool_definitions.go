package openai

import (
	"encoding/json"
	"strings"

	"apartbot/internal/domain"
)

func toolDefinitions() json.RawMessage {
	noArgs := map[string]any{"type": "object", "properties": map[string]any{}, "required": []string{}, "additionalProperties": false}
	properties := map[string]any{
		"rental_period": map[string]any{"type": []string{"string", "null"}, "enum": []any{"long", "short", nil}},
		"location":      map[string]any{"type": []string{"array", "null"}, "minItems": 1, "items": map[string]any{"type": "string", "enum": domain.Districts()}},
	}
	for _, name := range []string{"rooms", "price", "space"} {
		minimum := 1
		if name == "price" {
			minimum = 0
		}

		properties[name] = map[string]any{"type": []string{"object", "null"}, "description": "Inclusive integer bounds. At least one bound is required. Replaces the whole range; null removes it.", "properties": map[string]any{"min": map[string]any{"type": []string{"integer", "null"}, "minimum": minimum}, "max": map[string]any{"type": []string{"integer", "null"}, "minimum": minimum}}, "required": []string{}, "additionalProperties": false, "anyOf": []any{map[string]any{"type": "null"}, map[string]any{"required": []string{"min"}, "properties": map[string]any{"min": map[string]any{"type": "integer"}}}, map[string]any{"required": []string{"max"}, "properties": map[string]any{"max": map[string]any{"type": "integer"}}}}}
	}

	descriptions := []string{"Read editable and active filters. Null active means no active filter.", "Update only supplied fields. Omitted fields keep their values. Null removes a condition. Keep the previous active filter. Changes require a new summary and permission.", "Prepare a snapshot and complete summary. The application must display this exact summary and ask for separate user permission. This does not grant permission.", "Activate only after the application displays the summary and records one-use permission. This tool cannot grant permission."}
	tools := []any{}
	for i, name := range strings.Fields("read_filter save_filter prepare_activation activate_filter") {
		parameters := noArgs
		if name == "save_filter" {
			parameters = map[string]any{"type": "object", "properties": properties, "required": []string{}, "additionalProperties": false}
		}

		tools = append(tools, map[string]any{"type": "function", "name": name, "description": descriptions[i], "parameters": parameters, "strict": name != "save_filter"})
	}

	raw, _ := json.Marshal(tools)
	return raw
}
