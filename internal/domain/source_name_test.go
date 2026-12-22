package domain

import "testing"

func TestListingSourceName(t *testing.T) {
	for _, tc := range []struct {
		parser string
		url    string
		want   string
	}{
		{"inberlinwohnen", "https://www.berlinovo.de/de/wohnung-id/1230-2388-3411", "berlinovo (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://www.degewo.de/de/properties/W1100-22215-0023-0402.html", "degewo (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://www.gesobau.de/?immo_ref=10-00207", "GESOBAU (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://www.gewobag.de/fuer-mietinteressentinnen/mietangebote/0100", "Gewobag (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://www.howoge.de/wohnungen-gewerbe/wohnungssuche/detail/1770.html?t=ibw", "HOWOGE (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://www.stadtundland.de/wohnungssuche/1001%2F5128%2F00145", "Stadt und Land (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://www.wbm.de/wohnungen-berlin/angebote/details/", "WBM (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://berlinovo.de/x", "berlinovo (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://degewo.de/x", "degewo (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://gesobau.de/x", "GESOBAU (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://gewobag.de/x", "Gewobag (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://howoge.de/x", "HOWOGE (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://stadtundland.de/x", "Stadt und Land (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://wbm.de/x", "WBM (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://WWW.DEGEWO.DE/x", "degewo (inberlinwohnen.de)"},
		{"inberlinwohnen", "https://www.example.com/x", "inberlinwohnen.de"},
		{"inberlinwohnen", "://bad", "inberlinwohnen.de"},
		{"stadtundland", "https://www.stadtundland.de/wohnungssuche/1", "Stadt und Land"},
		{"covivio", "https://www.covivio.immo/x", "Covivio"},
		{"gewobag", "https://www.gewobag.de/x", "Gewobag"},
		{"howoge", "https://www.howoge.de/x", "HOWOGE"},
		{"berlinovo", "https://www.berlinovo.de/de/wohnung-id/1", "berlinovo"},
		{"degewo", "https://www.degewo.de/x", "degewo"},
		{"gesobau", "https://www.gesobau.de/x", "GESOBAU"},
		{"wbm", "https://www.wbm.de/x", "WBM"},
		{"berlinflatsbot", "https://www.degewo.de/x", ""},
	} {
		if got := ListingSourceName(Listing{Parser: tc.parser, URL: tc.url}); got != tc.want {
			t.Errorf("%s %s: got %q, want %q", tc.parser, tc.url, got, tc.want)
		}
	}
}
