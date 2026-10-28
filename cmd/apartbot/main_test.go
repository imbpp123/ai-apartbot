package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestRunCLI(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		args                  []string
		key, model            string
		code                  int
		wantOutput, wantError string
	}{
		{"help", []string{"--help"}, "", "", 0, "Usage", ""},
		{"short help", []string{"-h"}, "", "", 0, "Usage", ""},
		{"bad args", []string{"other"}, "", "", 2, "", "Usage"},
		{"too many", []string{"chat", "chat"}, "", "", 2, "", "Usage"},
		{"no key", nil, " ", "test-model", 1, "", "OPENAI_API_KEY"},
		{"no model", nil, "test-key", " ", 1, "", "OPENAI_MODEL"},
		{"chat", []string{"chat"}, "test-key", "test-model", 0, "Goodbye.", ""},
		{"default", nil, "test-key", "test-model", 0, "Goodbye.", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output, errorOutput bytes.Buffer
			getenv := func(name string) string {
				if tc.wantOutput == "Usage" || tc.wantError == "Usage" {
					t.Fatal("CLI arguments must be checked before configuration")
				}

				switch name {
				case "OPENAI_API_KEY":
					return tc.key
				case "OPENAI_MODEL":
					return tc.model
				default:
					return ""
				}
			}

			code := run(context.Background(), tc.args, getenv, strings.NewReader("/exit\n"), &output, &errorOutput)
			if code != tc.code || !strings.Contains(output.String(), tc.wantOutput) || !strings.Contains(errorOutput.String(), tc.wantError) {
				t.Fatal(code, output.String(), errorOutput.String())
			}

			if tc.wantOutput == "" && output.Len() != 0 || tc.wantError == "" && errorOutput.Len() != 0 {
				t.Fatal("unexpected CLI output", output.String(), errorOutput.String())
			}
		})
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("output failed") }

func TestRunIOErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		input  io.Reader
		output io.Writer
	}{
		{"input failed", iotest.ErrReader(errors.New("input failed")), io.Discard},
		{"output failed", strings.NewReader("/exit\n"), failingWriter{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"OPENAI_API_KEY": "test-key", "OPENAI_MODEL": "test-model"}
			var errorOutput bytes.Buffer
			code := run(context.Background(), nil, func(name string) string { return env[name] }, tc.input, tc.output, &errorOutput)
			if code != 1 || !strings.Contains(errorOutput.String(), "Error: "+tc.name) {
				t.Fatal(code, errorOutput.String())
			}
		})
	}
}
