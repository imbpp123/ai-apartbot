package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/google/uuid"

	"apartbot/internal/app"
	"apartbot/internal/domain"
)

const usage = "Usage: apartbot [chat] [--user-id UUID] | apartbot telegram"

type options struct {
	telegram bool
	userID   uuid.UUID
	help     bool
}

func (o *options) parse(args []string) error {
	o.telegram = len(args) > 0 && args[0] == "telegram"
	hasCommand := len(args) > 0 && (args[0] == "chat" || o.telegram)
	if hasCommand {
		args = args[1:]
	}

	flags := flag.NewFlagSet("apartbot", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	rawID := flags.String("user-id", "", "Resume an existing user by UUID v4")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			o.help = true
			return nil
		}

		return err
	}
	if flags.NArg() != 0 && (hasCommand || flags.NArg() != 1 || flags.Arg(0) != "chat") {
		return fmt.Errorf("unexpected arguments")
	}

	provided := false
	flags.Visit(func(item *flag.Flag) {
		if item.Name == "user-id" {
			provided = true
		}
	})
	if !provided {
		return nil
	}

	if o.telegram {
		return fmt.Errorf("--user-id is only supported in console mode")
	}

	id, err := uuid.Parse(*rawID)
	if err != nil {
		return fmt.Errorf("--user-id must be a UUID v4")
	}
	if err := (domain.User{ID: id}).Validate(); err != nil {
		return fmt.Errorf("--user-id must be a UUID v4")
	}

	o.userID = id
	return nil
}

type application interface {
	Run(context.Context) error
	Close()
}

type command struct {
	newApplication func(context.Context, app.Config, io.Reader, io.Writer) (application, error)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	os.Exit(run(ctx, os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, getenv func(string) string, input io.Reader, output, errors io.Writer) int {
	cli := command{newApplication: func(ctx context.Context, config app.Config, input io.Reader, output io.Writer) (application, error) {
		return app.NewApplication(ctx, config, input, output)
	}}
	return cli.run(ctx, args, getenv, input, output, errors)
}

func (c command) run(ctx context.Context, args []string, getenv func(string) string, input io.Reader, output, errors io.Writer) int {
	var opts options
	if err := opts.parse(args); err != nil {
		_, _ = fmt.Fprintln(errors, "Error:", err)
		_, _ = fmt.Fprintln(errors, usage)
		return 2
	}
	if opts.help {
		_, _ = fmt.Fprintln(output, usage+"\nConfigure and activate a Berlin apartment filter.\ntelegram: start the Telegram bot.\n--user-id UUID: resume an existing user (UUID v4).")
		return 0
	}

	loadConfig := app.LoadConfig
	if opts.telegram {
		loadConfig = app.LoadTelegramConfig
	}

	config, err := loadConfig(getenv)
	if err != nil {
		_, _ = fmt.Fprintln(errors, "Error:", err)
		return 1
	}
	config.UserID = opts.userID

	application, err := c.newApplication(ctx, config, input, output)
	if err != nil {
		_, _ = fmt.Fprintln(errors, "Error:", err)
		return 1
	}
	defer application.Close()

	if err := application.Run(ctx); err != nil {
		_, _ = fmt.Fprintln(errors, "Error:", err)
		return 1
	}

	return 0
}
