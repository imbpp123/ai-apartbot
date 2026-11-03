package observability

import (
	"path"
	"strings"

	"github.com/getsentry/sentry-go"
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
