package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"apartbot/internal/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	os.Exit(run(ctx, os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, getenv func(string) string, input io.Reader, output, errors io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, _ = fmt.Fprintln(output, "Usage: apartbot [chat]\nConfigure and activate a Berlin apartment filter.")
		return 0
	}

	if len(args) > 1 || len(args) == 1 && args[0] != "chat" {
		_, _ = fmt.Fprintln(errors, "Usage: apartbot [chat]")
		return 2
	}

	config, err := app.LoadConfig(getenv)
	if err != nil {
		_, _ = fmt.Fprintln(errors, "Error:", err)
		return 1
	}

	application, err := app.NewApplication(config, input, output)
	if err != nil {
		_, _ = fmt.Fprintln(errors, "Error:", err)
		return 1
	}

	if err := application.Run(ctx); err != nil {
		_, _ = fmt.Fprintln(errors, "Error:", err)
		return 1
	}

	return 0
}
