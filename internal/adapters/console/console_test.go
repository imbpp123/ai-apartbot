package console

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type brokenIO struct{}

func (brokenIO) Read([]byte) (int, error) { return 0, errors.New("read failed") }

func (brokenIO) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestConsoleIO(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var out bytes.Buffer
	ui := NewConsoleUI(strings.NewReader("one\ntwo"), &out)
	for _, want := range []string{"one", "two"} {
		got, err := ui.Read(ctx, "You: ")
		if got != want || err != nil {
			t.Fatal(got, err)
		}
	}

	if _, err := ui.Read(ctx, "You: "); err != io.EOF {
		t.Fatal(err)
	}

	if err := ui.Write("text"); err != nil || !strings.Contains(out.String(), "text\n") {
		t.Fatal(err)
	}

	ui = NewConsoleUI(brokenIO{}, io.Discard)
	if _, err := ui.Read(ctx, ""); err == nil {
		t.Fatal("read failure ignored")
	}

	ui = NewConsoleUI(strings.NewReader(""), brokenIO{})
	if _, err := ui.Read(ctx, ""); err == nil {
		t.Fatal("prompt failure ignored")
	}

	if ui.Write("text") == nil {
		t.Fatal("write failure ignored")
	}

	cancel()
	ui = NewConsoleUI(strings.NewReader(""), io.Discard)
	if _, err := ui.Read(ctx, ""); err == nil {
		t.Fatal("cancel ignored")
	}
}
