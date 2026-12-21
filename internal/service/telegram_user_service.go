package service

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type TelegramUserService struct {
	store  TelegramUserStore
	random io.Reader
}

func NewTelegramUserService(store TelegramUserStore, random io.Reader) *TelegramUserService {
	return &TelegramUserService{store: store, random: random}
}

func (s *TelegramUserService) Register(ctx context.Context, telegramID int64) (domain.User, error) {
	if telegramID <= 0 {
		return domain.User{}, fmt.Errorf("invalid Telegram user ID")
	}

	id, err := uuid.NewRandomFromReader(s.random)
	if err != nil {
		return domain.User{}, fmt.Errorf("generate user ID: %w", err)
	}

	user := domain.User{ID: id, TelegramID: strconv.FormatInt(telegramID, 10)}
	return s.store.RegisterTelegram(ctx, user)
}

func (s *TelegramUserService) Get(ctx context.Context, telegramID int64) (domain.User, error) {
	if telegramID <= 0 {
		return domain.User{}, fmt.Errorf("invalid Telegram user ID")
	}

	return s.store.GetByTelegramID(ctx, strconv.FormatInt(telegramID, 10))
}

// Unblock allows notifications again after a user who blocked the bot writes to it.
func (s *TelegramUserService) Unblock(ctx context.Context, telegramID int64) error {
	return s.store.UnblockTelegram(ctx, strconv.FormatInt(telegramID, 10))
}
