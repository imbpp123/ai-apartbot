package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type ChatSession struct {
	userID       uuid.UUID
	model        Model
	tools        *ToolOrchestration
	conversation ConversationStore
	ui           UI
	maxRounds    int
	activation   activationText
}

func NewChatSession(model Model, tools *ToolOrchestration, conversation ConversationStore, ui UI, maxRounds int) (*ChatSession, error) {
	if maxRounds < 1 {
		return nil, fmt.Errorf("max_rounds must be positive")
	}

	return &ChatSession{userID: tools.service.userID, model: model, tools: tools, conversation: conversation, ui: ui, maxRounds: maxRounds}, nil
}

func (s *ChatSession) Run(ctx context.Context) error {
	if err := s.ui.Write(fmt.Sprintf("Apartbot: describe your filter. Use /help or /exit.\nUser ID: %s", s.userID)); err != nil {
		return err
	}

	for {
		prompt := "You: "
		pending, err := s.tools.ConfirmationPending(ctx)
		if err != nil {
			return err
		}
		if pending {
			prompt = s.activation.messages().prompt
		}

		text, err := s.ui.Read(ctx, prompt)
		if err == io.EOF || ctx.Err() != nil {
			break
		}
		if err != nil {
			return err
		}

		text = strings.TrimSpace(text)
		if text == "/exit" {
			break
		}

		switch {
		case text == "/help":
			err = s.ui.Write("Describe or change your filter. All fields are optional. After the complete summary, answer yes to activate, no to refuse, or enter changes. /exit ends the session.")
		case text == "":
			err = s.ui.Write("Please enter a message.")
		case strings.HasPrefix(text, "/"):
			err = s.ui.Write("Unknown command. Use /help or /exit.")
		default:
			err = s.handleMessage(ctx, text)
		}
		if err != nil {
			return err
		}
	}

	return s.ui.Write("Goodbye.")
}

func (s *ChatSession) say(ctx context.Context, text string) error {
	message := domain.Message{Role: domain.RoleAgent, Content: text}
	if err := message.Validate(); err != nil {
		return err
	}

	if err := s.ui.Write(text); err != nil {
		return err
	}

	return s.conversation.Append(ctx, s.userID, message)
}

func (s *ChatSession) handleMessage(ctx context.Context, text string) error {
	message := domain.Message{Role: domain.RoleUser, Content: text}
	if err := message.Validate(); err != nil {
		return err
	}

	if err := s.conversation.Append(ctx, s.userID, message); err != nil {
		return err
	}
	s.tools.BeginTurn()
	approved, recognized := s.activation.confirmation(text)
	pending, err := s.tools.ConfirmationPending(ctx)
	if err != nil {
		return err
	}
	if pending && recognized {
		messages := s.activation.messages()
		if err := s.tools.ConfirmActivation(ctx, approved); err != nil {
			return s.say(ctx, messages.failed+err.Error())
		}

		if !approved {
			return s.say(ctx, messages.declined)
		}

		result := s.tools.Execute(ctx, "activate_filter", json.RawMessage(`{}`))
		if !result.OK {
			return s.say(ctx, messages.failed+result.Error.Message)
		}

		return s.say(ctx, messages.activated)
	}

	return s.modelTurn(ctx)
}

func (s *ChatSession) modelTurn(ctx context.Context) error {
	history, err := s.conversation.Read(ctx, s.userID)
	if err != nil {
		return err
	}

	technical := []ModelExchange{}
	seen := map[string]bool{}
	summaryDisplayed := false

	for range s.maxRounds {
		reply, err := s.model.Respond(ctx, history, technical)
		if err != nil {
			return s.ui.Write(err.Error())
		}

		if len(reply.Calls) == 0 {
			pending, err := s.tools.ConfirmationPending(ctx)
			if err != nil {
				return err
			}
			if summaryDisplayed && pending {
				return nil
			}

			return s.say(ctx, reply.Text)
		}

		for _, call := range reply.Calls {
			if seen[call.ID] {
				return s.ui.Write("OpenAI repeated a tool call identifier.")
			}
		}

		technical = append(technical, ModelExchange{Output: reply.Output})
		for _, call := range reply.Calls {
			seen[call.ID] = true
			result := s.tools.Execute(ctx, call.Name, call.Arguments)
			exchange := &technical[len(technical)-1]
			exchange.Results = append(exchange.Results, ToolOutput{CallID: call.ID, Result: result})

			if result.OK && call.Name == "prepare_activation" {
				activation := result.Result.(ActivationSummary)
				if err := s.say(ctx, activation.Summary); err != nil {
					return err
				}

				if err := s.tools.RecordSummaryDisplayed(ctx, activation.Summary); err != nil {
					return err
				}

				s.activation = activationText{language: activation.Language}
				summaryDisplayed = true
			}

			if !result.OK && result.Error.Code == "call_limit" {
				return s.say(ctx, "Tool call limit reached. Please send another message.")
			}
		}
	}

	return s.say(ctx, "Model tool round limit reached. Please send another message.")
}
