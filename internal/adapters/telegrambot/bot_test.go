package telegrambot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/google/uuid"

	"apartbot/internal/domain"
	"apartbot/internal/service"
)

type sentMessage struct {
	chatID int64
	text   string
}

type clientStub struct {
	mu       sync.Mutex
	messages []sentMessage
	params   []*bot.SendMessageParams
	sender   *sender
	errors   []error
	onSend   func()
	start    func(context.Context)
	initErr  error
	webhook  string
}

func (c *clientStub) SendMessage(_ context.Context, params *bot.SendMessageParams) (*models.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.messages = append(c.messages, sentMessage{params.ChatID.(int64), params.Text})
	c.params = append(c.params, params)
	if c.sender != nil {
		// Delivery tests bypass elapsed pacing; limiter behavior is tested separately.
		c.sender.mu.Lock()
		c.sender.next = time.Time{}
		c.sender.chats = nil
		c.sender.mu.Unlock()
	}
	if c.onSend != nil {
		c.onSend()
	}
	if len(c.errors) > 0 {
		err := c.errors[0]
		c.errors = c.errors[1:]
		if err != nil {
			return nil, err
		}
	}

	return &models.Message{ID: 123}, nil
}

func (c *clientStub) texts() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var texts []string
	for _, message := range c.messages {
		texts = append(texts, message.text)
	}

	return strings.Join(texts, "\n")
}

func (c *clientStub) Start(ctx context.Context) {
	if c.start != nil {
		c.start(ctx)
	}
}

func (c *clientStub) GetMe(context.Context) (*models.User, error) {
	return &models.User{}, c.initErr
}

func (c *clientStub) GetWebhookInfo(context.Context) (*models.WebhookInfo, error) {
	return &models.WebhookInfo{URL: c.webhook}, c.initErr
}

type usersStub struct {
	mu            sync.Mutex
	users         map[int64]domain.User
	registrations int
	unblocks      int
	lookupErr     error
	registerErr   error
	err           error
}

func (u *usersStub) Register(_ context.Context, id int64) (domain.User, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.registrations++
	if u.registerErr != nil {
		return domain.User{}, u.registerErr
	}
	if u.err != nil {
		return domain.User{}, u.err
	}
	if u.users[id].ID == uuid.Nil {
		u.users[id] = domain.User{ID: uuid.New()}
	}

	return u.users[id], nil
}

func (u *usersStub) Get(_ context.Context, id int64) (domain.User, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.lookupErr != nil {
		return domain.User{}, u.lookupErr
	}
	if u.err != nil {
		return domain.User{}, u.err
	}
	if u.users[id].ID == uuid.Nil {
		return domain.User{}, domain.ErrUserNotFound
	}

	return u.users[id], nil
}

func (u *usersStub) Unblock(context.Context, int64) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.unblocks++

	return u.err
}

type dialogueStub struct {
	languages       []string
	handleLanguages []string
	introErr        error
	output          service.Output
	handle          func(context.Context, string) error
	prompt          string
	err             error
}

func (d *dialogueStub) Introduce(ctx context.Context, language string) error {
	d.languages = append(d.languages, language)
	if d.introErr != nil {
		return d.introErr
	}

	return d.output.Write(ctx, "Hi! Generated introduction")
}

func (d *dialogueStub) Handle(ctx context.Context, text, language string) error {
	d.handleLanguages = append(d.handleLanguages, language)
	if d.handle != nil {
		return d.handle(ctx, text)
	}
	if d.err != nil {
		return d.err
	}

	return d.output.Write(ctx, "Reply: "+text)
}

func (d *dialogueStub) ConfirmationPrompt(context.Context) (string, error) {
	return d.prompt, nil
}

type factoryStub struct {
	mu    sync.Mutex
	ids   []uuid.UUID
	users []domain.User
	err   error
}

func (f *factoryStub) New(user domain.User, output service.Output) (Dialogue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ids = append(f.ids, user.ID)
	f.users = append(f.users, user)
	return &dialogueStub{output: output}, f.err
}

func newRuntime(t *testing.T, concurrency, queue int) (*Runtime, *clientStub, *usersStub, *factoryStub) {
	t.Helper()
	users := &usersStub{users: make(map[int64]domain.User)}
	factory := &factoryStub{}
	r, err := New("123:test-token", users, factory, concurrency, queue)
	if err != nil {
		t.Fatal(err)
	}

	client := &clientStub{sender: r.sender}
	r.client = client
	r.sender.client = client
	return r, client, users, factory
}

func privateUpdate(id, chatID int64, text string) *models.Update {
	return &models.Update{ID: id, Message: &models.Message{Text: text, From: &models.User{ID: chatID}, Chat: models.Chat{ID: chatID, Type: models.ChatTypePrivate}}}
}

func TestProcessCommandsAndResumption(t *testing.T) {
	r, client, users, factory := newRuntime(t, 2, 4)
	worker := &chatWorker{}
	for _, text := range []string{"hello", "/start payload", "hello", "/start", "next", "/start@apartbot", ""} {
		r.process(t.Context(), worker, privateUpdate(1, 42, text).Message)
	}
	if users.registrations != 4 || len(users.users) != 1 || len(factory.ids) != 1 {
		t.Fatal("commands replaced the saved user or active session", users, factory.ids)
	}
	for _, want := range []string{"Reply: hello", "Reply: next", "Only text"} {
		if !strings.Contains(client.texts(), want) {
			t.Fatal("missing command response", want, client.texts())
		}
	}
}

func TestProcessRestoresRegisteredUser(t *testing.T) {
	r, client, users, factory := newRuntime(t, 1, 1)
	users.users[42] = domain.User{ID: uuid.New(), TelegramID: "42"}
	r.process(t.Context(), &chatWorker{}, privateUpdate(1, 42, "hello").Message)
	if users.registrations != 0 || len(factory.ids) != 1 || factory.ids[0] != users.users[42].ID || !strings.Contains(client.texts(), "Reply: hello") {
		t.Fatal("saved user was not restored", client.texts())
	}
	if len(client.messages) != 1 || client.messages[0].chatID != 42 {
		t.Fatal("reply did not use the Telegram user ID", client.messages)
	}

	if len(factory.users) != 1 || factory.users[0] != users.users[42] {
		t.Fatal("factory did not get the user with its Telegram ID", factory.users)
	}
}

func TestProcessErrorsArePrivate(t *testing.T) {
	for _, stage := range []string{"storage", "factory", "dialogue"} {
		t.Run(stage, func(t *testing.T) {
			r, client, users, factory := newRuntime(t, 1, 1)
			var logs bytes.Buffer
			setLogOutput(t, &logs)
			secret := errors.New("password=test-secret")
			worker := &chatWorker{}
			switch stage {
			case "storage":
				users.err = secret
			case "factory":
				factory.err = secret
			case "dialogue":
				worker.dialogue = &dialogueStub{err: secret}
			}
			text := "/start"
			if stage == "dialogue" {
				text = "hello"
			}
			r.process(t.Context(), worker, privateUpdate(1, 42, text).Message)
			if strings.Contains(client.texts(), "test-secret") || !strings.Contains(client.texts(), "Request failed") || worker.dialogue != nil {
				t.Fatal("internal failure leaked or kept permission", client.texts())
			}
			if strings.Contains(logs.String(), "test-secret") || !strings.Contains(logs.String(), `level=ERROR msg="dialogue failed"`) {
				t.Fatal("failure log is missing or leaked private data", logs.String())
			}
		})
	}
}

func TestForbiddenAndFailedPrompt(t *testing.T) {
	for _, failure := range []error{bot.ErrorForbidden, errors.New("network failed")} {
		r, client, users, _ := newRuntime(t, 1, 1)
		client.errors = []error{failure}
		worker := &chatWorker{dialogue: &dialogueStub{prompt: "Confirm?", handle: func(context.Context, string) error { return nil }}}
		r.process(t.Context(), worker, privateUpdate(1, 42, "ready").Message)
		if worker.dialogue != nil || worker.blocked != errors.Is(failure, bot.ErrorForbidden) {
			t.Fatal("failed prompt kept activation state", worker)
		}
		if worker.blocked {
			before := client.texts()
			r.process(t.Context(), worker, privateUpdate(2, 42, "retry").Message)
			if client.texts() != before {
				t.Fatal("blocked user was contacted again")
			}
			r.process(t.Context(), worker, privateUpdate(3, 42, "/start").Message)
			if worker.blocked || worker.dialogue == nil {
				t.Fatal("new start did not restore delivery")
			}

			worker.block()
			later := privateUpdate(4, 42, "I am back").Message
			later.Date = int(worker.blockedAt) + 1
			unblocks := users.unblocks
			r.process(t.Context(), worker, later)
			if worker.blocked || users.unblocks != unblocks+1 || !strings.Contains(client.texts(), "Reply: I am back") {
				t.Fatal("new message did not restore delivery", client.texts())
			}
		}
	}
}

func TestDispatchIgnoresOtherUpdates(t *testing.T) {
	r, _, _, _ := newRuntime(t, 1, 1)
	group := privateUpdate(1, 42, "hello")
	group.Message.Chat.Type = models.ChatTypeGroup
	botMessage := privateUpdate(2, 42, "hello")
	botMessage.Message.From.IsBot = true
	wrongID := privateUpdate(3, 42, "hello")
	wrongID.Message.Chat.ID = 43
	for _, update := range []*models.Update{nil, {}, {Message: &models.Message{}}, group, botMessage, wrongID} {
		r.handleUpdate(t.Context(), nil, update)
	}
	if len(r.chats) != 0 {
		t.Fatal("non-private update created a worker")
	}
}

func TestOrderedQueueDuplicatesAndOverflow(t *testing.T) {
	r, client, _, _ := newRuntime(t, 1, 2)
	ctx, cancel := context.WithCancel(t.Context())
	defer func() { cancel(); r.workers.Wait() }()
	started := make(chan struct{})
	release := make(chan struct{})
	processed := make(chan string, 4)
	worker := &chatWorker{queue: make(chan *models.Message, 2), dialogue: &dialogueStub{handle: func(ctx context.Context, text string) error {
		if text == "first" {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		processed <- text
		return nil
	}}}
	r.chats[42] = worker
	r.workers.Go(func() { r.serve(ctx, 42, worker) })
	r.handleUpdate(ctx, nil, privateUpdate(1, 42, "first"))
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not start")
	}
	for _, update := range []*models.Update{privateUpdate(2, 42, "second"), privateUpdate(2, 42, "duplicate"), privateUpdate(3, 42, "third"), privateUpdate(4, 42, "dropped")} {
		r.handleUpdate(ctx, nil, update)
	}
	close(release)
	for _, want := range []string{"first", "second", "third"} {
		select {
		case got := <-processed:
			if got != want {
				t.Fatal("message order changed", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("queued message was not processed")
		}
	}
	if !strings.Contains(client.texts(), "Some messages were skipped") {
		t.Fatal("queue overflow was silent", client.texts())
	}
	select {
	case extra := <-processed:
		t.Fatal("duplicate or overflow was processed", extra)
	default:
	}
}

func TestRuntimeStartupAndFatalPolling(t *testing.T) {
	for _, stage := range []string{"auth", "webhook", "conflict", "cancel"} {
		t.Run(stage, func(t *testing.T) {
			r, client, _, _ := newRuntime(t, 1, 1)
			var logs bytes.Buffer
			setLogOutput(t, &logs)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch stage {
			case "auth":
				client.initErr = errors.New("token=test-secret")
			case "webhook":
				client.webhook = "https://example.test/secret"
			case "conflict":
				client.start = func(ctx context.Context) {
					if !strings.Contains(logs.String(), "Telegram bot ready; starting long polling") {
						t.Fatal("polling started without a ready log", logs.String())
					}
					r.pollError(bot.ErrorConflict)
					<-ctx.Done()
				}
			case "cancel":
				client.start = func(context.Context) { cancel() }
			}
			err := r.Run(ctx)
			if stage == "cancel" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || strings.Contains(err.Error(), "test-secret") {
				t.Fatal("startup error was ignored or leaked", err)
			}
			ready := strings.Contains(logs.String(), "Telegram bot ready; starting long polling")
			if ready != (stage == "cancel" || stage == "conflict") || !strings.Contains(logs.String(), `level=INFO msg="checking Telegram connection"`) || strings.Contains(logs.String(), "secret") {
				t.Fatal("wrong startup logs", logs.String())
			}
			if stage == "conflict" && !strings.Contains(logs.String(), `level=ERROR msg="polling failed; stopping bot"`) {
				t.Fatal("fatal polling error has no error log", logs.String())
			}
		})
	}
}

func TestSenderSplitsUnicodeAndStopsOnFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		client := &clientStub{}
		s := &sender{client: client}
		client.sender = s
		if fail {
			client.errors = []error{nil, bot.ErrorForbidden}
		}
		text := strings.Repeat("😀", 4097)
		err := s.send(t.Context(), 42, text)
		if fail {
			if !errors.Is(err, bot.ErrorForbidden) || len(client.messages) != 2 {
				t.Fatal("partial delivery continued", err, client.messages)
			}
			continue
		}
		var got strings.Builder
		for _, message := range client.messages {
			if len(utf16.Encode([]rune(message.text))) > 4096 || message.chatID != 42 {
				t.Fatal("invalid Telegram chunk")
			}
			got.WriteString(message.text)
		}
		if err != nil || got.String() != text || len(client.messages) != 3 {
			t.Fatal("split changed the message", err)
		}
	}
}

func TestSenderRetriesOnlyRateLimits(t *testing.T) {
	client := &clientStub{errors: []error{&bot.TooManyRequestsError{RetryAfter: 0}, nil}}
	s := &sender{client: client}
	client.sender = s
	if err := s.send(t.Context(), 42, "hello"); err != nil || len(client.messages) != 2 {
		t.Fatal("rate limit was not retried", err)
	}

	failure := errors.New("network failed after send")
	client.errors = []error{failure}
	if err := s.send(t.Context(), 42, "next"); !errors.Is(err, failure) || len(client.messages) != 3 {
		t.Fatal("ambiguous send was retried", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	client.errors = []error{&bot.TooManyRequestsError{RetryAfter: 3600}}
	client.onSend = cancel
	if err := s.send(ctx, 42, "canceled"); !errors.Is(err, context.Canceled) {
		t.Fatal("retry ignored cancellation", err)
	}
}

func TestLimiterCancellationAndPacing(t *testing.T) {
	s := &sender{}
	if err := s.wait(t.Context(), 42); err != nil {
		t.Fatal(err)
	}
	if s.chats[42].Sub(s.next) != 960*time.Millisecond {
		t.Fatal("chat and global pacing were not reserved")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.wait(ctx, 42); !errors.Is(err, context.Canceled) {
		t.Fatal("limiter ignored cancellation", err)
	}
}

func TestConstructorValidationAndSafeLogs(t *testing.T) {
	for _, pair := range [][2]int{{0, 1}, {1, 0}, {-1, 1}} {
		if _, err := New("token", nil, nil, pair[0], pair[1]); err == nil {
			t.Fatal("invalid worker settings accepted")
		}
	}
	if _, err := New("", nil, nil, 1, 1); err == nil {
		t.Fatal("empty token accepted")
	}
	var logs bytes.Buffer
	setLogOutput(t, &logs)
	r, err := New("123:secret", nil, nil, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	r.pollError(errors.New("secret database password"))
	r.pollError(context.Canceled)
	if strings.Contains(logs.String(), "secret") || strings.Count(logs.String(), "polling failed") != 1 || !strings.Contains(logs.String(), "level=WARN") {
		t.Fatal("logs leaked credentials", logs.String())
	}
}

func TestDifferentUsersRunInParallel(t *testing.T) {
	r, _, _, _ := newRuntime(t, 2, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer func() { cancel(); r.workers.Wait() }()
	started := make(chan string, 2)
	for _, id := range []int64{41, 42} {
		worker := &chatWorker{queue: make(chan *models.Message, 1), dialogue: &dialogueStub{handle: func(ctx context.Context, text string) error {
			started <- text
			<-ctx.Done()
			return ctx.Err()
		}}}
		r.chats[id] = worker
		r.workers.Go(func() { r.serve(ctx, id, worker) })
		r.handleUpdate(ctx, nil, privateUpdate(id, id, "running"))
	}
	var got []string
	for range 2 {
		select {
		case text := <-started:
			got = append(got, text)
		case <-time.After(5 * time.Second):
			t.Fatal("one user blocked another")
		}
	}
	if !reflect.DeepEqual(got, []string{"running", "running"}) {
		t.Fatal(got)
	}
}

func TestDuplicateWindowIsBounded(t *testing.T) {
	r, _, _, _ := newRuntime(t, 1, 1)
	r.chats[42] = &chatWorker{queue: make(chan *models.Message, 1)}
	for id := int64(1); id <= 4100; id++ {
		r.handleUpdate(t.Context(), nil, privateUpdate(id, 42, "hello"))
	}
	if len(r.seen) != 4096 || len(r.recent) != 4096 || r.seen[1] || !r.seen[4100] {
		t.Fatal("duplicate window is unbounded or evicted the wrong update")
	}
}

func TestProcessRegistersFirstMessage(t *testing.T) {
	for _, tc := range []struct {
		name, text, reply string
	}{
		{"text", "Ищу квартиру до 900 евро", "Reply: Ищу квартиру до 900 евро"},
		{"unknown command", "/other", "Reply: /other"},
		{"attachment", "", "Only text messages are supported."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, client, users, factory := newRuntime(t, 1, 1)
			worker := &chatWorker{}
			r.process(t.Context(), worker, privateUpdate(1, 42, tc.text).Message)
			if users.registrations != 1 || len(users.users) != 1 || len(factory.ids) != 1 || factory.ids[0] != users.users[42].ID {
				t.Fatal("first message did not register its user", users.registrations, factory.ids)
			}
			if len(client.messages) != 2 || !strings.HasPrefix(client.messages[0].text, "Hi!") || client.messages[1].chatID != 42 || !strings.HasPrefix(client.messages[1].text, tc.reply) {
				t.Fatal("first message was not processed right away", client.messages)
			}

			worker.dialogue = nil
			r.process(t.Context(), worker, privateUpdate(2, 42, "next").Message)
			if users.registrations != 1 || len(factory.ids) != 2 || factory.ids[0] != factory.ids[1] || len(client.messages) != 3 || client.messages[2].text != "Reply: next" {
				t.Fatal("new dialogue replaced the registered user", users.registrations, factory.ids, client.texts())
			}
		})
	}
}

func TestFirstMessageRegistrationFailures(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		lookupErr, registerErr error
		registrations          int
	}{
		{"lookup", errors.New("password=test-secret"), nil, 0},
		{"lookup canceled", context.Canceled, nil, 0},
		{"registration", nil, errors.New("password=test-secret"), 1},
		{"registration canceled", nil, context.Canceled, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, client, users, factory := newRuntime(t, 1, 1)
			users.lookupErr = tc.lookupErr
			users.registerErr = tc.registerErr
			worker := &chatWorker{}
			r.process(t.Context(), worker, privateUpdate(1, 42, "first message").Message)
			if users.registrations != tc.registrations || len(users.users) != 0 || len(factory.ids) != 0 || worker.dialogue != nil {
				t.Fatal("failed registration created a user or processed the text", users.registrations, factory.ids)
			}
			if !strings.Contains(client.texts(), "Request failed") || strings.Contains(client.texts(), "test-secret") {
				t.Fatal("failure was silent or leaked private data", client.texts())
			}
		})
	}
}

func TestFirstMessageRegistersWrappedMissingUser(t *testing.T) {
	r, client, users, factory := newRuntime(t, 1, 1)
	users.lookupErr = fmt.Errorf("lookup: %w", domain.ErrUserNotFound)
	r.process(t.Context(), &chatWorker{}, privateUpdate(1, 42, "hello").Message)
	if users.registrations != 1 || len(factory.ids) != 1 || len(client.messages) != 2 || client.messages[1].text != "Reply: hello" {
		t.Fatal("wrapped missing user was not registered", users.registrations, client.texts())
	}
}

func TestSenderPreservesParagraphs(t *testing.T) {
	for _, text := range []string{
		"Сохранено: 1 комната, до 1500 евро в месяц.\n\nХотите добавить или изменить что-нибудь ещё?",
		"A kitchen is not a supported filter condition. Other conditions are saved.\n\nWould you like to change anything else?",
		"Rooms: 1\nPrice: up to 1500\nLocation: Mitte",
		strings.Repeat("a", 4095) + "\n\nWould you like to add anything else?",
	} {
		client := &clientStub{}
		s := &sender{client: client}
		client.sender = s
		if err := s.send(t.Context(), 42, text); err != nil {
			t.Fatal(err)
		}

		var sent strings.Builder
		for _, message := range client.messages {
			if message.chatID != 42 {
				t.Fatal("reply sent to the wrong chat")
			}
			sent.WriteString(message.text)
		}
		if sent.String() != text {
			t.Fatal("Telegram paragraph breaks changed", sent.String())
		}
	}
}

func setLogOutput(t *testing.T, output io.Writer) {
	t.Helper()
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
}
