package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"apartbot/internal/domain"
	"github.com/google/uuid"
)

type replyOutput struct {
	texts  []string
	failAt int
	ctx    context.Context
}

func (o *replyOutput) Write(ctx context.Context, text string) error {
	o.ctx = ctx
	o.texts = append(o.texts, text)
	if len(o.texts) == o.failAt {
		return errors.New("partial delivery")
	}

	return nil
}

func TestDialogueActivation(t *testing.T) {
	store, _, tools := newTools(t, 6)
	model := &scriptedModel{replies: []ModelReply{toolReply("prepare", "prepare_activation", `{"language":"ru"}`), {Text: "Hidden"}}}
	output := &replyOutput{}
	session, err := NewDialogue(model, tools, &conversationStoreStub{}, output, 8)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Handle(t.Context(), "готово"); err != nil {
		t.Fatal(err)
	}

	prompt, err := session.ConfirmationPrompt(t.Context())
	if err != nil || !strings.Contains(prompt, "Активировать") || output.ctx != t.Context() || len(output.texts) != 1 {
		t.Fatal("dialogue lost the output context or confirmation", prompt, err, output)
	}
	if err := session.Handle(t.Context(), "да"); err != nil || readActive(t, store, testUserID) == nil {
		t.Fatal("dialogue did not activate the filter", err)
	}

	if prompt, err := session.ConfirmationPrompt(t.Context()); err != nil || prompt != "" {
		t.Fatal("confirmation was not consumed", prompt, err)
	}
}

func TestDialogueFailedDeliveryAndStorage(t *testing.T) {
	for _, historyFailure := range []bool{false, true} {
		store, _, tools := newTools(t, 6)
		model := &scriptedModel{replies: []ModelReply{toolReply("prepare", "prepare_activation", `{"language":"en"}`)}}
		output := &replyOutput{failAt: 1}
		var history ConversationStore = &conversationStoreStub{}
		if historyFailure {
			output.failAt = 0
			history = &agentFailingHistory{}
		}

		session, err := NewDialogue(model, tools, history, output, 8)
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Handle(t.Context(), "ready"); err == nil {
			t.Fatal("failed summary was accepted")
		}
		if err := tools.ConfirmActivation(t.Context(), true); err == nil || readActive(t, store, testUserID) != nil {
			t.Fatal("failed summary granted activation permission")
		}
	}
}

type agentFailingHistory struct {
	conversationStoreStub
}

func (h *agentFailingHistory) Append(ctx context.Context, id uuid.UUID, message domain.Message) error {
	if message.Role == domain.RoleAgent {
		return errors.New("storage failed")
	}

	return h.conversationStoreStub.Append(ctx, id, message)
}

func TestDialogueRejectsConsoleRunAndInvalidLimit(t *testing.T) {
	_, _, tools := newTools(t, 6)
	if _, err := NewDialogue(&scriptedModel{}, tools, &conversationStoreStub{}, &replyOutput{}, 0); err == nil {
		t.Fatal("invalid round limit accepted")
	}
	session, err := NewDialogue(&scriptedModel{}, tools, &conversationStoreStub{}, &replyOutput{}, 8)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Run(t.Context()); err == nil {
		t.Fatal("input-free dialogue started a console loop")
	}
}

func TestDialogueActivationOfferNeedsSummaryAndSeparateConfirmation(t *testing.T) {
	for _, tc := range []struct {
		language, invitation, request, confirmation string
	}{
		{"ru", "Сохранено: 1 комната, до 900 евро в месяц.\n\nХотите что-нибудь добавить или изменить? Если всё готово, напишите «активировать».", "активировать", "да"},
		{"en", "Saved: 1 room, up to 900 euros per month.\n\nWould you like to add or change anything? If everything is ready, say 'activate'.", "activate", "yes"},
		{"de", "Gespeichert: 1 Zimmer, bis 900 Euro im Monat.\n\nMöchten Sie etwas ergänzen oder ändern? Wenn alles passt, schreiben Sie „aktivieren“.", "aktivieren", "ja"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			store, _, tools := newTools(t, 6)
			model := &scriptedModel{replies: []ModelReply{
				toolReply("save", "save_filter", `{"rooms":{"min":1,"max":1},"price":{"max":900}}`),
				{Text: tc.invitation},
				toolReply("prepare", "prepare_activation", `{"language":"`+tc.language+`"}`),
				{Text: "Hidden"},
			}}
			output := &replyOutput{}
			session, err := NewDialogue(model, tools, &conversationStoreStub{}, output, 8)
			if err != nil {
				t.Fatal(err)
			}
			if err := session.Handle(t.Context(), "1 room, up to 900 euros"); err != nil {
				t.Fatal(err)
			}
			if len(output.texts) != 1 || output.texts[0] != tc.invitation || readActive(t, store, testUserID) != nil {
				t.Fatal("activation offer changed the active filter", output.texts)
			}
			if prompt, err := session.ConfirmationPrompt(t.Context()); err != nil || prompt != "" {
				t.Fatal("offer was treated as a displayed summary", prompt, err)
			}

			if err := session.Handle(t.Context(), tc.request); err != nil {
				t.Fatal(err)
			}
			want := (FilterSummary{language: tc.language}).Format(readEditable(t, store, testUserID))
			if len(output.texts) != 2 || output.texts[1] != want || readActive(t, store, testUserID) != nil {
				t.Fatal("request skipped the filter summary or activated without confirmation", output.texts)
			}
			if prompt, err := session.ConfirmationPrompt(t.Context()); err != nil || prompt == "" {
				t.Fatal("summary did not request confirmation", prompt, err)
			}

			if err := session.Handle(t.Context(), tc.confirmation); err != nil {
				t.Fatal(err)
			}
			active := readActive(t, store, testUserID)
			if active == nil || !active.Equal(readEditable(t, store, testUserID)) || model.calls != 4 {
				t.Fatal("separate confirmation did not activate the saved filter", active, model.calls)
			}
		})
	}
}
