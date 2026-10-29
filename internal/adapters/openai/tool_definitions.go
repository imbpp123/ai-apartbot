package openai

import (
	_ "embed"
	"encoding/json"
)

//go:embed tool_definitions.json
var toolDefinitionsJSON string

func toolDefinitions() json.RawMessage {
	return json.RawMessage(toolDefinitionsJSON)
}
