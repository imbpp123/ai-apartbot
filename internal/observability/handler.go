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
	if record.Level >= slog.LevelError {
		capture(h.client, record.Message, sentry.LevelError)
	}
	switch {
	case record.Level >= slog.LevelError:
		h.logger.Error().Emit(record.Message)
	case record.Level >= slog.LevelWarn:
		h.logger.Warn().Emit(record.Message)
	case record.Level >= slog.LevelInfo:
		h.logger.Info().Emit(record.Message)
	}

	return err
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &handler{next: h.next.WithAttrs(attrs), client: h.client, logger: h.logger}
}

func (h *handler) WithGroup(name string) slog.Handler {
	return &handler{next: h.next.WithGroup(name), client: h.client, logger: h.logger}
}
