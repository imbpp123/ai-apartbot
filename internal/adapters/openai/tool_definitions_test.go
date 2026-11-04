package openai

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"apartbot/internal/domain"
)

func TestToolSchema(t *testing.T) {
	var definitions []struct {
		Type       string
		Name       string
		Strict     bool
		Parameters struct {
			Type                 string
			Properties           map[string]json.RawMessage
			Required             []string
			AdditionalProperties bool
		}
	}
	if err := json.Unmarshal(toolDefinitions(), &definitions); err != nil {
		t.Fatal(err)
	}

	if len(definitions) != 4 {
		t.Fatal("wrong tool count")
	}

	for i, name := range []string{"read_filter", "save_filter", "prepare_activation", "activate_filter"} {
		d := definitions[i]
		if d.Name != name || d.Type != "function" || d.Strict == (name == "save_filter") {
			t.Fatalf("bad tool definition: %s", name)
		}

		if d.Parameters.Type != "object" || d.Parameters.AdditionalProperties || d.Parameters.Required == nil {
			t.Fatalf("bad argument schema: %s", name)
		}

		if name == "prepare_activation" {
			var language struct {
				Type string
				Enum []string
			}
			if err := json.Unmarshal(d.Parameters.Properties["language"], &language); err != nil {
				t.Fatal(err)
			}

			if len(d.Parameters.Properties) != 1 || !slices.Equal(d.Parameters.Required, []string{"language"}) || language.Type != "string" || !slices.Equal(language.Enum, []string{"en", "ru", "de"}) {
				t.Fatal("activation must require a supported language")
			}

			continue
		}

		if len(d.Parameters.Required) != 0 {
			t.Fatalf("unexpected required arguments: %s", name)
		}

		if name != "save_filter" {
			if len(d.Parameters.Properties) != 0 {
				t.Fatalf("unexpected arguments: %s", name)
			}

			continue
		}

		if len(d.Parameters.Properties) != 4 {
			t.Fatal("missing fields")
		}
		if _, exists := d.Parameters.Properties["space"]; exists {
			t.Fatal("area filtering is still exposed")
		}

		t.Run("location", func(t *testing.T) {
			var location struct {
				Items struct{ Enum []string }
			}
			if err := json.Unmarshal(d.Parameters.Properties["location"], &location); err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(location.Items.Enum, domain.Localities()) {
				t.Fatal("tool localities differ from domain localities")
			}
		})

		for _, name := range []string{"rooms", "price"} {
			t.Run(name, func(t *testing.T) {
				var bounds struct {
					Description          string
					Type                 []string
					Required             []string
					AdditionalProperties bool
					Properties           map[string]struct {
						Type    []string
						Minimum *int
					}
					AnyOf []struct {
						Type       string
						Required   []string
						Properties map[string]struct{ Type string }
					}
				}
				if err := json.Unmarshal(d.Parameters.Properties[name], &bounds); err != nil {
					t.Fatal(err)
				}

				if name == "rooms" {
					for _, rule := range []string{
						`min is inclusive, max is exclusive`,
						`Equal bounds are invalid`,
						`From 2 means {"min":2}`,
						`below 3 means {"max":3}`,
						`2 to 3 means {"min":2,"max":3}`,
						`do not silently include half rooms`,
					} {
						if !strings.Contains(bounds.Description, rule) {
							t.Fatalf("room description is missing a rule: %s", rule)
						}
					}
				}

				if !slices.Equal(bounds.Type, []string{"object", "null"}) || bounds.AdditionalProperties || bounds.Required == nil || len(bounds.Required) != 0 {
					t.Fatal("bad range schema")
				}

				if len(bounds.Properties) != 2 || len(bounds.AnyOf) != 3 || bounds.AnyOf[0].Type != "null" {
					t.Fatal("range must allow null or at least one integer bound")
				}

				minimum := 1
				if name == "price" {
					minimum = 0
				}

				for i, name := range []string{"min", "max"} {
					property := bounds.Properties[name]
					if !slices.Equal(property.Type, []string{"integer", "null"}) || property.Minimum == nil || *property.Minimum != minimum {
						t.Fatalf("bad %s bound", name)
					}

					variant := bounds.AnyOf[i+1]
					if !slices.Equal(variant.Required, []string{name}) || variant.Properties[name].Type != "integer" {
						t.Fatalf("%s must support a non-null bound", name)
					}
				}
			})
		}
	}
}
