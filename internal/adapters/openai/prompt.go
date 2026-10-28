package openai

import (
	_ "embed"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"
)

//go:embed prompts/system.txt
var defaultPrompt string

type PromptLoader struct{ Path string }

func (l PromptLoader) Load() (string, error) {
	prompt := defaultPrompt
	if l.Path != "" {
		data, err := os.ReadFile(l.Path)
		if err != nil {
			return "", err
		}

		prompt = string(data)
	}

	if !utf8.ValidString(prompt) {
		return "", fmt.Errorf("model prompt must be valid UTF-8")
	}

	if strings.TrimSpace(prompt) == "" {
		return "", fmt.Errorf("model prompt must not be empty")
	}

	return prompt, nil
}
