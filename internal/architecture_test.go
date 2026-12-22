package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestLayerDependencies(t *testing.T) {
	const prefix = "apartbot/internal/"
	allowed := map[string]map[string]bool{
		"domain":                   {},
		"observability":            {},
		"repository":               {"domain": true},
		"service":                  {"domain": true},
		"adapters/berlinflats":     {"domain": true},
		"adapters/telegramaccount": {"domain": true, "observability": true},
		"adapters/telegrambot":     {"domain": true, "service": true, "observability": true},
		"adapters/openai":          {"domain": true, "service": true},
		"websource":                {"domain": true},
		"adapters/stadtundland":    {"domain": true},
		"adapters/inberlinwohnen":  {"domain": true},
		"adapters/gewobag":         {"domain": true},
		"adapters/vonoviaapi":      {"domain": true},
		"adapters/covivio":         {"domain": true},
		"adapters/howoge":          {"domain": true},
		"adapters/berlinovo":       {"domain": true},
		"adapters/degewo":          {"domain": true},
		"adapters/gesobau":         {"domain": true},
		"adapters/wbm":             {"domain": true},
		"adapters/vonovia":         {"adapters/vonoviaapi": true},
		"adapters/deutschewohnen":  {"adapters/vonoviaapi": true},
		"app":                      {"domain": true, "repository": true, "service": true, "observability": true, "adapters/openai": true, "adapters/telegrambot": true, "adapters/telegramaccount": true, "adapters/berlinflats": true, "adapters/stadtundland": true, "adapters/inberlinwohnen": true, "adapters/gewobag": true, "adapters/covivio": true, "adapters/howoge": true, "adapters/berlinovo": true, "adapters/degewo": true, "adapters/gesobau": true, "adapters/wbm": true, "adapters/vonovia": true, "adapters/deutschewohnen": true, "websource": true},
	}

	// Source adapters may share only the Vonovia API client, which itself
	// imports nothing but domain.
	const sharedClient = "adapters/vonoviaapi"
	for layer, rules := range allowed {
		for dependency := range rules {
			shared := dependency == sharedClient && layer != sharedClient
			if strings.HasPrefix(layer, "adapters/") && ((strings.HasPrefix(dependency, "adapters/") && !shared) || dependency == "websource") {
				t.Errorf("source adapter %s must stay independent of %s", layer, dependency)
			}
		}
	}

	_, source, _, _ := runtime.Caller(0)
	root := filepath.Dir(source)

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		relative, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}

		layer := filepath.ToSlash(relative)
		rules, ok := allowed[layer]
		if !ok {
			t.Errorf("unknown architecture layer: %s", layer)
			return nil
		}

		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}

		for _, item := range file.Imports {
			imported, err := strconv.Unquote(item.Path.Value)
			if err != nil {
				return err
			}

			if dependency, local := strings.CutPrefix(imported, prefix); local {
				if !rules[dependency] {
					t.Errorf("%s must not import %s", layer, dependency)
				}
			} else if strings.Contains(strings.Split(imported, "/")[0], ".") && (layer == "domain" || layer == "service") && imported != "github.com/google/uuid" {
				t.Errorf("%s must not import external dependency %s", layer, imported)
			}

			if layer == "domain" && imported == "encoding/json" {
				t.Error("domain must not parse JSON")
			}
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
