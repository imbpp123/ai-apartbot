package observability

import (
	"path"
	"regexp"
	"strings"

	"github.com/getsentry/sentry-go"
	"github.com/getsentry/sentry-go/attribute"
)

// reasonKey and sourceKey name the only attributes that may leave the process.
const (
	reasonKey = "reason"
	sourceKey = "source"
)

// reasonPattern allows short error classes such as AUTH_KEY_UNREGISTERED or timeout.
var reasonPattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

// sourcePattern allows source names such as covivio, but no chat keys such as user:42.
var sourcePattern = regexp.MustCompile(`^[a-z]{1,32}$`)

func safeSource(source string) string {
	if !sourcePattern.MatchString(source) {
		return ""
	}

	return source
}

func safeReason(reason string) string {
	if !reasonPattern.MatchString(reason) {
		return ""
	}

	return reason
}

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
	tags := map[string]string{"commit": config.Commit}
	if reason := safeReason(event.Tags[reasonKey]); reason != "" {
		tags[reasonKey] = reason
	}

	// The stack is the same for all sources, so give each source its own issue.
	var fingerprint []string
	if source := safeSource(event.Tags[sourceKey]); source != "" {
		tags[sourceKey] = source
		fingerprint = []string{"{{ default }}", message, source}
	}

	// Build a new event so future SDK fields cannot add private context by default.
	return &sentry.Event{
		EventID: event.EventID, Timestamp: event.Timestamp, Level: event.Level,
		Message: message, Platform: "go", Logger: "wohnzilla", ServerName: "wohnzilla",
		Release: "wohnzilla@" + config.Version, Environment: config.Environment,
		Tags: tags, Fingerprint: fingerprint, Sdk: event.Sdk,
		Exception: []sentry.Exception{{Type: kind, Value: message, Stacktrace: stack, Mechanism: &sentry.Mechanism{Type: "generic", Handled: &handled}}},
	}
}

func safeMessage(message string) string {
	switch message {
	case "configuration failed", "application startup failed", "application failed",
		"polling failed; stopping bot", "dialogue failed", "message delivery failed", "Unhandled panic",
		"source sync keeps failing", "OpenAI request failed", "global daily message limit reached",
		"web source check failed", "web source lists no offers", "web source list is incomplete", "source gave no listings for a day",
		"source listings cannot be read", "source subscription was deactivated", "source parser panicked",
		"web source offer rejected", "web source offer skipped", "web source exposé read failed three times",
		"notifications were not delivered":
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

	attributes := map[string]attribute.Value{
		"sentry.release":        attribute.StringValue("wohnzilla@" + config.Version),
		"sentry.environment":    attribute.StringValue(config.Environment),
		"sentry.server.address": attribute.StringValue("wohnzilla"),
		"sentry.sdk.name":       attribute.StringValue("sentry.go"),
		"sentry.sdk.version":    attribute.StringValue(sentry.SDKVersion),
		"commit":                attribute.StringValue(config.Commit),
	}
	if value, ok := log.Attributes[reasonKey]; ok && value.Type() == attribute.STRING {
		if reason := safeReason(value.AsString()); reason != "" {
			attributes[reasonKey] = attribute.StringValue(reason)
		}
	}

	if value, ok := log.Attributes[sourceKey]; ok && value.Type() == attribute.STRING {
		if source := safeSource(value.AsString()); source != "" {
			attributes[sourceKey] = attribute.StringValue(source)
		}
	}

	return &sentry.Log{
		Timestamp: log.Timestamp, TraceID: log.TraceID, SpanID: log.SpanID,
		Level: log.Level, Severity: log.Severity, Body: safeLogMessage(log.Body),
		Attributes: attributes,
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
		"source message needs review", "source sync recovered", "daily message limit reached",
		"web source poller started", "web source checked", "web source recovered",
		"web source check failed; will retry", "web source pipeline failed; will retry",
		"web source check read", "web source exposé read failed",
		"translation unavailable; using English fallback", "translations unavailable at startup; using built-in texts",
		"old dialogue messages were not deleted; will retry":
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
