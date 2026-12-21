package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"apartbot/migrations"
)

const usage = `Usage: migrate <up|down|status> | --version

  up      apply all new migrations
  down    roll back the last migration; this can delete data
  status  show all migrations

DATABASE_URL must hold the PostgreSQL connection string.`

var version = "dev"

var commit = "unknown"

type migrationProvider interface {
	Up(context.Context) ([]*goose.MigrationResult, error)
	Down(context.Context) (*goose.MigrationResult, error)
	Status(context.Context) ([]*goose.MigrationStatus, error)
}

type command struct {
	provider migrationProvider
	output   io.Writer
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	os.Exit(run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, getenv func(string) string, output, errors io.Writer) int {
	if len(args) == 1 && args[0] == "--version" {
		_, _ = fmt.Fprintf(output, "migrate %s (%s)\n", version, commit)
		return 0
	}

	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, _ = fmt.Fprintln(output, usage)
		return 0
	}

	if len(args) != 1 || args[0] != "up" && args[0] != "down" && args[0] != "status" {
		_, _ = fmt.Fprintln(errors, usage)
		return 2
	}

	url := strings.TrimSpace(getenv("DATABASE_URL"))
	if url == "" {
		_, _ = fmt.Fprintln(errors, "Error: set DATABASE_URL before running migrations")
		return 1
	}

	config, err := pgx.ParseConfig(url)
	if err != nil {
		_, _ = fmt.Fprintln(errors, "Error: DATABASE_URL must be a valid PostgreSQL connection string")
		return 1
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	config.ConnectTimeout = 10 * time.Second
	db := stdlib.OpenDB(*config)
	defer func() { _ = db.Close() }()

	if err := db.PingContext(ctx); err != nil {
		_, _ = fmt.Fprintln(errors, "Error: cannot connect to PostgreSQL; check DATABASE_URL and server availability")
		return 1
	}

	provider, err := migrations.NewProvider(db)
	if err != nil {
		_, _ = fmt.Fprintln(errors, "Error:", err)
		return 1
	}

	if err := (command{provider: provider, output: output}).execute(ctx, args[0]); err != nil {
		_, _ = fmt.Fprintln(errors, "Error:", err)
		return 1
	}

	return 0
}

func (c command) execute(ctx context.Context, action string) error {
	switch action {
	case "up":
		results, err := c.provider.Up(ctx)
		if err != nil {
			return err
		}

		_, err = fmt.Fprintf(c.output, "Applied %d migration(s).\n", len(results))
		return err
	case "down":
		result, err := c.provider.Down(ctx)
		if err != nil {
			return err
		}

		_, err = fmt.Fprintf(c.output, "Rolled back migration %05d.\n", result.Source.Version)
		return err
	case "status":
		statuses, err := c.provider.Status(ctx)
		if err != nil {
			return err
		}

		for _, status := range statuses {
			if _, err := fmt.Fprintf(c.output, "%05d %s %s\n", status.Source.Version, status.State, status.Source.Path); err != nil {
				return err
			}
		}

		return nil
	default:
		return fmt.Errorf("unknown migration command: %s", action)
	}
}
