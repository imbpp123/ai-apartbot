package telegramaccount

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"apartbot/internal/observability"
)

type terminalPrompt struct {
	input  *os.File
	output io.Writer
}

func (p terminalPrompt) Read(ctx context.Context, label string, secret bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	fd := int(p.input.Fd())
	if !term.IsTerminal(fd) {
		return "", fmt.Errorf("login needs an interactive terminal")
	}
	state, err := term.MakeRaw(fd)
	if err != nil {
		return "", err
	}
	defer func() { _ = term.Restore(fd, state) }()

	terminal := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{p.input, p.output}, label)
	type result struct {
		value string
		err   error
	}
	done := make(chan result, 1)
	// Only this process reads stdin. On cancellation the application exits.
	go func() {
		defer observability.Recover()
		if secret {
			value, err := terminal.ReadPassword(label)
			done <- result{value: value, err: err}
			return
		}
		value, err := terminal.ReadLine()
		done <- result{value: value, err: err}
	}()

	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case read := <-done:
		if read.err != nil {
			return "", read.err
		}
		value := read.value
		if !secret {
			value = strings.TrimSpace(value)
		}
		if value == "" {
			return "", fmt.Errorf("input must not be empty")
		}
		return value, ctx.Err()
	}
}
