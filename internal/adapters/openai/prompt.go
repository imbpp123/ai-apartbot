package openai

import _ "embed"

//go:embed prompts/system.txt
var defaultPrompt string

//go:embed prompts/introduction.txt
var introductionPrompt string
