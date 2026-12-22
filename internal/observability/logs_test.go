package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/getsentry/sentry-go/attribute"
)

func TestSentryLogLevels(t *testing.T) {
	for _, tc := range []struct {
		name  string
		level slog.Level
		want  sentry.LogLevel
	}{
		{"debug excluded", slog.LevelDebug, ""},
		{"info", slog.LevelInfo, sentry.LogLevelInfo},
		{"warning", slog.LevelWarn, sentry.LogLevelWarn},
		{"error", slog.LevelError, sentry.LogLevelError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous := slog.Default()
			localLevel := slog.LevelError
			if tc.level == slog.LevelDebug {
				localLevel = slog.LevelDebug
			}
			slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: localLevel})))
			t.Cleanup(func() { slog.SetDefault(previous) })
			transport := &testTransport{}
			stop, err := setup(testConfig(), transport)
			if err != nil {
				t.Fatal(err)
			}
			slog.Log(t.Context(), tc.level, "Telegram account ready", "user_id", 123)
			stop()
			if tc.want == "" {
				if len(transport.logs) != 0 {
					t.Fatal("debug record was exported")
				}
				return
			}
			if len(transport.logs) != 1 {
				t.Fatalf("exported %d logs, want 1", len(transport.logs))
			}
			log := transport.logs[0]
			if log.Level != tc.want || log.Body != "Telegram account ready" || log.Timestamp.IsZero() {
				t.Fatal("wrong exported log", log)
			}
			if log.Attributes["sentry.release"].AsString() != "wohnzilla@v1.2.3" || log.Attributes["sentry.environment"].AsString() != "verification" || log.Attributes["commit"].AsString() != "abc123" {
				t.Fatal("missing log build metadata", log.Attributes)
			}
			if _, exists := log.Attributes["user_id"]; exists {
				t.Fatal("user ID was exported")
			}
		})
	}
}

func TestSentryLogsKeepLocalOutputAndErrorEvents(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	transport := &testTransport{}
	stop, err := setup(testConfig(), transport)
	if err != nil {
		t.Fatal(err)
	}
	slog.With("token", "private-secret").WithGroup("request").Error("dialogue failed", "chat_id", 123)
	stop()
	if len(transport.events) != 1 || len(transport.logs) != 1 || transport.logs[0].Body != "dialogue failed" {
		t.Fatal("error event or structured log was lost")
	}
	if !strings.Contains(output.String(), "token=private-secret") || !strings.Contains(output.String(), "request.chat_id=123") {
		t.Fatal("local grouped attributes were lost", output.String())
	}
	payload, err := json.Marshal(transport.logs)
	if err != nil || bytes.Contains(payload, []byte("private-secret")) || bytes.Contains(payload, []byte("chat_id")) {
		t.Fatal("private attributes were exported", err)
	}
}

func TestLocalWriteFailureStillExportsLogs(t *testing.T) {
	want := errors.New("local output failed")
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(failingWriter{err: want}, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	transport := &testTransport{}
	stop, err := setup(testConfig(), transport)
	if err != nil {
		t.Fatal(err)
	}
	err = slog.Default().Handler().Handle(t.Context(), slog.NewRecord(time.Now(), slog.LevelInfo, "starting apartbot", 0))
	stop()
	if !errors.Is(err, want) || len(transport.logs) != 1 {
		t.Fatal("local write failure lost the remote log", err)
	}
}

func TestSentryLogPrivacyIncludesSDKAndScope(t *testing.T) {
	transport := &testTransport{}
	stop, err := setup(testConfig(), transport)
	if err != nil {
		t.Fatal(err)
	}
	hub := sentry.NewHub(sentry.CurrentHub().Client(), sentry.NewScope())
	hub.Scope().SetUser(sentry.User{ID: "private-secret", Email: "private-secret@example.com"})
	hub.Scope().SetTags(map[string]string{"token": "private-secret"})
	logger := sentry.NewLogger(sentry.SetHubOnContext(context.Background(), hub))
	logger.SetAttributes(attribute.String("token", "private-secret"), attribute.String("sentry.release", "private-secret"))
	logger.Debug().Emit("starting apartbot")
	logger.Info().Emitf("private-secret %s", "private-secret")
	stop()
	if len(transport.logs) != 1 || transport.logs[0].Body != "Application log" {
		t.Fatal("unknown log body was not replaced")
	}
	payload, err := json.Marshal(transport.logs)
	if err != nil || bytes.Contains(payload, []byte("private-secret")) || bytes.Contains(payload, []byte("user.")) || bytes.Contains(payload, []byte("sentry.message.parameters")) {
		t.Fatal("private SDK context was exported", err)
	}
	if transport.logs[0].Attributes["sentry.release"].AsString() != "wohnzilla@v1.2.3" {
		t.Fatal("scope overrode trusted release metadata")
	}
}

func TestConcurrentLogsFlushAtShutdown(t *testing.T) {
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	transport := &testTransport{}
	stop, err := setup(testConfig(), transport)
	if err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for range 20 {
		workers.Go(func() { slog.Info("Telegram source history saved") })
	}
	workers.Wait()
	stop()
	if len(transport.logs) != 20 || !transport.closed {
		t.Fatalf("shutdown exported %d logs, want 20", len(transport.logs))
	}
}

func TestSafeFailureReasonIsExported(t *testing.T) {
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	transport := &testTransport{}
	stop, err := setup(testConfig(), transport)
	if err != nil {
		t.Fatal(err)
	}

	slog.Warn("source sync failed; will retry", "reason", "AUTH_KEY_UNREGISTERED", "source", "user:42")
	slog.Error("source sync keeps failing", "reason", "AUTH_KEY_UNREGISTERED")
	slog.Warn("source sync failed; will retry", "reason", "password=private-secret")
	stop()

	if len(transport.logs) != 3 || len(transport.events) != 1 {
		t.Fatalf("got %d logs and %d events, want 3 and 1", len(transport.logs), len(transport.events))
	}

	if transport.logs[0].Attributes["reason"].AsString() != "AUTH_KEY_UNREGISTERED" {
		t.Fatal("safe reason was not exported", transport.logs[0].Attributes)
	}

	event := transport.events[0]
	if event.Message != "source sync keeps failing" || event.Tags["reason"] != "AUTH_KEY_UNREGISTERED" {
		t.Fatal("alert event lost its message or reason", event.Message, event.Tags)
	}

	payload, err := json.Marshal(transport.logs)
	if err != nil || bytes.Contains(payload, []byte("private-secret")) || bytes.Contains(payload, []byte("user:42")) {
		t.Fatal("unsafe values were exported", err)
	}
}

func TestDailyLimitLogsReachSentryWithoutUserID(t *testing.T) {
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	transport := &testTransport{}
	stop, err := setup(testConfig(), transport)
	if err != nil {
		t.Fatal(err)
	}

	slog.Warn("daily message limit reached", "user_id", "private-user")
	slog.Error("global daily message limit reached")
	stop()
	if len(transport.logs) != 2 || transport.logs[0].Body != "daily message limit reached" || transport.logs[1].Body != "global daily message limit reached" {
		t.Fatal("limit logs were not exported with their text", transport.logs)
	}

	if len(transport.events) != 1 || transport.events[0].Message != "global daily message limit reached" {
		t.Fatal("global limit did not create one Sentry event", transport.events)
	}

	payload, err := json.Marshal(transport.logs)
	if err != nil || bytes.Contains(payload, []byte("private-user")) || bytes.Contains(payload, []byte("user_id")) {
		t.Fatal("user ID was exported", err)
	}
}

func TestWebSourceAlertsNameTheirSource(t *testing.T) {
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	transport := &testTransport{}
	stop, err := setup(testConfig(), transport)
	if err != nil {
		t.Fatal(err)
	}

	for _, source := range []string{"covivio", "vonovia", "user:42"} {
		slog.Error("web source check failed", "source", source, "reason", "http_503")
	}
	stop()

	if len(transport.events) != 3 || len(transport.logs) != 3 {
		t.Fatal("alerts were lost", len(transport.events), len(transport.logs))
	}

	first, second, private := transport.events[0], transport.events[1], transport.events[2]
	if first.Message != "web source check failed" || first.Tags["source"] != "covivio" || first.Tags["reason"] != "http_503" || second.Tags["source"] != "vonovia" {
		t.Fatal("alert does not name its source", first.Message, first.Tags, second.Tags)
	}

	if len(first.Fingerprint) == 0 || slices.Equal(first.Fingerprint, second.Fingerprint) {
		t.Fatal("two sources share one issue", first.Fingerprint, second.Fingerprint)
	}

	if _, ok := private.Tags["source"]; ok || len(private.Fingerprint) != 0 {
		t.Fatal("chat ID was exported", private.Tags, private.Fingerprint)
	}

	if transport.logs[0].Attributes["source"].AsString() != "covivio" || transport.logs[0].Body != "web source check failed" {
		t.Fatal("log does not name its source", transport.logs[0])
	}
}
