package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getsentry/sentry-go"
)

type testTransport struct {
	mu      sync.Mutex
	events  []*sentry.Event
	logs    []sentry.Log
	flushes int
	closed  bool
}

func (s *testTransport) Configure(sentry.ClientOptions) {}

func (s *testTransport) SendEvent(event *sentry.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(event.Logs) > 0 {
		s.logs = append(s.logs, event.Logs...)
	} else {
		s.events = append(s.events, event)
	}
}

func (s *testTransport) Flush(time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flushes++
	return false
}

func (s *testTransport) FlushWithContext(context.Context) bool {
	return s.Flush(0)
}

func (s *testTransport) Close() {
	s.closed = true
}

func testConfig() Config {
	return Config{DSN: "https://public@example.com/1", Environment: "verification", Version: "v1.2.3", Commit: "abc123"}
}

func TestSetupConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name string
		dsn  string
		env  string
		fail bool
	}{
		{"disabled", "", "invalid", false},
		{"invalid DSN", "private-secret", "production", true},
		{"invalid environment", "https://public@example.com/1", "private-secret", true},
		{"default environment", "https://public@example.com/1", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previousLogger, previousClient := slog.Default(), sentry.CurrentHub().Client()
			transport := &testTransport{}
			stop, err := setup(Config{DSN: tc.dsn, Environment: tc.env, Version: "dev"}, transport)
			if (err != nil) != tc.fail {
				t.Fatalf("unexpected setup error: %v", err)
			}
			if err != nil {
				if strings.Contains(err.Error(), "private-secret") {
					t.Fatal("configuration error contains private data")
				}
				return
			}
			if tc.dsn == "" && (slog.Default() != previousLogger || sentry.CurrentHub().Client() != previousClient) {
				t.Fatal("disabled monitoring changed global state")
			}
			stop()
			if tc.dsn != "" && (transport.flushes == 0 || !transport.closed) {
				t.Fatal("monitoring did not flush and close its transport")
			}
			if slog.Default() != previousLogger || sentry.CurrentHub().Client() != previousClient {
				t.Fatal("monitoring did not restore global state")
			}
		})
	}
}

func TestErrorCaptureAndForwarding(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	transport := &testTransport{}
	stop, err := setup(testConfig(), transport)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	slog.Info("normal log")
	slog.Warn("retry log")
	slog.With("token", "private-secret").WithGroup("request").Error("dialogue failed", "error", errors.New("private-secret"), "chat_id", 123)
	slog.Error("private-secret")
	if len(transport.events) != 2 {
		t.Fatalf("captured %d events", len(transport.events))
	}
	for i, event := range transport.events {
		want := "dialogue failed"
		if i == 1 {
			want = "Application error"
		}
		if event.Message != want || event.Release != "wohnzilla@v1.2.3" || event.Environment != "verification" || event.Tags["commit"] != "abc123" {
			t.Fatal("wrong event metadata", event.Message, event.Release, event.Environment, event.Tags)
		}
		payload, err := json.Marshal(event)
		if err != nil || bytes.Contains(payload, []byte("private-secret")) || bytes.Contains(payload, []byte("chat_id")) {
			t.Fatal("private log data escaped", err)
		}
		if event.Exception[0].Stacktrace == nil || len(event.Exception[0].Stacktrace.Frames) == 0 {
			t.Fatal("missing error stack")
		}
	}
	if !strings.Contains(logs.String(), "normal log") || !strings.Contains(logs.String(), "request") {
		t.Fatal("local logs were not forwarded")
	}
}

func TestPanicCaptureRemainsFatal(t *testing.T) {
	transport := &testTransport{}
	stop, err := setup(testConfig(), transport)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	value := errors.New("private-secret")
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		func() {
			defer Recover()
			panic(value)
		}()
	}()
	if recovered != value || len(transport.events) != 1 || transport.flushes != 1 {
		t.Fatal("panic was swallowed, duplicated or not flushed")
	}
	event := transport.events[0]
	if event.Level != sentry.LevelFatal || event.Message != "Unhandled panic" {
		t.Fatal("wrong panic event")
	}
	if event.Exception[0].Mechanism == nil || event.Exception[0].Mechanism.Handled == nil || *event.Exception[0].Mechanism.Handled {
		t.Fatal("panic was not marked as unhandled")
	}
	payload, _ := json.Marshal(event)
	if bytes.Contains(payload, []byte("private-secret")) {
		t.Fatal("panic value escaped")
	}
}

func TestConcurrentErrors(t *testing.T) {
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	transport := &testTransport{}
	stop, err := setup(testConfig(), transport)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	var workers sync.WaitGroup
	for range 20 {
		workers.Go(func() { slog.Error("dialogue failed") })
	}
	workers.Wait()
	if len(transport.events) != 20 {
		t.Fatalf("captured %d events", len(transport.events))
	}
}

func TestPrivacyPolicy(t *testing.T) {
	event := &sentry.Event{
		Message: "private-secret", Level: sentry.LevelError,
		User: sentry.User{ID: "private-secret"}, Request: &sentry.Request{URL: "private-secret"},
		Tags: map[string]string{"token": "private-secret"}, Contexts: map[string]sentry.Context{"private": {"text": "private-secret"}},
		Breadcrumbs: []*sentry.Breadcrumb{{Message: "private-secret"}},
		Attachments: []*sentry.Attachment{{Filename: "private-secret"}},
		Exception: []sentry.Exception{{Value: "private-secret", Stacktrace: &sentry.Stacktrace{Frames: []sentry.Frame{
			{Filename: "/Users/private-secret/apartbot/cmd/apartbot/main.go", AbsPath: "private-secret", Function: "run", Lineno: 42, Vars: map[string]any{"token": "private-secret"}, ContextLine: "private-secret"},
			{Filename: "apartbot/internal/observability/handler.go", Function: "Handle"},
		}}}},
	}
	safe := sanitize(testConfig(), event)
	payload, err := json.Marshal(safe)
	if err != nil || bytes.Contains(payload, []byte("private-secret")) || len(safe.Attachments) != 0 {
		t.Fatal("private fields escaped", err)
	}
	frames := safe.Exception[0].Stacktrace.Frames
	if len(frames) != 1 || frames[0].Filename != "cmd/apartbot/main.go" || !frames[0].InApp || frames[0].Lineno != 42 {
		t.Fatal("application source frame was lost", frames)
	}
	event.Type = "transaction"
	if sanitize(testConfig(), event) != nil {
		t.Fatal("unexpected telemetry was accepted")
	}
}

func TestSafeStackPaths(t *testing.T) {
	for _, tc := range []struct {
		name     string
		filename string
		absolute string
		want     string
		own      bool
	}{
		{"trimmed", "apartbot/cmd/apartbot/main.go", "", "cmd/apartbot/main.go", true},
		{"absolute", "", "/Users/private/apartbot/cmd/apartbot/main.go", "cmd/apartbot/main.go", true},
		{"windows", "", `C:\Users\private\apartbot\internal\app\app.go`, "internal/app/app.go", true},
		{"dependency", "github.com/example/client.go", "", "client.go", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stack := safeStack(&sentry.Stacktrace{Frames: []sentry.Frame{{Filename: tc.filename, AbsPath: tc.absolute, Lineno: 7}}})
			frame := stack.Frames[0]
			if frame.Filename != tc.want || frame.InApp != tc.own || frame.AbsPath != "" || frame.Lineno != 7 {
				t.Fatal("wrong safe source frame", frame)
			}
		})
	}
}

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func TestLocalLogFailureStillCaptures(t *testing.T) {
	want := errors.New("log write failed")
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(failingWriter{err: want}, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	transport := &testTransport{}
	stop, err := setup(testConfig(), transport)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	err = slog.Default().Handler().Handle(t.Context(), slog.NewRecord(time.Now(), slog.LevelError, "dialogue failed", 0))
	if !errors.Is(err, want) || len(transport.events) != 1 {
		t.Fatal("log failure lost the error event", err)
	}
}

func TestRootPanicFlushesOnceAndRestoresState(t *testing.T) {
	previousLogger, previousClient := slog.Default(), sentry.CurrentHub().Client()
	transport := &testTransport{}
	stop, err := setup(testConfig(), transport)
	if err != nil {
		t.Fatal(err)
	}
	value := errors.New("private-secret")
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		func() {
			defer stop()
			panic(value)
		}()
	}()
	if recovered != value || len(transport.events) != 1 || transport.flushes != 1 || !transport.closed {
		t.Fatalf("root panic lifecycle: events %d, flushes %d, closed %v", len(transport.events), transport.flushes, transport.closed)
	}
	if slog.Default() != previousLogger || sentry.CurrentHub().Client() != previousClient {
		t.Fatal("panic shutdown did not restore global state")
	}
}
