package openai

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
)

//go:embed prompts/system.txt
var defaultPrompt string

//go:embed prompts/introduction.txt
var introductionPrompt string

func IntroductionVersion() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(introductionPrompt)))
}
