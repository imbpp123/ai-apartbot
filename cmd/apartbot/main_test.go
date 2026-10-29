package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/app"
)

type fakeApplication struct {
	output io.Writer
	err    error
	closed bool
}

func (a *fakeApplication) Run(context.Context) error {
	if a.err != nil {
		return a.err
	}

	_, err := fmt.Fprintln(a.output, "Goodbye.")
	return err
}

func (a *fakeApplication) Close() {
	a.closed = true
}

func TestRunCLI(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		args                  []string
		key, model, database  string
		code                  int
		wantOutput, wantError string
	}{
		{"help", []string{"--help"}, "", "", "", 0, "Usage", ""},
		{"short help", []string{"-h"}, "", "", "", 0, "Usage", ""},
		{"bad args", []string{"other"}, "", "", "", 2, "", "Usage"},
		{"too many", []string{"chat", "chat"}, "", "", "", 2, "", "Usage"},
		{"no key", nil, " ", "test-model", "test-db", 1, "", "OPENAI_API_KEY"},
		{"no model", nil, "test-key", " ", "test-db", 1, "", "OPENAI_MODEL"},
		{"no database", nil, "test-key", "test-model", " ", 1, "", "DATABASE_URL"},
		{"chat", []string{"chat"}, "test-key", "test-model", "test-db", 0, "Goodbye.", ""},
		{"default", nil, "test-key", "test-model", "test-db", 0, "Goodbye.", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output, errorOutput bytes.Buffer
			created := 0
			instance := &fakeApplication{output: &output}
			cli := command{newApplication: func(ctx context.Context, config app.Config, _ io.Reader, _ io.Writer) (application, error) {
				created++
				if ctx != t.Context() || config.DatabaseURL != tc.database || config.APIKey != tc.key || config.Model != tc.model {
					t.Fatal("application did not receive configuration and context")
				}

				return instance, nil
			}}
			getenv := func(name string) string {
				if tc.wantOutput == "Usage" || tc.wantError == "Usage" {
					t.Fatal("CLI arguments must be checked before configuration")
				}

				return map[string]string{"OPENAI_API_KEY": tc.key, "OPENAI_MODEL": tc.model, "DATABASE_URL": tc.database}[name]
			}
			code := cli.run(t.Context(), tc.args, getenv, strings.NewReader("/exit\n"), &output, &errorOutput)
			if code != tc.code || !strings.Contains(output.String(), tc.wantOutput) || !strings.Contains(errorOutput.String(), tc.wantError) {
				t.Fatal(code, output.String(), errorOutput.String())
			}

			if tc.wantOutput == "" && output.Len() != 0 || tc.wantError == "" && errorOutput.Len() != 0 {
				t.Fatal("unexpected CLI output", output.String(), errorOutput.String())
			}

			wantCreated := 0
			if tc.wantOutput == "Goodbye." {
				wantCreated = 1
			}
			if created != wantCreated || instance.closed != (wantCreated == 1) {
				t.Fatal("unexpected application lifecycle", created, instance.closed)
			}
		})
	}
}

func TestRunApplicationFailures(t *testing.T) {
	for _, startup := range []bool{false, true} {
		t.Run(fmt.Sprintf("startup=%v", startup), func(t *testing.T) {
			want := errors.New("application failed")
			instance := &fakeApplication{output: io.Discard, err: want}
			cli := command{newApplication: func(context.Context, app.Config, io.Reader, io.Writer) (application, error) {
				if startup {
					return nil, want
				}

				return instance, nil
			}}
			var output, errorOutput bytes.Buffer
			getenv := func(name string) string {
				return map[string]string{"OPENAI_API_KEY": "key", "OPENAI_MODEL": "model", "DATABASE_URL": "db"}[name]
			}
			if code := cli.run(t.Context(), nil, getenv, strings.NewReader(""), &output, &errorOutput); code != 1 || !strings.Contains(errorOutput.String(), want.Error()) || instance.closed == startup {
				t.Fatal("application error or cleanup was lost", code, errorOutput.String(), instance.closed)
			}
		})
	}
}

func TestRunHelpWithoutDatabase(t *testing.T) {
	var output bytes.Buffer
	code := run(t.Context(), []string{"--help"}, func(string) string {
		t.Fatal("unexpected configuration read")
		return ""
	}, strings.NewReader(""), &output, io.Discard)
	if code != 0 || !strings.Contains(output.String(), "Usage") {
		t.Fatal(code, output.String())
	}
}

func TestRunUserID(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	for _, tc := range []struct {
		name  string
		args  []string
		valid bool
	}{
		{"default command", []string{"--user-id", id}, true},
		{"explicit command", []string{"chat", "--user-id", id}, true},
		{"equals", []string{"--user-id=" + id}, true},
		{"command with equals", []string{"chat", "--user-id=" + id}, true},
		{"flags before command", []string{"--user-id", id, "chat"}, true},
		{"missing value", []string{"--user-id"}, false},
		{"empty value", []string{"--user-id="}, false},
		{"invalid UUID", []string{"--user-id", "bad-id"}, false},
		{"nil UUID", []string{"--user-id", uuid.Nil.String()}, false},
		{"wrong version", []string{"--user-id", "00000000-0000-1000-8000-000000000001"}, false},
		{"wrong variant", []string{"--user-id", "00000000-0000-4000-c000-000000000001"}, false},
		{"extra argument", []string{"chat", "--user-id", id, "other"}, false},
		{"unknown flag", []string{"--other", id}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output, errorOutput bytes.Buffer
			instance := &fakeApplication{output: &output}
			created := 0
			cli := command{newApplication: func(_ context.Context, config app.Config, _ io.Reader, _ io.Writer) (application, error) {
				created++
				if config.UserID != uuid.MustParse(id) {
					t.Fatal("CLI did not pass the selected user ID")
				}

				return instance, nil
			}}
			getenv := func(name string) string {
				if !tc.valid {
					t.Fatal("invalid arguments reached configuration")
				}

				return map[string]string{"OPENAI_API_KEY": "key", "OPENAI_MODEL": "model", "DATABASE_URL": "db"}[name]
			}
			code := cli.run(t.Context(), tc.args, getenv, strings.NewReader("/exit\n"), &output, &errorOutput)
			if tc.valid {
				if code != 0 || created != 1 || !instance.closed || errorOutput.Len() != 0 {
					t.Fatal("valid user ID was rejected", code, errorOutput.String())
				}
			} else if code != 2 || created != 0 || output.Len() != 0 || !strings.Contains(errorOutput.String(), usage) {
				t.Fatal("invalid arguments were accepted", code, errorOutput.String())
			}
		})
	}
}

func TestChatHelpWithoutConfiguration(t *testing.T) {
	for _, arg := range []string{"-h", "--help"} {
		var output bytes.Buffer
		code := run(t.Context(), []string{"chat", arg}, func(string) string {
			t.Fatal("help must not read configuration")
			return ""
		}, strings.NewReader(""), &output, io.Discard)
		if code != 0 || !strings.Contains(output.String(), "--user-id") {
			t.Fatal("chat help failed", code, output.String())
		}
	}
}

func TestTelegramCLI(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		token   string
		code    int
		created bool
	}{
		{"help", []string{"telegram", "--help"}, "", 0, false},
		{"missing token", []string{"telegram"}, "", 1, false},
		{"run", []string{"telegram"}, "123:token", 0, true},
		{"user flag", []string{"telegram", "--user-id", "00000000-0000-4000-8000-000000000001"}, "123:token", 2, false},
		{"extra command", []string{"telegram", "chat"}, "123:token", 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output, errorOutput bytes.Buffer
			created := false
			instance := &fakeApplication{output: &output}
			cli := command{newApplication: func(_ context.Context, config app.Config, _ io.Reader, _ io.Writer) (application, error) {
				created = true
				if !config.Telegram || config.TelegramToken != tc.token || config.UserID != uuid.Nil {
					t.Fatal("wrong Telegram configuration", config.Telegram)
				}
				return instance, nil
			}}
			env := map[string]string{"OPENAI_API_KEY": "test-key", "OPENAI_MODEL": "test-model", "DATABASE_URL": "test-db", "TELEGRAM_BOT_TOKEN": tc.token}
			code := cli.run(t.Context(), tc.args, func(key string) string { return env[key] }, strings.NewReader(""), &output, &errorOutput)
			if code != tc.code || created != tc.created || instance.closed != tc.created {
				t.Fatal(code, created, output.String(), errorOutput.String())
			}
			if tc.name == "missing token" && !strings.Contains(errorOutput.String(), "TELEGRAM_BOT_TOKEN") {
				t.Fatal("token validation was not reported")
			}
		})
	}
}
