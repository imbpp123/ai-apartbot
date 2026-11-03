package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"apartbot/internal/app"
	"apartbot/internal/observability"
)

const usage = "Usage: apartbot [telegram] [--version]"

var version = "dev"

var commit = "unknown"

type options struct {
	help    bool
	version bool
}

func (o *options) parse(args []string) error {
	if len(args) > 0 && args[0] == "telegram" {
		args = args[1:]
	}

	flags := flag.NewFlagSet("apartbot", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&o.version, "version", false, "Show build version")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			o.help = true
			return nil
		}

		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments")
	}

	return nil
}

type application interface {
	Run(context.Context) error
	Close()
}

type command struct {
	newApplication func(context.Context, app.Config) (application, error)
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	os.Exit(run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, getenv func(string) string, output, errors io.Writer) int {
	cli := command{newApplication: func(ctx context.Context, config app.Config) (application, error) {
		return app.NewApplication(ctx, config)
	}}
	return cli.run(ctx, args, getenv, output, errors)
}

func (c command) run(ctx context.Context, args []string, getenv func(string) string, output, errors io.Writer) int {
	var opts options
	if err := opts.parse(args); err != nil {
		_, _ = fmt.Fprintln(errors, "Error:", err)
		_, _ = fmt.Fprintln(errors, usage)
		return 2
	}
	if opts.help {
		_, _ = fmt.Fprintln(output, usage+"\nStart Apartbot with both Telegram clients.")
		return 0
	}
	if opts.version {
		_, _ = fmt.Fprintf(output, "apartbot %s (%s)\n", version, commit)
		return 0
	}
	stopMonitoring, err := observability.Setup(observability.Config{
		DSN: getenv("SENTRY_DSN"), Environment: getenv("SENTRY_ENVIRONMENT"), Version: version, Commit: commit,
	})
	if err != nil {
		slog.Error("monitoring configuration failed", "error", err)
		return 1
	}
	defer stopMonitoring()
	defer observability.Recover()

	slog.Info("starting apartbot", "version", version, "commit", commit)

	config, err := app.LoadConfig(getenv)
	if err != nil {
		slog.Error("configuration failed", "error", err)
		return 1
	}

	application, err := c.newApplication(ctx, config)
	if err != nil {
		slog.Error("application startup failed", "error", err)
		return 1
	}
	defer func() {
		application.Close()
		slog.Info("apartbot stopped")
	}()

	if err := application.Run(ctx); err != nil {
		slog.Error("application failed", "error", err)
		return 1
	}

	return 0
}
