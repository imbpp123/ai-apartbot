package observability

import (
	"path"
	"strings"

	"github.com/getsentry/sentry-go"
	"github.com/getsentry/sentry-go/attribute"
)

func sanitize(config Config, event *sentry.Event) *sentry.Event {
	if event.Type != "" {
		return nil
	}
	message := safeMessage(event.Message)
	kind := "ApplicationError"
	if event.Level == sentry.LevelFatal && message == "Unhandled panic" {
		kind = "Panic"
	}
	handled := kind != "Panic"
	var stack *sentry.Stacktrace
	if len(event.Exception) > 0 {
		stack = safeStack(event.Exception[0].Stacktrace)
	}
	// Build a new event so future SDK fields cannot add private context by default.
	return &sentry.Event{
		EventID: event.EventID, Timestamp: event.Timestamp, Level: event.Level,
		Message: message, Platform: "go", Logger: "wohnzilla", ServerName: "wohnzilla",
		Release: "wohnzilla@" + config.Version, Environment: config.Environment,
		Tags: map[string]string{"commit": config.Commit}, Sdk: event.Sdk,
		Exception: []sentry.Exception{{Type: kind, Value: message, Stacktrace: stack, Mechanism: &sentry.Mechanism{Type: "generic", Handled: &handled}}},
	}
}

func safeMessage(message string) string {
	switch message {
	case "configuration failed", "application startup failed", "application failed",
		"polling failed; stopping bot", "dialogue failed", "message delivery failed", "Unhandled panic":
		return message
	default:
		return "Application error"
	}
}

func sanitizeLog(config Config, log *sentry.Log) *sentry.Log {
	switch log.Level {
	case sentry.LogLevelInfo, sentry.LogLevelWarn, sentry.LogLevelError, sentry.LogLevelFatal:
	default:
		return nil
	}

	return &sentry.Log{
		Timestamp: log.Timestamp, TraceID: log.TraceID, SpanID: log.SpanID,
		Level: log.Level, Severity: log.Severity, Body: safeLogMessage(log.Body),
		Attributes: map[string]attribute.Value{
			"sentry.release":        attribute.StringValue("wohnzilla@" + config.Version),
			"sentry.environment":    attribute.StringValue(config.Environment),
			"sentry.server.address": attribute.StringValue("wohnzilla"),
			"sentry.sdk.name":       attribute.StringValue("sentry.go"),
			"sentry.sdk.version":    attribute.StringValue(sentry.SDKVersion),
			"commit":                attribute.StringValue(config.Commit),
		},
	}
}

func safeLogMessage(message string) string {
	switch message {
	case "starting apartbot", "apartbot stopped", "checking Telegram connection",
		"Telegram bot ready; starting long polling", "Telegram account ready",
		"Telegram acceptance source resolved", "Telegram source reader started", "Telegram source history saved",
		"polling failed; waiting for reconnect", "source sync failed; will retry",
		"introduction unavailable; using English fallback", "active filter is invalid; matching skipped",
		"notification delivery failed; will retry", "notification result save failed; will retry",
		"source message needs review":
		return message
	}
	if safe := safeMessage(message); safe != "Application error" {
		return safe
	}

	return "Application log"
}

func safeStack(stack *sentry.Stacktrace) *sentry.Stacktrace {
	if stack == nil {
		return nil
	}
	safe := &sentry.Stacktrace{}
	for _, frame := range stack.Frames {
		filename := frame.Filename
		if filename == "" {
			filename = frame.AbsPath
		}
		filename = strings.ReplaceAll(filename, "\\", "/")
		own := strings.HasPrefix(filename, "apartbot/")
		if !own {
			if index := strings.Index(filename, "/apartbot/"); index >= 0 {
				filename = filename[index+1:]
				own = true
			}
		}
		if own {
			filename = strings.TrimPrefix(filename, "apartbot/")
			if strings.HasPrefix(filename, "internal/observability/") {
				continue
			}
		} else {
			filename = path.Base(filename)
		}
		safe.Frames = append(safe.Frames, sentry.Frame{
			Filename: filename, Function: frame.Function, Module: frame.Module,
			Lineno: frame.Lineno, Colno: frame.Colno, InApp: own,
		})
	}
	return safe
}
