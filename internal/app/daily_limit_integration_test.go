package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"apartbot/internal/repository"
	"apartbot/internal/service"
)

func TestTelegramApplicationDailyMessageLimit(t *testing.T) {
	config := testConfig(t)
	config.DatabaseURL = testDatabaseURL(t)
	config.TelegramToken = "123:test-token"
	config.StadtUndLand = false
	// All 23 updates arrive in one poll, so the queue must hold them.
	config.UserQueueSize = 32
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	var updates []string
	for i := 1; i <= 22; i++ {
		updates = append(updates, fmt.Sprintf(`{"update_id":%d,"message":{"message_id":%d,"from":{"id":42,"language_code":"en"},"chat":{"id":42,"type":"private"},"text":"message %d"}}`, i, i, i))
	}

	updates = append(updates, `{"update_id":23,"message":{"message_id":23,"from":{"id":42},"chat":{"id":42,"type":"private"},"text":"/other"}}`)
	var mu sync.Mutex
	polls := 0
	modelCalls := 0
	var sent []string
	setTransport(t, func(request *http.Request) (*http.Response, error) {
		body := ""
		switch {
		case strings.HasSuffix(request.URL.Path, "/getMe"):
			body = `{"ok":true,"result":{"id":123,"is_bot":true,"first_name":"Apartbot","username":"apartbot"}}`
		case strings.HasSuffix(request.URL.Path, "/getWebhookInfo"):
			body = `{"ok":true,"result":{"url":""}}`
		case strings.HasSuffix(request.URL.Path, "/getUpdates"):
			mu.Lock()
			polls++
			first := polls == 1
			mu.Unlock()
			if !first {
				<-request.Context().Done()
				return nil, request.Context().Err()
			}

			body = `{"ok":true,"result":[` + strings.Join(updates, ",") + `]}`
		case strings.HasSuffix(request.URL.Path, "/sendMessage"):
			if err := request.ParseMultipartForm(1 << 20); err != nil {
				return nil, err
			}

			defer func() { _ = request.MultipartForm.RemoveAll() }()
			text := request.FormValue("text")
			mu.Lock()
			sent = append(sent, text)
			mu.Unlock()
			body = `{"ok":true,"result":{"message_id":100,"chat":{"id":42,"type":"private"}}}`
			if strings.HasPrefix(text, "Unknown command.") {
				cancel()
			}
		case request.URL.Host == "api.openai.com":
			mu.Lock()
			modelCalls++
			mu.Unlock()
			body = `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Answer"}]}]}`
		default:
			return nil, errors.New("unexpected HTTP request")
		}

		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})

	application, err := NewApplication(ctx, config)
	if err != nil {
		t.Fatal(err)
	}

	defer application.Close()
	application.account = waitingRunner{}
	if err := application.Run(ctx); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	// One OpenAI call makes the introduction of the new user; 20 calls answer messages.
	if modelCalls != 21 {
		t.Fatal("wrong number of model calls", modelCalls)
	}

	notice := service.EnglishCatalog()["userLimit"]
	if len(sent) != 23 || sent[21] != notice || !strings.HasPrefix(sent[22], "Unknown command.") || strings.Count(strings.Join(sent, "\n"), notice) != 1 {
		t.Fatal("21st message did not get one notice and 22nd was not silent", len(sent), sent)
	}

	user, err := repository.NewPostgresUserRepository(application.db).GetByTelegramID(t.Context(), "42")
	if err != nil {
		t.Fatal(err)
	}

	var turns int
	var notified bool
	if err := application.db.QueryRow(t.Context(), "SELECT turns, notified FROM ai_user_daily_usage WHERE user_id = $1", user.ID).Scan(&turns, &notified); err != nil || turns != 20 || !notified {
		t.Fatal("usage was not stored", turns, notified, err)
	}
}
