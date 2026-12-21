package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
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

func pageServer(t *testing.T, pageSize, total int) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, _ := strconv.Atoi(r.URL.Query().Get("STARTINDEX"))
		var features []string
		for i := start; i < min(start+pageSize, total); i++ {
			features = append(features, `{"properties":{"plz":"10115","ort_name":"Mitte"}}`)
		}

		_, _ = fmt.Fprintf(w, `{"numberMatched":%d,"features":[%s]}`, total, strings.Join(features, ","))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestDownloadPagesByReturnedCount(t *testing.T) {
	// The server returns 3 addresses a page although 50,000 were asked for.
	server := pageServer(t, 3, 7)
	dir := t.TempDir()
	stale := filepath.Join(dir, "page-0099999.json")
	if err := os.WriteFile(stale, []byte(`{"features":[{"properties":{"plz":"10115","ort_name":"Wedding"}}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	day := time.Date(2026, time.December, 21, 12, 0, 0, 0, time.UTC)
	if err := downloadPages(context.Background(), server.Client(), server.URL, dir, day, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}

	files, err := filepath.Glob(filepath.Join(dir, "page-*.json"))
	if err != nil || len(files) != 3 || slices.Contains(files, stale) {
		t.Fatal("unexpected pages", files, err)
	}

	data, err := readFiles(files)
	if err != nil || data["10115"]["Mitte"] != 7 || data["10115"]["Wedding"] != 0 {
		t.Fatal("pages lost addresses or kept stale data", data, err)
	}

	out := filepath.Join(dir, "table.go")
	if err := run(append([]string{"-out", out}, files...), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}

	source, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(source), "Data date: 2026-12-21") {
		t.Fatal("download date not used", string(source), err)
	}
}

func TestDownloadFailsWhenAddressesAreMissing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("STARTINDEX") == "0" {
			_, _ = w.Write([]byte(`{"numberMatched":5,"features":[{"properties":{"plz":"10115","ort_name":"Mitte"}}]}`))
			return
		}

		_, _ = w.Write([]byte(`{"numberMatched":5,"features":[]}`))
	}))
	defer server.Close()

	if err := downloadPages(context.Background(), server.Client(), server.URL, t.TempDir(), time.Now(), &bytes.Buffer{}); err == nil {
		t.Fatal("incomplete download accepted")
	}
}

func TestRunNeedsDate(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "page.json")
	if err := os.WriteFile(input, []byte(`{"features":[{"properties":{"plz":"10115","ort_name":"Mitte"}}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := run([]string{"-out", filepath.Join(dir, "table.go"), input}, &bytes.Buffer{}); err == nil {
		t.Fatal("table without data date written")
	}
}

func TestDownloadFailsOnHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	if err := downloadPages(context.Background(), server.Client(), server.URL, t.TempDir(), time.Now(), &bytes.Buffer{}); err == nil {
		t.Fatal("HTTP error accepted")
	}
}
