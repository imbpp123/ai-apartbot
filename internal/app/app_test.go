package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/adapters/telegrambot"
	"apartbot/internal/domain"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func setTransport(t *testing.T, transport roundTripFunc) {
	t.Helper()
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previous })
}

func TestNewApplicationInvalidConfig(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Config)
	}{
		{"TELEGRAM_SOURCE_CHATS", func(c *Config) { c.TelegramAccount.SourceChats = "bad, " }},
		{"TELEGRAM_API_ID", func(c *Config) { c.TelegramAccount.APIID = 0 }},
		{"TELEGRAM_API_HASH", func(c *Config) { c.TelegramAccount.APIHash = " " }},
		{"TELEGRAM_SESSION_PATH", func(c *Config) { c.TelegramAccount.SessionPath = " " }},
		{"TELEGRAM_BOT_TOKEN", func(c *Config) { c.TelegramToken = " " }},
		{"APARTBOT_MAX_CONCURRENT_TURNS", func(c *Config) { c.MaxConcurrentTurns = 0 }},
		{"APARTBOT_USER_QUEUE_SIZE", func(c *Config) { c.UserQueueSize = 0 }},
		{"OPENAI_API_KEY", func(c *Config) { c.APIKey = " " }},
		{"OPENAI_MODEL", func(c *Config) { c.Model = " " }},
		{"DATABASE_URL", func(c *Config) { c.DatabaseURL = " " }},
		{"OPENAI_REQUEST_TIMEOUT", func(c *Config) { c.RequestTimeout = 0 }},
		{"OPENAI_MAX_RETRIES", func(c *Config) { c.MaxRetries = -1 }},
		{"OPENAI_MAX_OUTPUT_TOKENS", func(c *Config) { c.MaxOutputTokens = 0 }},
		{"APARTBOT_MAX_TOOL_CALLS", func(c *Config) { c.MaxToolCalls = 0 }},
		{"APARTBOT_MAX_MODEL_ROUNDS", func(c *Config) { c.MaxModelRounds = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := testConfig(t)
			tc.change(&config)

			application, err := NewApplication(t.Context(), config)
			if err == nil || application != nil || !strings.Contains(err.Error(), tc.name) {
				t.Fatal("invalid injected configuration was not rejected", err)
			}
		})
	}
}

func TestApplicationRequestSettings(t *testing.T) {
	for _, tc := range []struct {
		name     string
		retries  int
		failures int
		calls    int
		want     string
	}{
		{"no retries", 0, 1, 1, "temporarily unavailable"},
		{"retry success", 2, 2, 3, "Answer"},
		{"retry limit", 2, 3, 3, "temporarily unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("OPENAI_API_KEY", "unused-key")
			config := testConfig(t)
			config.APIKey, config.Model = " injected-key ", " injected-model "
			config.RequestTimeout, config.MaxRetries, config.MaxOutputTokens = 17*time.Second, tc.retries, 1234
			calls := 0

			setTransport(t, func(request *http.Request) (*http.Response, error) {
				calls++
				if request.Header.Get("Authorization") != "Bearer injected-key" || request.Header.Get("X-Stainless-Timeout") != "17" {
					t.Fatal("injected credentials or timeout were not applied")
				}

				var body struct {
					Model           string `json:"model"`
					MaxOutputTokens int    `json:"max_output_tokens"`
				}
				if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}

				if body.Model != "injected-model" || body.MaxOutputTokens != 1234 {
					t.Fatal("injected model settings were not applied")
				}

				status := http.StatusOK
				bodyText := `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Answer"}]}]}`
				if calls <= tc.failures {
					status, bodyText = http.StatusInternalServerError, `{"error":{"message":"test failure"}}`
				}

				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}, "Retry-After-Ms": {"1"}}, Body: io.NopCloser(strings.NewReader(bodyText))}, nil
			})

			var out bytes.Buffer
			application, err := newTestDialogue(t, config, &out)
			if err != nil {
				t.Fatal(err)
			}

			if err := application.Handle(t.Context(), "hello", ""); err != nil {
				t.Fatal(err)
			}

			if calls != tc.calls || !strings.Contains(out.String(), tc.want) {
				t.Fatal(calls, out.String())
			}
		})
	}
}

func TestApplicationToolLimits(t *testing.T) {
	for _, tc := range []struct {
		name          string
		tools, rounds int
		calls         int
		want          string
	}{
		{"tool limit", 1, 4, 2, "Tool call limit reached"},
		{"round limit", 4, 1, 1, "Model tool round limit reached"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := testConfig(t)
			config.MaxToolCalls, config.MaxModelRounds = tc.tools, tc.rounds
			calls := 0

			setTransport(t, func(*http.Request) (*http.Response, error) {
				calls++
				body := fmt.Sprintf(`{"status":"completed","output":[{"type":"function_call","call_id":"call-%d","name":"read_filter","arguments":"{}"}]}`, calls)
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})

			var out bytes.Buffer
			application, err := newTestDialogue(t, config, &out)
			if err != nil {
				t.Fatal(err)
			}

			if err := application.Handle(t.Context(), "hello", ""); err != nil {
				t.Fatal(err)
			}

			if calls != tc.calls || !strings.Contains(out.String(), tc.want) {
				t.Fatal(calls, out.String())
			}
		})
	}
}

func TestNewApplicationDatabaseErrors(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		t.Run(fmt.Sprintf("invalid=%v", invalid), func(t *testing.T) {
			config := testConfig(t)
			config.DatabaseURL = "postgresql://user:private-password@127.0.0.1:1/db?sslmode=disable"
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			cancel()
			want := "cannot connect to PostgreSQL"
			if invalid {
				config.DatabaseURL = "postgresql://user:private-password@localhost:bad/db"
				want = "DATABASE_URL must be a valid PostgreSQL connection string"
			}

			application, err := NewApplication(ctx, config)
			if err == nil || application != nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "private-password") {
				t.Fatal("database startup failure was ignored or exposed credentials", err)
			}
		})
	}
}

type writerOutput struct {
	writer io.Writer
}

func (o writerOutput) Write(_ context.Context, text string) error {
	_, err := fmt.Fprintln(o.writer, text)
	return err
}

func newTestDialogue(t *testing.T, config Config, output io.Writer) (telegrambot.Dialogue, error) {
	t.Helper()
	factory, err := newDialogueFactory(config, &filterStoreStub{}, &conversationStoreStub{}, nil)
	if err != nil {
		return nil, err
	}

	return factory.New(domain.User{ID: uuid.MustParse("00000000-0000-4000-8000-000000000001")}, writerOutput{output})
}
