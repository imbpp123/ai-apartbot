package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"

	"apartbot/internal/domain"
	"apartbot/internal/service"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const textResponse = `{"status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"Answer"}]}]}`

func fakeClient(t *testing.T, handler roundTripFunc) *ModelClient {
	t.Helper()
	client := openai.NewClient(option.WithAPIKey("test-key"), option.WithBaseURL("https://example.invalid/v1/"), option.WithMaxRetries(0), option.WithRequestTimeout(30*time.Second), option.WithHTTPClient(&http.Client{Transport: handler}))
	m, err := NewModelClient(client, "test-model", 4096)
	if err != nil {
		t.Fatal(err)
	}

	return m
}

func httpReply(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestSDKRequestAndContinuation(t *testing.T) {
	calls := 0
	m := fakeClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/v1/responses" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatal("wrong request")
		}

		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}

		if body["model"] != "test-model" || body["store"] != false || body["parallel_tool_calls"] != false || body["max_output_tokens"] != float64(4096) {
			t.Fatalf("wrong policy: %+v", body)
		}

		if body["instructions"] != defaultPrompt {
			t.Fatal("prompt missing")
		}

		tools := body["tools"].([]any)
		if len(tools) != 4 || tools[1].(map[string]any)["strict"] != false {
			t.Fatal("partial update schema lost")
		}

		input := body["input"].([]any)
		if input[0].(map[string]any)["role"] != "user" || input[1].(map[string]any)["role"] != "assistant" {
			t.Fatal("role mapping failed")
		}

		if calls == 1 {
			return httpReply(`{"status":"completed","output":[{"type":"reasoning","id":"r1","summary":[]},{"type":"function_call","call_id":"c1","name":"read_filter","arguments":"{}","status":"completed"}]}`), nil
		}

		if len(input) != 5 || input[2].(map[string]any)["type"] != "reasoning" || input[3].(map[string]any)["call_id"] != "c1" || input[4].(map[string]any)["type"] != "function_call_output" {
			t.Fatalf("lost technical context: %+v", input)
		}

		return httpReply(textResponse), nil
	})

	history := []domain.Message{{Role: domain.RoleUser, Content: "hello"}, {Role: domain.RoleAgent, Content: "question"}}
	reply, err := m.Respond(context.Background(), history, nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(reply.Calls) != 1 || reply.Calls[0].ID != "c1" {
		t.Fatal(reply)
	}

	technical := []service.ModelExchange{{Output: reply.Output, Results: []service.ToolOutput{{CallID: "c1", Result: service.ToolResult{OK: true}}}}}
	reply, err = m.Respond(context.Background(), history, technical)
	if err != nil || reply.Text != "Answer" {
		t.Fatalf("%+v %v", reply, err)
	}
}

func TestResponseValidation(t *testing.T) {
	invalid := []string{
		`{}`, `null`, `{"status":"incomplete","output":[]}`,
		`{"status":"completed","error":{"message":"error"},"output":[{}]}`,
		`{"status":"completed","output":[{"type":"reasoning"}]}`,
		`{"status":"completed","output":[{"type":"unsupported"}]}`,
		`{"status":"completed","output":[{"type":"message","role":"user","content":[]}]}`,
		`{"status":"completed","output":[{"type":"message","role":"assistant","status":"in_progress","content":[]}]}`,
		`{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"image"}]}]}`,
		`{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":null}]}]}`,
		`{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":" "}]}]}`,
		`{"status":"completed","output":[{"type":"function_call","call_id":"c","name":"read_filter","arguments":"null"}]}`,
		`{"status":"completed","output":[{"type":"function_call","call_id":"c","name":"read_filter","arguments":"[]"}]}`,
		`{"status":"completed","output":[{"type":"function_call","call_id":" ","name":"read_filter","arguments":"{}"}]}`,
		`{"status":"completed","output":[{"type":"function_call","call_id":"c","name":" ","arguments":"{}"}]}`,
		`{"status":"completed","output":[{"type":"function_call","call_id":"c","name":"read_filter","arguments":"{}"},{"type":"function_call","call_id":"c","name":"read_filter","arguments":"{}"}]}`,
	}
	for _, raw := range invalid {
		t.Run(raw, func(t *testing.T) {
			m := fakeClient(t, func(*http.Request) (*http.Response, error) { return httpReply(raw), nil })
			if _, err := m.Respond(context.Background(), []domain.Message{{Role: domain.RoleUser, Content: "hello"}}, nil); err == nil {
				t.Fatal("invalid response accepted")
			}
		})
	}

	m := fakeClient(t, func(*http.Request) (*http.Response, error) {
		return httpReply(`{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"refusal","refusal":"Cannot help"}]}]}`), nil
	})
	reply, err := m.Respond(context.Background(), []domain.Message{{Role: domain.RoleUser, Content: "hello"}}, nil)
	if err != nil || reply.Text != "Cannot help" {
		t.Fatal(reply, err)
	}
}

func TestModelFailuresAndInputValidation(t *testing.T) {
	for _, mode := range []string{"network", "timeout", "http"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			m := fakeClient(t, func(*http.Request) (*http.Response, error) {
				calls++
				switch mode {
				case "network":
					return nil, errors.New("secret details")
				case "timeout":
					return nil, context.DeadlineExceeded
				default:
					r := httpReply(`{"error":{"message":"secret details"}}`)
					r.StatusCode = 500
					return r, nil
				}
			})
			_, err := m.Respond(context.Background(), []domain.Message{{Role: domain.RoleUser, Content: "hello"}}, nil)
			if err == nil || strings.Contains(err.Error(), "secret") || calls != 1 {
				t.Fatal("unsafe error or retry", err, calls)
			}
		})
	}

	m := fakeClient(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid history made request")
		return nil, nil
	})
	for _, history := range [][]domain.Message{nil, {{Role: domain.RoleAgent, Content: " "}}, {{Role: "system", Content: "text"}}} {
		if _, err := m.Respond(context.Background(), history, nil); err == nil {
			t.Fatal("invalid history")
		}
	}

	for _, tc := range []struct {
		model  string
		tokens int
	}{{" ", 1}, {"test", 0}} {
		if _, err := NewModelClient(openai.Client{}, tc.model, tc.tokens); err == nil {
			t.Fatal("invalid config")
		}
	}
}

func TestSDKPreservesExchangeOrder(t *testing.T) {
	model := fakeClient(t, func(request *http.Request) (*http.Response, error) {
		var body struct {
			Input []map[string]json.RawMessage `json:"input"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}

		if len(body.Input) != 5 {
			t.Fatalf("wrong input count: %d", len(body.Input))
		}

		for index, id := range []string{"first", "second"} {
			call, result := body.Input[1+index*2], body.Input[2+index*2]
			if string(call["call_id"]) != `"`+id+`"` || string(result["call_id"]) != `"`+id+`"` {
				t.Fatal("tool rounds were reordered")
			}

			var encoded string
			if err := json.Unmarshal(result["output"], &encoded); err != nil {
				t.Fatal(err)
			}

			var output service.ToolResult
			if err := json.Unmarshal([]byte(encoded), &output); err != nil {
				t.Fatal(err)
			}

			if output.OK != (index == 0) {
				t.Fatal("tool result changed")
			}
		}

		return httpReply(textResponse), nil
	})

	exchanges := []service.ModelExchange{
		{Output: []json.RawMessage{json.RawMessage(`{"type":"function_call","call_id":"first","name":"read_filter","arguments":"{}"}`)}, Results: []service.ToolOutput{{CallID: "first", Result: service.ToolResult{OK: true}}}},
		{Output: []json.RawMessage{json.RawMessage(`{"type":"function_call","call_id":"second","name":"activate_filter","arguments":"{}"}`)}, Results: []service.ToolOutput{{CallID: "second", Result: service.ToolResult{Error: &service.ToolError{Code: "permission_denied", Message: "Permission required"}}}}},
	}
	if _, err := model.Respond(context.Background(), []domain.Message{{Role: domain.RoleUser, Content: "hello"}}, exchanges); err != nil {
		t.Fatal(err)
	}
}

func TestSDKPreservesReplyParagraphs(t *testing.T) {
	for _, text := range []string{
		"Сохранено: 1 комната, до 1500 евро в месяц.\n\nХотите добавить или изменить что-нибудь ещё?",
		"Saved: 1 room, up to 1500 euros per month.\n\nWould you like to add or change anything else?",
		"Gespeichert: 1 Zimmer, bis 1500 Euro im Monat.\n\nMöchten Sie etwas ergänzen oder ändern?",
	} {
		model := fakeClient(t, func(request *http.Request) (*http.Response, error) {
			var body struct {
				Input []struct {
					Content string `json:"content"`
				} `json:"input"`
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if len(body.Input) != 2 || body.Input[0].Content != text {
				t.Fatal("history paragraph breaks changed", body.Input)
			}

			encoded, err := json.Marshal(text)
			if err != nil {
				t.Fatal(err)
			}
			return httpReply(strings.Replace(textResponse, `"Answer"`, string(encoded), 1)), nil
		})
		history := []domain.Message{{Role: domain.RoleAgent, Content: text}, {Role: domain.RoleUser, Content: "Continue"}}
		reply, err := model.Respond(t.Context(), history, nil)
		if err != nil || reply.Text != text {
			t.Fatal("reply paragraph breaks changed", reply.Text, err)
		}
	}
}

func TestIntroductionRequest(t *testing.T) {
	for _, tc := range []struct{ language, want string }{
		{"ru", "ru"}, {" de-DE ", "de-DE"}, {"fr", "fr"}, {"", "en"}, {"  ", "en"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			model := fakeClient(t, func(r *http.Request) (*http.Response, error) {
				var body struct {
					Instructions string                           `json:"instructions"`
					Tools        []any                            `json:"tools"`
					Store        bool                             `json:"store"`
					Input        []struct{ Role, Content string } `json:"input"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if len(body.Tools) != 0 || body.Store || body.Instructions != introductionPrompt || len(body.Input) != 1 || body.Input[0].Role != "user" || !strings.Contains(body.Input[0].Content, `"`+tc.want+`"`) {
					t.Fatal("wrong introduction request", body)
				}
				return httpReply(textResponse), nil
			})
			text, err := model.Introduce(t.Context(), tc.language)
			if err != nil || text != "Answer" {
				t.Fatal("generated introduction was lost", text, err)
			}
		})
	}
}

func TestIntroductionRejectsFailedOrToolResponse(t *testing.T) {
	for _, body := range []string{
		`{"status":"incomplete","output":[]}`,
		`{"status":"completed","output":[{"type":"function_call","call_id":"c","name":"save_filter","arguments":"{}"}]}`,
		textResponse,
	} {
		model := fakeClient(t, func(*http.Request) (*http.Response, error) {
			if body == textResponse {
				return nil, errors.New("private transport failure")
			}
			return httpReply(body), nil
		})
		text, err := model.Introduce(t.Context(), "en")
		if err == nil || text != "" || strings.Contains(err.Error(), "private transport failure") {
			t.Fatal("invalid introduction was accepted or error leaked", text, err)
		}
	}
}

func TestFailureReason(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"api code", &openai.Error{Code: "expired_secret_key", StatusCode: 401}, "expired_secret_key"},
		{"wrapped api code", fmt.Errorf("request: %w", &openai.Error{Code: "insufficient_quota", StatusCode: 429}), "insufficient_quota"},
		{"status only", &openai.Error{StatusCode: 503}, "http_503"},
		{"timeout", fmt.Errorf("request: %w", context.DeadlineExceeded), "timeout"},
		{"other", errors.New("dial tcp: private details"), "network"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := failureReason(tc.err); got != tc.want {
				t.Fatalf("failureReason() = %q, want %q", got, tc.want)
			}
		})
	}
}
