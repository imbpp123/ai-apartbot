package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"apartbot/internal/repository"
	"apartbot/migrations"
)

func testDatabaseURL(t *testing.T) string {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL application tests")
	}

	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		t.Fatal("TEST_DATABASE_URL must be a PostgreSQL URL")
	}

	admin, err := pgx.Connect(t.Context(), raw)
	if err != nil {
		t.Fatal("cannot connect to test PostgreSQL")
	}

	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	schema := "application_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	config, err := pgx.ParseConfig(parsed.String())
	if err != nil {
		t.Fatal("invalid scoped test database URL")
	}

	db := stdlib.OpenDB(*config)
	defer func() { _ = db.Close() }()
	provider, err := migrations.NewProvider(db)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}

	return parsed.String()
}

func TestTelegramApplicationRegistersFirstMessage(t *testing.T) {
	config := testConfig(t)
	config.DatabaseURL = testDatabaseURL(t)
	config.TelegramToken = "123:test-token"
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var mu sync.Mutex
	polls := 0
	modelCalls := 0
	var sent []string
	var transportErr error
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
			body = `{"ok":true,"result":[
			{"update_id":2,"message":{"message_id":2,"from":{"id":42},"chat":{"id":42,"type":"private"},"text":"2.5 rooms, below 900 euros. Ready to activate."}},
			{"update_id":3,"message":{"message_id":3,"from":{"id":42},"chat":{"id":42,"type":"private"},"text":"/start"}},
			{"update_id":4,"message":{"message_id":4,"from":{"id":42},"chat":{"id":42,"type":"private"},"text":"yes"}},
			{"update_id":5,"message":{"message_id":5,"from":{"id":42},"chat":{"id":42,"type":"private"},"text":"/other"}}
			]}`
		case strings.HasSuffix(request.URL.Path, "/sendMessage"):
			if err := request.ParseMultipartForm(1 << 20); err != nil {
				return nil, err
			}
			defer func() { _ = request.MultipartForm.RemoveAll() }()
			mu.Lock()
			if request.FormValue("chat_id") != "42" {
				transportErr = errors.New("reply sent to the wrong chat")
			}
			text := request.FormValue("text")
			sent = append(sent, text)
			mu.Unlock()
			body = `{"ok":true,"result":{"message_id":100,"chat":{"id":42,"type":"private"}}}`
			if strings.HasPrefix(text, "Unknown command.") {
				cancel()
			}
		case request.URL.Host == "api.openai.com":
			mu.Lock()
			modelCalls++
			call := modelCalls
			mu.Unlock()
			body = `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Hidden"}]}]}`
			switch call {
			case 1:
				body = `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Hi! Generated introduction."}]}]}`
			case 2:
				body = `{"status":"completed","output":[{"type":"function_call","call_id":"save","name":"save_filter","arguments":"{\"rooms\":{\"exact\":2.5},\"price\":{\"max\":900}}"}]}`
			case 3:
				body = `{"status":"completed","output":[{"type":"function_call","call_id":"prepare","name":"prepare_activation","arguments":"{\"language\":\"en\"}"}]}`
			}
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
	if application.telegram == nil {
		t.Fatal("Telegram runtime was not created")
	}
	if err := application.Run(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if transportErr != nil || modelCalls != 4 || len(sent) != 6 || !strings.HasPrefix(sent[0], "Hi!") || sent[3] != sent[0] || sent[4] != "Filter activated." || strings.Contains(strings.Join(sent, ""), "Hidden") {
		t.Fatal("Telegram dialogue failed", modelCalls, sent, transportErr)
	}
	if !strings.Contains(sent[1], "\nRooms: 2.5\n") {
		t.Fatal("Telegram summary lost the exact room count", sent[1])
	}

	users := repository.NewPostgresUserRepository(application.db)
	user, err := users.GetByTelegramID(t.Context(), "42")
	if err != nil {
		t.Fatal(err)
	}
	active, err := repository.NewPostgresFilterRepository(application.db).ReadActive(t.Context(), user.ID)
	if err != nil || active.Price == nil || *active.Price.Max != 900 {
		t.Fatal("Telegram filter was not saved", active, err)
	}
	if active.Rooms == nil || active.Rooms.Exact == nil || *active.Rooms.Exact != 2.5 {
		t.Fatal("Telegram activation lost the exact room count")
	}
	history, err := repository.NewPostgresConversationRepository(application.db).Read(t.Context(), user.ID)
	if err != nil || len(history) != 6 || history[0].Content != sent[0] || history[1].Content != "2.5 rooms, below 900 euros. Ready to activate." || history[3].Content != sent[0] || history[5].Content != "Filter activated." {
		t.Fatal("Telegram history was not saved", history, err)
	}
	var count int
	if err := application.db.QueryRow(t.Context(), "SELECT count(*) FROM users").Scan(&count); err != nil || count != 1 {
		t.Fatal("Telegram startup created an unused user", count, err)
	}
}
