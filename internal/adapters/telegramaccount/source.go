package telegramaccount

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"golang.org/x/sync/errgroup"

	"apartbot/internal/domain"
	"apartbot/internal/observability"
)

type SourceStore interface {
	ReadCursor(context.Context, int64, string) (domain.SourceCursor, error)
	SaveCursor(context.Context, domain.SourceCursor) error
	SaveMessage(context.Context, domain.SourceMessage) error
	PruneExpired(context.Context, int64, string, time.Time) error
}

type SourceProcessor interface {
	Process(context.Context, string, int64, string) error
}

type sourceAPI interface {
	ContactsResolveUsername(context.Context, *tg.ContactsResolveUsernameRequest) (*tg.ContactsResolvedPeer, error)
	MessagesGetHistory(context.Context, *tg.MessagesGetHistoryRequest) (tg.MessagesMessagesClass, error)
	MessagesCheckChatInvite(context.Context, string) (tg.ChatInviteClass, error)
}

// alertAfterFailures is the number of failed cycles in a row before an error alert.
// Earlier failures log a warning. Later failures repeat the alert once per alertInterval.
const alertAfterFailures = 3

const alertInterval = time.Hour

// requestTimeout stops a Telegram request that gets no answer.
const requestTimeout = time.Minute

// maxRetryDelay limits the wait after failures. It stays below the five-minute
// window in which source messages are processed.
const maxRetryDelay = 2 * time.Minute

type sourceReader struct {
	failures   int
	lastAlert  time.Time
	api        sourceAPI
	store      SourceStore
	accountID  int64
	key        string
	peer       tg.InputPeerClass
	interval   time.Duration
	name       string
	processor  SourceProcessor
	now        func() time.Time
	acceptance bool
}

func readSources(ctx context.Context, api sourceAPI, store SourceStore, processor SourceProcessor, accountID int64, names []string, acceptanceInvite string) error {
	readers := make([]*sourceReader, 0, len(names))
	seen := make(map[string]bool)
	for _, name := range names {
		reader, err := resolveSource(ctx, api, name)
		if err != nil {
			return err
		}
		if seen[reader.key] {
			continue
		}
		seen[reader.key] = true
		reader.store, reader.accountID, reader.processor = store, accountID, processor
		reader.interval = 15 * time.Second
		readers = append(readers, reader)
	}
	if acceptanceInvite != "" {
		reader, err := resolveAcceptanceSource(ctx, api, acceptanceInvite)
		if err != nil {
			return err
		}
		if seen[reader.key] {
			return fmt.Errorf("the acceptance channel must be separate from normal sources")
		}
		reader.store, reader.accountID, reader.processor = store, accountID, processor
		reader.interval = 15 * time.Second
		readers = append(readers, reader)
		slog.Info("Telegram acceptance source resolved", "source", reader.key, "recipient_id", accountID)
	}
	group, runCtx := errgroup.WithContext(ctx)
	for _, reader := range readers {
		group.Go(func() error {
			defer observability.Recover()
			return reader.run(runCtx)
		})
	}
	return group.Wait()
}

func resolveSource(ctx context.Context, api sourceAPI, name string) (*sourceReader, error) {
	resolved, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: strings.TrimPrefix(strings.TrimSpace(name), "@")})
	if err != nil {
		return nil, err
	}
	r := &sourceReader{api: api, name: name, now: time.Now}
	switch peer := resolved.Peer.(type) {
	case *tg.PeerUser:
		for _, value := range resolved.Users {
			if user, ok := value.(*tg.User); ok && user.ID == peer.UserID && !user.Min {
				r.key = fmt.Sprintf("user:%d", user.ID)
				r.peer = &tg.InputPeerUser{UserID: user.ID, AccessHash: user.AccessHash}
				return r, nil
			}
		}
	case *tg.PeerChannel:
		for _, value := range resolved.Chats {
			if channel, ok := value.(*tg.Channel); ok && channel.ID == peer.ChannelID && !channel.Min && !channel.Left {
				r.key = fmt.Sprintf("channel:%d", channel.ID)
				r.peer = &tg.InputPeerChannel{ChannelID: channel.ID, AccessHash: channel.AccessHash}
				return r, nil
			}
		}
	}
	return nil, fmt.Errorf("source chat is not available")
}

func (r *sourceReader) run(ctx context.Context) error {
	slog.Info("Telegram source reader started", "component", "telegram_account", "source", r.key)
	for ctx.Err() == nil {
		if err := r.cycle(ctx); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}

			r.recordFailure(err)
		} else {
			r.recordSuccess()
		}

		if err := waitSource(ctx, r.retryDelay()); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// retryDelay doubles the interval after each failure in a row, up to maxRetryDelay.
func (r *sourceReader) retryDelay() time.Duration {
	delay := r.interval
	for range r.failures - 1 {
		if delay >= maxRetryDelay {
			break
		}

		delay *= 2
	}

	return min(delay, maxRetryDelay)
}

func (r *sourceReader) recordFailure(err error) {
	r.failures++
	reason := failureReason(err)
	if r.failures < alertAfterFailures {
		slog.Warn("source sync failed; will retry", "component", "telegram_account", "source", r.key, "reason", reason, "failures", r.failures)
	}

	now := r.now()
	if r.failures == alertAfterFailures || r.failures > alertAfterFailures && now.Sub(r.lastAlert) >= alertInterval {
		r.lastAlert = now
		slog.Error("source sync keeps failing", "component", "telegram_account", "source", r.key, "reason", reason, "failures", r.failures)
	}
}

func (r *sourceReader) recordSuccess() {
	if r.failures == 0 {
		return
	}

	slog.Info("source sync recovered", "component", "telegram_account", "source", r.key, "failures", r.failures)
	r.failures = 0
}

// failureReason returns a short error class without private data,
// for example a Telegram RPC error type such as AUTH_KEY_UNREGISTERED.
func failureReason(err error) string {
	if rpc, ok := tgerr.As(err); ok {
		return rpc.Type
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}

	return "internal"
}

func (r *sourceReader) cycle(ctx context.Context) error {
	syncErr := r.sync(ctx)
	if r.processor != nil && ctx.Err() == nil {
		if err := r.processor.Process(ctx, r.name, r.accountID, r.key); err != nil {
			return err
		}
	}
	return syncErr
}

func (r *sourceReader) sync(ctx context.Context) error {
	if err := r.store.PruneExpired(ctx, r.accountID, r.key, r.now()); err != nil {
		return err
	}

	checkpoint, err := r.store.ReadCursor(ctx, r.accountID, r.key)
	if err != nil {
		return err
	}

	cursor := checkpoint.MessageID
	newest, offset := cursor, 0
	for {
		result, err := r.history(ctx, &tg.MessagesGetHistoryRequest{Peer: r.peer, MinID: cursor, OffsetID: offset, Limit: 100})
		if err != nil {
			return err
		}
		page, ok := result.AsModified()
		if !ok {
			return fmt.Errorf("unexpected source history response")
		}
		messages := page.GetMessages()
		if len(messages) == 0 {
			break
		}

		oldest := 0
		reachedOld := false
		for _, item := range messages {
			id := item.GetID()
			if id <= cursor || id <= 0 {
				continue
			}
			newest = max(newest, id)
			if oldest == 0 || id < oldest {
				oldest = id
			}
			var sentAt time.Time
			switch message := item.(type) {
			case *tg.Message:
				sentAt = time.Unix(int64(message.Date), 0).UTC()
			case *tg.MessageService:
				sentAt = time.Unix(int64(message.Date), 0).UTC()
			default:
				continue
			}
			candidate := domain.SourceMessage{AccountID: r.accountID, Source: r.key, MessageID: id, SentAt: sentAt}
			if !candidate.IsFresh(r.now()) {
				reachedOld = true
				continue
			}
			message, ok := item.(*tg.Message)
			if !ok || (message.Out && !r.acceptance) || !r.contains(message.PeerID) {
				continue
			}
			payload, err := json.Marshal(message)
			if err != nil {
				return fmt.Errorf("encode source message: %w", err)
			}
			candidate.Text, candidate.Payload = message.Message, payload
			if err := r.store.SaveMessage(ctx, candidate); err != nil {
				return err
			}
		}
		if oldest == 0 || reachedOld {
			break
		}
		if offset > 0 && oldest >= offset {
			return fmt.Errorf("source history did not advance")
		}
		offset = oldest
	}

	// Advance after recent pages are saved, including IDs skipped for age.
	if newest > cursor {
		checkpoint.MessageID = newest
		if err := r.store.SaveCursor(ctx, checkpoint); err != nil {
			return err
		}
		slog.Info("Telegram source history saved", "component", "telegram_account", "source", r.key, "message_id", newest)
	}
	return nil
}

func (r *sourceReader) contains(peer tg.PeerClass) bool {
	switch input := r.peer.(type) {
	case *tg.InputPeerUser:
		user, ok := peer.(*tg.PeerUser)
		return ok && user.UserID == input.UserID
	case *tg.InputPeerChannel:
		channel, ok := peer.(*tg.PeerChannel)
		return ok && channel.ChannelID == input.ChannelID
	}
	return false
}

func (r *sourceReader) history(ctx context.Context, request *tg.MessagesGetHistoryRequest) (tg.MessagesMessagesClass, error) {
	for {
		result, err := r.requestHistory(ctx, request)
		rpc, limited := tgerr.As(err)
		if !limited || rpc.Type != "FLOOD_WAIT" {
			return result, err
		}
		// Retry the same page so a large initial import can make progress.
		if err := waitSource(ctx, max(r.interval, time.Duration(rpc.Argument)*time.Second)); err != nil {
			return nil, err
		}
	}
}

func (r *sourceReader) requestHistory(ctx context.Context, request *tg.MessagesGetHistoryRequest) (tg.MessagesMessagesClass, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	return r.api.MessagesGetHistory(ctx, request)
}

func waitSource(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
