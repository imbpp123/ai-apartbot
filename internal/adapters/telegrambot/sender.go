package telegrambot

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type messageClient interface {
	SendMessage(context.Context, *bot.SendMessageParams) (*models.Message, error)
}

type sender struct {
	client messageClient
	mu     sync.Mutex
	next   time.Time
	chats  map[int64]time.Time
}

func (s *sender) wait(ctx context.Context, chatID int64) error {
	s.mu.Lock()
	now := time.Now()
	at := now
	if s.next.After(at) {
		at = s.next
	}
	if s.chats[chatID].After(at) {
		at = s.chats[chatID]
	}
	if s.chats == nil {
		s.chats = make(map[int64]time.Time)
	}
	s.next = at.Add(40 * time.Millisecond)
	s.chats[chatID] = at.Add(time.Second)
	s.mu.Unlock()

	return s.pause(ctx, at.Sub(now))
}

func (s *sender) pause(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

func (s *sender) send(ctx context.Context, chatID int64, text string) error {
	// Count UTF-16 units so non-BMP characters also fit Telegram's limit.
	var chunk []rune
	units := 0
	for _, char := range text {
		size := 1
		if char > 0xffff {
			size = 2
		}
		if units+size > 4096 {
			if err := s.sendChunk(ctx, chatID, string(chunk)); err != nil {
				return err
			}

			chunk = nil
			units = 0
		}

		chunk = append(chunk, char)
		units += size
	}
	if len(chunk) == 0 {
		return nil
	}

	return s.sendChunk(ctx, chatID, string(chunk))
}

func (s *sender) sendChunk(ctx context.Context, chatID int64, text string) error {
	for attempt := 0; attempt < 3; attempt++ {
		if err := s.wait(ctx, chatID); err != nil {
			return err
		}

		_, err := s.client.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text})
		if err == nil {
			return nil
		}

		var limited *bot.TooManyRequestsError
		if !errors.As(err, &limited) || attempt == 2 {
			return err
		}

		delay := max(time.Second, time.Duration(limited.RetryAfter)*time.Second)
		if err := s.pause(ctx, delay); err != nil {
			return err
		}
	}

	return fmt.Errorf("telegram send limit reached")
}

type chatOutput struct {
	sender *sender
	chatID int64
}

func (o chatOutput) Write(ctx context.Context, text string) error {
	return o.sender.send(ctx, o.chatID, text)
}
