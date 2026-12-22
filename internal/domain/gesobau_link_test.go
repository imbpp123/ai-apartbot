package domain

import "testing"

func TestGesobauObject(t *testing.T) {
	const want = "10-00001-00002-1003"
	for _, reference := range []string{
		want,
		want + "-11111111-2222-4333-8444-555555555555",
		want + "-aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee",
	} {
		number, link, ok := GesobauObject(reference)
		if !ok || number != want || link != "https://www.gesobau.de/?immo_ref="+want {
			t.Fatalf("%q: got %q, %q, %v", reference, number, link, ok)
		}
	}

	for _, reference := range []string{"", "10-00001", want + "-", want + "-abc", want + "&x=1", "x" + want} {
		if number, link, ok := GesobauObject(reference); ok {
			t.Fatalf("%q accepted: %q, %q", reference, number, link)
		}
	}
}
