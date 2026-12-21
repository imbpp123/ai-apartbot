package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

// unavailableText is shown when the model cannot answer. The cause is in the logs.
const unavailableText = "Wohnzilla is temporarily unavailable. Please try again later."

// releaseTimeout bounds the release of a limit notice that was not sent.
const releaseTimeout = 5 * time.Second

type ChatSession struct {
	userID       uuid.UUID
	model        Model
	tools        *ToolOrchestration
	conversation ConversationStore
	output       Output
	maxRounds    int
	activation   activationText
	limiter      *DailyLimiter
	catalogs     CatalogSource
	refused      bool
}

// CatalogSource gives the text catalog of a language.
type CatalogSource interface {
	Ensure(context.Context, string) (TextCatalog, error)
}

func (s *ChatSession) say(ctx context.Context, text string) error {
	message := domain.Message{Role: domain.RoleAgent, Content: text}
	if err := message.Validate(); err != nil {
		return err
	}

	if err := s.output.Write(ctx, text); err != nil {
		return err
	}

	return s.conversation.Append(ctx, s.userID, message)
}

func (s *ChatSession) handleMessage(ctx context.Context, text, language string) error {
	message := domain.Message{Role: domain.RoleUser, Content: text}
	if err := message.Validate(); err != nil {
		return err
	}

	s.tools.BeginTurn()
	approved, recognized := s.activation.confirmation(text)
	pending, err := s.tools.ConfirmationPending(ctx)
	if err != nil {
		return err
	}

	if pending && recognized {
		if err := s.conversation.Append(ctx, s.userID, message); err != nil {
			return err
		}

		messages := s.activation.messages()
		if err := s.tools.ConfirmActivation(ctx, approved); err != nil {
			return s.say(ctx, messages.failed+"Please try again.")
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

	allowed, err := s.checkLimit(ctx, language)
	if err != nil || !allowed {
		return err
	}

	if err := s.conversation.Append(ctx, s.userID, message); err != nil {
		return err
	}

	return s.modelTurn(ctx)
}

// checkLimit counts the message for the daily limit. A refused message is not
// stored, and the user gets at most one notice per day. A notice that cannot
// be sent is released, so the next refused message tries it again.
func (s *ChatSession) checkLimit(ctx context.Context, language string) (bool, error) {
	if s.limiter == nil {
		return true, nil
	}

	decision, err := s.limiter.Check(ctx, s.userID)
	if err != nil {
		return false, err
	}

	if decision.Outcome == domain.UsageAllowed {
		return true, nil
	}

	s.refused = true
	if !decision.Notify {
		return false, nil
	}

	key := "globalLimit"
	if decision.Outcome == domain.UsageUserLimit {
		key = "userLimit"
	}

	if err := s.output.Write(ctx, s.noticeCatalog(ctx, language)[key]); err != nil {
		// The send may fail because ctx was canceled, so release with a
		// context that outlives it.
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
		defer cancel()

		return false, errors.Join(err, s.limiter.ReleaseNotice(release, s.userID))
	}

	return false, nil
}

// noticeCatalog returns the catalog of the user's language, or English when
// the language is not valid or its catalog cannot be made.
func (s *ChatSession) noticeCatalog(ctx context.Context, language string) TextCatalog {
	language, err := NormalizeLanguage(language)
	if err != nil || s.catalogs == nil {
		language = "en"
	}

	if s.catalogs != nil {
		if catalog, err := s.catalogs.Ensure(ctx, language); err == nil && catalog["userLimit"] != "" && catalog["globalLimit"] != "" {
			return catalog
		}
	}

	return EnglishCatalog()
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
			return s.output.Write(ctx, unavailableText)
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
				return s.output.Write(ctx, "OpenAI repeated a tool call identifier.")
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

				s.activation = activationText{language: activation.Language, catalog: s.tools.service.catalog}
				summaryDisplayed = true
			}

			if !result.OK && result.Error.Code == "call_limit" {
				return s.say(ctx, "Tool call limit reached. Please send another message.")
			}
		}
	}

	return s.say(ctx, "Model tool round limit reached. Please send another message.")
}

// NewDialogue creates a session that handles one message at a time.
func NewDialogue(model Model, tools *ToolOrchestration, conversation ConversationStore, output Output, maxRounds int) (*ChatSession, error) {
	if maxRounds < 1 {
		return nil, fmt.Errorf("max_rounds must be positive")
	}

	return &ChatSession{userID: tools.service.userID, model: model, tools: tools, conversation: conversation, output: output, maxRounds: maxRounds}, nil
}

// Limit makes the session check the daily limit before each model turn.
// Notices use catalogs; nil catalogs means English.
func (s *ChatSession) Limit(limiter *DailyLimiter, catalogs CatalogSource) {
	s.limiter = limiter
	s.catalogs = catalogs
}

// Handle answers one user message. Language is the Telegram language code of
// the message and is used only for limit notices.
func (s *ChatSession) Handle(ctx context.Context, text, language string) error {
	s.refused = false
	text = strings.TrimSpace(text)

	switch {
	case text == "":
		return s.output.Write(ctx, "Please enter a message.")
	case strings.HasPrefix(text, "/"):
		return s.output.Write(ctx, "Unknown command. Please describe your apartment requirements.")
	default:
		return s.handleMessage(ctx, text, language)
	}
}

func (s *ChatSession) Introduce(ctx context.Context, language string) error {
	text, err := s.model.Introduce(ctx, language)
	if err != nil {
		return err
	}

	return s.say(ctx, text)
}

// ConfirmationPrompt returns the yes/no prompt when a filter waits for
// confirmation. After a refused message it returns nothing.
func (s *ChatSession) ConfirmationPrompt(ctx context.Context) (string, error) {
	if s.refused {
		return "", nil
	}

	pending, err := s.tools.ConfirmationPending(ctx)
	if err != nil || !pending {
		return "", err
	}

	return s.activation.messages().prompt, nil
}
