package telegrambot

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/google/uuid"

	"apartbot/internal/adapters/berlinflats"
	"apartbot/internal/domain"
	"apartbot/internal/service"
)

type recipientStub struct {
	state   domain.TelegramRecipient
	err     error
	blocked []int64
}

func TestTelegramRetryDelayDoesNotOverflow(t *testing.T) {
	for _, tc := range []struct {
		seconds int
		want    time.Duration
	}{
		{-1, time.Second}, {0, time.Second}, {7, 7 * time.Second}, {int(^uint(0) >> 1), time.Duration(1<<63 - 1)},
	} {
		if got := telegramRetryDelay(tc.seconds); got != tc.want {
			t.Fatalf("delay for %d = %v, want %v", tc.seconds, got, tc.want)
		}
	}
}

func TestNotificationDoesNotSplitDialogueReply(t *testing.T) {
	r, client, _, _ := newRuntime(t, 1, 1)
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	client.onSend = func() {
		once.Do(func() {
			close(entered)
			<-release
		})
	}
	dialogueDone, notificationDone := make(chan error, 1), make(chan error, 1)
	go func() { dialogueDone <- r.sender.send(t.Context(), 42, strings.Repeat("a", 4097)) }()
	<-entered
	go func() {
		_, err := r.SendNotification(t.Context(), "42", func(context.Context) (service.NotificationMessage, error) {
			return service.NotificationMessage{Text: "Notification"}, nil
		})
		notificationDone <- err
	}()
	close(release)
	if err := <-dialogueDone; err != nil {
		t.Fatal(err)
	}
	if err := <-notificationDone; err != nil {
		t.Fatal(err)
	}
	if len(client.messages) != 3 || len(client.messages[0].text) != 4096 || client.messages[1].text != "a" || client.messages[2].text != "Notification" {
		t.Fatal("notification interleaved dialogue chunks", client.messages)
	}
}

func (s *recipientStub) TelegramRecipient(context.Context, string) (domain.TelegramRecipient, error) {
	return s.state, s.err
}

func (s *recipientStub) BlockTelegram(_ context.Context, _ string, epoch int64) error {
	s.blocked = append(s.blocked, epoch)
	return s.err
}

func TestNotificationSenderOneAttemptAndSafeErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code string
	}{
		{nil, ""},
		{bot.ErrorForbidden, "forbidden"},
		{bot.ErrorUnauthorized, "unauthorized"},
		{bot.ErrorBadRequest, "invalid_request"},
		{bot.ErrorNotFound, "invalid_request"},
		{bot.ErrorConflict, "invalid_request"},
		{&bot.MigrateError{MigrateToChatID: 42}, "invalid_recipient"},
		{&bot.TooManyRequestsError{RetryAfter: 60}, "rate_limited"},
		{errors.New("https://api.telegram.org/bot-secret-token network failed"), "temporary"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			r, client, _, _ := newRuntime(t, 1, 1)
			if tc.err != nil {
				client.errors = []error{tc.err}
			}
			called := false
			messageID, err := r.SendNotification(t.Context(), "42", func(context.Context) (service.NotificationMessage, error) {
				called = true
				return service.NotificationMessage{Text: "Prepared"}, nil
			})
			if !called || len(client.messages) != 1 || client.messages[0].text != "Prepared" {
				t.Fatal("notification was retried or changed", err)
			}
			if tc.err == nil {
				if err != nil || messageID != 123 {
					t.Fatal("Telegram message ID lost", messageID, err)
				}
			} else {
				var failure *service.DeliveryError
				if !errors.As(err, &failure) || failure.Code != tc.code || strings.Contains(err.Error(), "secret") {
					t.Fatal("error classification or redaction failed", err)
				}
				if tc.code == "rate_limited" && (failure.RetryAfter != time.Minute || r.sender.cooldown.IsZero()) {
					t.Fatal("shared cooldown was not applied", failure)
				}
			}
		})
	}
}

func TestNotificationSenderSkipsInvalidWork(t *testing.T) {
	for _, mode := range []string{"invalid recipient", "blocked", "missing user", "database error", "prepare error", "cancelled", "chat locked"} {
		t.Run(mode, func(t *testing.T) {
			r, client, _, _ := newRuntime(t, 1, 1)
			recipients := &recipientStub{}
			r.sender.recipients = recipients
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			id := "42"
			failure := errors.New("preparation failed")
			prepare := func(context.Context) (service.NotificationMessage, error) {
				return service.NotificationMessage{Text: "Prepared"}, nil
			}
			switch mode {
			case "invalid recipient":
				id = "not-an-ID"
			case "blocked":
				recipients.state.Blocked = true
			case "missing user":
				recipients.err = domain.ErrUserNotFound
			case "database error":
				recipients.err = failure
			case "prepare error":
				prepare = func(context.Context) (service.NotificationMessage, error) {
					return service.NotificationMessage{}, failure
				}
			case "cancelled":
				prepare = func(context.Context) (service.NotificationMessage, error) {
					cancel()
					return service.NotificationMessage{Text: "Prepared"}, nil
				}
			case "chat locked":
				unlock, err := r.sender.lockChat(ctx, 42)
				if err != nil {
					t.Fatal(err)
				}
				defer unlock()
				cancel()
			}
			_, err := r.SendNotification(ctx, id, prepare)
			if err == nil || len(client.messages) != 0 {
				t.Fatal("invalid work reached Telegram", err)
			}
		})
	}
}

func TestDialogueForbiddenIsPersisted(t *testing.T) {
	r, client, _, _ := newRuntime(t, 1, 1)
	recipients := &recipientStub{state: domain.TelegramRecipient{Epoch: 7}}
	r.sender.recipients = recipients
	client.errors = []error{bot.ErrorForbidden}
	if err := r.sender.send(t.Context(), 42, "Reply"); !errors.Is(err, bot.ErrorForbidden) || len(recipients.blocked) != 1 || recipients.blocked[0] != 7 {
		t.Fatal("blocked recipient was not persisted", err, recipients.blocked)
	}
}

type runtimeDeliveryStore struct {
	recipientStub
	claim domain.NotificationDelivery
	state *domain.DeliveryState
}

func (s *runtimeDeliveryStore) Claim(_ context.Context, token uuid.UUID, _ time.Time, until time.Time) (domain.NotificationDelivery, error) {
	claim := s.claim
	claim.ClaimToken, claim.LeaseUntil = token, until
	return claim, nil
}

func (s *runtimeDeliveryStore) CloseStale(context.Context, time.Time) (int, int, error) {
	return 0, 0, nil
}

func (s *runtimeDeliveryStore) Prepare(_ context.Context, claim domain.NotificationDelivery, _ time.Time, _ time.Time,
	prepare func(domain.DeliveryState) (domain.Notification, error)) (domain.NotificationDelivery, error) {
	state := domain.DeliveryState{Delivery: claim, Listing: domain.Listing{RentalPeriod: "long", Rooms: 2, PriceEUR: 100,
		Address: "Mitte, Berlin", URL: claim.URL, ExternalID: "1"}, SentAt: time.Now(), ParseStatus: "parsed", TelegramID: claim.TelegramID,
		Filter: &domain.ApartmentFilter{ID: uuid.New()}}
	if s.state != nil {
		state = *s.state
		state.Delivery = claim
	}
	n, err := prepare(state)
	claim.Notification = n
	claim.Attempts++
	return claim, err
}

type notificationHTTPClient func(*http.Request) (*http.Response, error)

func (c notificationHTTPClient) Do(request *http.Request) (*http.Response, error) {
	return c(request)
}

func TestNotificationDeliverySendsListingButtons(t *testing.T) {
	for _, tc := range []struct {
		name, language, kind, parseStatus, label string
		mapLabel                                 string
		address, locality                        string
		noFilter                                 bool
		translated                               bool
		cancelled                                bool
	}{
		{name: "Russian", language: "ru", parseStatus: "parsed", label: "🔗 Объявление", mapLabel: "🗺 Карта"},
		{name: "German", language: "de", parseStatus: "parsed", label: "🔗 Angebot", mapLabel: "🗺 Karte"},
		{name: "English", language: "en", parseStatus: "parsed", label: "🔗 Listing", mapLabel: "🗺 Map"},
		{name: "French catalog", language: "fr", parseStatus: "parsed", label: "🔗 Voir annonce", mapLabel: "🗺 Carte", translated: true},
		{name: "fallback", language: "fr", parseStatus: "parsed", label: "🔗 Listing", mapLabel: "🗺 Map"},
		{name: "acceptance", language: "de", kind: "acceptance", parseStatus: "parsed", label: "🔗 Объявление", mapLabel: "🗺 Карта"},
		{name: "acceptance without filter", kind: "acceptance", parseStatus: "parsed", label: "🔗 Объявление", mapLabel: "🗺 Карта", noFilter: true},
		{name: "acceptance ignored", kind: "acceptance", parseStatus: "ignored", noFilter: true},
		{name: "acceptance review", kind: "acceptance", parseStatus: "review", noFilter: true},
		{name: "selected locality", language: "ru", parseStatus: "parsed", label: "🔗 Объявление", mapLabel: "🗺 Карта", address: "Prenzlauer Berg", locality: "Prenzlauer Berg"},
		{name: "other locality", parseStatus: "parsed", address: "Weißensee", locality: "Prenzlauer Berg", cancelled: true},
		{name: "parent is not locality", parseStatus: "parsed", address: "Prenzlauer Berg", locality: "Pankow", cancelled: true},
		{name: "ambiguous source", parseStatus: "parsed", address: "Pankow", locality: "Pankow", cancelled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := make(chan url.Values, 1)
			httpClient := notificationHTTPClient(func(request *http.Request) (*http.Response, error) {
				if request.Method != http.MethodPost || request.URL.Path != "/bottest-token/sendMessage" {
					t.Errorf("unexpected Telegram request: %s %s", request.Method, request.URL.Path)
				}
				if err := request.ParseMultipartForm(1 << 20); err != nil {
					t.Error(err)
				}
				requests <- request.PostForm
				return &http.Response{StatusCode: http.StatusOK,
					Body: io.NopCloser(strings.NewReader(`{"ok":true,"result":{"message_id":123}}`))}, nil
			})

			client, err := bot.New("test-token", bot.WithSkipGetMe(), bot.WithHTTPClient(time.Second, httpClient))
			if err != nil {
				t.Fatal(err)
			}
			r := &Runtime{client: client, sender: &sender{client: client}}
			now := time.Now()
			address := tc.address
			if address == "" {
				address = "Straße des 17. Juni 1 & 2"
			}
			listing, err := (berlinflats.Parser{}).Parse(domain.SourceMessage{
				Text: "Long term: 2 rooms for €1000 flat offering at " + address + ", Berlin. https://www.immobilienscout24.de/expose/123",
			})
			if err != nil {
				t.Fatal(err)
			}
			store := &runtimeDeliveryStore{
				claim: domain.NotificationDelivery{Notification: domain.Notification{ID: uuid.New(), Kind: tc.kind,
					TelegramID: "42", URL: listing.URL, ExpiresAt: now.Add(time.Minute)}},
				state: &domain.DeliveryState{Listing: listing, SentAt: now, ParseStatus: tc.parseStatus,
					TelegramID: "42", SourceAccountID: 42, Filter: &domain.ApartmentFilter{NotificationLanguage: tc.language}},
			}
			if tc.locality != "" {
				store.state.Filter.Location = []string{tc.locality}
			}
			if tc.noFilter {
				store.state.Filter = nil
			}
			var catalogs *service.Translations
			if tc.translated {
				catalogs = service.NewTranslations(buttonTranslationStore{}, nil, "v1")
				if err := catalogs.Load(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			processor := service.NewNotificationDelivery(store, r, bytes.NewReader(make([]byte, 64)), catalogs)
			if worked, err := processor.ProcessOne(t.Context()); err != nil || !worked {
				t.Fatal("notification delivery failed", worked, err)
			}
			if tc.cancelled {
				select {
				case request := <-requests:
					t.Fatal("non-matching locality reached Telegram", request)
				default:
				}
				return
			}

			var request url.Values
			select {
			case request = <-requests:
			default:
				t.Fatal("notification did not reach Telegram")
			}
			if request.Get("chat_id") != "42" || request.Get("text") == "" {
				t.Fatal("notification content or recipient was lost", request)
			}
			if tc.parseStatus != "parsed" {
				if request.Get("reply_markup") != "" {
					t.Fatal("report has buttons for an unparsed listing", request)
				}
				return
			}
			body := request.Get("text")
			if request.Get("parse_mode") != "" {
				t.Fatal("notification uses a parse mode", request.Get("parse_mode"))
			}
			var entities []models.MessageEntity
			if err := json.Unmarshal([]byte(request.Get("entities")), &entities); err != nil {
				t.Fatal("bold entity is missing or invalid", err)
			}
			card := strings.SplitN(body[strings.Index(body, "🏠 "):], "\n", 2)[0]
			prefix := utf16.Encode([]rune(body[:strings.Index(body, "🏠 ")]))
			if len(entities) != 1 || entities[0].Type != models.MessageEntityTypeBold || entities[0].Offset != len(prefix) ||
				entities[0].Length != len(utf16.Encode([]rune(card))) {
				t.Fatal("bold entity does not cover the card line", entities, body)
			}
			if tc.kind == "acceptance" && entities[0].Offset == 0 {
				t.Fatal("acceptance report header is bold", entities)
			}
			if strings.Contains(body, listing.URL) || strings.Contains(body, "Новое объявление") ||
				strings.Contains(body, "New apartment") || strings.Contains(body, "Neues Wohnungsangebot") {
				t.Fatal("listing body has a heading or plain URL", body)
			}
			var markup models.InlineKeyboardMarkup
			if err := json.Unmarshal([]byte(request.Get("reply_markup")), &markup); err != nil {
				t.Fatal("listing buttons are missing or invalid", err)
			}
			if len(markup.InlineKeyboard) != 1 || len(markup.InlineKeyboard[0]) != 2 {
				t.Fatal("expected two buttons in one row", markup)
			}
			buttons := markup.InlineKeyboard[0]
			if buttons[0].Text != tc.label || buttons[0].URL != "https://www.immobilienscout24.de/expose/123" || buttons[0].CallbackData != "" {
				t.Fatal("listing button has the wrong target or language", buttons[0])
			}
			maps, err := url.Parse(buttons[1].URL)
			if err != nil {
				t.Fatal(err)
			}
			if buttons[1].Text != tc.mapLabel || buttons[1].CallbackData != "" || maps.Scheme != "https" || maps.Host != "www.google.com" ||
				maps.Path != "/maps/search/" || maps.Query().Get("api") != "1" || maps.Query().Get("query") != address+", Berlin" || len(maps.Query()) != 2 {
				t.Fatal("map button has the wrong address or URL", buttons[1])
			}
		})
	}
}

func (s *runtimeDeliveryStore) Finish(context.Context, domain.NotificationDelivery, domain.DeliveryResult) error {
	return nil
}

func TestRuntimeStopsOnDeliveryUnauthorized(t *testing.T) {
	r, client, _, _ := newRuntime(t, 1, 1)
	client.errors = []error{bot.ErrorUnauthorized}
	client.start = func(ctx context.Context) { <-ctx.Done() }
	store := &runtimeDeliveryStore{claim: domain.NotificationDelivery{Notification: domain.Notification{
		ID: uuid.New(), UserID: uuid.New(), TelegramID: "42", URL: "https://example.com/1", ExpiresAt: time.Now().Add(time.Minute),
	}}}
	r.ConfigureNotifications(store, rand.Reader)
	if err := r.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "TELEGRAM_BOT_TOKEN") {
		t.Fatal("delivery failure did not stop polling", err)
	}
}

type buttonTranslationStore struct{}

func (buttonTranslationStore) Read(context.Context, string, string) (domain.Translation, error) {
	return domain.Translation{}, nil
}

func (buttonTranslationStore) Save(_ context.Context, row domain.Translation) (domain.Translation, error) {
	return row, nil
}

func (buttonTranslationStore) List(context.Context, string) ([]domain.Translation, error) {
	c := service.EnglishCatalog()
	c["openListing"] = "Voir annonce"
	c["openMap"] = "Carte"
	return []domain.Translation{{ID: uuid.New(), Language: "fr", Version: "v1", Texts: c}}, nil
}

func TestSendNotificationBoldEntity(t *testing.T) {
	text := "🏠 2 rooms · €1000\n<b>Straße & *1_</b>\n\n🏢 Source: <i>"
	for _, tc := range []struct {
		name string
		bold *service.TextSpan
	}{
		{name: "bold", bold: &service.TextSpan{Offset: 0, Length: 18}},
		{name: "plain"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, client, _, _ := newRuntime(t, 1, 1)
			_, err := r.SendNotification(t.Context(), "42", func(context.Context) (service.NotificationMessage, error) {
				return service.NotificationMessage{Text: text, Bold: tc.bold}, nil
			})
			if err != nil || len(client.params) != 1 {
				t.Fatal("notification was not sent", err)
			}

			params := client.params[0]
			if params.Text != text || params.ParseMode != "" {
				t.Fatal("notification text was not sent as plain text", params.Text, params.ParseMode)
			}
			if tc.bold == nil {
				if len(params.Entities) != 0 {
					t.Fatal("plain notification has entities", params.Entities)
				}
				return
			}
			want := []models.MessageEntity{{Type: models.MessageEntityTypeBold, Offset: 0, Length: 18}}
			if !reflect.DeepEqual(params.Entities, want) {
				t.Fatal("wrong bold entity", params.Entities)
			}
		})
	}
}
