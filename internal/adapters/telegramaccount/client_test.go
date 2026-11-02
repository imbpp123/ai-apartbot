package telegramaccount

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
)

type fakeAuth struct {
	status     *auth.Status
	err        error
	loginError error
	logins     int
}

func (a *fakeAuth) IfNecessary(context.Context, auth.Flow) error {
	a.logins++
	return a.loginError
}

func (a *fakeAuth) Status(context.Context) (*auth.Status, error) {
	return a.status, a.err
}

func TestConnect(t *testing.T) {
	want := errors.New("request failed")
	for _, tc := range []struct {
		name    string
		account fakeAuth
		want    error
	}{
		{"saved session", fakeAuth{status: &auth.Status{Authorized: true, User: &tg.User{ID: 42}}}, context.Canceled},
		{"login failed", fakeAuth{loginError: want}, want},
		{"status failed", fakeAuth{err: want}, want},
		{"unauthorized", fakeAuth{status: &auth.Status{}}, nil},
		{"bot", fakeAuth{status: &auth.Status{Authorized: true, User: &tg.User{Bot: true}}}, nil},
		{"missing user", fakeAuth{status: &auth.Status{Authorized: true}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			client := New(123, "hash", "unused", nil, nil, nil)
			err := client.connect(ctx, &tc.account, nil)
			if tc.account.logins != 1 || err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatal("wrong connection result", err)
			}
		})
	}
}

type promptStub struct {
	secret bool
	err    error
}

func (p *promptStub) Read(_ context.Context, _ string, secret bool) (string, error) {
	p.secret = secret
	return "input", p.err
}

func TestAuthenticator(t *testing.T) {
	p := &promptStub{}
	a := authenticator{UserAuthenticator: auth.CodeOnly("", nil), prompt: p}
	for _, tc := range []struct {
		read   func() (string, error)
		secret bool
	}{
		{func() (string, error) { return a.Phone(t.Context()) }, false},
		{func() (string, error) { return a.Code(t.Context(), nil) }, true},
		{func() (string, error) { return a.Password(t.Context()) }, true},
	} {
		p.err = nil
		value, err := tc.read()
		if err != nil || value != "input" || p.secret != tc.secret {
			t.Fatal("wrong input or visibility", err)
		}
		p.err = io.EOF
		if _, err := tc.read(); !errors.Is(err, io.EOF) {
			t.Fatal("prompt error was lost", err)
		}
	}
	if _, err := a.SignUp(t.Context()); err == nil {
		t.Fatal("account registration must be disabled")
	}
	if err := a.AcceptTermsOfService(t.Context(), tg.HelpTermsOfService{}); err == nil {
		t.Fatal("terms must not be accepted automatically")
	}
}

func TestSessionStorage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telegram", "account.json")
	if err := prepareSession(path); err != nil {
		t.Fatal(err)
	}
	dir, err := os.Stat(filepath.Dir(path))
	if err != nil || dir.Mode().Perm() != 0700 {
		t.Fatal("session directory is not private", err)
	}
	storage := &session.FileStorage{Path: path}
	if _, err := storage.LoadSession(t.Context()); !errors.Is(err, session.ErrNotFound) {
		t.Fatal("missing session was not reported", err)
	}
	if err := storage.StoreSession(t.Context(), []byte("session data")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if err := prepareSession(path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("session file is not private", err)
	}
	data, err := storage.LoadSession(t.Context())
	if err != nil || string(data) != "session data" {
		t.Fatal("session was not preserved", err)
	}
	if err := prepareSession(filepath.Dir(path)); err == nil {
		t.Fatal("directory accepted as session")
	}
	link := filepath.Join(t.TempDir(), "session")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := prepareSession(link); err == nil {
		t.Fatal("symlink accepted as session")
	}
	if err := prepareSession(filepath.Join(path, "child")); err == nil {
		t.Fatal("invalid session directory accepted")
	}
}

func TestTerminalPromptRejectsPipeAndCancellation(t *testing.T) {
	input, output, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close() }()
	defer func() { _ = output.Close() }()
	p := terminalPrompt{input: input, output: io.Discard}
	if _, err := p.Read(t.Context(), "Code: ", true); err == nil {
		t.Fatal("non-interactive input was accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.Read(ctx, "Code: ", true); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation was ignored", err)
	}
}
