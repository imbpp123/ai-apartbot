package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"apartbot/internal/app"
)

type fakeApplication struct {
	err    error
	closed bool
	ran    bool
}

func (a *fakeApplication) Run(context.Context) error {
	a.ran = true
	return a.err
}

func (a *fakeApplication) Close() {
	a.closed = true
}

func TestTelegramCLI(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		missing string
		code    int
	}{
		{"default", nil, "", 0},
		{"explicit", []string{"telegram"}, "", 0},
		{"help", []string{"--help"}, "", 0},
		{"short help", []string{"-h"}, "", 0},
		{"telegram help", []string{"telegram", "--help"}, "", 0},
		{"chat removed", []string{"chat"}, "", 2},
		{"user flag removed", []string{"--user-id=00000000-0000-4000-8000-000000000001"}, "", 2},
		{"telegram user flag", []string{"telegram", "--user-id", "id"}, "", 2},
		{"extra command", []string{"telegram", "chat"}, "", 2},
		{"unknown flag", []string{"--other"}, "", 2},
		{"missing account id", nil, "TELEGRAM_API_ID", 1},
		{"missing account hash", nil, "TELEGRAM_API_HASH", 1},
		{"missing token", nil, "TELEGRAM_BOT_TOKEN", 1},
		{"missing key", nil, "OPENAI_API_KEY", 1},
		{"missing model", nil, "OPENAI_MODEL", 1},
		{"missing database", nil, "DATABASE_URL", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output, errorOutput bytes.Buffer
			setLogOutput(t, &errorOutput)
			instance := &fakeApplication{}
			created := false
			cli := command{newApplication: func(ctx context.Context, config app.Config) (application, error) {
				created = true
				if ctx != t.Context() || config.TelegramAccount.APIID != 123 || config.TelegramAccount.APIHash != "hash" || config.TelegramToken != "token" || config.APIKey != "key" || config.Model != "model" || config.DatabaseURL != "db" {
					t.Fatal("wrong application configuration")
				}
				return instance, nil
			}}
			help := strings.Contains(tc.name, "help")
			getenv := func(key string) string {
				if help || tc.code == 2 {
					t.Fatal("arguments must be checked before configuration")
				}
				if key == tc.missing {
					return " "
				}
				return map[string]string{"TELEGRAM_API_ID": "123", "TELEGRAM_API_HASH": "hash", "TELEGRAM_BOT_TOKEN": "token", "OPENAI_API_KEY": "key", "OPENAI_MODEL": "model", "DATABASE_URL": "db"}[key]
			}
			code := cli.run(t.Context(), tc.args, getenv, &output, &errorOutput)
			wantCreated := tc.code == 0 && !help
			if code != tc.code || created != wantCreated || instance.ran != wantCreated || instance.closed != wantCreated {
				t.Fatal("wrong lifecycle", code, created, instance, errorOutput.String())
			}
			if help && !strings.Contains(output.String(), usage) || tc.code == 2 && !strings.Contains(errorOutput.String(), usage) || tc.code == 1 && !strings.Contains(errorOutput.String(), tc.missing) {
				t.Fatal("missing command output", output.String(), errorOutput.String())
			}
			if wantCreated {
				start := strings.Index(errorOutput.String(), `level=INFO msg="starting apartbot"`)
				stop := strings.Index(errorOutput.String(), `level=INFO msg="apartbot stopped"`)
				if start < 0 || stop <= start {
					t.Fatal("missing lifecycle logs", errorOutput.String())
				}
				if !strings.Contains(errorOutput.String(), "version=dev commit=unknown") {
					t.Fatal("missing build information", errorOutput.String())
				}
			} else if strings.Contains(errorOutput.String(), "apartbot stopped") {
				t.Fatal("logged shutdown without an application", errorOutput.String())
			}
			if help && errorOutput.Len() != 0 {
				t.Fatal("help produced logs", errorOutput.String())
			}
			if tc.code == 1 && !strings.Contains(errorOutput.String(), "level=ERROR") {
				t.Fatal("configuration failure has no error level", errorOutput.String())
			}
		})
	}
}

func TestApplicationFailures(t *testing.T) {
	for _, startup := range []bool{false, true} {
		want := errors.New("application failed")
		instance := &fakeApplication{err: want}
		cli := command{newApplication: func(context.Context, app.Config) (application, error) {
			if startup {
				return nil, want
			}
			return instance, nil
		}}
		var output, errorOutput bytes.Buffer
		setLogOutput(t, &errorOutput)
		getenv := func(key string) string {
			return map[string]string{"TELEGRAM_API_ID": "123", "TELEGRAM_API_HASH": "hash", "TELEGRAM_BOT_TOKEN": "token", "OPENAI_API_KEY": "key", "OPENAI_MODEL": "model", "DATABASE_URL": "db"}[key]
		}
		if code := cli.run(t.Context(), nil, getenv, &output, &errorOutput); code != 1 || !strings.Contains(errorOutput.String(), want.Error()) || instance.closed == startup {
			t.Fatal("failure or cleanup was lost", code, errorOutput.String(), instance.closed)
		}
		if !strings.Contains(errorOutput.String(), "level=ERROR") || strings.Contains(errorOutput.String(), "apartbot stopped") == startup {
			t.Fatal("wrong failure lifecycle logs", output.String(), errorOutput.String())
		}
	}
}

func TestHelpWithoutConfiguration(t *testing.T) {
	var output bytes.Buffer
	code := run(t.Context(), []string{"--help"}, func(string) string {
		t.Fatal("help read configuration")
		return ""
	}, &output, io.Discard)
	if code != 0 || !strings.Contains(output.String(), usage) {
		t.Fatal(code, output.String())
	}
}

func TestVersionWithoutConfiguration(t *testing.T) {
	for _, args := range [][]string{{"--version"}, {"telegram", "--version"}} {
		var output, errorOutput bytes.Buffer
		setLogOutput(t, &errorOutput)
		code := run(t.Context(), args, func(string) string {
			t.Fatal("version read configuration")
			return ""
		}, &output, &errorOutput)
		if code != 0 || output.String() != "apartbot dev (unknown)\n" || errorOutput.Len() != 0 {
			t.Fatalf("code %d, stdout %q, stderr %q", code, output.String(), errorOutput.String())
		}
	}
}

func TestVersionRejectsExtraArguments(t *testing.T) {
	var output, errorOutput bytes.Buffer
	code := run(t.Context(), []string{"--version", "extra"}, func(string) string {
		t.Fatal("invalid arguments read configuration")
		return ""
	}, &output, &errorOutput)
	if code != 2 || output.Len() != 0 || !strings.Contains(errorOutput.String(), usage) {
		t.Fatalf("code %d, stdout %q, stderr %q", code, output.String(), errorOutput.String())
	}
}

func TestInvalidMonitoringStopsBeforeApplication(t *testing.T) {
	var output, errorOutput bytes.Buffer
	setLogOutput(t, &errorOutput)
	cli := command{newApplication: func(context.Context, app.Config) (application, error) {
		t.Fatal("invalid monitoring started the application")
		return nil, nil
	}}
	code := cli.run(t.Context(), nil, func(name string) string {
		if name == "SENTRY_DSN" {
			return "private-secret"
		}
		if name == "SENTRY_ENVIRONMENT" {
			return "production"
		}
		t.Fatal("invalid monitoring read application settings")
		return ""
	}, &output, &errorOutput)
	if code != 1 || output.Len() != 0 || !strings.Contains(errorOutput.String(), "SENTRY_DSN") || strings.Contains(errorOutput.String(), "private-secret") {
		t.Fatalf("code %d, stdout %q, stderr %q", code, output.String(), errorOutput.String())
	}
}

func setLogOutput(t *testing.T, output io.Writer) {
	t.Helper()
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
}
