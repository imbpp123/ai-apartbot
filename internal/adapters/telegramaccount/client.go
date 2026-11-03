package telegramaccount

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"apartbot/internal/observability"
)

type prompt interface {
	Read(context.Context, string, bool) (string, error)
}

type authenticator struct {
	auth.UserAuthenticator
	prompt prompt
}

func (a authenticator) Phone(ctx context.Context) (string, error) {
	return a.prompt.Read(ctx, "Phone number (international format): ", false)
}

func (a authenticator) Code(ctx context.Context, _ *tg.AuthSentCode) (string, error) {
	return a.prompt.Read(ctx, "Telegram login code: ", true)
}

func (a authenticator) Password(ctx context.Context) (string, error) {
	return a.prompt.Read(ctx, "Telegram 2FA password: ", true)
}

type Client struct {
	apiID            int
	apiHash          string
	sessionPath      string
	prompt           prompt
	sources          []string
	store            SourceStore
	processor        SourceProcessor
	acceptanceInvite string
}

func (c *Client) ConfigureAcceptance(invite string) {
	c.acceptanceInvite = invite
}

func New(apiID int, apiHash, sessionPath string, sources []string, store SourceStore, processor SourceProcessor) *Client {
	return &Client{apiID: apiID, apiHash: apiHash, sessionPath: sessionPath, sources: sources, store: store, processor: processor, prompt: terminalPrompt{input: os.Stdin, output: os.Stderr}}
}

func (c *Client) Run(ctx context.Context) error {
	if err := prepareSession(c.sessionPath); err != nil {
		return err
	}

	client := telegram.NewClient(c.apiID, c.apiHash, telegram.Options{
		SessionStorage: &session.FileStorage{Path: c.sessionPath},
		NoUpdates:      true,
		Device:         telegram.DeviceConfig{DeviceModel: "Apartbot", AppVersion: "1.0"},
	})
	err := client.Run(ctx, func(ctx context.Context) error {
		defer observability.Recover()
		return c.connect(ctx, client.Auth(), client.API())
	})
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, errAcceptanceSource) {
		return err
	}
	if rpc, ok := tgerr.As(err); ok {
		return fmt.Errorf("personal Telegram account error: %s (%d)", rpc.Type, rpc.Argument)
	}
	return fmt.Errorf("cannot connect Telegram account; check credentials, session, terminal and network")
}

type accountAuth interface {
	IfNecessary(context.Context, auth.Flow) error
	Status(context.Context) (*auth.Status, error)
}

func (c *Client) connect(ctx context.Context, account accountAuth, api sourceAPI) error {
	a := authenticator{UserAuthenticator: auth.CodeOnly("", nil), prompt: c.prompt}
	if err := account.IfNecessary(ctx, auth.NewFlow(a, auth.SendCodeOptions{})); err != nil {
		return err
	}

	status, err := account.Status(ctx)
	if err != nil {
		return err
	}
	if !status.Authorized || status.User == nil || status.User.Bot {
		return fmt.Errorf("a connected personal Telegram account is required")
	}

	slog.Info("Telegram account ready", "component", "telegram_account", "user_id", status.User.ID)
	if err := ctx.Err(); err != nil {
		return err
	}
	return readSources(ctx, api, c.store, c.processor, status.User.ID, c.sources, c.acceptanceInvite)
}

func prepareSession(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("cannot create Telegram session directory")
	}

	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("session file for Telegram must be a regular file")
	}
	if err := os.Chmod(path, 0600); err != nil {
		return fmt.Errorf("cannot protect Telegram session file")
	}
	return nil
}
