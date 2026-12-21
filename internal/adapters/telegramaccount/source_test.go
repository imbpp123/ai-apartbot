package telegramaccount

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"apartbot/internal/domain"
)

type sourceAPIStub struct {
	resolved *tg.ContactsResolvedPeer
	pages    []tg.MessagesMessagesClass
	requests []tg.MessagesGetHistoryRequest
	names    []string
	err      error
	failPage int
}

func (s *sourceAPIStub) ContactsResolveUsername(_ context.Context, request *tg.ContactsResolveUsernameRequest) (*tg.ContactsResolvedPeer, error) {
	s.names = append(s.names, request.Username)
	return s.resolved, s.err
}

func (s *sourceAPIStub) MessagesGetHistory(_ context.Context, request *tg.MessagesGetHistoryRequest) (tg.MessagesMessagesClass, error) {
	index := len(s.requests)
	s.requests = append(s.requests, *request)
	if s.err != nil && index == s.failPage {
		return nil, s.err
	}
	if index >= len(s.pages) {
		return &tg.MessagesMessages{}, nil
	}
	return s.pages[index], nil
}

type sourceStoreStub struct {
	mu          sync.Mutex
	cursor      int
	saved       []domain.SourceMessage
	checkpoints []int
	pruned      []time.Time
	fail        string
	err         error
}

func (s *sourceStoreStub) ReadCursor(_ context.Context, accountID int64, source string) (domain.SourceCursor, error) {
	if s.fail == "read" {
		return domain.SourceCursor{}, s.err
	}
	return domain.SourceCursor{AccountID: accountID, Source: source, MessageID: s.cursor}, nil
}

func (s *sourceStoreStub) SaveCursor(_ context.Context, cursor domain.SourceCursor) error {
	if s.fail == "cursor" {
		return s.err
	}
	s.checkpoints = append(s.checkpoints, cursor.MessageID)
	return nil
}

func (s *sourceStoreStub) SaveMessage(_ context.Context, message domain.SourceMessage) error {
	if s.fail == "message" {
		return s.err
	}
	s.saved = append(s.saved, message)
	return nil
}

func (s *sourceStoreStub) PruneExpired(_ context.Context, _ int64, _ string, now time.Time) error {
	if s.fail == "prune" {
		return s.err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruned = append(s.pruned, now)
	return nil
}

func sourceMessage(id int) *tg.Message {
	return &tg.Message{ID: id, Date: 1700000000, PeerID: &tg.PeerUser{UserID: 42}, Message: "Apartment"}
}

func testReader(api sourceAPI, store SourceStore) *sourceReader {
	return &sourceReader{api: api, store: store, accountID: 7, key: "user:42", peer: &tg.InputPeerUser{UserID: 42, AccessHash: 123}, interval: time.Millisecond, now: func() time.Time { return time.Unix(1700000000, 0).UTC() }}
}

func TestSourceSyncPagesAndMetadata(t *testing.T) {
	message := sourceMessage(13)
	message.Entities = []tg.MessageEntityClass{&tg.MessageEntityTextURL{Offset: 0, Length: 9, URL: "https://example.com/listing"}}
	message.ReplyMarkup = &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{Buttons: []tg.KeyboardInlineButton{{Text: "Open", Type: &tg.InlineButtonTypeURL{URL: "https://example.com/button"}}}}}}
	message.GroupedID = 99
	outgoing := sourceMessage(14)
	outgoing.Out = true
	other := sourceMessage(12)
	other.PeerID = &tg.PeerUser{UserID: 99}
	photo := sourceMessage(10)
	photo.Message = ""
	photo.Media = &tg.MessageMediaPhoto{}
	api := &sourceAPIStub{pages: []tg.MessagesMessagesClass{
		&tg.MessagesMessagesSlice{Messages: []tg.MessageClass{outgoing, message, other}},
		&tg.MessagesMessages{Messages: []tg.MessageClass{&tg.MessageService{ID: 11, Date: 1700000000}, photo, sourceMessage(9)}},
	}}
	store := &sourceStoreStub{cursor: 9}
	reader := testReader(api, store)
	if err := reader.sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(store.saved) != 2 || !reflect.DeepEqual(store.checkpoints, []int{14}) {
		t.Fatal("wrong saved messages or checkpoint", store.saved, store.checkpoints)
	}
	got := store.saved[0]
	if got.AccountID != 7 || got.Source != "user:42" || got.MessageID != 13 || got.Text != message.Message || !got.SentAt.Equal(time.Unix(1700000000, 0)) || !json.Valid(got.Payload) {
		t.Fatal("message data changed", got)
	}
	for _, value := range []string{"https://example.com/listing", "https://example.com/button", "99"} {
		if !strings.Contains(string(got.Payload), value) {
			t.Fatal("message metadata was lost", value)
		}
	}
	for i, offset := range []int{0, 12, 10} {
		request := api.requests[i]
		if request.OffsetID != offset || request.MinID != 9 || request.Limit != 100 || request.Peer != reader.peer {
			t.Fatal("wrong history page", request)
		}
	}
}

func TestSourceSyncFailureKeepsCursor(t *testing.T) {
	want := errors.New("operation failed")
	for _, failure := range []string{"prune", "read", "message", "cursor", "history"} {
		t.Run(failure, func(t *testing.T) {
			api := &sourceAPIStub{pages: []tg.MessagesMessagesClass{&tg.MessagesMessages{Messages: []tg.MessageClass{sourceMessage(2)}}}}
			store := &sourceStoreStub{fail: failure, err: want}
			if failure == "history" {
				api.err, api.failPage = want, 1
			}
			if err := testReader(api, store).sync(t.Context()); !errors.Is(err, want) || len(store.checkpoints) != 0 {
				t.Fatal("failed sync advanced the cursor or lost the error", err)
			}
		})
	}
}

func TestSourceSyncSkipsOldHistoryAndAdvancesCursor(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	fresh, boundary, old := sourceMessage(30), sourceMessage(29), sourceMessage(28)
	boundary.Date = int(now.Add(-5 * time.Minute).Unix())
	old.Date = int(now.Add(-5*time.Minute - time.Second).Unix())
	api := &sourceAPIStub{pages: []tg.MessagesMessagesClass{
		&tg.MessagesMessages{Messages: []tg.MessageClass{fresh, boundary, old}},
		&tg.MessagesMessages{Messages: []tg.MessageClass{sourceMessage(27)}},
	}}
	store := &sourceStoreStub{}
	if err := testReader(api, store).sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(store.saved) != 2 || store.saved[0].MessageID != 30 || store.saved[1].MessageID != 29 || len(api.requests) != 1 || !reflect.DeepEqual(store.checkpoints, []int{30}) {
		t.Fatal("old history was stored, fetched again or did not advance the cursor", store.saved, store.checkpoints, api.requests)
	}
	if len(store.pruned) != 1 || !store.pruned[0].Equal(now) {
		t.Fatal("monthly retention was not applied", store.pruned)
	}
}

func TestSourceSyncOldOnlyChatIsCheckpointed(t *testing.T) {
	old := sourceMessage(99)
	old.Date -= 301
	api := &sourceAPIStub{pages: []tg.MessagesMessagesClass{&tg.MessagesMessages{Messages: []tg.MessageClass{old}}}}
	store := &sourceStoreStub{}
	if err := testReader(api, store).sync(t.Context()); err != nil || len(store.saved) != 0 || len(api.requests) != 1 || !reflect.DeepEqual(store.checkpoints, []int{99}) {
		t.Fatal("stale chat was imported or left for repeated history scans", err, store.checkpoints)
	}
}

func TestSourceSyncUsesCurrentTimeForEachMessage(t *testing.T) {
	message := sourceMessage(2)
	message.Date -= 300
	api := &sourceAPIStub{pages: []tg.MessagesMessagesClass{&tg.MessagesMessages{Messages: []tg.MessageClass{message}}}}
	store := &sourceStoreStub{}
	reader := testReader(api, store)
	calls := 0
	reader.now = func() time.Time {
		calls++
		return time.Unix(1700000000, 0).Add(time.Duration(calls-1) * time.Second)
	}
	if err := reader.sync(t.Context()); err != nil || len(store.saved) != 0 || !reflect.DeepEqual(store.checkpoints, []int{2}) {
		t.Fatal("message that expired during loading was stored", err)
	}
}

func TestSourceSyncEmptyAndInvalidPages(t *testing.T) {
	for _, tc := range []struct {
		name      string
		pages     []tg.MessagesMessagesClass
		wantError bool
	}{
		{"empty", nil, false},
		{"old", []tg.MessagesMessagesClass{&tg.MessagesMessages{Messages: []tg.MessageClass{sourceMessage(1)}}}, false},
		{"not modified", []tg.MessagesMessagesClass{&tg.MessagesMessagesNotModified{}}, true},
		{"repeated page", []tg.MessagesMessagesClass{
			&tg.MessagesMessages{Messages: []tg.MessageClass{sourceMessage(3)}},
			&tg.MessagesMessages{Messages: []tg.MessageClass{sourceMessage(3)}},
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &sourceStoreStub{cursor: 1}
			err := testReader(&sourceAPIStub{pages: tc.pages}, store).sync(t.Context())
			if (err != nil) != tc.wantError || len(store.checkpoints) != 0 {
				t.Fatal("wrong empty or invalid page handling", err, store.checkpoints)
			}
		})
	}
}

func TestResolveSources(t *testing.T) {
	for _, tc := range []struct {
		name string
		peer *tg.ContactsResolvedPeer
		key  string
	}{
		{"bot", &tg.ContactsResolvedPeer{Peer: &tg.PeerUser{UserID: 42}, Users: []tg.UserClass{&tg.User{ID: 42, Bot: true, AccessHash: 123}}}, "user:42"},
		{"channel", &tg.ContactsResolvedPeer{Peer: &tg.PeerChannel{ChannelID: 42}, Chats: []tg.ChatClass{&tg.Channel{ID: 42, AccessHash: 456}}}, "channel:42"},
		{"missing entity", &tg.ContactsResolvedPeer{Peer: &tg.PeerUser{UserID: 42}}, ""},
		{"wrong entity", &tg.ContactsResolvedPeer{Peer: &tg.PeerUser{UserID: 42}, Users: []tg.UserClass{&tg.User{ID: 99}}}, ""},
		{"minimal entity", &tg.ContactsResolvedPeer{Peer: &tg.PeerUser{UserID: 42}, Users: []tg.UserClass{&tg.User{ID: 42, Min: true}}}, ""},
		{"left channel", &tg.ContactsResolvedPeer{Peer: &tg.PeerChannel{ChannelID: 42}, Chats: []tg.ChatClass{&tg.Channel{ID: 42, Left: true}}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &sourceAPIStub{resolved: tc.peer}
			reader, err := resolveSource(t.Context(), api, " @BerlinFlatsBot ")
			if api.names[0] != "BerlinFlatsBot" || (err != nil) != (tc.key == "") {
				t.Fatal("wrong resolution", reader, err)
			}
			if err == nil && reader.key != tc.key {
				t.Fatal("source identity changed", reader.key)
			}
		})
	}
	want := errors.New("resolve failed")
	if _, err := resolveSource(t.Context(), &sourceAPIStub{err: want}, "bot"); !errors.Is(err, want) {
		t.Fatal("resolution error was lost", err)
	}
}

func TestSourcePeerIsolation(t *testing.T) {
	for _, peer := range []tg.InputPeerClass{&tg.InputPeerUser{UserID: 42}, &tg.InputPeerChannel{ChannelID: 42}} {
		reader := &sourceReader{peer: peer}
		for _, candidate := range []tg.PeerClass{&tg.PeerUser{UserID: 42}, &tg.PeerUser{UserID: 99}, &tg.PeerChannel{ChannelID: 42}, nil} {
			want := false
			switch peer.(type) {
			case *tg.InputPeerUser:
				user, ok := candidate.(*tg.PeerUser)
				want = ok && user.UserID == 42
			case *tg.InputPeerChannel:
				channel, ok := candidate.(*tg.PeerChannel)
				want = ok && channel.ChannelID == 42
			}
			if reader.contains(candidate) != want {
				t.Fatal("source matched another peer", peer, candidate)
			}
		}
	}
}

func TestSourceReaderCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	api := &sourceAPIStub{}
	if err := testReader(api, &sourceStoreStub{}).run(ctx); !errors.Is(err, context.Canceled) || len(api.requests) != 0 {
		t.Fatal("canceled reader requested history", err)
	}
}

func TestSourceFloodWaitRetriesSamePage(t *testing.T) {
	api := &sourceAPIStub{err: tgerr.New(420, "FLOOD_WAIT_0"), failPage: 0,
		pages: []tg.MessagesMessagesClass{nil, &tg.MessagesMessages{Messages: []tg.MessageClass{sourceMessage(2)}}}}
	store := &sourceStoreStub{}
	reader := testReader(api, store)
	reader.interval = 0
	if err := reader.sync(t.Context()); err != nil || len(store.saved) != 1 || !reflect.DeepEqual(store.checkpoints, []int{2}) {
		t.Fatal("rate-limited page was lost", err, store.checkpoints)
	}
	if api.requests[0].OffsetID != api.requests[1].OffsetID {
		t.Fatal("rate-limited retry changed page")
	}
}

func TestSourceFloodWaitCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	reader := testReader(&sourceAPIStub{err: tgerr.New(420, "FLOOD_WAIT_60")}, &sourceStoreStub{})
	if _, err := reader.history(ctx, &tg.MessagesGetHistoryRequest{}); !errors.Is(err, context.Canceled) {
		t.Fatal("rate limit wait ignored cancellation", err)
	}
}

type multipleSourceAPI struct {
	started chan int64
}

func (a *multipleSourceAPI) ContactsResolveUsername(_ context.Context, request *tg.ContactsResolveUsernameRequest) (*tg.ContactsResolvedPeer, error) {
	if request.Username == "missing" {
		return nil, errors.New("source not found")
	}
	id := int64(42)
	if request.Username == "second" {
		id = 99
	}
	return &tg.ContactsResolvedPeer{Peer: &tg.PeerUser{UserID: id}, Users: []tg.UserClass{&tg.User{ID: id}}}, nil
}

func (a *multipleSourceAPI) MessagesGetHistory(ctx context.Context, request *tg.MessagesGetHistoryRequest) (tg.MessagesMessagesClass, error) {
	a.started <- request.Peer.(*tg.InputPeerUser).UserID
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestMultipleSourceReaders(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	api := &multipleSourceAPI{started: make(chan int64, 3)}
	done := make(chan error, 1)
	go func() {
		done <- readSources(ctx, api, &sourceStoreStub{}, nil, 7, []string{"first", "alias", "second"}, "")
	}()
	seen := make(map[int64]bool)
	for range 2 {
		select {
		case id := <-api.started:
			seen[id] = true
		case <-ctx.Done():
			t.Fatal("source readers did not start")
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) || !seen[42] || !seen[99] || len(api.started) != 0 {
		t.Fatal("sources were mixed, duplicated or did not stop", seen, err)
	}
}

func TestSourceResolutionFailureStartsNoReaders(t *testing.T) {
	api := &multipleSourceAPI{started: make(chan int64, 2)}
	if err := readSources(t.Context(), api, &sourceStoreStub{}, nil, 7, []string{"first", "missing"}, ""); err == nil || len(api.started) != 0 {
		t.Fatal("source resolution failure started partial readers", err)
	}
}

type sourceProcessorStub struct {
	calls     int
	name, key string
	accountID int64
	err       error
}

func (p *sourceProcessorStub) Process(_ context.Context, name string, accountID int64, key string) error {
	p.calls++
	p.name, p.accountID, p.key = name, accountID, key
	return p.err
}

func TestSourceCycleProcessesStoredBacklog(t *testing.T) {
	want := errors.New("storage failed")
	for _, syncFails := range []bool{false, true} {
		store := &sourceStoreStub{}
		if syncFails {
			store.fail, store.err = "read", want
		}
		reader := testReader(&sourceAPIStub{}, store)
		processor := &sourceProcessorStub{}
		reader.name, reader.processor = "BerlinFlatsBot", processor
		err := reader.cycle(t.Context())
		if (err != nil) != syncFails || processor.calls != 1 || processor.name != "BerlinFlatsBot" || processor.accountID != 7 || processor.key != "user:42" {
			t.Fatal("stored messages were not processed independently of collection", err, processor)
		}
		processor.err = want
		if err := reader.cycle(t.Context()); !errors.Is(err, want) {
			t.Fatal("processor error was lost", err)
		}
	}
}

func (s *sourceAPIStub) MessagesCheckChatInvite(context.Context, string) (tg.ChatInviteClass, error) {
	return nil, s.err
}

func (a *multipleSourceAPI) MessagesCheckChatInvite(context.Context, string) (tg.ChatInviteClass, error) {
	return nil, nil
}

func TestFailureReason(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"telegram rpc", tgerr.New(401, "AUTH_KEY_UNREGISTERED"), "AUTH_KEY_UNREGISTERED"},
		{"wrapped rpc", fmt.Errorf("history: %w", tgerr.New(400, "CHANNEL_PRIVATE")), "CHANNEL_PRIVATE"},
		{"timeout", fmt.Errorf("history: %w", context.DeadlineExceeded), "timeout"},
		{"other", errors.New("database password=secret"), "internal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := failureReason(tc.err); got != tc.want {
				t.Fatalf("failureReason() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSourceFailuresAlertOnceAndReset(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	reader := testReader(&sourceAPIStub{}, &sourceStoreStub{})
	failure := tgerr.New(401, "AUTH_KEY_UNREGISTERED")
	for range 10 {
		reader.recordFailure(failure)
	}

	if got := strings.Count(output.String(), "level=WARN"); got != 2 {
		t.Fatalf("got %d warnings, want 2", got)
	}

	if got := strings.Count(output.String(), "level=ERROR"); got != 1 {
		t.Fatalf("got %d error alerts, want 1", got)
	}

	if !strings.Contains(output.String(), "reason=AUTH_KEY_UNREGISTERED") {
		t.Fatal("failure reason was not logged", output.String())
	}

	reader.recordSuccess()
	if reader.failures != 0 || !strings.Contains(output.String(), "source sync recovered") || !strings.Contains(output.String(), "failures=10") {
		t.Fatal("success did not reset the failure count", output.String())
	}

	for range 3 {
		reader.recordFailure(failure)
	}

	if got := strings.Count(output.String(), "level=WARN"); got != 4 {
		t.Fatalf("got %d warnings after a new failure series, want 4", got)
	}

	if got := strings.Count(output.String(), "level=ERROR"); got != 2 {
		t.Fatalf("got %d error alerts after a new failure series, want 2", got)
	}
}

func TestSourceFailuresAlertAgainEveryHour(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	reader := testReader(&sourceAPIStub{}, &sourceStoreStub{})
	clock := time.Unix(1700000000, 0)
	reader.now = func() time.Time { return clock }
	for range 63 {
		reader.recordFailure(errors.New("failed"))
		clock = clock.Add(maxRetryDelay)
	}

	// The third failure is at 4 minutes, so the next alerts are at 64 and 124 minutes.
	if got := strings.Count(output.String(), "level=ERROR"); got != 3 {
		t.Fatalf("got %d error alerts in two hours, want 3", got)
	}
}

func TestSourceHistoryRequestHasTimeout(t *testing.T) {
	api := &deadlineAPI{}
	reader := testReader(api, &sourceStoreStub{})
	if err := reader.sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left := time.Until(api.deadline); left <= 0 || left > requestTimeout {
		t.Fatal("request has no usable deadline", api.deadline)
	}
}

type deadlineAPI struct {
	sourceAPIStub
	deadline time.Time
}

func (a *deadlineAPI) MessagesGetHistory(ctx context.Context, _ *tg.MessagesGetHistoryRequest) (tg.MessagesMessagesClass, error) {
	a.deadline, _ = ctx.Deadline()
	return &tg.MessagesMessages{}, nil
}

func TestSourceRetryDelay(t *testing.T) {
	reader := testReader(&sourceAPIStub{}, &sourceStoreStub{})
	reader.interval = 15 * time.Second
	for failures, want := range map[int]time.Duration{
		0:    15 * time.Second,
		1:    15 * time.Second,
		2:    30 * time.Second,
		3:    time.Minute,
		4:    2 * time.Minute,
		5:    2 * time.Minute,
		1000: 2 * time.Minute,
	} {
		reader.failures = failures
		if got := reader.retryDelay(); got != want {
			t.Fatalf("retryDelay() with %d failures = %s, want %s", failures, got, want)
		}
	}
}

func TestSourceReaderWaitsLongerAfterFailures(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	store := &sourceStoreStub{fail: "read", err: errors.New("database down")}
	reader := testReader(&sourceAPIStub{}, store)
	reader.interval = 20 * time.Millisecond
	if err := reader.run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("reader did not stop", err)
	}

	// Cycles run at 0, 20 and 60 ms. The next one would run at 140 ms.
	if got := len(store.pruned); got != 3 {
		t.Fatalf("got %d sync cycles, want 3", got)
	}
}
