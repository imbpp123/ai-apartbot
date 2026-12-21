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
	if err := session.Handle(t.Context(), "готово", ""); err != nil {
		t.Fatal(err)
	}

	prompt, err := session.ConfirmationPrompt(t.Context())
	if err != nil || !strings.Contains(prompt, "Активировать") || output.ctx != t.Context() || len(output.texts) != 1 {
		t.Fatal("dialogue lost the output context or confirmation", prompt, err, output)
	}
	if err := session.Handle(t.Context(), "да", ""); err != nil || readActive(t, store, testUserID) == nil {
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
		if err := session.Handle(t.Context(), "ready", ""); err == nil {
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

func TestDialogueRejectsInvalidLimit(t *testing.T) {
	_, _, tools := newTools(t, 6)
	if _, err := NewDialogue(&scriptedModel{}, tools, &conversationStoreStub{}, &replyOutput{}, 0); err == nil {
		t.Fatal("invalid round limit accepted")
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
				toolReply("save", "save_filter", `{"rooms":{"exact":1},"price":{"max":900}}`),
				{Text: tc.invitation},
				toolReply("prepare", "prepare_activation", `{"language":"`+tc.language+`"}`),
				{Text: "Hidden"},
			}}
			output := &replyOutput{}
			session, err := NewDialogue(model, tools, &conversationStoreStub{}, output, 8)
			if err != nil {
				t.Fatal(err)
			}
			if err := session.Handle(t.Context(), "1 room, up to 900 euros", ""); err != nil {
				t.Fatal(err)
			}
			if len(output.texts) != 1 || output.texts[0] != tc.invitation || readActive(t, store, testUserID) != nil {
				t.Fatal("activation offer changed the active filter", output.texts)
			}
			if prompt, err := session.ConfirmationPrompt(t.Context()); err != nil || prompt != "" {
				t.Fatal("offer was treated as a displayed summary", prompt, err)
			}

			if err := session.Handle(t.Context(), tc.request, ""); err != nil {
				t.Fatal(err)
			}
			want := (FilterSummary{language: tc.language}).Format(readEditable(t, store, testUserID))
			if len(output.texts) != 2 || output.texts[1] != want || readActive(t, store, testUserID) != nil {
				t.Fatal("request skipped the filter summary or activated without confirmation", output.texts)
			}
			if prompt, err := session.ConfirmationPrompt(t.Context()); err != nil || prompt == "" {
				t.Fatal("summary did not request confirmation", prompt, err)
			}

			if err := session.Handle(t.Context(), tc.confirmation, ""); err != nil {
				t.Fatal(err)
			}
			active := readActive(t, store, testUserID)
			if active == nil || !active.Equal(readEditable(t, store, testUserID)) || model.calls != 4 {
				t.Fatal("separate confirmation did not activate the saved filter", active, model.calls)
			}

			if active.Rooms == nil || active.Rooms.Exact == nil || *active.Rooms.Exact != 1 {
				t.Fatal("activation lost the exact room count")
			}
		})
	}
}

func TestIntroductionKeepsPendingActivationAndHistory(t *testing.T) {
	store, _, tools := newTools(t, 6)
	model := &scriptedModel{replies: []ModelReply{
		toolReply("prepare", "prepare_activation", `{"language":"ru"}`),
		{Text: "Hidden"},
		{Text: "Привет!"},
	}}
	history := &conversationStoreStub{}
	output := &replyOutput{}
	session, err := NewDialogue(model, tools, history, output, 8)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Handle(t.Context(), "готово", ""); err != nil {
		t.Fatal(err)
	}
	before, err := session.ConfirmationPrompt(t.Context())
	if err != nil || before == "" {
		t.Fatal("missing confirmation", err)
	}
	if err := session.Introduce(t.Context(), "ru"); err != nil {
		t.Fatal(err)
	}
	after, err := session.ConfirmationPrompt(t.Context())
	if err != nil || after != before || readActive(t, store, testUserID) != nil {
		t.Fatal("introduction changed activation state", after, err)
	}
	messages := readHistory(t, history, testUserID)
	if len(messages) != 3 || messages[2].Role != domain.RoleAgent || messages[2].Content != "Привет!" {
		t.Fatal("introduction was not saved", messages)
	}
	if err := session.Handle(t.Context(), "да", ""); err != nil || readActive(t, store, testUserID) == nil || model.calls != 3 {
		t.Fatal("introduction lost confirmation permission", err)
	}
}

func TestIntroductionFailures(t *testing.T) {
	for _, stage := range []string{"model", "empty reply", "delivery", "history"} {
		t.Run(stage, func(t *testing.T) {
			_, _, tools := newTools(t, 6)
			model := &scriptedModel{replies: []ModelReply{{Text: "Hello"}}}
			history := &conversationStoreStub{}
			var conversation ConversationStore = history
			output := &replyOutput{}
			switch stage {
			case "model":
				model.failAt = 1
			case "empty reply":
				model.replies[0].Text = " "
			case "delivery":
				output.failAt = 1
			case "history":
				conversation = &agentFailingHistory{}
			}
			session, err := NewDialogue(model, tools, conversation, output, 8)
			if err != nil {
				t.Fatal(err)
			}
			if err := session.Introduce(t.Context(), "en"); err == nil {
				t.Fatal("introduction failure was ignored")
			}
			if len(readHistory(t, history, testUserID)) != 0 {
				t.Fatal("failed introduction was saved")
			}
		})
	}
}
