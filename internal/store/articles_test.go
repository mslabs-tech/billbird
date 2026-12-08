package store

import "testing"

// Preise von Hand gerechnet: Umrechnung netto ↔ brutto mit dem Satz des Artikels, kaufmännisch gerundet.
func TestArticlePriceFor(t *testing.T) {
	for _, c := range []struct {
		name    string
		price   int64
		gross   bool
		rate    int64
		toGross bool
		small   bool
		want    int64
	}{
		{"netto → brutto glatt", 10000, false, 1900, true, false, 11900},
		{"netto → brutto gerundet", 9999, false, 1900, true, false, 11899}, // 118,9881 → 118,99
		{"halber Cent aufrunden", 50, false, 700, true, false, 54},         // 0,535 → 0,54
		{"brutto → netto glatt", 11900, true, 1900, false, false, 10000},
		{"brutto → netto 19 %", 1000, true, 1900, false, false, 840}, // 8,4033… → 8,40
		{"brutto → netto 7 %", 1000, true, 700, false, false, 935},   // 9,3457… → 9,35
		{"gleiche Art", 1234, true, 1900, true, false, 1234},
		{"0 %", 5000, false, 0, true, false, 5000},
		{"Kleinunternehmer unverändert", 9999, false, 1900, true, true, 9999},
	} {
		a := &Article{PriceCents: c.price, PriceGross: c.gross, RateBP: c.rate}
		if got := a.PriceFor(c.toGross, c.small); got != c.want {
			t.Errorf("%s: %d, erwartet %d", c.name, got, c.want)
		}
	}
}

func TestArticles(t *testing.T) {
	st := openTest(t)
	a := &Article{Number: " W-01 ", Name: " Wartung ", Unit: "Monat", PriceCents: 4900, RateBP: 1900}
	if err := st.SaveArticle(a); err != nil {
		t.Fatal(err)
	}
	if a.Number != "W-01" || a.Name != "Wartung" || a.Text() != "Wartung" {
		t.Errorf("getrimmt: %+v", a)
	}
	b := &Article{Name: "Beratung 100% remote_", Description: "Beratung per Video", Unit: "Std.", PriceCents: 8500, RateBP: 1900}
	if err := st.SaveArticle(b); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]*Article{
		"ohne Name":      {Name: " ", PriceCents: 1},
		"negativ":        {Name: "x", PriceCents: -1},
		"zu teuer":       {Name: "x", PriceCents: MaxPriceCents + 1},
		"Satz":           {Name: "x", RateBP: 10001},
		"Nummer doppelt": {Number: "W-01", Name: "x"},
	} {
		if err := st.SaveArticle(bad); !isValidation(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// gleiche Nummer beim eigenen Artikel ist erlaubt; ohne Nummer beliebig oft
	a.PriceCents = 5900
	if err := st.SaveArticle(a); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveArticle(&Article{Name: "ohne Nummer", PriceCents: 1}); err != nil {
		t.Fatal(err)
	}
	// Suche: % und _ sind wörtlich gemeint
	if l, _ := st.Articles(false, "100%"); len(l) != 1 || l[0].ID != b.ID {
		t.Errorf("Suche %%: %+v", l)
	}
	if l, _ := st.Articles(false, "Video"); len(l) != 1 {
		t.Errorf("Suche im Text: %d", len(l))
	}
	if l, _ := st.Articles(false, "_"); len(l) != 1 {
		t.Errorf("Suche _: %d", len(l))
	}
	// Archiv
	b.Archived = true
	st.SaveArticle(b)
	if l, _ := st.Articles(false, ""); len(l) != 2 || l[0].Number != "W-01" {
		t.Errorf("aktiv: %+v", l)
	}
	if l, _ := st.Articles(true, ""); len(l) != 3 {
		t.Errorf("alle: %d", len(l))
	}
	if got, _ := st.Article(a.ID); got.PriceCents != 5900 {
		t.Errorf("gespeichert: %+v", got)
	}
	if err := st.DeleteArticle(b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Article(b.ID); err != ErrNotFound {
		t.Errorf("gelöscht: %v", err)
	}
	if err := st.SaveArticle(&Article{ID: 999, Name: "x"}); err != ErrNotFound {
		t.Errorf("unbekannt: %v", err)
	}
}
