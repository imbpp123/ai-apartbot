package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"apartbot/internal/domain"
	"apartbot/internal/repository"
)

type fakeUI struct {
	input           []string
	output, prompts []string
	writeError      bool
}

func (u *fakeUI) Read(_ context.Context, prompt string) (string, error) {
	u.prompts = append(u.prompts, prompt)

	if len(u.input) == 0 {
		return "", io.EOF
	}

	text := u.input[0]
	u.input = u.input[1:]

	return text, nil
}

func (u *fakeUI) Write(text string) error {
	if u.writeError {
		return errors.New("write failed")
	}
	u.output = append(u.output, text)
	return nil
}

func (u *fakeUI) contains(text string) bool {
	return strings.Contains(strings.Join(u.output, "\n"), text)
}

type scriptedModel struct {
	replies   []ModelReply
	failAt    int
	calls     int
	histories [][]domain.Message
	contexts  [][]ModelExchange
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

func runChat(t *testing.T, inputs []string, model *scriptedModel, maxCalls, maxRounds int) (*repository.InMemoryFilterRepository, *ToolOrchestration, *repository.InMemoryConversationRepository, *fakeUI) {
	t.Helper()
	r, _, tools := newTools(t, maxCalls)
	history := &repository.InMemoryConversationRepository{}
	ui := &fakeUI{input: inputs}
	session, err := NewChatSession(model, tools, history, ui, maxRounds)
	if err != nil {
		t.Fatal(err)
	}

	if err := session.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	return r, tools, history, ui
}

func TestChatCompleteActivation(t *testing.T) {
	m := &scriptedModel{replies: []ModelReply{toolReply("1", "save_filter", `{"rooms":{"min":2},"price":{"max":900}}`), toolReply("2", "prepare_activation", `{"language":"en"}`), {Text: "Model summary must be hidden"}}}
	r, _, history, ui := runChat(t, []string{"two rooms, ready", "YES", "/exit"}, m, 6, 8)

	if r.ReadActive() == nil || *r.ReadActive().Price.Max != 900 || !ui.contains("Filter activated.") || ui.contains("must be hidden") {
		t.Fatal(ui.output)
	}

	if !strings.Contains(strings.Join(ui.prompts, ""), "Activate this filter?") {
		t.Fatal("confirmation not requested")
	}

	if m.calls != 3 || len(m.contexts[2]) != 2 {
		t.Fatal("wrong model loop")
	}

	for _, message := range history.Read() {
		if strings.Contains(message.Content, "function_call") {
			t.Fatal("technical history leaked")
		}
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
				toolReply("1", "save_filter", `{"rental_period":"long","rooms":{"min":2},"price":{"max":2000},"space":{"min":65},"location":["Marzahn-Hellersdorf"]}`),
				{Text: "Saved"},
				toolReply("2", "prepare_activation", `{"language":"`+tc.language+`"}`),
				{Text: "Model summary must be hidden"},
			}}
			r, _, history, ui := runChat(t, []string{"я ищу в бисдорфе долгосрочную до 2 тысячи от 65 квадратов и от 2 комнат", "вроде все", tc.answer}, m, 6, 8)

			if (r.ReadActive() != nil) != tc.active || !ui.contains(tc.result) || ui.contains("must be hidden") {
				t.Fatal(ui.output)
			}

			if tc.active && !r.ReadActive().Equal(r.ReadEditable()) {
				t.Fatal("activated filter differs from the shown filter")
			}

			if len(ui.prompts) < 3 || ui.prompts[2] != tc.prompt || m.calls != 4 {
				t.Fatal("localized confirmation was not handled by the application", ui.prompts, m.calls)
			}

			want := (FilterSummary{language: tc.language}).Format(r.ReadEditable())
			if ui.output[2] != want || history.Read()[3].Content != want {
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
			if r.ReadActive() != nil || r.ReadEditable().Price == nil || *r.ReadEditable().Price.Max != 900 || !tools.ConfirmationPending() || m.calls != 5 {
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
		if r.ReadActive() != nil || m.calls != 1 {
			t.Fatal("answer without a summary must go to the model")
		}
	}
}

func TestChatLocalizedSummaryOutputFailure(t *testing.T) {
	_, _, tools := newTools(t, 6)
	m := &scriptedModel{replies: []ModelReply{toolReply("1", "prepare_activation", `{"language":"ru"}`)}}
	ui := &fakeUI{writeError: true}
	session, err := NewChatSession(m, tools, &repository.InMemoryConversationRepository{}, ui, 8)
	if err != nil {
		t.Fatal(err)
	}

	if session.handleMessage(context.Background(), "готово") == nil {
		t.Fatal("summary output failure was ignored")
	}

	if tools.ConfirmActivation(true) == nil {
		t.Fatal("failed summary output granted permission")
	}
}

func TestChatRefusalAndChanges(t *testing.T) {
	for _, answer := range []string{"no", "n", "yes, but change price to 800"} {
		t.Run(answer, func(t *testing.T) {
			m := &scriptedModel{replies: []ModelReply{toolReply("1", "prepare_activation", `{"language":"en"}`), {Text: "Ready"}, toolReply("2", "save_filter", `{"price":{"max":800}}`), toolReply("3", "prepare_activation", `{"language":"en"}`), {Text: "Ready"}}}
			r, _, _, ui := runChat(t, []string{"ready", answer, "/exit"}, m, 6, 8)

			if r.ReadActive() != nil {
				t.Fatal("confirmation with changes activated filter")
			}

			if answer == "no" || answer == "n" {
				if m.calls != 2 || !ui.contains("not activated") {
					t.Fatal(ui.output)
				}
			} else {
				if r.ReadEditable().Price == nil || m.calls != 5 {
					t.Fatal("changes not processed")
				}
			}
		})
	}
}

func TestChatModelCannotActivate(t *testing.T) {
	m := &scriptedModel{replies: []ModelReply{toolReply("1", "prepare_activation", `{"language":"en"}`), toolReply("2", "activate_filter", `{}`), {Text: "Ready"}}}
	r, _, _, ui := runChat(t, []string{"ready", "y"}, m, 6, 8)

	if r.ReadActive() == nil || !ui.contains("Filter activated.") {
		t.Fatal(ui.output)
	}

	if result := m.contexts[2][1].Results[0]; result.CallID != "2" || result.Result.Error.Code != "permission_denied" {
		t.Fatal("model activation was allowed")
	}
}

func TestChatCommandsAndPlainYes(t *testing.T) {
	m := &scriptedModel{}
	_, _, history, ui := runChat(t, []string{"/help", "", "/other", "yes", "/exit"}, m, 6, 8)

	if m.calls != 1 || len(history.Read()) != 2 || !ui.contains("Please enter") || !ui.contains("Unknown command") || !ui.contains("Goodbye.") {
		t.Fatal(ui.output)
	}
}

func TestChatErrorsKeepChangesAndHistory(t *testing.T) {
	m := &scriptedModel{failAt: 2, replies: []ModelReply{toolReply("1", "save_filter", `{"price":{"max":900}}`), {Text: "Recovered"}}}
	r, _, history, ui := runChat(t, []string{"set price", "retry"}, m, 6, 8)

	if r.ReadEditable().Price == nil || !ui.contains("request failed") || !ui.contains("Recovered") || len(history.Read()) != 3 {
		t.Fatal(ui.output, history.Read())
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

			if tc.name == "repeated" && *r.ReadEditable().Price.Max != 900 {
				t.Fatal("repeated side effect")
			}
		})
	}
}

func TestChatNewQuestionAfterSummary(t *testing.T) {
	m := &scriptedModel{replies: []ModelReply{toolReply("1", "prepare_activation", `{"language":"en"}`), {Text: "Hidden"}, {Text: "All districts are included."}}}
	_, _, _, ui := runChat(t, []string{"ready", "which districts?"}, m, 6, 8)

	if !ui.contains("All districts are included.") {
		t.Fatal(ui.output)
	}
}

func TestChatOutputFailureDoesNotGrantPermission(t *testing.T) {
	_, _, tools := newTools(t, 6)
	history := &repository.InMemoryConversationRepository{}
	ui := &fakeUI{writeError: true}
	m := &scriptedModel{}
	session, err := NewChatSession(m, tools, history, ui, 8)
	if err != nil {
		t.Fatal(err)
	}

	if session.Run(context.Background()) == nil {
		t.Fatal("output failure ignored")
	}

	if _, err := NewChatSession(m, tools, history, ui, 0); err == nil {
		t.Fatal("invalid round limit")
	}

	ui.writeError = false
	prepare(t, tools)
	ui.writeError = true

	if session.say("summary") == nil || len(history.Read()) != 0 || tools.ConfirmActivation(true) == nil {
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
			history := &repository.InMemoryConversationRepository{}
			model := &scriptedModel{}
			ui := &fakeUI{}
			session, err := NewChatSession(model, tools, history, ui, 8)
			if err != nil {
				t.Fatal(err)
			}

			if tc.agent {
				err = session.say(tc.text)
			} else {
				err = session.handleMessage(context.Background(), tc.text)
			}
			if err == nil {
				t.Fatal("empty message accepted")
			}

			if len(history.Read()) != 0 || len(ui.output) != 0 || model.calls != 0 {
				t.Fatal("empty message changed the conversation")
			}
		})
	}
}

type failingConversation struct{}

func (failingConversation) Append(domain.Message) error { return errors.New("history write failed") }

func (failingConversation) Read() []domain.Message { return nil }

func TestChatUsesConversationInterface(t *testing.T) {
	_, _, tools := newTools(t, 6)
	model := &scriptedModel{}
	ui := &fakeUI{input: []string{"hello"}}
	session, err := NewChatSession(model, tools, failingConversation{}, ui, 8)
	if err != nil {
		t.Fatal(err)
	}

	if err := session.Run(context.Background()); err == nil || err.Error() != "history write failed" {
		t.Fatalf("repository error was lost: %v", err)
	}

	if model.calls != 0 {
		t.Fatal("model called after history write failed")
	}
}
