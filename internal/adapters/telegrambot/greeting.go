package telegrambot

import (
	"context"
	"errors"

	"github.com/go-telegram/bot"
)

func (r *Runtime) introduce(ctx context.Context, worker *chatWorker, telegramID int64, language string) bool {
	if err := worker.dialogue.Introduce(ctx, language); err != nil {
		if errors.Is(err, bot.ErrorForbidden) {
			worker.blocked = true
			worker.dialogue = nil
			return false
		}

		r.failed(ctx, worker, telegramID)
		return false
	}

	return true
}
