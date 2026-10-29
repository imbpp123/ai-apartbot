package service

import (
	"strings"
	"testing"

	"apartbot/internal/domain"
)

func TestLocalizedSummary(t *testing.T) {
	filter := domain.ApartmentFilter{
		RentalPeriod: stringPtr("long"),
		Rooms:        &domain.IntRange{Min: intPtr(2), Max: intPtr(3)},
		Price:        &domain.IntRange{Max: intPtr(2000)},
		Location:     []string{"Pankow", "Mitte"},
		Space:        &domain.IntRange{Min: intPtr(65)},
	}
	before := filter.Clone()
	for _, tc := range []struct {
		language, full, empty, short string
	}{
		{
			"ru",
			"Срок аренды: долгосрочная, без мебели\nКомнаты: от 2 до 3\nЦена (€/месяц): до 2000\nРайоны: Mitte, Pankow\nПлощадь (м²): от 65",
			"Срок аренды: без ограничений\nКомнаты: без ограничений\nЦена (€/месяц): без ограничений\nРайоны: весь Берлин\nПлощадь (м²): без ограничений\nВы будете получать все входящие объявления.",
			"Срок аренды: краткосрочная, с мебелью",
		},
		{
			"de",
			"Mietdauer: langfristig, unmöbliert\nZimmer: von 2 bis 3\nPreis (€/Monat): bis 2000\nBezirke: Mitte, Pankow\nFläche (m²): ab 65",
			"Mietdauer: keine Einschränkungen\nZimmer: keine Einschränkungen\nPreis (€/Monat): keine Einschränkungen\nBezirke: ganz Berlin\nFläche (m²): keine Einschränkungen\nSie erhalten alle neuen Wohnungsangebote.",
			"Mietdauer: kurzfristig, möbliert",
		},
	} {
		t.Run(tc.language, func(t *testing.T) {
			summary := FilterSummary{language: tc.language}
			if got := summary.Format(filter); got != tc.full {
				t.Fatalf("wrong full summary:\n%s", got)
			}

			if !filter.Equal(before) || filter.Location[0] != "Pankow" {
				t.Fatal("formatting changed the filter")
			}

			if got := summary.Format(domain.ApartmentFilter{}); got != tc.empty {
				t.Fatalf("wrong empty summary:\n%s", got)
			}

			if got := summary.Format(domain.ApartmentFilter{RentalPeriod: stringPtr("short")}); !strings.HasPrefix(got, tc.short+"\n") {
				t.Fatalf("wrong short-term summary:\n%s", got)
			}
		})
	}
}

func TestLocalizedSummaryRanges(t *testing.T) {
	for _, tc := range []struct {
		r      *domain.IntRange
		ru, de string
	}{
		{nil, "без ограничений", "keine Einschränkungen"},
		{&domain.IntRange{Min: intPtr(2)}, "от 2", "ab 2"},
		{&domain.IntRange{Max: intPtr(0)}, "до 0", "bis 0"},
		{&domain.IntRange{Min: intPtr(2), Max: intPtr(2)}, "2", "2"},
		{&domain.IntRange{Min: intPtr(0), Max: intPtr(4)}, "от 0 до 4", "von 0 bis 4"},
	} {
		for language, want := range map[string]string{"ru": tc.ru, "de": tc.de} {
			if got := (FilterSummary{language: language}).formatRange(tc.r); got != want {
				t.Fatalf("%s: %q != %q", language, got, want)
			}
		}
	}
}
