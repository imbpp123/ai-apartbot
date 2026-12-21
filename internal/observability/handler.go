package observability

import (
	"context"
	"log/slog"

	"github.com/getsentry/sentry-go"
)

type handler struct {
	next   slog.Handler
	client *sentry.Client
	logger sentry.Logger
}

func (h *handler) Enabled(ctx context.Context, level slog.Level) bool {
	return level >= slog.LevelInfo || h.next.Enabled(ctx, level)
}

func (h *handler) Handle(ctx context.Context, record slog.Record) error {
	var err error
	if h.next.Enabled(ctx, record.Level) {
		err = h.next.Handle(ctx, record)
	}

	reason, source := recordLabels(record)
	if record.Level >= slog.LevelError {
		capture(h.client, record.Message, sentry.LevelError, reason, source)
	}

	var entry sentry.LogEntry
	switch {
	case record.Level >= slog.LevelError:
		entry = h.logger.Error()
	case record.Level >= slog.LevelWarn:
		entry = h.logger.Warn()
	case record.Level >= slog.LevelInfo:
		entry = h.logger.Info()
	default:
		return err
	}

	if reason != "" {
		entry = entry.String(reasonKey, reason)
	}
	if source != "" {
		entry = entry.String(sourceKey, source)
	}
	entry.Emit(record.Message)

	return err
}

// recordLabels returns the record's "reason" and "source" attributes when they
// are safe to export.
func recordLabels(record slog.Record) (reason, source string) {
	record.Attrs(func(attr slog.Attr) bool {
		switch attr.Key {
		case reasonKey:
			reason = safeReason(attr.Value.String())
		case sourceKey:
			source = safeSource(attr.Value.String())
		}

		return true
	})

	return reason, source
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &handler{next: h.next.WithAttrs(attrs), client: h.client, logger: h.logger}
}

func (h *handler) WithGroup(name string) slog.Handler {
	return &handler{next: h.next.WithGroup(name), client: h.client, logger: h.logger}
}
