package telegrambot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"apartbot/internal/domain"
	"apartbot/internal/service"
)

type recipientStore interface {
	TelegramRecipient(context.Context, string) (domain.TelegramRecipient, error)
	BlockTelegram(context.Context, string, int64) error
}

type messageClient interface {
	SendMessage(context.Context, *bot.SendMessageParams) (*models.Message, error)
}

type sender struct {
	client     messageClient
	mu         sync.Mutex
	next       time.Time
	chats      map[int64]time.Time
	locks      map[int64]chan struct{}
	cooldown   time.Time
	recipients recipientStore
}

func (s *sender) lockChat(ctx context.Context, chatID int64) (func(), error) {
	s.mu.Lock()
	if s.locks == nil {
		s.locks = make(map[int64]chan struct{})
	}
	gate := s.locks[chatID]
	if gate == nil {
		gate = make(chan struct{}, 1)
		s.locks[chatID] = gate
	}
	s.mu.Unlock()
	select {
	case gate <- struct{}{}:
		return func() { <-gate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *sender) wait(ctx context.Context, chatID int64) error {
	for {
		s.mu.Lock()
		now := time.Now()
		at := now
		if s.next.After(at) {
			at = s.next
		}
		if s.chats[chatID].After(at) {
			at = s.chats[chatID]
		}
		if s.cooldown.After(at) {
			at = s.cooldown
		}
		if s.chats == nil {
			s.chats = make(map[int64]time.Time)
		}
		s.next = at.Add(40 * time.Millisecond)
		s.chats[chatID] = at.Add(time.Second)
		s.mu.Unlock()

		if err := s.pause(ctx, at.Sub(now)); err != nil {
			return err
		}
		s.mu.Lock()
		limited := time.Now().Before(s.cooldown)
		s.mu.Unlock()
		if !limited {
			return ctx.Err()
		}
	}
}

func (s *sender) rateLimited(delay time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	until := time.Now().Add(max(time.Second, delay))
	if until.After(s.cooldown) {
		s.cooldown = until
	}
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
	unlock, err := s.lockChat(ctx, chatID)
	if err != nil {
		return err
	}
	defer unlock()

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

		recipient, err := s.recipient(ctx, chatID)
		if err != nil {
			return err
		}
		_, err = s.client.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text})
		if errors.Is(err, bot.ErrorForbidden) && s.recipients != nil {
			err = errors.Join(err, s.recipients.BlockTelegram(ctx, strconv.FormatInt(chatID, 10), recipient.Epoch))
		}
		if err == nil {
			return nil
		}

		var limited *bot.TooManyRequestsError
		if !errors.As(err, &limited) {
			return err
		}

		delay := telegramRetryDelay(limited.RetryAfter)
		s.rateLimited(delay)
		if attempt == 2 {
			return err
		}
		if err := s.pause(ctx, delay); err != nil {
			return err
		}
	}

	return fmt.Errorf("telegram send limit reached")
}

func (s *sender) recipient(ctx context.Context, chatID int64) (domain.TelegramRecipient, error) {
	if s.recipients == nil {
		return domain.TelegramRecipient{}, nil
	}
	recipient, err := s.recipients.TelegramRecipient(ctx, strconv.FormatInt(chatID, 10))
	if errors.Is(err, domain.ErrUserNotFound) {
		return recipient, bot.ErrorBadRequest
	}
	if err == nil && recipient.Blocked {
		return recipient, bot.ErrorForbidden
	}
	return recipient, err
}

func (r *Runtime) SendNotification(ctx context.Context, telegramID string, prepare func(context.Context) (service.NotificationMessage, error)) (int, error) {
	chatID, err := strconv.ParseInt(telegramID, 10, 64)
	if err != nil || chatID <= 0 {
		return 0, &service.DeliveryError{Code: "invalid_recipient"}
	}
	unlock, err := r.sender.lockChat(ctx, chatID)
	if err != nil {
		return 0, err
	}
	defer unlock()
	if _, err := r.sender.recipient(ctx, chatID); err != nil {
		if errors.Is(err, bot.ErrorForbidden) || errors.Is(err, bot.ErrorBadRequest) {
			return 0, classifyDeliveryError(err)
		}
		return 0, err
	}
	if err := r.sender.wait(ctx, chatID); err != nil {
		return 0, err
	}
	_, err = r.sender.recipient(ctx, chatID)
	if err != nil {
		if errors.Is(err, bot.ErrorForbidden) || errors.Is(err, bot.ErrorBadRequest) {
			return 0, classifyDeliveryError(err)
		}
		return 0, err
	}
	content, err := prepare(ctx)
	if err != nil {
		return 0, err
	}
	params := &bot.SendMessageParams{ChatID: chatID, Text: content.Text}
	if content.Bold != nil {
		params.Entities = []models.MessageEntity{{Type: models.MessageEntityTypeBold, Offset: content.Bold.Offset, Length: content.Bold.Length}}
	}
	if len(content.Links) > 0 {
		buttons := make([]models.InlineKeyboardButton, 0, len(content.Links))
		for _, link := range content.Links {
			buttons = append(buttons, models.InlineKeyboardButton{Text: link.Text, URL: link.URL})
		}
		params.ReplyMarkup = &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{buttons}}
	}
	sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := sendCtx.Err(); err != nil {
		return 0, err
	}
	message, err := r.client.SendMessage(sendCtx, params)
	if err != nil {
		failure := classifyDeliveryError(err)
		if failure.Code == "rate_limited" {
			r.sender.rateLimited(failure.RetryAfter)
		}
		return 0, failure
	}
	if message == nil || message.ID <= 0 {
		return 0, &service.DeliveryError{Code: "temporary"}
	}
	return message.ID, nil
}

func classifyDeliveryError(err error) *service.DeliveryError {
	var limited *bot.TooManyRequestsError
	switch {
	case errors.As(err, &limited):
		return &service.DeliveryError{Code: "rate_limited", RetryAfter: telegramRetryDelay(limited.RetryAfter)}
	case errors.Is(err, bot.ErrorUnauthorized):
		return &service.DeliveryError{Code: "unauthorized"}
	case errors.Is(err, bot.ErrorForbidden):
		return &service.DeliveryError{Code: "forbidden"}
	case errors.Is(err, bot.ErrorBadRequest), errors.Is(err, bot.ErrorNotFound), errors.Is(err, bot.ErrorConflict):
		return &service.DeliveryError{Code: "invalid_request"}
	default:
		var migration *bot.MigrateError
		if errors.As(err, &migration) {
			return &service.DeliveryError{Code: "invalid_recipient"}
		}
		return &service.DeliveryError{Code: "temporary"}
	}
}

func telegramRetryDelay(seconds int) time.Duration {
	if seconds < 1 {
		return time.Second
	}
	if int64(seconds) > (1<<63-1)/int64(time.Second) {
		return time.Duration(1<<63 - 1)
	}
	return time.Duration(seconds) * time.Second
}

type chatOutput struct {
	sender *sender
	chatID int64
}

func (o chatOutput) Write(ctx context.Context, text string) error {
	return o.sender.send(ctx, o.chatID, text)
}
