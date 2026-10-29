package telegrambot

import (
	"errors"
	"strings"
	"testing"

	"github.com/go-telegram/bot"
)

func TestStartIntroducesBotInAccountLanguage(t *testing.T) {
	for _, tc := range []struct {
		language string
		parts    []string
	}{
		{"ru", []string{"Привет!", "Берлине", "бюджет", "Например:", "подтвердить фильтр"}},
		{" RU-ru ", []string{"Привет!", "Берлине"}},
		{"de-DE", []string{"Hallo!", "Berlin", "Budget", "Zum Beispiel:", "bestätigen"}},
		{"en", []string{"Hi!", "Berlin", "budget", "For example:", "confirm the filter"}},
		{"fr", []string{"Hi!", "Berlin"}},
		{"", []string{"Hi!", "Berlin"}},
	} {
		t.Run(tc.language, func(t *testing.T) {
			r, client, users, factory := newRuntime(t, 1, 1)
			worker := &chatWorker{}
			message := privateUpdate(1, 42, "/start").Message
			message.From.LanguageCode = tc.language
			r.process(t.Context(), worker, message)
			if len(client.messages) != 1 || client.messages[0].chatID != 42 || users.registrations != 1 || len(factory.ids) != 1 {
				t.Fatal("start did not send one introduction", client.messages)
			}
			for _, part := range append(tc.parts, "/help", "/exit") {
				if !strings.Contains(client.messages[0].text, part) {
					t.Fatal("introduction missed useful information", part, client.messages[0].text)
				}
			}

			dialogue := worker.dialogue.(*dialogueStub)
			dialogue.prompt = "Confirm this filter?"
			r.process(t.Context(), worker, message)
			if worker.dialogue != dialogue || dialogue.prompt != "Confirm this filter?" || len(factory.ids) != 1 || len(client.messages) != 2 || client.messages[0] != client.messages[1] {
				t.Fatal("repeated start changed the session or introduction", client.messages)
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
	if users.registrations != 1 || len(client.messages) != 2 || !strings.HasPrefix(client.messages[0].text, "Привет!") || client.messages[1].text != "Reply: Ищу квартиру до 900 евро" {
		t.Fatal("introduction replaced the first requirements", client.messages)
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
		if users.registrations != 1 || len(factory.ids) != 1 || worker.dialogue != nil || len(client.messages) != 1 || !strings.HasPrefix(client.messages[0].text, "Hi!") || worker.blocked != errors.Is(failure, bot.ErrorForbidden) {
			t.Fatal("failed introduction continued the dialogue", client.messages, worker)
		}
	}
}
