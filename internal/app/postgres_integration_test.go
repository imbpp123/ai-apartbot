package app

import (
	"context"
	"encoding/json"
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

	"apartbot/internal/domain"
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

func TestApplicationUsesPostgres(t *testing.T) {
	config := testConfig(t)
	config.DatabaseURL = testDatabaseURL(t)
	calls := 0
	setTransport(t, func(*http.Request) (*http.Response, error) {
		calls++
		body := `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Ready"}]}]}`
		switch calls {
		case 1:
			body = `{"status":"completed","output":[{"type":"function_call","call_id":"save","name":"save_filter","arguments":"{\"price\":{\"max\":900}}"}]}`
		case 2:
			body = `{"status":"completed","output":[{"type":"function_call","call_id":"prepare","name":"prepare_activation","arguments":"{\"language\":\"en\"}"}]}`
		}

		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})

	var output strings.Builder
	application, err := NewApplication(t.Context(), config, strings.NewReader("hello\nyes\n/exit\n"), &output)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(application.Close)
	if _, ok := application.users.(*repository.PostgresUserRepository); !ok || application.db == nil {
		t.Fatal("application did not select PostgreSQL repositories")
	}

	if err := application.Run(t.Context()); err != nil || calls != 3 || !strings.Contains(output.String(), "Filter activated.") {
		t.Fatal("PostgreSQL dialogue failed", calls, output.String(), err)
	}

	application.Close()
	if err := application.db.Ping(t.Context()); err == nil {
		t.Fatal("application did not close its database pool")
	}

	conn, err := pgx.Connect(t.Context(), config.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	var userID string
	var telegramMissing bool
	if err := conn.QueryRow(t.Context(), "SELECT id, telegram_id IS NULL FROM users").Scan(&userID, &telegramMissing); err != nil || !telegramMissing {
		t.Fatal("console user was not saved", err)
	}

	var editable, active int
	if err := conn.QueryRow(t.Context(), "SELECT max(price_max) FILTER (WHERE state = 'editable'), max(price_max) FILTER (WHERE state = 'active') FROM filters WHERE user_id = $1", userID).Scan(&editable, &active); err != nil || editable != 900 || active != 900 {
		t.Fatal("editable or active filter was not saved", editable, active, err)
	}

	var count int
	if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM messages WHERE user_id = $1", userID).Scan(&count); err != nil || count != 4 {
		t.Fatal("dialogue history was not saved", count, err)
	}

	second, err := NewApplication(t.Context(), config, strings.NewReader("/exit\n"), io.Discard)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(second.Close)
	if err := second.Run(t.Context()); err != nil {
		t.Fatal(err)
	}

	second.Close()
	if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM users").Scan(&count); err != nil || count != 2 {
		t.Fatal("new console session did not create a separate persisted user", count, err)
	}

	if _, err := conn.Exec(t.Context(), "UPDATE filters SET price_max = 1200 WHERE user_id = $1 AND state = 'editable'", userID); err != nil {
		t.Fatal(err)
	}

	resumeCalls := 0
	setTransport(t, func(request *http.Request) (*http.Response, error) {
		resumeCalls++
		var body struct {
			Input []struct {
				Role, Content, Type, Output string
			}
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}

		response := `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Resumed"}]}]}`
		switch resumeCalls {
		case 1:
			if len(body.Input) != 5 || body.Input[0].Content != "hello" || body.Input[1].Role != "assistant" || body.Input[2].Content != "yes" || body.Input[3].Content != "Filter activated." || body.Input[4].Content != "continue" {
				t.Fatal("resumed model request did not include the saved history", body.Input)
			}

			response = `{"status":"completed","output":[{"type":"function_call","call_id":"read","name":"read_filter","arguments":"{}"}]}`
		case 2:
			var result struct {
				OK     bool
				Result struct {
					Editable, Active domain.ApartmentFilter
				}
			}
			if err := json.Unmarshal([]byte(body.Input[len(body.Input)-1].Output), &result); err != nil || !result.OK || result.Result.Editable.Price == nil || result.Result.Editable.Price.Max == nil || *result.Result.Editable.Price.Max != 1200 || result.Result.Active.Price == nil || result.Result.Active.Price.Max == nil || *result.Result.Active.Price.Max != 900 {
				t.Fatal("resumed session did not load both saved filters", result, err)
			}

			response = `{"status":"completed","output":[{"type":"function_call","call_id":"activate","name":"activate_filter","arguments":"{}"}]}`
		case 3:
			var result struct {
				OK    bool
				Error struct{ Code string }
			}
			if err := json.Unmarshal([]byte(body.Input[len(body.Input)-1].Output), &result); err != nil || result.OK || result.Error.Code != "permission_denied" {
				t.Fatal("resumed session reused activation permission", result, err)
			}
		default:
			t.Fatal("unexpected resumed model call")
		}

		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
	})
	config.UserID = uuid.MustParse(userID)
	output.Reset()
	resumed, err := NewApplication(t.Context(), config, strings.NewReader("continue\n/exit\n"), &output)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(resumed.Close)
	if err := resumed.Run(t.Context()); err != nil || resumeCalls != 3 || !strings.Contains(output.String(), "User ID: "+userID) || !strings.Contains(output.String(), "Resumed") {
		t.Fatal("resume failed", resumeCalls, output.String(), err)
	}

	resumed.Close()
	if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM users").Scan(&count); err != nil || count != 2 {
		t.Fatal("resume created another user", count, err)
	}

	if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM messages WHERE user_id = $1", userID).Scan(&count); err != nil || count != 6 {
		t.Fatal("resume did not append to the existing history", count, err)
	}

	if err := conn.QueryRow(t.Context(), "SELECT price_max FROM filters WHERE user_id = $1 AND state = 'active'", userID).Scan(&active); err != nil || active != 900 {
		t.Fatal("resume changed the active filter without permission", active, err)
	}
}

func TestApplicationRejectsMissingPostgresUser(t *testing.T) {
	config := testConfig(t)
	config.DatabaseURL = testDatabaseURL(t)
	config.UserID = uuid.New()
	var output strings.Builder
	application, err := NewApplication(t.Context(), config, strings.NewReader("/exit\n"), &output)
	if !errors.Is(err, domain.ErrUserNotFound) || application != nil || output.Len() != 0 {
		t.Fatal("missing user was accepted", err)
	}

	conn, err := pgx.Connect(t.Context(), config.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	var count int
	if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM users").Scan(&count); err != nil || count != 0 {
		t.Fatal("missing user lookup created a new user", count, err)
	}
}

func TestTelegramApplicationRegistersFirstMessage(t *testing.T) {
	config := testConfig(t)
	config.DatabaseURL = testDatabaseURL(t)
	config.Telegram = true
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
			{"update_id":2,"message":{"message_id":2,"from":{"id":42},"chat":{"id":42,"type":"private"},"text":"ready"}},
			{"update_id":3,"message":{"message_id":3,"from":{"id":42},"chat":{"id":42,"type":"private"},"text":"yes"}},
			{"update_id":4,"message":{"message_id":4,"from":{"id":42},"chat":{"id":42,"type":"private"},"text":"/exit"}}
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
			if strings.HasPrefix(text, "Goodbye") {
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
				body = `{"status":"completed","output":[{"type":"function_call","call_id":"save","name":"save_filter","arguments":"{\"price\":{\"max\":900}}"}]}`
			case 2:
				body = `{"status":"completed","output":[{"type":"function_call","call_id":"prepare","name":"prepare_activation","arguments":"{\"language\":\"en\"}"}]}`
			}
		default:
			return nil, errors.New("unexpected HTTP request")
		}

		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})

	application, err := NewApplication(ctx, config, strings.NewReader(""), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	if application.session != nil || application.telegram == nil {
		t.Fatal("Telegram mode created a console session")
	}
	if err := application.Run(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if transportErr != nil || modelCalls != 3 || len(sent) != 5 || !strings.HasPrefix(sent[0], "Hi!") || sent[3] != "Filter activated." || strings.Contains(strings.Join(sent, ""), "Hidden") {
		t.Fatal("Telegram dialogue failed", modelCalls, sent, transportErr)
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
	history, err := repository.NewPostgresConversationRepository(application.db).Read(t.Context(), user.ID)
	if err != nil || len(history) != 4 || history[0].Content != "ready" || history[3].Content != "Filter activated." {
		t.Fatal("Telegram history was not saved", history, err)
	}
	var count int
	if err := application.db.QueryRow(t.Context(), "SELECT count(*) FROM users").Scan(&count); err != nil || count != 1 {
		t.Fatal("Telegram startup created an unused console user", count, err)
	}
}
