package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/adapters/berlinflats"
	"apartbot/internal/domain"
	"apartbot/internal/repository"
	"apartbot/internal/service"
)

func TestTranslationPipelineRestartAndFallback(t *testing.T) {
	for _, tc := range []struct {
		name, summary, prompt, activation, notification, button, mapButton string
		fail                                                               bool
	}{
		{name: "saved translation", summary: "Pièces:", prompt: "Activer [yes/no]", activation: "Filtre activé.", notification: "🏠 2 pièces", button: "🔗 Voir annonce", mapButton: "🗺 Carte"},
		{name: "generation failure", fail: true, summary: "Rooms:", prompt: "Activate this filter? [yes/no", activation: "Filter activated.", notification: "🏠 2 rooms", button: "🔗 Listing", mapButton: "🗺 Map"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := testConfig(t)
			config.DatabaseURL = testDatabaseURL(t)
			config.TelegramToken = "123:test-token"
			ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
			defer cancel()

			var mu sync.Mutex
			var sent []string
			var markup, notificationText string
			var first *Application
			var modelCalls, translationCalls, polls, phase int
			delivered := make(chan struct{})
			var finish context.CancelFunc
			var transportErr error
			setTransport(t, func(request *http.Request) (*http.Response, error) {
				var body string
				switch {
				case strings.HasSuffix(request.URL.Path, "/getMe"):
					body = `{"ok":true,"result":{"id":123,"is_bot":true,"first_name":"Apartbot","username":"apartbot"}}`
				case strings.HasSuffix(request.URL.Path, "/getWebhookInfo"):
					body = `{"ok":true,"result":{"url":""}}`
				case strings.HasSuffix(request.URL.Path, "/getUpdates"):
					mu.Lock()
					polls++
					n, current := polls, phase
					mu.Unlock()
					if n != 1 {
						<-request.Context().Done()
						return nil, request.Context().Err()
					}
					if current == 1 {
						body = `{"ok":true,"result":[{"update_id":1,"message":{"message_id":1,"from":{"id":42},"chat":{"id":42,"type":"private"},"text":"ready"}},{"update_id":2,"message":{"message_id":2,"from":{"id":42},"chat":{"id":42,"type":"private"},"text":"yes"}},{"update_id":3,"message":{"message_id":3,"from":{"id":42},"chat":{"id":42,"type":"private"},"text":"/other"}}]}`
					} else {
						select {
						case <-delivered:
						case <-request.Context().Done():
							return nil, request.Context().Err()
						}
						body = `{"ok":true,"result":[{"update_id":4,"message":{"message_id":4,"from":{"id":42},"chat":{"id":42,"type":"private"},"text":"/other"}}]}`
					}
				case strings.HasSuffix(request.URL.Path, "/sendMessage"):
					if err := request.ParseMultipartForm(1 << 20); err != nil {
						return nil, err
					}
					defer func() { _ = request.MultipartForm.RemoveAll() }()
					text := request.FormValue("text")
					if strings.Contains(text, tc.prompt) {
						var count int
						err := first.db.QueryRow(request.Context(), "SELECT count(*) FROM filters WHERE state='active'").Scan(&count)
						if err != nil || count != 0 {
							mu.Lock()
							transportErr = fmt.Errorf("filter active before confirmation: count=%d: %v", count, err)
							mu.Unlock()
						}
					}
					mu.Lock()
					if request.FormValue("chat_id") != "42" {
						transportErr = errors.New("wrong recipient")
					}
					sent = append(sent, text)
					if request.FormValue("reply_markup") != "" {
						markup = request.FormValue("reply_markup")
						notificationText = text
						close(delivered)
					}
					stop := strings.HasPrefix(text, "Unknown command.")
					stopRun := finish
					mu.Unlock()
					if stop {
						stopRun()
					}
					body = `{"ok":true,"result":{"message_id":100,"chat":{"id":42,"type":"private"}}}`
				case request.URL.Host == "api.openai.com":
					var payload map[string]json.RawMessage
					if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
						return nil, err
					}
					mu.Lock()
					modelCalls++
					call := modelCalls
					isTranslation := len(payload["text"]) > 0
					if isTranslation {
						translationCalls++
					}
					mu.Unlock()
					switch {
					case isTranslation && tc.fail:
						return &http.Response{StatusCode: http.StatusBadRequest, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"unavailable","type":"invalid_request_error"}}`))}, nil
					case isTranslation:
						catalog := service.EnglishCatalog()
						catalog["rooms"], catalog["nRooms"], catalog["openListing"], catalog["openMap"] = "Pièces", "pièces", "Voir annonce", "Carte"
						catalog["prompt"], catalog["activated"] = "Activer [{yes}/{no}]", "Filtre activé."
						translated, _ := json.Marshal(catalog)
						reply, _ := json.Marshal(map[string]any{"status": "completed", "output": []any{map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": string(translated)}}}}})
						body = string(reply)
					case call == 1:
						body = `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Hello"}]}]}`
					case call == 2:
						body = `{"status":"completed","output":[{"type":"function_call","call_id":"prepare","name":"prepare_activation","arguments":"{\"language\":\"fr\"}"}]}`
					default:
						body = `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Hidden"}]}]}`
					}
				default:
					return nil, fmt.Errorf("unexpected HTTP request: %s", request.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})

			phase = 1
			firstCtx, stopFirst := context.WithCancel(ctx)
			finish = stopFirst
			var err error
			first, err = NewApplication(firstCtx, config)
			if err != nil {
				t.Fatal(err)
			}
			first.account = waitingRunner{}
			if err := first.Run(firstCtx); err != nil {
				t.Fatal(err)
			}
			user, err := repository.NewPostgresUserRepository(first.db).GetByTelegramID(ctx, "42")
			if err != nil {
				t.Fatal(err)
			}
			active, err := repository.NewPostgresFilterRepository(first.db).ReadActive(ctx, user.ID)
			if err != nil || active.NotificationLanguage != "fr" {
				t.Fatal("active filter not saved", active, err)
			}
			var count int
			if err := first.db.QueryRow(ctx, "SELECT count(*) FROM translations WHERE language='fr'").Scan(&count); err != nil {
				t.Fatal(err)
			}
			if (count == 1) == tc.fail {
				t.Fatal("unexpected saved translation count", count)
			}
			first.Close()

			mu.Lock()
			firstMessages := strings.Join(sent, "\n")
			initialCalls := translationCalls
			phase, polls = 2, 0
			secondCtx, stopSecond := context.WithCancel(ctx)
			finish = stopSecond
			mu.Unlock()
			if !strings.Contains(firstMessages, tc.summary) || !strings.Contains(firstMessages, tc.prompt) || !strings.Contains(firstMessages, tc.activation) || initialCalls != 1 {
				t.Fatal("dialogue did not use expected catalog", firstMessages, initialCalls)
			}

			second, err := NewApplication(secondCtx, config)
			if err != nil {
				t.Fatal(err)
			}
			defer second.Close()
			second.account = waitingRunner{}
			translations, err := newTranslations(config, repository.NewPostgresTranslationRepository(second.db))
			if err != nil {
				t.Fatal(err)
			}
			if err := translations.Load(ctx); err != nil {
				t.Fatal(err)
			}
			source := domain.SourceMessage{ID: uuid.New(), AccountID: 7, Source: "user:42", MessageID: 1, SentAt: time.Now(), Payload: []byte(`{}`), Text: "Long term: 2 rooms for €950 flat offering at Prenzlauer Berg, Berlin. https://www.immobilienscout24.de/expose/123"}
			if err := repository.NewPostgresSourceRepository(second.db).SaveMessage(ctx, source); err != nil {
				t.Fatal(err)
			}
			pipeline := sourcePipeline{
				listings: service.NewListingProcessor(repository.NewPostgresListingRepository(second.db), map[string]service.ListingParser{"berlinflatsbot": berlinflats.Parser{}}, rand.Reader),
				matching: service.NewMatchingProcessor(repository.NewPostgresMatchingRepository(second.db), rand.Reader, translations),
			}
			if err := pipeline.Process(ctx, "berlinflatsbot", 7, "user:42"); err != nil {
				t.Fatal(err)
			}
			if err := second.Run(secondCtx); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			notification, buttons, calls, sendErr := notificationText, markup, translationCalls, transportErr
			mu.Unlock()
			if sendErr != nil || calls != initialCalls || !strings.Contains(notification, tc.notification) || !strings.Contains(buttons, tc.button) || !strings.Contains(buttons, tc.mapButton) {
				t.Fatal("delivery did not use saved catalog or fallback", notification, buttons, calls, sendErr)
			}
			var status string
			if err := second.db.QueryRow(ctx, "SELECT status FROM listing_notifications").Scan(&status); err != nil || status != "sent" {
				t.Fatal("delivery not recorded", status, err)
			}
		})
	}
}
