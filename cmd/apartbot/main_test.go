package main

import (
	"bytes"
	"context"
	"errors"
	"io"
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
		{"missing token", nil, "TELEGRAM_BOT_TOKEN", 1},
		{"missing key", nil, "OPENAI_API_KEY", 1},
		{"missing model", nil, "OPENAI_MODEL", 1},
		{"missing database", nil, "DATABASE_URL", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output, errorOutput bytes.Buffer
			instance := &fakeApplication{}
			created := false
			cli := command{newApplication: func(ctx context.Context, config app.Config, logs io.Writer) (application, error) {
				created = true
				if ctx != t.Context() || config.TelegramToken != "token" || config.APIKey != "key" || config.Model != "model" || config.DatabaseURL != "db" || logs != &output {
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
				return map[string]string{"TELEGRAM_BOT_TOKEN": "token", "OPENAI_API_KEY": "key", "OPENAI_MODEL": "model", "DATABASE_URL": "db"}[key]
			}
			code := cli.run(t.Context(), tc.args, getenv, &output, &errorOutput)
			wantCreated := tc.code == 0 && !help
			if code != tc.code || created != wantCreated || instance.ran != wantCreated || instance.closed != wantCreated {
				t.Fatal("wrong lifecycle", code, created, instance, errorOutput.String())
			}
			if help && !strings.Contains(output.String(), usage) || tc.code == 2 && !strings.Contains(errorOutput.String(), usage) || tc.code == 1 && !strings.Contains(errorOutput.String(), tc.missing) {
				t.Fatal("missing command output", output.String(), errorOutput.String())
			}
		})
	}
}

func TestApplicationFailures(t *testing.T) {
	for _, startup := range []bool{false, true} {
		want := errors.New("application failed")
		instance := &fakeApplication{err: want}
		cli := command{newApplication: func(context.Context, app.Config, io.Writer) (application, error) {
			if startup {
				return nil, want
			}
			return instance, nil
		}}
		var errorOutput bytes.Buffer
		getenv := func(key string) string {
			return map[string]string{"TELEGRAM_BOT_TOKEN": "token", "OPENAI_API_KEY": "key", "OPENAI_MODEL": "model", "DATABASE_URL": "db"}[key]
		}
		if code := cli.run(t.Context(), nil, getenv, io.Discard, &errorOutput); code != 1 || !strings.Contains(errorOutput.String(), want.Error()) || instance.closed == startup {
			t.Fatal("failure or cleanup was lost", code, errorOutput.String(), instance.closed)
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
