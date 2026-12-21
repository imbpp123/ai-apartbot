package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type replyRecorder struct {
	output, prompts []string
	writeError      bool
	// cancelOnWrite makes Write cancel the context and fail, like a send
	// stopped by shutdown.
	cancelOnWrite bool
	cancel        context.CancelFunc
}

func (u *replyRecorder) Write(ctx context.Context, text string) error {
	if u.cancelOnWrite {
		u.cancel()
		return ctx.Err()
	}

	if u.writeError {
		return errors.New("write failed")
	}
	u.output = append(u.output, text)
	return nil
}

func (u *replyRecorder) contains(text string) bool {
	return strings.Contains(strings.Join(u.output, "\n"), text)
}

type scriptedModel struct {
	replies   []ModelReply
	failAt    int
	calls     int
	histories [][]domain.Message
	contexts  [][]ModelExchange
}

func (m *scriptedModel) Introduce(ctx context.Context, language string) (string, error) {
	reply, err := m.Respond(ctx, []domain.Message{{Role: domain.RoleUser, Content: language}}, nil)
	return reply.Text, err
}

func (m *scriptedModel) Respond(_ context.Context, history []domain.Message, technical []ModelExchange) (ModelReply, error) {
	m.calls++
	m.histories = append(m.histories, history)
	m.contexts = append(m.contexts, append([]ModelExchange(nil), technical...))

	if m.calls == m.failAt {
		return ModelReply{}, errors.New("OpenAI request failed. Please try again.")
	}

	if len(m.replies) == 0 {
		return ModelReply{Text: "Continue"}, nil
	}
	reply := m.replies[0]
	m.replies = m.replies[1:]

	return reply, nil
}

func toolReply(id, name, args string) ModelReply {
	raw, _ := json.Marshal(map[string]string{"type": "function_call", "call_id": id, "name": name, "arguments": args})
	return ModelReply{Calls: []ToolCall{{id, name, json.RawMessage(args)}}, Output: []json.RawMessage{raw}}
}

func runChat(t *testing.T, inputs []string, model *scriptedModel, maxCalls, maxRounds int) (*filterStoreStub, *ToolOrchestration, *conversationStoreStub, *replyRecorder) {
	t.Helper()
	r, _, tools := newTools(t, maxCalls)
	history := &conversationStoreStub{}
	ui := &replyRecorder{}
	session, err := NewDialogue(model, tools, history, ui, maxRounds)
	if err != nil {
		t.Fatal(err)
	}

	for _, text := range inputs {
		prompt, err := session.ConfirmationPrompt(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		ui.prompts = append(ui.prompts, prompt)
		if err := session.Handle(t.Context(), text, ""); err != nil {
			t.Fatal(err)
		}
	}
	prompt, err := session.ConfirmationPrompt(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ui.prompts = append(ui.prompts, prompt)

	return r, tools, history, ui
}

func TestChatCompleteActivation(t *testing.T) {
	m := &scriptedModel{replies: []ModelReply{toolReply("1", "save_filter", `{"rooms":{"min":2},"price":{"max":900}}`), toolReply("2", "prepare_activation", `{"language":"en"}`), {Text: "Model summary must be hidden"}}}
	r, _, history, ui := runChat(t, []string{"two rooms, ready", "YES"}, m, 6, 8)

	if readActive(t, r, testUserID) == nil || *readActive(t, r, testUserID).Price.Max != 900 || !ui.contains("Filter activated.") || ui.contains("must be hidden") {
		t.Fatal(ui.output)
	}

	if !strings.Contains(strings.Join(ui.prompts, ""), "Activate this filter?") {
		t.Fatal("confirmation not requested")
	}

	if m.calls != 3 || len(m.contexts[2]) != 2 {
		t.Fatal("wrong model loop")
	}

	for _, message := range readHistory(t, history, testUserID) {
		if strings.Contains(message.Content, "function_call") {
			t.Fatal("technical history leaked")
		}
	}
}

func TestChatRoomIntervalActivation(t *testing.T) {
	for _, tc := range []struct {
		language, request, answer, summary string
	}{
		{"ru", "от 2 до 3 комнат в Панкове на долгий срок до 2000, готово", "да", "Срок аренды: долгосрочная, без мебели\nКомнаты: от 2 включительно до 3 исключительно\nЦена (€/месяц): до (включительно) 2000\nЧасти районов: Pankow"},
		{"en", "2 to 3 rooms in Pankow, long term, up to 2000, ready", "yes", "Rental period: long-term (unfurnished)\nRooms: from 2 inclusive to 3 exclusive\nPrice (€/month): up to (inclusive) 2000\nLocalities: Pankow"},
		{"de", "2 bis unter 3 Zimmer in Pankow, langfristig, bis 2000, fertig", "ja", "Mietdauer: langfristig, unmöbliert\nZimmer: ab 2 einschließlich, unter 3\nPreis (€/Monat): bis (einschließlich) 2000\nOrtsteile: Pankow"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			model := &scriptedModel{replies: []ModelReply{
				toolReply("1", "read_filter", `{}`),
				toolReply("2", "save_filter", `{"rental_period":"long","rooms":{"min":2,"max":3},"price":{"max":2000},"location":["Pankow"]}`),
				toolReply("3", "prepare_activation", `{"language":"`+tc.language+`"}`),
				{Text: "Hidden"},
			}}
			store, _, history, ui := runChat(t, []string{tc.request, tc.answer}, model, 6, 8)
			want := domain.ApartmentFilter{
				RentalPeriod: stringPtr("long"),
				Rooms:        &domain.RoomFilter{Min: intPtr(2), Max: intPtr(3)},
				Price:        &domain.IntRange{Max: intPtr(2000)},
				Location:     []string{"Pankow"},
			}
			if !readEditable(t, store, testUserID).Equal(want) {
				t.Fatal("saved filter lost the room interval or other conditions")
			}

			active := readActive(t, store, testUserID)
			if active == nil || !active.Equal(want) || active.NotificationLanguage != tc.language {
				t.Fatal("activated filter differs from the room interval requirement")
			}

			if !slices.Contains(ui.output, tc.summary) || ui.contains("Hidden") {
				t.Fatal("room interval summary was not displayed", ui.output)
			}

			messages := readHistory(t, history, testUserID)
			if len(messages) < 2 || messages[1].Content != tc.summary {
				t.Fatal("room interval summary was not saved in history", messages)
			}
		})
	}
}

func TestChatLocalizedConfirmation(t *testing.T) {
	for _, tc := range []struct {
		language, answer, prompt, result string
		active                           bool
	}{
		{"ru", " ДА ", "Активировать этот фильтр? [да/нет, или введите изменения]: ", "Фильтр активирован.", true},
		{"ru", "НЕТ", "Активировать этот фильтр? [да/нет, или введите изменения]: ", "Фильтр не активирован. Вы можете изменить условия.", false},
		{"de", "JA", "Diesen Filter aktivieren? [ja/nein, oder Änderungen eingeben]: ", "Filter aktiviert.", true},
		{"de", "NEIN", "Diesen Filter aktivieren? [ja/nein, oder Änderungen eingeben]: ", "Filter nicht aktiviert. Sie können die Bedingungen ändern.", false},
	} {
		t.Run(tc.language+"/"+tc.answer, func(t *testing.T) {
			m := &scriptedModel{replies: []ModelReply{
				toolReply("1", "save_filter", `{"rental_period":"long","rooms":{"min":2},"price":{"max":2000},"location":["Marzahn"]}`),
				{Text: "Saved"},
				toolReply("2", "prepare_activation", `{"language":"`+tc.language+`"}`),
				{Text: "Model summary must be hidden"},
			}}
			r, _, history, ui := runChat(t, []string{"я ищу в бисдорфе долгосрочную до 2 тысячи от 65 квадратов и от 2 комнат", "вроде все", tc.answer}, m, 6, 8)

			if (readActive(t, r, testUserID) != nil) != tc.active || !ui.contains(tc.result) || ui.contains("must be hidden") {
				t.Fatal(ui.output)
			}

			if tc.active && !readActive(t, r, testUserID).Equal(readEditable(t, r, testUserID)) {
				t.Fatal("activated filter differs from the shown filter")
			}

			if len(ui.prompts) < 3 || ui.prompts[2] != tc.prompt || m.calls != 4 {
				t.Fatal("localized confirmation was not handled by the application", ui.prompts, m.calls)
			}

			want := (FilterSummary{language: tc.language}).Format(readEditable(t, r, testUserID))
			if ui.output[1] != want || readHistory(t, history, testUserID)[3].Content != want {
				t.Fatal("saved filter summary was not displayed and recorded", ui.output)
			}
		})
	}
}

func TestChatLocalizedChangesNeedNewConfirmation(t *testing.T) {
	for _, tc := range []struct {
		language, answer string
	}{
		{"ru", "да, но измени цену на 900"},
		{"de", "ja, aber ändere den Preis auf 900"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			m := &scriptedModel{replies: []ModelReply{
				toolReply("1", "prepare_activation", `{"language":"`+tc.language+`"}`),
				{Text: "Hidden"},
				toolReply("2", "save_filter", `{"price":{"max":900}}`),
				toolReply("3", "prepare_activation", `{"language":"`+tc.language+`"}`),
				{Text: "Hidden"},
			}}
			r, tools, _, ui := runChat(t, []string{"ready", tc.answer}, m, 6, 8)
			if readActive(t, r, testUserID) != nil || readEditable(t, r, testUserID).Price == nil || *readEditable(t, r, testUserID).Price.Max != 900 || !confirmationPending(t, tools) || m.calls != 5 {
				t.Fatal("changes must require a new confirmation", ui.output)
			}

			if len(ui.prompts) != 3 || ui.prompts[1] != ui.prompts[2] {
				t.Fatal("new confirmation question was not shown", ui.prompts)
			}
		})
	}
}

func TestChatLocalizedYesWithoutSummary(t *testing.T) {
	for _, answer := range []string{"да", "ja"} {
		m := &scriptedModel{}
		r, _, _, _ := runChat(t, []string{answer}, m, 6, 8)
		if readActive(t, r, testUserID) != nil || m.calls != 1 {
			t.Fatal("answer without a summary must go to the model")
		}
	}
}

func TestChatLocalizedSummaryOutputFailure(t *testing.T) {
	_, _, tools := newTools(t, 6)
	m := &scriptedModel{replies: []ModelReply{toolReply("1", "prepare_activation", `{"language":"ru"}`)}}
	ui := &replyRecorder{writeError: true}
	session, err := NewDialogue(m, tools, &conversationStoreStub{}, ui, 8)
	if err != nil {
		t.Fatal(err)
	}

	if session.handleMessage(context.Background(), "готово", "") == nil {
		t.Fatal("summary output failure was ignored")
	}

	if tools.ConfirmActivation(t.Context(), true) == nil {
		t.Fatal("failed summary output granted permission")
	}
}

func TestChatRefusalAndChanges(t *testing.T) {
	for _, answer := range []string{"no", "n", "yes, but change price to 800"} {
		t.Run(answer, func(t *testing.T) {
			m := &scriptedModel{replies: []ModelReply{toolReply("1", "prepare_activation", `{"language":"en"}`), {Text: "Ready"}, toolReply("2", "save_filter", `{"price":{"max":800}}`), toolReply("3", "prepare_activation", `{"language":"en"}`), {Text: "Ready"}}}
			r, _, _, ui := runChat(t, []string{"ready", answer}, m, 6, 8)

			if readActive(t, r, testUserID) != nil {
				t.Fatal("confirmation with changes activated filter")
			}

			if answer == "no" || answer == "n" {
				if m.calls != 2 || !ui.contains("not activated") {
					t.Fatal(ui.output)
				}
			} else {
				if readEditable(t, r, testUserID).Price == nil || m.calls != 5 {
					t.Fatal("changes not processed")
				}
			}
		})
	}
}

func TestChatModelCannotActivate(t *testing.T) {
	m := &scriptedModel{replies: []ModelReply{toolReply("1", "prepare_activation", `{"language":"en"}`), toolReply("2", "activate_filter", `{}`), {Text: "Ready"}}}
	r, _, _, ui := runChat(t, []string{"ready", "y"}, m, 6, 8)

	if readActive(t, r, testUserID) == nil || !ui.contains("Filter activated.") {
		t.Fatal(ui.output)
	}

	if result := m.contexts[2][1].Results[0]; result.CallID != "2" || result.Result.Error.Code != "permission_denied" {
		t.Fatal("model activation was allowed")
	}
}

func TestChatCommandsAndPlainYes(t *testing.T) {
	m := &scriptedModel{}
	_, _, history, ui := runChat(t, []string{"", "/other", "yes"}, m, 6, 8)

	if m.calls != 1 || len(readHistory(t, history, testUserID)) != 2 || !ui.contains("Please enter") || !ui.contains("Unknown command") {
		t.Fatal(ui.output)
	}
}

func TestChatErrorsKeepChangesAndHistory(t *testing.T) {
	m := &scriptedModel{failAt: 2, replies: []ModelReply{toolReply("1", "save_filter", `{"price":{"max":900}}`), {Text: "Recovered"}}}
	r, _, history, ui := runChat(t, []string{"set price", "retry"}, m, 6, 8)

	if readEditable(t, r, testUserID).Price == nil || !ui.contains("temporarily unavailable") || !ui.contains("Recovered") || len(readHistory(t, history, testUserID)) != 3 {
		t.Fatal(ui.output, readHistory(t, history, testUserID))
	}

	if len(m.contexts[2]) != 0 {
		t.Fatal("previous technical context retained")
	}
}

func TestChatBudgetsAndRepeatedIDs(t *testing.T) {
	for _, tc := range []struct {
		name          string
		calls, rounds int
		replies       []ModelReply
		want          string
	}{
		{"rounds", 6, 1, []ModelReply{toolReply("1", "read_filter", `{}`)}, "round limit"},
		{"calls", 1, 8, []ModelReply{toolReply("1", "read_filter", `{}`), toolReply("2", "read_filter", `{}`)}, "Tool call limit"},
		{"repeated", 6, 8, []ModelReply{toolReply("1", "save_filter", `{"price":{"max":900}}`), toolReply("1", "save_filter", `{"price":{"max":800}}`)}, "repeated a tool call"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scriptedModel{replies: tc.replies}
			r, _, _, ui := runChat(t, []string{"hello"}, m, tc.calls, tc.rounds)

			if !ui.contains(tc.want) {
				t.Fatal(ui.output)
			}

			if tc.name == "repeated" && *readEditable(t, r, testUserID).Price.Max != 900 {
				t.Fatal("repeated side effect")
			}
		})
	}
}

func TestChatNewQuestionAfterSummary(t *testing.T) {
	m := &scriptedModel{replies: []ModelReply{toolReply("1", "prepare_activation", `{"language":"en"}`), {Text: "Hidden"}, {Text: "All localities are included."}}}
	_, _, _, ui := runChat(t, []string{"ready", "which localities?"}, m, 6, 8)

	if !ui.contains("All localities are included.") {
		t.Fatal(ui.output)
	}
}

func TestChatOutputFailureDoesNotGrantPermission(t *testing.T) {
	_, _, tools := newTools(t, 6)
	history := &conversationStoreStub{}
	ui := &replyRecorder{writeError: true}
	m := &scriptedModel{}
	session, err := NewDialogue(m, tools, history, ui, 8)
	if err != nil {
		t.Fatal(err)
	}

	if session.say(t.Context(), "summary") == nil {
		t.Fatal("output failure ignored")
	}

	if _, err := NewDialogue(m, tools, history, ui, 0); err == nil {
		t.Fatal("invalid round limit")
	}

	ui.writeError = false
	prepare(t, tools)
	ui.writeError = true

	if session.say(t.Context(), "summary") == nil || len(readHistory(t, history, testUserID)) != 0 || tools.ConfirmActivation(t.Context(), true) == nil {
		t.Fatal("failed output recorded")
	}
}

func TestChatRejectsEmptyMessages(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		agent      bool
	}{
		{"empty user", "", false},
		{"blank user", " \n", false},
		{"empty agent", "", true},
		{"blank agent", " \n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, tools := newTools(t, 6)
			history := &conversationStoreStub{}
			model := &scriptedModel{}
			ui := &replyRecorder{}
			session, err := NewDialogue(model, tools, history, ui, 8)
			if err != nil {
				t.Fatal(err)
			}

			if tc.agent {
				err = session.say(t.Context(), tc.text)
			} else {
				err = session.handleMessage(context.Background(), tc.text, "")
			}
			if err == nil {
				t.Fatal("empty message accepted")
			}

			if len(readHistory(t, history, testUserID)) != 0 || len(ui.output) != 0 || model.calls != 0 {
				t.Fatal("empty message changed the conversation")
			}
		})
	}
}

type failingConversation struct{}

func (failingConversation) Append(context.Context, uuid.UUID, domain.Message) error {
	return errors.New("history write failed")
}

func (failingConversation) Read(context.Context, uuid.UUID) ([]domain.Message, error) {
	return nil, nil
}

func TestChatUsesConversationInterface(t *testing.T) {
	_, _, tools := newTools(t, 6)
	model := &scriptedModel{}
	ui := &replyRecorder{}
	session, err := NewDialogue(model, tools, failingConversation{}, ui, 8)
	if err != nil {
		t.Fatal(err)
	}

	if err := session.Handle(t.Context(), "hello", ""); err == nil || err.Error() != "history write failed" {
		t.Fatalf("repository error was lost: %v", err)
	}

	if model.calls != 0 {
		t.Fatal("model called after history write failed")
	}
}

type readFailingConversation struct {
	conversationStoreStub
	err error
}

func (s *readFailingConversation) Read(context.Context, uuid.UUID) ([]domain.Message, error) {
	return nil, s.err
}

func TestChatStopsOnHistoryReadFailure(t *testing.T) {
	_, _, tools := newTools(t, 6)
	want := errors.New("history read failed")
	history := &readFailingConversation{err: want}
	model := &scriptedModel{}
	ui := &replyRecorder{}
	session, err := NewDialogue(model, tools, history, ui, 8)
	if err != nil {
		t.Fatal(err)
	}

	if err := session.Handle(t.Context(), "hello", ""); !errors.Is(err, want) || model.calls != 0 {
		t.Fatal("history error was lost or model called without history", err)
	}

	if messages := readHistory(t, &history.conversationStoreStub, testUserID); len(messages) != 1 || messages[0].Content != "hello" {
		t.Fatal("accepted user message was lost", messages)
	}
}

func TestChatSessionsKeepUserDataAndPermissionSeparate(t *testing.T) {
	filters := &filterStoreStub{}
	history := &conversationStoreStub{}
	ids := []uuid.UUID{testUserID, uuid.MustParse("00000000-0000-4000-8000-000000000002")}
	models := []*scriptedModel{
		{replies: []ModelReply{
			toolReply("1", "save_filter", `{"price":{"max":900}}`),
			toolReply("2", "prepare_activation", `{"language":"en"}`),
			{Text: "Hidden"},
		}},
		{replies: []ModelReply{
			toolReply("1", "activate_filter", `{}`),
			toolReply("2", "save_filter", `{"price":{"max":1200}}`),
			toolReply("3", "prepare_activation", `{"language":"en"}`),
			{Text: "Hidden"},
		}},
	}
	sessions := make([]*ChatSession, len(ids))
	for i, id := range ids {
		tools, err := NewToolOrchestration(newFilterService(t, filters, id), &PermissionGuard{}, 6)
		if err != nil {
			t.Fatal(err)
		}

		sessions[i], err = NewDialogue(models[i], tools, history, &replyRecorder{}, 8)
		if err != nil {
			t.Fatal(err)
		}
	}

	if err := sessions[0].handleMessage(context.Background(), "first user ready", ""); err != nil {
		t.Fatal(err)
	}

	if err := sessions[1].handleMessage(context.Background(), "yes", ""); err != nil {
		t.Fatal(err)
	}

	denied := models[1].contexts[1][0].Results[0].Result
	if denied.OK || denied.Error.Code != "permission_denied" || readActive(t, filters, ids[1]) != nil {
		t.Fatal("another user's summary granted permission")
	}

	if *readEditable(t, filters, ids[0]).Price.Max != 900 || *readEditable(t, filters, ids[1]).Price.Max != 1200 {
		t.Fatal("user filters were mixed")
	}

	for i, model := range models {
		want := []domain.Message{{Role: domain.RoleUser, Content: "first user ready"}}
		if i == 1 {
			want[0].Content = "yes"
		}

		for _, got := range model.histories {
			if !slices.Equal(got, want) {
				t.Fatalf("model received another user's history: %+v", got)
			}
		}
	}

	secondHistory := readHistory(t, history, ids[1])
	if err := sessions[0].handleMessage(context.Background(), "yes", ""); err != nil {
		t.Fatal(err)
	}

	active := readActive(t, filters, ids[0])
	if active == nil || *active.Price.Max != 900 || readActive(t, filters, ids[1]) != nil {
		t.Fatal("confirmation activated another user's filter")
	}

	if !confirmationPending(t, sessions[1].tools) || !slices.Equal(readHistory(t, history, ids[1]), secondHistory) {
		t.Fatal("confirmation changed another user's state")
	}

	if err := sessions[1].handleMessage(context.Background(), "no", ""); err != nil {
		t.Fatal(err)
	}

	if readActive(t, filters, ids[1]) != nil || !readActive(t, filters, ids[0]).Equal(*active) {
		t.Fatal("refusal changed another user's active filter")
	}

	if models[0].calls != 3 || models[1].calls != 4 {
		t.Fatal("confirmation was sent to the model")
	}
}

func TestChatKeepsReplyParagraphs(t *testing.T) {
	text := "Сохранено: 1 комната, до 1500 евро в месяц.\n\nХотите добавить или изменить что-нибудь ещё?"
	model := &scriptedModel{replies: []ModelReply{{Text: text}}}
	_, _, history, ui := runChat(t, []string{"one room, up to 1500"}, model, 6, 8)
	if !slices.Contains(ui.output, text) {
		t.Fatal("paragraph breaks changed in the reply", ui.output)
	}
	messages := readHistory(t, history, testUserID)
	if len(messages) != 2 || messages[1].Role != domain.RoleAgent || messages[1].Content != text {
		t.Fatal("paragraph breaks changed in saved history", messages)
	}
}
