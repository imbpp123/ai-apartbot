package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/packages/param"
	"github.com/openai/openai-go/v3/responses"

	"apartbot/internal/domain"
	"apartbot/internal/service"
)

type ModelClient struct {
	client    openai.Client
	model     string
	maxTokens int
}

func NewModelClient(client openai.Client, model string, maxTokens int) (*ModelClient, error) {
	if strings.TrimSpace(model) == "" || maxTokens < 1 {
		return nil, fmt.Errorf("model and a positive token limit are required")
	}

	return &ModelClient{client, strings.TrimSpace(model), maxTokens}, nil
}

func (m *ModelClient) Respond(ctx context.Context, history []domain.Message, technical []service.ModelExchange) (service.ModelReply, error) {
	return m.respond(ctx, history, technical, defaultPrompt, true)
}

func (m *ModelClient) Introduce(ctx context.Context, language string) (string, error) {
	language = strings.TrimSpace(language)
	if language == "" {
		language = "en"
	}

	history := []domain.Message{{Role: domain.RoleUser, Content: fmt.Sprintf("Introduce yourself in the language with IETF tag %q.", language)}}
	reply, err := m.respond(ctx, history, nil, introductionPrompt, false)
	if err != nil {
		return "", err
	}
	if len(reply.Calls) != 0 {
		return "", fmt.Errorf("unexpected tool call in introduction")
	}

	return reply.Text, nil
}

func (m *ModelClient) respond(ctx context.Context, history []domain.Message, technical []service.ModelExchange, instructions string, withTools bool, formats ...responses.ResponseTextConfigParam) (service.ModelReply, error) {
	if len(history) == 0 {
		return service.ModelReply{}, fmt.Errorf("conversation history must not be empty")
	}

	inputs := []responses.ResponseInputItemUnionParam{}
	for _, message := range history {
		if err := message.Validate(); err != nil {
			return service.ModelReply{}, err
		}

		role := string(message.Role)
		if message.Role == domain.RoleAgent {
			role = "assistant"
		}

		raw, _ := json.Marshal(map[string]string{"role": role, "content": message.Content})
		inputs = append(inputs, param.Override[responses.ResponseInputItemUnionParam](json.RawMessage(raw)))
	}

	for _, exchange := range technical {
		for _, raw := range exchange.Output {
			inputs = append(inputs, param.Override[responses.ResponseInputItemUnionParam](raw))
		}

		for _, result := range exchange.Results {
			output, _ := json.Marshal(result.Result)
			raw, _ := json.Marshal(map[string]string{"type": "function_call_output", "call_id": result.CallID, "output": string(output)})
			inputs = append(inputs, param.Override[responses.ResponseInputItemUnionParam](json.RawMessage(raw)))
		}
	}

	var rawTools []json.RawMessage
	if withTools {
		if err := json.Unmarshal(toolDefinitions(), &rawTools); err != nil {
			return service.ModelReply{}, err
		}
	}

	tools := make([]responses.ToolUnionParam, 0, len(rawTools))
	for _, raw := range rawTools {
		tools = append(tools, param.Override[responses.ToolUnionParam](raw))
	}

	params := responses.ResponseNewParams{
		Model: m.model, Instructions: openai.String(instructions), Input: responses.ResponseNewParamsInputUnion{OfInputItemList: inputs},
		Tools: tools, Store: openai.Bool(false), ParallelToolCalls: openai.Bool(false), MaxOutputTokens: openai.Int(int64(m.maxTokens)),
	}
	if len(formats) > 0 {
		params.Text = formats[0]
	}
	response, err := m.client.Responses.New(ctx, params)
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("OpenAI request failed", "component", "openai", "reason", failureReason(err))
		}

		return service.ModelReply{}, fmt.Errorf("OpenAI request failed; please try again")
	}

	if response == nil {
		return service.ModelReply{}, fmt.Errorf("OpenAI returned an invalid or incomplete response")
	}
	reply, err := m.parseResponse([]byte(response.RawJSON()))
	if err != nil {
		return service.ModelReply{}, fmt.Errorf("OpenAI returned an invalid or incomplete response")
	}

	return reply, nil
}

func (m *ModelClient) parseResponse(raw []byte) (service.ModelReply, error) {
	var response struct {
		Status string            `json:"status"`
		Error  json.RawMessage   `json:"error"`
		Output []json.RawMessage `json:"output"`
	}
	invalid := fmt.Errorf("invalid response")
	if err := json.Unmarshal(raw, &response); err != nil {
		return service.ModelReply{}, invalid
	}

	if response.Status != "completed" || len(response.Output) == 0 || len(response.Error) > 0 && string(response.Error) != "null" {
		return service.ModelReply{}, invalid
	}

	reply := service.ModelReply{Output: response.Output}
	parts := []string{}
	ids := map[string]bool{}

	for _, rawItem := range response.Output {
		var item outputItem
		if err := json.Unmarshal(rawItem, &item); err != nil {
			return service.ModelReply{}, invalid
		}

		if item.Type == "reasoning" {
			continue
		}

		if item.Status != "" && item.Status != "completed" {
			return service.ModelReply{}, invalid
		}

		switch item.Type {
		case "function_call":
			call, ok := item.toolCall()
			if !ok || ids[call.ID] {
				return service.ModelReply{}, invalid
			}

			ids[call.ID] = true
			reply.Calls = append(reply.Calls, call)
		case "message":
			texts, ok := item.texts()
			if !ok {
				return service.ModelReply{}, invalid
			}

			parts = append(parts, texts...)
		default:
			return service.ModelReply{}, invalid
		}
	}

	reply.Text = strings.Join(parts, "\n")
	if len(reply.Calls) == 0 && strings.TrimSpace(reply.Text) == "" {
		return service.ModelReply{}, invalid
	}

	return reply, nil
}

// outputItem is one item of the Responses API output array.
type outputItem struct {
	Type, Status, Role string
	CallID             string `json:"call_id"`
	Name               string
	Arguments          string
	Content            []struct {
		Type    string
		Text    *string
		Refusal *string
	}
}

func (i outputItem) toolCall() (service.ToolCall, bool) {
	if strings.TrimSpace(i.CallID) == "" || strings.TrimSpace(i.Name) == "" {
		return service.ToolCall{}, false
	}

	var args map[string]json.RawMessage
	if err := json.Unmarshal([]byte(i.Arguments), &args); err != nil || args == nil {
		return service.ToolCall{}, false
	}

	return service.ToolCall{ID: i.CallID, Name: i.Name, Arguments: json.RawMessage(i.Arguments)}, true
}

func (i outputItem) texts() ([]string, bool) {
	if i.Role != "assistant" || i.Content == nil {
		return nil, false
	}

	texts := make([]string, 0, len(i.Content))
	for _, content := range i.Content {
		var text *string
		switch content.Type {
		case "output_text":
			text = content.Text
		case "refusal":
			text = content.Refusal
		default:
			return nil, false
		}

		if text == nil {
			return nil, false
		}

		texts = append(texts, *text)
	}

	return texts, true
}

// failureReason returns a short error class without private data,
// for example the OpenAI error code expired_secret_key or insufficient_quota.
func failureReason(err error) string {
	var apiErr *openai.Error
	if errors.As(err, &apiErr) {
		if apiErr.Code != "" {
			return apiErr.Code
		}

		return fmt.Sprintf("http_%d", apiErr.StatusCode)
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}

	return "network"
}
