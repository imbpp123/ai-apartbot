package service

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

type AcceptanceStore interface {
	AcceptanceBatch(context.Context, int64, string, time.Time,
		func(domain.SourceMessage, domain.User, *domain.ApartmentFilter) (domain.AcceptanceResult, error)) (bool, error)
}

type AcceptanceProcessor struct {
	store  AcceptanceStore
	parser ListingParser
	random io.Reader
	now    func() time.Time
}

func NewAcceptanceProcessor(store AcceptanceStore, parser ListingParser, random io.Reader) *AcceptanceProcessor {
	return &AcceptanceProcessor{store: store, parser: parser, random: random, now: time.Now}
}

func (p *AcceptanceProcessor) Process(ctx context.Context, accountID int64, source string) error {
	for ctx.Err() == nil {
		more, err := p.store.AcceptanceBatch(ctx, accountID, source, p.now().Add(-domain.SourceMessageMaxAge), p.prepare)
		if err != nil {
			return err
		}
		if !more {
			return nil
		}
	}
	return ctx.Err()
}

func (p *AcceptanceProcessor) prepare(message domain.SourceMessage, user domain.User, filter *domain.ApartmentFilter) (domain.AcceptanceResult, error) {
	now := p.now()
	if !message.IsFresh(now) {
		return domain.AcceptanceResult{}, domain.ErrNotificationExpired
	}
	result, err := prepareListingResult(message, "berlinflatsbot", p.parser, p.random)
	if err != nil {
		return domain.AcceptanceResult{}, err
	}
	id, err := uuid.NewRandomFromReader(p.random)
	if err != nil {
		return domain.AcceptanceResult{}, fmt.Errorf("generate acceptance notification ID: %w", err)
	}
	n := domain.Notification{ID: id, Kind: "acceptance", SourceMessageID: message.ID, UserID: user.ID, TelegramID: user.TelegramID,
		Status: "pending", CreatedAt: now, ExpiresAt: message.SentAt.Add(domain.SourceMessageMaxAge)}
	state := domain.DeliveryState{Delivery: domain.NotificationDelivery{Notification: n}, ParseStatus: result.Status,
		ParseReasonCode: result.ReasonCode, Filter: filter, SourceMessageNumber: message.MessageID}
	if result.Listing != nil {
		state.Listing = *result.Listing
		state.Delivery.ListingID, state.Delivery.URL = result.Listing.ID, result.Listing.URL
	}
	n, err = prepareAcceptanceReport(state)
	if err != nil {
		return domain.AcceptanceResult{}, err
	}
	return domain.AcceptanceResult{ParseResult: result, Notification: n}, nil
}

func prepareAcceptanceReport(state domain.DeliveryState) (domain.Notification, error) {
	n := state.Delivery.Notification
	status, reason := "parse_error", state.ParseReasonCode
	switch state.ParseStatus {
	case "ignored":
		status, reason = "ignored", "not_listing"
	case "parsed":
		if state.Filter == nil {
			status, reason = "insufficient_data", "no_active_filter"
		} else {
			match := domain.MatchListing(state.Listing, *state.Filter)
			status, reason = string(match.Status), match.Reason
		}
	}
	n.AcceptanceStatus, n.AcceptanceReason = status, reason
	if state.Filter != nil {
		n.FilterSnapshot = state.Filter.Clone()
	}
	header := fmt.Sprintf("Приёмочный тест #%d\nРезультат: %s", state.SourceMessageNumber, status)
	if reason != "" {
		header += "\nПричина: " + acceptanceReason(reason)
	}
	if reason == "invalid_filter" && state.Filter != nil {
		if err := state.Filter.Validate(); err != nil {
			header += "\n" + err.Error()
		}
	}
	n.Text = header
	if state.ParseStatus == "parsed" {
		body, err := compactNotificationLimit(state.Listing, "ru", 4096-notificationUnits(header)-2)
		if err != nil {
			return n, err
		}
		n.Text += "\n\n" + body
	}
	return n, nil
}

func acceptanceReason(code string) string {
	reasons := map[string]string{
		"invalid_filter":    "активный фильтр некорректен; проверь диапазоны [min, max)",
		"no_active_filter":  "нет активного фильтра",
		"rooms":             "количество комнат вне диапазона",
		"price":             "цена вне диапазона",
		"area":              "площадь вне диапазона",
		"district":          "район не входит в выбранные",
		"rental_period":     "срок аренды не подходит",
		"unknown_area":      "площадь не указана, а фильтр её ограничивает",
		"unknown_district":  "район не определён, а фильтр его ограничивает",
		"not_listing":       "служебное сообщение, не объявление",
		"unknown_format":    "текст не соответствует шаблону BerlinFlatsBot",
		"invalid_rooms":     "некорректное количество комнат",
		"conflicting_rooms": "комнаты в тексте и предпросмотре ссылки не совпадают",
	}
	if reason := reasons[code]; reason != "" {
		return reason + " (" + code + ")"
	}
	return code
}
