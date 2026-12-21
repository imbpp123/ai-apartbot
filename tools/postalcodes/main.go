// Command postalcodes builds the postal code to Ortsteil table of the domain
// package from the "Adressen Berlin" data set of Geoportal Berlin.
//
//	go run ./tools/postalcodes -download DIR
//	go run ./tools/postalcodes DIR/*.json
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"apartbot/internal/domain"
)

const (
	serviceURL = "https://gdi.berlin.de/services/wfs/adressen_berlin"
	pageSize   = 50000
	dateFile   = "date.txt"
	minCode    = 10115
	maxCode    = 14199
)

type featureCollection struct {
	NumberMatched *int `json:"numberMatched"`
	Features      []struct {
		Properties struct {
			PostalCode string `json:"plz"`
			Locality   string `json:"ort_name"`
		} `json:"properties"`
	} `json:"features"`
}

type counts map[string]map[string]int

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "postalcodes:", err)
		os.Exit(1)
	}
}

func run(args []string, output io.Writer) error {
	flags := flag.NewFlagSet("postalcodes", flag.ContinueOnError)
	download := flags.String("download", "", "download the data set as JSON pages into this directory")
	out := flags.String("out", "internal/domain/postal_localities_gen.go", "generated Go file")
	date := flags.String("date", "", "date of the data set; default: the download date saved with the pages")
	minShare := flags.Float64("min-share", 0.01, "smallest share of a postal code's addresses that an Ortsteil needs")
	if err := flags.Parse(args); err != nil {
		return err
	}

	if *download != "" {
		return downloadPages(context.Background(), http.DefaultClient, serviceURL, *download, time.Now(), output)
	}

	if flags.NArg() == 0 {
		return errors.New("give the downloaded JSON pages as arguments")
	}

	data, err := readFiles(flags.Args())
	if err != nil {
		return err
	}

	if *date == "" {
		saved, err := os.ReadFile(filepath.Join(filepath.Dir(flags.Arg(0)), dateFile))
		if err != nil {
			return errors.New("no download date found; give -date")
		}

		*date = strings.TrimSpace(string(saved))
	}

	table, err := buildTable(data, *minShare)
	if err != nil {
		return err
	}

	source, err := render(table, *date, *minShare)
	if err != nil {
		return err
	}

	if err := os.WriteFile(*out, source, 0o644); err != nil {
		return err
	}

	_, err = fmt.Fprintf(output, "wrote %d postal codes to %s\n", len(table), *out)
	return err
}

func downloadPages(ctx context.Context, client *http.Client, baseURL, dir string, now time.Time, output io.Writer) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	old, err := filepath.Glob(filepath.Join(dir, "page-*.json"))
	if err != nil {
		return err
	}

	for _, path := range old {
		if err := os.Remove(path); err != nil {
			return err
		}
	}

	matched := -1
	start := 0
	for {
		url := baseURL + "?SERVICE=WFS&VERSION=2.0.0&REQUEST=GetFeature&TYPENAMES=adressen_berlin:adressen_berlin" +
			"&PROPERTYNAME=plz,ort_name&OUTPUTFORMAT=application/json&SORTBY=adressid" +
			"&COUNT=" + strconv.Itoa(pageSize) + "&STARTINDEX=" + strconv.Itoa(start)
		body, err := get(ctx, client, url)
		if err != nil {
			return err
		}

		var page featureCollection
		if err := json.Unmarshal(body, &page); err != nil {
			return fmt.Errorf("page %d: %w", start, err)
		}

		if matched < 0 && page.NumberMatched != nil {
			matched = *page.NumberMatched
		}

		if len(page.Features) == 0 {
			break
		}

		path := filepath.Join(dir, fmt.Sprintf("page-%07d.json", start))
		if err := os.WriteFile(path, body, 0o644); err != nil {
			return err
		}

		if _, err := fmt.Fprintf(output, "%s: %d addresses\n", path, len(page.Features)); err != nil {
			return err
		}

		start += len(page.Features)
	}

	if matched >= 0 && start != matched {
		return fmt.Errorf("downloaded %d addresses, the service has %d", start, matched)
	}

	return os.WriteFile(filepath.Join(dir, dateFile), []byte(now.Format(time.DateOnly)+"\n"), 0o644)
}

func get(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download: HTTP %d", response.StatusCode)
	}

	return io.ReadAll(response.Body)
}

func readFiles(paths []string) (counts, error) {
	data := counts{}
	for _, path := range paths {
		body, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}

		var page featureCollection
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}

		for _, feature := range page.Features {
			code, name := feature.Properties.PostalCode, feature.Properties.Locality
			if data[code] == nil {
				data[code] = map[string]int{}
			}

			data[code][name]++
		}
	}

	return data, nil
}

func buildTable(data counts, minShare float64) (map[string][]string, error) {
	known := domain.Localities()
	table := map[string][]string{}
	for code, names := range data {
		number, err := strconv.Atoi(code)
		if err != nil || len(code) != 5 || number < minCode || number > maxCode {
			continue
		}

		total := 0
		for _, count := range names {
			total += count
		}

		for name, count := range names {
			if !slices.Contains(known, name) {
				return nil, fmt.Errorf("postal code %s: unknown Ortsteil %q", code, name)
			}

			if float64(count) >= minShare*float64(total) {
				table[code] = append(table[code], name)
			}
		}

		slices.Sort(table[code])
	}

	if len(table) == 0 {
		return nil, errors.New("no Berlin postal codes in the data")
	}

	return table, nil
}

func render(table map[string][]string, date string, minShare float64) ([]byte, error) {
	codes := make([]string, 0, len(table))
	for code := range table {
		codes = append(codes, code)
	}
	slices.Sort(codes)

	var b bytes.Buffer
	fmt.Fprintln(&b, "// Code generated by tools/postalcodes; DO NOT EDIT.")
	fmt.Fprintln(&b, "//")
	fmt.Fprintln(&b, "// Source: \"Adressen Berlin\", Geoportal Berlin,", serviceURL)
	fmt.Fprintln(&b, "// License: Datenlizenz Deutschland - Zero - Version 2.0, https://www.govdata.de/dl-de/zero-2-0")
	fmt.Fprintln(&b, "// Data date:", date)
	fmt.Fprintf(&b, "// An Ortsteil is listed when it has at least %g%% of the postal code's addresses.\n", minShare*100)
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "package domain")
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "var postalLocalities = map[string][]string{")
	for _, code := range codes {
		fmt.Fprintf(&b, "\t%q: {", code)
		for i, name := range table[code] {
			if i > 0 {
				fmt.Fprint(&b, ", ")
			}

			fmt.Fprintf(&b, "%q", name)
		}
		fmt.Fprintln(&b, "},")
	}
	fmt.Fprintln(&b, "}")

	return format.Source(b.Bytes())
}
