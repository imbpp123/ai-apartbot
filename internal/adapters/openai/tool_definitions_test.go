package openai

import (
	"encoding/json"
	"testing"
)

func TestToolSchema(t *testing.T) {
	var definitions []struct {
		Name       string
		Strict     bool
		Parameters struct {
			Properties           map[string]any
			AdditionalProperties bool
		}
	}
	if err := json.Unmarshal(toolDefinitions(), &definitions); err != nil {
		t.Fatal(err)
	}

	if len(definitions) != 4 {
		t.Fatal("wrong tool count")
	}

	for _, d := range definitions {
		if d.Strict == (d.Name == "save_filter") || d.Parameters.AdditionalProperties {
			t.Fatal("bad schema")
		}

		if d.Name == "save_filter" && len(d.Parameters.Properties) != 5 {
			t.Fatal("missing fields")
		}
	}
}
