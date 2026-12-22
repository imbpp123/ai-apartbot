package telegrambot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"golang.org/x/sync/errgroup"

	"apartbot/internal/domain"
	"apartbot/internal/observability"
	"apartbot/internal/service"
)

// deliveryWorkers is the number of users that can get notifications in parallel.
const deliveryWorkers = 4

type userService interface {
	Register(context.Context, int64) (domain.User, error)
	Get(context.Context, int64) (domain.User, error)
	Unblock(context.Context, int64) error
}

type Dialogue interface {
	Handle(context.Context, string, string) error
	Introduce(context.Context, string) error
	ConfirmationPrompt(context.Context) (string, error)
}

type SessionFactory interface {
	New(domain.User, service.Output) (Dialogue, error)
}

type telegramClient interface {
	messageClient
	Start(context.Context)
	GetMe(context.Context) (*models.User, error)
	GetWebhookInfo(context.Context) (*models.WebhookInfo, error)
}

type chatWorker struct {
	queue    chan *models.Message
	dialogue Dialogue
	overflow bool
	blocked  bool
	// blockedAt is the Unix time of the block.
	blockedAt int64
}

type Runtime struct {
	client      telegramClient
	users       userService
	factory     SessionFactory
	sender      *sender
	limit       chan struct{}
	queueSize   int
	mu          sync.Mutex
	chats       map[int64]*chatWorker
	seen        map[int64]bool
	recent      []int64
	recentIndex int
	workers     sync.WaitGroup
	cancel      context.CancelFunc
	fatal       bool
	delivery    *service.NotificationDelivery
}

type NotificationStore interface {
	service.NotificationDeliveryStore
	recipientStore
}

func (r *Runtime) ConfigureNotifications(store NotificationStore, random io.Reader, translations ...*service.Translations) {
	r.sender.recipients = store
	r.delivery = service.NewNotificationDelivery(store, r, random, translations...)
}

func New(token string, users userService, factory SessionFactory, concurrency, queueSize int) (*Runtime, error) {
	if concurrency < 1 || queueSize < 1 {
		return nil, fmt.Errorf("telegram concurrency and queue size must be positive")
	}

	r := &Runtime{users: users, factory: factory, limit: make(chan struct{}, concurrency), queueSize: queueSize, chats: make(map[int64]*chatWorker), seen: make(map[int64]bool)}
	client, err := bot.New(token, bot.WithSkipGetMe(), bot.WithWorkers(1), bot.WithNotAsyncHandlers(), bot.WithAllowedUpdates(bot.AllowedUpdates{"message"}), bot.WithDefaultHandler(r.handleUpdate), bot.WithErrorsHandler(r.pollError))
	if err != nil {
		return nil, fmt.Errorf("cannot create Telegram bot; check TELEGRAM_BOT_TOKEN")
	}

	r.client = client
	r.sender = &sender{client: client}
	return r, nil
}

func (r *Runtime) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r.mu.Lock()
	r.cancel = cancel
	r.mu.Unlock()

	startup, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	slog.Info("checking Telegram connection", "component", "telegram")
	if _, err := r.client.GetMe(startup); err != nil {
		return fmt.Errorf("cannot authenticate Telegram bot; check token and connection")
	}

	info, err := r.client.GetWebhookInfo(startup)
	if err != nil {
		return fmt.Errorf("cannot check Telegram webhook")
	}
	if info.URL != "" {
		return fmt.Errorf("telegram webhook is active; remove it before using long polling")
	}

	slog.Info("Telegram bot ready; starting long polling", "component", "telegram")
	group, runCtx := errgroup.WithContext(ctx)
	group.Go(func() error {
		defer observability.Recover()
		r.client.Start(runCtx)
		cancel()
		return nil
	})
	if r.delivery != nil {
		tasks := []func(context.Context) error{r.delivery.Watch}
		for range deliveryWorkers {
			tasks = append(tasks, r.delivery.Run)
		}

		for _, task := range tasks {
			group.Go(func() error {
				defer observability.Recover()
				err := task(runCtx)
				cancel()
				if err != nil && !errors.Is(err, ctx.Err()) {
					return err
				}
				return nil
			})
		}
	}
	err = group.Wait()
	cancel()
	r.workers.Wait()
	r.mu.Lock()
	fatal := r.fatal
	r.mu.Unlock()
	if fatal {
		return fmt.Errorf("telegram polling stopped; check token and ensure only one bot instance is running")
	}
	return err
}

func (r *Runtime) pollError(err error) {
	defer observability.Recover()

	if errors.Is(err, context.Canceled) {
		return
	}

	if errors.Is(err, bot.ErrorUnauthorized) || errors.Is(err, bot.ErrorConflict) {
		slog.Error("polling failed; stopping bot", "component", "telegram")
		r.mu.Lock()
		r.fatal = true
		if r.cancel != nil {
			r.cancel()
		}
		r.mu.Unlock()
		return
	}

	slog.Warn("polling failed; waiting for reconnect", "component", "telegram")
}

func (r *Runtime) handleUpdate(ctx context.Context, _ *bot.Bot, update *models.Update) {
	defer observability.Recover()

	if update == nil || update.Message == nil || update.Message.From == nil {
		return
	}

	message := update.Message
	if message.Chat.Type != models.ChatTypePrivate || message.From.IsBot || message.From.ID <= 0 || message.Chat.ID != message.From.ID || ctx.Err() != nil {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seen[update.ID] {
		return
	}

	// Keep a bounded duplicate window for this process, including rejected updates.
	if len(r.recent) == 4096 {
		delete(r.seen, r.recent[r.recentIndex])
		r.recent[r.recentIndex] = update.ID
		r.recentIndex = (r.recentIndex + 1) % len(r.recent)
	} else {
		r.recent = append(r.recent, update.ID)
	}
	r.seen[update.ID] = true

	telegramID := message.From.ID
	worker := r.chats[telegramID]
	if worker == nil {
		worker = &chatWorker{queue: make(chan *models.Message, r.queueSize)}
		r.chats[telegramID] = worker
		r.workers.Go(func() {
			defer observability.Recover()
			r.serve(ctx, telegramID, worker)
		})
	}

	select {
	case worker.queue <- message:
	default:
		worker.overflow = true
	}
}

func (r *Runtime) serve(ctx context.Context, chatID int64, worker *chatWorker) {
	for {
		select {
		case <-ctx.Done():
			return
		case message := <-worker.queue:
			select {
			case <-ctx.Done():
				return
			case r.limit <- struct{}{}:
			}

			if ctx.Err() == nil {
				r.process(ctx, worker, message)
			}
			<-r.limit

			r.mu.Lock()
			overflow := worker.overflow
			worker.overflow = false
			r.mu.Unlock()
			if overflow && !worker.blocked {
				r.reply(ctx, worker, chatID, "Too many messages. Some messages were skipped. Please wait for a reply and send them again.")
			}
		}
	}
}

func (r *Runtime) process(ctx context.Context, worker *chatWorker, message *models.Message) {
	telegramID := message.From.ID
	text := strings.TrimSpace(message.Text)
	command := text
	if fields := strings.Fields(text); len(fields) > 0 && strings.HasPrefix(fields[0], "/start") {
		command = fields[0]
	}
	if at := strings.IndexByte(command, '@'); at >= 0 && strings.HasPrefix(command, "/") {
		command = command[:at]
	}

	if command != "/start" {
		// Skip messages that were already in the queue when the user blocked the bot.
		if worker.blocked && int64(message.Date) <= worker.blockedAt {
			return
		}
		if err := r.users.Unblock(ctx, telegramID); err != nil {
			r.failed(ctx, worker, telegramID)
			return
		}

		worker.blocked = false
	}

	if command == "/start" || worker.dialogue == nil {
		var user domain.User
		var err error
		registered := false
		if command == "/start" {
			user, err = r.users.Register(ctx, telegramID)
		} else {
			user, err = r.users.Get(ctx, telegramID)
			if errors.Is(err, domain.ErrUserNotFound) {
				user, err = r.users.Register(ctx, telegramID)
				registered = err == nil
			}
		}
		if err == nil && worker.dialogue == nil {
			worker.dialogue, err = r.factory.New(user, chatOutput{r.sender, telegramID})
		}
		if err != nil {
			r.failed(ctx, worker, telegramID)
			return
		}

		worker.blocked = false
		if command == "/start" || registered {
			if !r.introduce(ctx, worker, telegramID, message.From.LanguageCode) {
				return
			}
			if command == "/start" {
				return
			}
		}
	}

	if message.Text == "" {
		r.reply(ctx, worker, telegramID, "Only text messages are supported. Please send your requirements as text.")
		return
	}

	if err := worker.dialogue.Handle(ctx, command, message.From.LanguageCode); err != nil {
		if errors.Is(err, bot.ErrorForbidden) {
			worker.block()
			worker.dialogue = nil
			return
		}

		r.failed(ctx, worker, telegramID)
		return
	}

	prompt, err := worker.dialogue.ConfirmationPrompt(ctx)
	if err != nil {
		r.failed(ctx, worker, telegramID)
		return
	}
	if prompt != "" {
		r.reply(ctx, worker, telegramID, prompt)
	}
}

func (w *chatWorker) block() {
	w.blocked = true
	w.blockedAt = time.Now().Unix()
}

func (r *Runtime) failed(ctx context.Context, worker *chatWorker, chatID int64) {
	worker.dialogue = nil
	slog.Error("dialogue failed", "component", "telegram")
	r.reply(ctx, worker, chatID, "Request failed. Please try again. Filter activation may need a new summary.")
}

func (r *Runtime) reply(ctx context.Context, worker *chatWorker, chatID int64, text string) {
	if err := r.sender.send(ctx, chatID, text); err != nil {
		worker.dialogue = nil
		if errors.Is(err, bot.ErrorForbidden) {
			worker.block()
		}

		slog.Error("message delivery failed", "component", "telegram")
	}
}
