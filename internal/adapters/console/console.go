package console

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
)

type consoleLine struct {
	text string
	err  error
}

type ConsoleUI struct {
	input  io.Reader
	output io.Writer
	once   sync.Once
	lines  chan consoleLine
}

func NewConsoleUI(input io.Reader, output io.Writer) *ConsoleUI {
	return &ConsoleUI{input: input, output: output, lines: make(chan consoleLine)}
}

func (u *ConsoleUI) Read(ctx context.Context, prompt string) (string, error) {
	if _, err := fmt.Fprint(u.output, prompt); err != nil {
		return "", err
	}
	u.once.Do(func() {
		go func() {
			defer close(u.lines)
			reader := bufio.NewReader(u.input)

			for {
				text, err := reader.ReadString('\n')
				if len(text) > 0 {
					select {
					case u.lines <- consoleLine{text: strings.TrimSuffix(text, "\n")}:
					case <-ctx.Done():
						return
					}
				}

				if err != nil {
					select {
					case u.lines <- consoleLine{err: err}:
					case <-ctx.Done():
					}

					return
				}
			}
		}()
	})

	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case line, ok := <-u.lines:
		if !ok {
			return "", io.EOF
		}

		return line.text, line.err
	}
}

func (u *ConsoleUI) Write(text string) error {
	_, err := fmt.Fprintln(u.output, text)
	return err
}
