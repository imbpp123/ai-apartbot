package vonoviaapi

import "testing"

func TestWarmmieteFixtures(t *testing.T) {
	for name, want := range map[string]string{
		"vonovia-expose.html":                         "1.773,13",
		"deutschewohnen-expose.html":                  "1.280,84",
		"deutschewohnen-expose-heating-included.html": "1.098,84",
	} {
		got, ok := Warmmiete(fixture(t, name))
		if !ok || got != want {
			t.Fatal(name, got, ok)
		}
	}
}

func TestWarmmiete(t *testing.T) {
	for _, tc := range []struct {
		name string
		page string
		want string
	}{
		{"label then value", `<div>Warmmiete&nbsp;</div><div>980,00 €</div>`, "980,00"},
		{"colon", `<p>Warmmiete: 1.200 &euro;</p>`, "1.200"},
		{"value before label is skipped", `<div>1.773,13 €</div><p>Warmmiete</p><div>55,68 m²</div><li>Warmmiete 1.773,13 €</li>`, "1.773,13"},
		{"script is ignored", `<script>var x = "Warmmiete 1,00 €";</script><li>Warmmiete 700,50 €</li>`, "700,50"},
		{"attribute is ignored", `<div data-x="Warmmiete 1,00 €"></div><li>Warmmiete 700,50 €</li>`, "700,50"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Warmmiete(tc.page)
			if !ok || got != tc.want {
				t.Fatal(got, ok)
			}
		})
	}

	for _, page := range []string{
		"",
		`<div>1.773,13 €</div><p>Warmmiete</p><div>55,68 m²</div>`,
		`<li>Warmmiete auf Anfrage</li>`,
		`<li>Kaltmiete 700,00 €</li>`,
	} {
		if got, ok := Warmmiete(page); ok {
			t.Fatal("unexpected match", page, got)
		}
	}
}
