package telegramaccount

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/gotd/td/tg"
)

const AcceptanceSourceName = "acceptance:berlinflatsbot"

var errAcceptanceSource = errors.New("acceptance source unavailable")

func AcceptanceInviteHash(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	link, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || link.Scheme != "https" || link.Host != "t.me" || link.User != nil || link.RawQuery != "" || link.Fragment != "" {
		return "", fmt.Errorf("TELEGRAM_ACCEPTANCE_CHAT must be a private https://t.me/+ invite link")
	}
	hash, ok := strings.CutPrefix(link.Path, "/+")
	if !ok {
		hash, ok = strings.CutPrefix(link.Path, "/joinchat/")
	}
	if !ok || len(hash) < 16 || len(hash) > 128 || strings.ContainsFunc(hash, func(r rune) bool {
		return r != '-' && r != '_' && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9')
	}) {
		return "", fmt.Errorf("TELEGRAM_ACCEPTANCE_CHAT must contain a valid private invite hash")
	}
	return hash, nil
}

func resolveAcceptanceSource(ctx context.Context, api sourceAPI, invite string) (*sourceReader, error) {
	hash, err := AcceptanceInviteHash(invite)
	if err != nil || hash == "" {
		return nil, fmt.Errorf("%w: a private invite link is required", errAcceptanceSource)
	}
	result, err := api.MessagesCheckChatInvite(ctx, hash)
	if err != nil {
		return nil, fmt.Errorf("%w: check access and invite validity", errAcceptanceSource)
	}
	joined, ok := result.(*tg.ChatInviteAlready)
	if !ok {
		return nil, fmt.Errorf("%w: the personal account must already be a member of the channel", errAcceptanceSource)
	}
	channel, ok := joined.Chat.(*tg.Channel)
	if !ok || channel.Min || channel.Left || channel.ID <= 0 {
		return nil, fmt.Errorf("%w: an accessible channel or supergroup is required", errAcceptanceSource)
	}
	return &sourceReader{api: api, key: fmt.Sprintf("channel:%d", channel.ID), name: AcceptanceSourceName,
		peer: &tg.InputPeerChannel{ChannelID: channel.ID, AccessHash: channel.AccessHash}, now: time.Now, acceptance: true}, nil
}
