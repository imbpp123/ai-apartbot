package openai

import _ "embed"

//go:embed prompts/system.txt
var defaultPrompt string
