package telegramaccount

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gotd/td/tg"
)

type acceptanceAPIStub struct {
	sourceAPIStub
	invite      tg.ChatInviteClass
	inviteError error
	hash        string
}

func (a *acceptanceAPIStub) MessagesCheckChatInvite(_ context.Context, hash string) (tg.ChatInviteClass, error) {
	a.hash = hash
	return a.invite, a.inviteError
}

func TestAcceptanceInviteValidation(t *testing.T) {
	for _, tc := range []struct {
		raw, hash string
		valid     bool
	}{
		{"", "", true},
		{"https://t.me/+test_hash_123456789", "test_hash_123456789", true},
		{"https://t.me/joinchat/test_hash_123456789", "test_hash_123456789", true},
		{"https://t.me/username", "", false},
		{"http://t.me/+test_hash_123456789", "", false},
		{"https://other.example/+test_hash_123456789", "", false},
		{"https://t.me/+short", "", false},
		{"https://t.me/+test_hash_123456789?secret=1", "", false},
		{"https://user@t.me/+test_hash_123456789", "", false},
		{"https://t.me/+test_hash_123456789/path", "", false},
	} {
		hash, err := AcceptanceInviteHash(tc.raw)
		if (err == nil) != tc.valid || hash != tc.hash || err != nil && strings.Contains(err.Error(), "test_hash") {
			t.Fatal("invalid invite handling or invite leaked", hash, err)
		}
	}
}

func TestResolveAcceptanceSourceAndOwnPosts(t *testing.T) {
	channel := &tg.Channel{ID: 42, AccessHash: 123}
	api := &acceptanceAPIStub{invite: &tg.ChatInviteAlready{Chat: channel}}
	reader, err := resolveAcceptanceSource(t.Context(), api, "https://t.me/+test_hash_123456789")
	if err != nil || reader.key != "channel:42" || reader.name != AcceptanceSourceName || !reader.acceptance || api.hash != "test_hash_123456789" {
		t.Fatal("private channel was not resolved", reader, err)
	}
	store := &sourceStoreStub{}
	message := sourceMessage(1)
	message.PeerID, message.Out = &tg.PeerChannel{ChannelID: 42}, true
	message.FwdFrom = tg.MessageFwdHeader{Date: 1}
	api.pages = []tg.MessagesMessagesClass{&tg.MessagesMessages{Messages: []tg.MessageClass{message}}}
	reader.store, reader.accountID, reader.now = store, 7, testReader(nil, nil).now
	if err := reader.sync(t.Context()); err != nil || len(store.saved) != 1 {
		t.Fatal("own fresh channel post was dropped", err, store.saved)
	}
	reader.acceptance, api.requests, store.saved = false, nil, nil
	if err := reader.sync(t.Context()); err != nil || len(store.saved) != 0 {
		t.Fatal("normal source started accepting outgoing messages", err)
	}
}

func TestAcceptanceMembershipAndSourceIsolation(t *testing.T) {
	for _, result := range []tg.ChatInviteClass{&tg.ChatInvite{}, &tg.ChatInviteAlready{Chat: &tg.Chat{ID: 42}},
		&tg.ChatInviteAlready{Chat: &tg.Channel{ID: 42, Left: true}}, &tg.ChatInviteAlready{Chat: &tg.Channel{ID: 42, Min: true}}} {
		if _, err := resolveAcceptanceSource(t.Context(), &acceptanceAPIStub{invite: result}, "https://t.me/+test_hash_123456789"); err == nil {
			t.Fatal("unavailable channel was accepted")
		}
	}
	api := &acceptanceAPIStub{inviteError: errors.New("private invite error with secret hash")}
	if _, err := resolveAcceptanceSource(t.Context(), api, "https://t.me/+test_hash_123456789"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("invite failure leaked details", err)
	}
	api = &acceptanceAPIStub{invite: &tg.ChatInviteAlready{Chat: &tg.Channel{ID: 42, AccessHash: 123}}}
	api.resolved = &tg.ContactsResolvedPeer{Peer: &tg.PeerChannel{ChannelID: 42}, Chats: []tg.ChatClass{&tg.Channel{ID: 42, AccessHash: 123}}}
	if err := readSources(t.Context(), api, nil, nil, 7, []string{"normal"}, "https://t.me/+test_hash_123456789"); err == nil || len(api.requests) != 0 {
		t.Fatal("test source reused a production source", err)
	}
}
