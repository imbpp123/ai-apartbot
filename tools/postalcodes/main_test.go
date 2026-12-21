package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBuildTable(t *testing.T) {
	table, err := buildTable(counts{
		"10435": {"Prenzlauer Berg": 70, "Mitte": 30},
		"10115": {"Mitte": 999, "Wedding": 1},
		"15537": {"Schmöckwitz": 9},
		"":      {"Mitte": 3},
	}, 0.01)
	if err != nil {
		t.Fatal(err)
	}

	if len(table) != 2 || !slices.Equal(table["10435"], []string{"Mitte", "Prenzlauer Berg"}) || !slices.Equal(table["10115"], []string{"Mitte"}) {
		t.Fatal("unexpected table", table)
	}
}

func TestBuildTableRejectsUnknownName(t *testing.T) {
	for _, name := range []string{"Atlantis", "Tempelhof-Schöneberg", ""} {
		if _, err := buildTable(counts{"10115": {"Mitte": 10, name: 1}}, 0.01); err == nil {
			t.Errorf("unknown Ortsteil %q accepted", name)
		}
	}
}

func TestBuildTableRejectsEmptyData(t *testing.T) {
	if _, err := buildTable(counts{"15537": {"Schmöckwitz": 1}}, 0.01); err == nil {
		t.Fatal("table without Berlin codes accepted")
	}
}

func TestRunWritesFormattedTable(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "page.json")
	page := `{"features":[{"properties":{"plz":"10435","ort_name":"Mitte"}},{"properties":{"plz":"10435","ort_name":"Prenzlauer Berg"}}]}`
	if err := os.WriteFile(input, []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(dir, "table.go")
	var log bytes.Buffer
	if err := run([]string{"-out", out, "-date", "2026-12-21", input}, &log); err != nil {
		t.Fatal(err)
	}

	source, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"DO NOT EDIT", "dl-de/zero-2-0", "Data date: 2026-12-21", `"10435": {"Mitte", "Prenzlauer Berg"},`} {
		if !strings.Contains(string(source), want) {
			t.Errorf("generated file misses %q:\n%s", want, source)
		}
	}
}

func TestRunNeedsInput(t *testing.T) {
	if err := run(nil, &bytes.Buffer{}); err == nil {
		t.Fatal("run without input succeeded")
	}
}

func TestDownloadPages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("STARTINDEX") == "0" {
			_, _ = w.Write([]byte(`{"features":[{"properties":{"plz":"10115","ort_name":"Mitte"}}]}`))
			return
		}

		_, _ = w.Write([]byte(`{"features":[]}`))
	}))
	defer server.Close()

	dir := t.TempDir()
	if err := downloadPages(context.Background(), server.Client(), server.URL, dir, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}

	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatal("unexpected pages", files, err)
	}

	data, err := readFiles(files)
	if err != nil || data["10115"]["Mitte"] != 1 {
		t.Fatal("downloaded page is not readable", data, err)
	}
}

func TestDownloadFailsOnHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	if err := downloadPages(context.Background(), server.Client(), server.URL, t.TempDir(), &bytes.Buffer{}); err == nil {
		t.Fatal("HTTP error accepted")
	}
}
