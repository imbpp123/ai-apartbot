package observability

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
)

const flushTimeout = 5 * time.Second

type Config struct {
	DSN         string
	Environment string
	Version     string
	Commit      string
}

// Defer the returned function directly to capture root panics and close monitoring.
func Setup(config Config) (func(), error) {
	return setup(config, nil)
}

func setup(config Config, transport sentry.Transport) (func(), error) {
	config.DSN = strings.TrimSpace(config.DSN)
	if config.DSN == "" {
		return func() {}, nil
	}
	config.Environment = strings.TrimSpace(config.Environment)
	if config.Environment == "" {
		config.Environment = "development"
	}
	switch config.Environment {
	case "development", "staging", "production", "verification":
	default:
		return nil, fmt.Errorf("SENTRY_ENVIRONMENT must be development, staging, production or verification")
	}

	off := &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff}
	client, err := sentry.NewClient(sentry.ClientOptions{
		Dsn: config.DSN, Environment: config.Environment, Release: "wohnzilla@" + config.Version,
		ServerName: "wohnzilla", Transport: transport,
		DisableTelemetryBuffer: true, DisableClientReports: true,
		DataCollection: &sentry.DataCollection{
			UserInfo: sentry.Set(false), Cookies: off, QueryParams: off, HTTPBodies: []sentry.BodyType{},
			HTTPHeaders: &sentry.HeaderCollectionConfig{Request: off, Response: off},
		},
		Integrations: func([]sentry.Integration) []sentry.Integration { return nil },
		BeforeSend: func(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			return sanitize(config, event)
		},
		BeforeSendLog: func(log *sentry.Log) *sentry.Log {
			return sanitizeLog(config, log)
		},
	})
	if err != nil {
		return nil, fmt.Errorf("SENTRY_DSN must be a valid Sentry DSN")
	}

	hub := sentry.CurrentHub()
	previousClient, previousLogger := hub.Client(), slog.Default()
	hub.BindClient(client)
	logContext := sentry.SetHubOnContext(context.Background(), sentry.NewHub(client, sentry.NewScope()))
	slog.SetDefault(slog.New(&handler{next: previousLogger.Handler(), client: client, logger: sentry.NewLogger(logContext)}))
	return func() {
		value := recover()
		if value != nil {
			capture(client, "Unhandled panic", sentry.LevelFatal, "", "")
		}
		client.Flush(flushTimeout)
		client.Close()
		hub.BindClient(previousClient)
		slog.SetDefault(previousLogger)
		if value != nil {
			panic(value)
		}
	}, nil
}

// Recover must run in the goroutine that owns the panic. The panic remains fatal.
func Recover() {
	if value := recover(); value != nil {
		if client := sentry.CurrentHub().Client(); client != nil {
			capture(client, "Unhandled panic", sentry.LevelFatal, "", "")
			client.Flush(flushTimeout)
		}
		panic(value)
	}
}

func capture(client *sentry.Client, message string, level sentry.Level, reason, source string) {
	event := sentry.NewEvent()
	event.Message = message
	event.Level = level
	event.Tags = map[string]string{reasonKey: reason, sourceKey: source}
	event.Exception = []sentry.Exception{{Type: "ApplicationError", Value: message, Stacktrace: sentry.NewStacktrace()}}
	client.CaptureEvent(event, nil, sentry.NewScope())
}
