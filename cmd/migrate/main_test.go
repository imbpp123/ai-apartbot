package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestRunArgumentsAndConfig(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		url  string
		code int
		want string
	}{
		{"help", []string{"--help"}, "", 0, usage},
		{"short help", []string{"-h"}, "", 0, usage},
		{"version", []string{"--version"}, "", 0, "migrate dev (unknown)\n"},
		{"version extra argument", []string{"--version", "extra"}, "", 2, usage},
		{"missing command", nil, "", 2, usage},
		{"unknown command", []string{"reset"}, "", 2, usage},
		{"extra argument", []string{"up", "down"}, "", 2, usage},
		{"missing URL", []string{"up"}, "", 1, "set DATABASE_URL"},
		{"blank URL", []string{"status"}, " \t ", 1, "set DATABASE_URL"},
		{"invalid URL", []string{"down"}, "postgres://user:secret@localhost:bad/db", 1, "valid PostgreSQL connection string"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output, errorOutput bytes.Buffer
			getenv := func(name string) string {
				if tc.want == usage || tc.name == "version" {
					t.Fatal("arguments must be checked before reading configuration")
				}

				if name != "DATABASE_URL" {
					t.Fatalf("unexpected environment setting: %s", name)
				}

				return tc.url
			}

			code := run(t.Context(), tc.args, getenv, &output, &errorOutput)
			if code != tc.code {
				t.Fatalf("code = %d, want %d", code, tc.code)
			}

			got, empty := errorOutput.String(), output.String()
			if tc.code == 0 {
				got, empty = empty, got
			}

			if !strings.Contains(got, tc.want) || empty != "" || strings.Contains(got, "secret") {
				t.Fatalf("unexpected output: stdout %q, stderr %q", output.String(), errorOutput.String())
			}
		})
	}
}

func TestRunCanceledConnection(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var output, errorOutput bytes.Buffer
	code := run(ctx, []string{"up"}, func(string) string {
		return "postgres://user:secret@127.0.0.1:1/db?sslmode=disable"
	}, &output, &errorOutput)
	if code != 1 || output.Len() != 0 || !strings.Contains(errorOutput.String(), "cannot connect to PostgreSQL") || strings.Contains(errorOutput.String(), "secret") {
		t.Fatalf("code %d, stdout %q, stderr %q", code, output.String(), errorOutput.String())
	}
}

type fakeProvider struct {
	calls    []string
	err      error
	results  []*goose.MigrationResult
	statuses []*goose.MigrationStatus
	ctx      context.Context
}

func (p *fakeProvider) Up(ctx context.Context) ([]*goose.MigrationResult, error) {
	p.calls = append(p.calls, "up")
	p.ctx = ctx
	return p.results, p.err
}

func (p *fakeProvider) Down(ctx context.Context) (*goose.MigrationResult, error) {
	p.calls = append(p.calls, "down")
	p.ctx = ctx
	return &goose.MigrationResult{Source: &goose.Source{Version: 3}}, p.err
}

func (p *fakeProvider) Status(ctx context.Context) ([]*goose.MigrationStatus, error) {
	p.calls = append(p.calls, "status")
	p.ctx = ctx
	return p.statuses, p.err
}

func TestCommandExecute(t *testing.T) {
	for _, tc := range []struct {
		name   string
		action string
		count  int
		want   string
	}{
		{"apply", "up", 3, "Applied 3 migration(s).\n"},
		{"already applied", "up", 0, "Applied 0 migration(s).\n"},
		{"rollback", "down", 0, "Rolled back migration 00003.\n"},
		{"status", "status", 0, "00001 applied 00001_create_users.sql\n00002 pending 00002_create_filters.sql\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := &fakeProvider{
				results: make([]*goose.MigrationResult, tc.count),
				statuses: []*goose.MigrationStatus{
					{Source: &goose.Source{Version: 1, Path: "00001_create_users.sql"}, State: goose.StateApplied},
					{Source: &goose.Source{Version: 2, Path: "00002_create_filters.sql"}, State: goose.StatePending},
				},
			}
			var output bytes.Buffer
			ctx := t.Context()
			if err := (command{provider: provider, output: &output}).execute(ctx, tc.action); err != nil {
				t.Fatal(err)
			}

			if output.String() != tc.want || len(provider.calls) != 1 || provider.calls[0] != tc.action || provider.ctx != ctx {
				t.Fatalf("output %q, calls %v, context %v", output.String(), provider.calls, provider.ctx)
			}
		})
	}
}

type failingWriter struct{}

var errOutput = errors.New("output failed")

func (failingWriter) Write([]byte) (int, error) {
	return 0, errOutput
}

func TestCommandFailures(t *testing.T) {
	want := errors.New("migration failed")
	for _, action := range []string{"up", "down", "status"} {
		t.Run(action, func(t *testing.T) {
			provider := &fakeProvider{err: want}
			var output bytes.Buffer
			if err := (command{provider: provider, output: &output}).execute(t.Context(), action); !errors.Is(err, want) || output.Len() != 0 {
				t.Fatalf("error %v, output %q", err, output.String())
			}

			provider.err = nil
			provider.statuses = []*goose.MigrationStatus{{Source: &goose.Source{Version: 1}, State: goose.StateApplied}}
			if err := (command{provider: provider, output: failingWriter{}}).execute(t.Context(), action); !errors.Is(err, errOutput) {
				t.Fatalf("output error was lost: %v", err)
			}
		})
	}
}

func TestCommandUnknownAction(t *testing.T) {
	provider := &fakeProvider{}
	if err := (command{provider: provider, output: io.Discard}).execute(t.Context(), "reset"); err == nil || len(provider.calls) != 0 {
		t.Fatalf("unknown command reached provider: error %v, calls %v", err, provider.calls)
	}
}
