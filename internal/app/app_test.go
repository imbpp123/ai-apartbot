package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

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
		{"user ID", func(c *Config) { c.UserID = uuid.MustParse("00000000-0000-1000-8000-000000000001") }},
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

			application, err := NewApplication(t.Context(), config, strings.NewReader("/exit\n"), io.Discard)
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
		{"no retries", 0, 1, 1, "OpenAI request failed"},
		{"retry success", 2, 2, 3, "Answer"},
		{"retry limit", 2, 3, 3, "OpenAI request failed"},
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
			application, err := newTestApplication(t, config, strings.NewReader("hello\n/exit\n"), &out)
			if err != nil {
				t.Fatal(err)
			}

			if err := application.Run(context.Background()); err != nil {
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
			application, err := newTestApplication(t, config, strings.NewReader("hello\n/exit\n"), &out)
			if err != nil {
				t.Fatal(err)
			}

			if err := application.Run(context.Background()); err != nil {
				t.Fatal(err)
			}

			if calls != tc.calls || !strings.Contains(out.String(), tc.want) {
				t.Fatal(calls, out.String())
			}
		})
	}
}

type userStore struct {
	userStoreStub
	created     []domain.User
	err         error
	lookupError error
}

func (s *userStore) Create(ctx context.Context, user domain.User) error {
	if s.err != nil {
		return s.err
	}

	if err := s.userStoreStub.Create(ctx, user); err != nil {
		return err
	}

	s.created = append(s.created, user)
	return nil
}

func (s *userStore) Get(ctx context.Context, id uuid.UUID) (domain.User, error) {
	if s.lookupError != nil {
		return domain.User{}, s.lookupError
	}

	return s.userStoreStub.Get(ctx, id)
}

type checkedInput struct {
	reader io.Reader
	check  func()
}

func (r checkedInput) Read(data []byte) (int, error) {
	r.check()
	return r.reader.Read(data)
}

func TestApplicationCreatesUserBeforeInput(t *testing.T) {
	var ids []uuid.UUID
	for _, value := range []byte{0, 1} {
		users := &userStore{}
		input := checkedInput{reader: strings.NewReader("/exit\n"), check: func() {
			if len(users.created) != 1 {
				t.Error("input read before user creation")
			}
		}}
		application, err := newApplication(t.Context(), testConfig(t), input, io.Discard, users, &filterStoreStub{}, &conversationStoreStub{}, bytes.NewReader(bytes.Repeat([]byte{value}, 16)))
		if err != nil {
			t.Fatal(err)
		}

		user := users.created[len(users.created)-1]
		ids = append(ids, user.ID)
		if err := user.Validate(); err != nil {
			t.Fatal(err)
		}

		if saved, err := application.users.Get(t.Context(), user.ID); err != nil || saved != user {
			t.Fatal("application did not keep the user repository")
		}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		if err := application.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}

	if ids[0] == ids[1] {
		t.Fatal("application reused the previous user")
	}
}

func TestApplicationUserCreationFailure(t *testing.T) {
	storageError := errors.New("storage failed")
	for _, tc := range []struct {
		name   string
		random io.Reader
		users  *userStore
		want   error
	}{
		{"random", bytes.NewReader(nil), &userStore{}, io.EOF},
		{"storage", bytes.NewReader(make([]byte, 16)), &userStore{err: storageError}, storageError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := checkedInput{reader: strings.NewReader("hello\n"), check: func() {
				t.Error("input read after user creation failed")
			}}
			setTransport(t, func(*http.Request) (*http.Response, error) {
				t.Error("model called after user creation failed")
				return nil, errors.New("unexpected request")
			})

			var output bytes.Buffer
			application, err := newApplication(t.Context(), testConfig(t), input, &output, tc.users, &filterStoreStub{}, &conversationStoreStub{}, tc.random)
			if !errors.Is(err, tc.want) || application != nil || output.Len() != 0 || len(tc.users.created) != 0 {
				t.Fatalf("user creation failure was ignored: application %v, error %v", application, err)
			}
		})
	}
}

func newTestApplication(t *testing.T, config Config, input io.Reader, output io.Writer) (*Application, error) {
	t.Helper()
	return newApplication(t.Context(), config, input, output, &userStoreStub{}, &filterStoreStub{}, &conversationStoreStub{}, bytes.NewReader(make([]byte, 16)))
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

			application, err := NewApplication(ctx, config, strings.NewReader("/exit\n"), io.Discard)
			if err == nil || application != nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "private-password") {
				t.Fatal("database startup failure was ignored or exposed credentials", err)
			}
		})
	}
}

func TestApplicationSelectsExistingUser(t *testing.T) {
	config := testConfig(t)
	config.UserID = uuid.MustParse("00000000-0000-4000-8000-000000000001")
	user := domain.User{ID: config.UserID, TelegramID: "12345"}
	users := &userStore{userStoreStub: userStoreStub{users: map[uuid.UUID]domain.User{user.ID: user}}}
	var output bytes.Buffer
	input := checkedInput{reader: strings.NewReader("/exit\n"), check: func() {
		if len(users.created) != 0 {
			t.Error("resume created another user")
		}
	}}
	application, err := newApplication(t.Context(), config, input, &output, users, &filterStoreStub{}, &conversationStoreStub{}, bytes.NewReader(nil))
	if err != nil {
		t.Fatal(err)
	}

	if err := application.Run(t.Context()); err != nil || !strings.Contains(output.String(), "User ID: "+user.ID.String()) {
		t.Fatal("resumed session did not use the selected ID", output.String(), err)
	}

	if len(users.users) != 1 || len(users.created) != 0 || users.users[user.ID] != user {
		t.Fatal("resume changed the existing user")
	}
}

func TestApplicationUserLookupFailure(t *testing.T) {
	want := errors.New("lookup failed")
	for _, failure := range []error{nil, want, context.Canceled} {
		config := testConfig(t)
		config.UserID = uuid.MustParse("00000000-0000-4000-8000-000000000001")
		users := &userStore{lookupError: failure}
		input := checkedInput{reader: strings.NewReader("/exit\n"), check: func() { t.Error("input read after lookup failed") }}
		var output bytes.Buffer
		application, err := newApplication(t.Context(), config, input, &output, users, &filterStoreStub{}, &conversationStoreStub{}, bytes.NewReader(make([]byte, 16)))
		if err == nil || application != nil || len(users.created) != 0 || len(users.users) != 0 || output.Len() != 0 {
			t.Fatal("failed lookup created a user or started a session", err)
		}

		if failure != nil && !errors.Is(err, failure) {
			t.Fatal("lookup error was lost", err)
		}
		if failure == nil && !errors.Is(err, domain.ErrUserNotFound) {
			t.Fatal("missing user was not reported", err)
		}
	}
}
