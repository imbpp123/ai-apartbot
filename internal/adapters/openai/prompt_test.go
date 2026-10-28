package openai

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPromptLoader(t *testing.T) {
	loader := PromptLoader{}
	prompt, err := loader.Load()
	if err != nil || !strings.Contains(prompt, "You are Apartbot") {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "prompt.txt")
	loader.Path = path
	if _, err := loader.Load(); err == nil {
		t.Fatal("missing file")
	}

	for _, data := range [][]byte{[]byte(""), []byte(" \n"), {0xff}} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}

		if _, err := loader.Load(); err == nil {
			t.Fatal("invalid prompt")
		}
	}

	for _, text := range []string{" first prompt \n", "second prompt"} {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}

		got, err := loader.Load()
		if err != nil || got != text {
			t.Fatal(got, err)
		}
	}

	loader.Path = t.TempDir()
	if _, err := loader.Load(); err == nil {
		t.Fatal("directory prompt")
	}
}
