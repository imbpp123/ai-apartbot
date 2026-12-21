package telegrambot

import (
	"errors"
	"strings"
	"testing"

	"github.com/go-telegram/bot"
)

func TestStartIntroducesBotInAccountLanguage(t *testing.T) {
	for _, language := range []string{"ru", " RU-ru ", "de-DE", "en", "fr", ""} {
		t.Run(language, func(t *testing.T) {
			r, client, users, factory := newRuntime(t, 1, 1)
			worker := &chatWorker{}
			message := privateUpdate(1, 42, "/start payload").Message
			message.From.LanguageCode = language
			r.process(t.Context(), worker, message)
			if len(client.messages) != 1 || client.messages[0].chatID != 42 || users.registrations != 1 || len(factory.ids) != 1 {
				t.Fatal("start did not send one introduction", client.messages)
			}
			dialogue := worker.dialogue.(*dialogueStub)
			if len(dialogue.languages) != 1 || dialogue.languages[0] != language {
				t.Fatal("account language was not passed to the model", dialogue.languages)
			}

			dialogue.prompt = "Confirm this filter?"
			r.process(t.Context(), worker, message)
			if worker.dialogue != dialogue || dialogue.prompt != "Confirm this filter?" || len(factory.ids) != 1 || len(client.messages) != 2 || len(dialogue.languages) != 2 {
				t.Fatal("repeated start changed the session", client.messages)
			}
		})
	}
}

func TestFirstMessageIntroductionUsesAccountLanguage(t *testing.T) {
	r, client, users, _ := newRuntime(t, 1, 1)
	worker := &chatWorker{}
	message := privateUpdate(1, 42, "Ищу квартиру до 900 евро").Message
	message.From.LanguageCode = "ru"
	r.process(t.Context(), worker, message)
	if users.registrations != 1 || len(client.messages) != 2 || !strings.HasPrefix(client.messages[0].text, "Hi!") || client.messages[1].text != "Reply: Ищу квартиру до 900 евро" {
		t.Fatal("introduction replaced the first requirements", client.messages)
	}

	dialogue := worker.dialogue.(*dialogueStub)
	if len(dialogue.languages) != 1 || dialogue.languages[0] != "ru" {
		t.Fatal("first message lost the account language", dialogue.languages)
	}

	r.process(t.Context(), worker, privateUpdate(2, 42, "two rooms").Message)
	if len(client.messages) != 3 || client.messages[2].text != "Reply: two rooms" {
		t.Fatal("introduction repeated during the conversation", client.messages)
	}
}

func TestFailedIntroductionStopsFirstMessage(t *testing.T) {
	for _, failure := range []error{bot.ErrorForbidden, errors.New("network failed")} {
		r, client, users, factory := newRuntime(t, 1, 1)
		client.errors = []error{failure}
		worker := &chatWorker{}
		r.process(t.Context(), worker, privateUpdate(1, 42, "first requirements").Message)
		wantMessages := 2
		if errors.Is(failure, bot.ErrorForbidden) {
			wantMessages = 1
		}
		if users.registrations != 1 || len(factory.ids) != 1 || worker.dialogue != nil || len(client.messages) != wantMessages || !strings.HasPrefix(client.messages[0].text, "Hi!") || worker.blocked != errors.Is(failure, bot.ErrorForbidden) {
			t.Fatal("failed introduction continued the dialogue", client.messages, worker)
		}
	}
}

func TestIntroductionModelFailureStopsInput(t *testing.T) {
	r, client, _, _ := newRuntime(t, 1, 1)
	dialogue := &dialogueStub{introErr: errors.New("private model failure")}
	worker := &chatWorker{dialogue: dialogue}
	r.process(t.Context(), worker, privateUpdate(1, 42, "/start").Message)
	if worker.dialogue != nil || len(client.messages) != 1 || !strings.Contains(client.messages[0].text, "Request failed") {
		t.Fatal("model failure was ignored", client.messages)
	}
}

func TestMessageLanguageReachesDialogue(t *testing.T) {
	r, _, _, _ := newRuntime(t, 1, 1)
	worker := &chatWorker{}
	for i, language := range []string{"de", ""} {
		message := privateUpdate(int64(i+1), 42, "two rooms").Message
		message.From.LanguageCode = language
		r.process(t.Context(), worker, message)
	}

	dialogue := worker.dialogue.(*dialogueStub)
	if len(dialogue.handleLanguages) != 2 || dialogue.handleLanguages[0] != "de" || dialogue.handleLanguages[1] != "" {
		t.Fatal("message language did not reach the dialogue", dialogue.handleLanguages)
	}
}
