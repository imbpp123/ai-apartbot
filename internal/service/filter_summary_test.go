package service

import (
	"strings"
	"testing"

	"apartbot/internal/domain"
)

func TestLocalizedSummary(t *testing.T) {
	filter := domain.ApartmentFilter{
		RentalPeriod: stringPtr("long"),
		Rooms:        &domain.RoomFilter{Min: intPtr(2), Max: intPtr(3)},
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
			"Срок аренды: долгосрочная, без мебели\nКомнаты: от 2 включительно до 3 исключительно\nЦена (€/месяц): меньше 2000\nЧасти районов: Mitte, Pankow",
			"Срок аренды: без ограничений\nКомнаты: без ограничений\nЦена (€/месяц): без ограничений\nЧасти районов: весь Берлин\nВы будете получать все входящие объявления.",
			"Срок аренды: краткосрочная, с мебелью",
		},
		{
			"de",
			"Mietdauer: langfristig, unmöbliert\nZimmer: ab 2 einschließlich, unter 3\nPreis (€/Monat): weniger als 2000\nOrtsteile: Mitte, Pankow",
			"Mietdauer: keine Einschränkungen\nZimmer: keine Einschränkungen\nPreis (€/Monat): keine Einschränkungen\nOrtsteile: ganz Berlin\nSie erhalten alle neuen Wohnungsangebote.",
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
		{&domain.IntRange{Min: intPtr(2)}, "от (включительно) 2", "ab (einschließlich) 2"},
		{&domain.IntRange{Max: intPtr(0)}, "меньше 0", "weniger als 0"},
		{&domain.IntRange{Min: intPtr(0), Max: intPtr(4)}, "от 0 включительно до 4 исключительно", "ab 0 einschließlich, unter 4"},
	} {
		for language, want := range map[string]string{"ru": tc.ru, "de": tc.de} {
			if got := (FilterSummary{language: language}).formatRange(tc.r); got != want {
				t.Fatalf("%s: %q != %q", language, got, want)
			}
		}
	}
}

func TestAreaOnlyFilterHasUnrestrictedSummary(t *testing.T) {
	filter := domain.ApartmentFilter{Space: &domain.IntRange{Min: intPtr(65), Max: intPtr(65)}}
	for _, language := range []string{"ru", "de", "en"} {
		summary := FilterSummary{language: language}
		if got := summary.Format(filter); got != summary.Format(domain.ApartmentFilter{}) {
			t.Fatal("stored area changed the summary", language, got)
		}
	}
}
