package store

import "testing"

func TestImportArticles(t *testing.T) {
	st := openTest(t)
	if err := st.SaveArticle(&Article{Number: "A-1", Name: "Vorhanden", PriceCents: 100, RateBP: 1900}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveArticle(&Article{Name: "Ohne Nummer", PriceCents: 100, RateBP: 1900}); err != nil {
		t.Fatal(err)
	}
	// eine ungültige Zeile: nichts angelegt
	bad := []ImportArticle{{2, Article{Name: "Gut", PriceCents: 1}}, {3, Article{Name: "", PriceCents: 1}}, {4, Article{Name: "x", PriceCents: -1}}}
	res, rowErrs, err := st.ImportArticles(bad)
	if err != nil || res.Created != 0 || len(rowErrs) != 2 || rowErrs[0].Line != 3 || rowErrs[1].Line != 4 {
		t.Fatalf("ungültig: %+v %+v %v", res, rowErrs, err)
	}
	if l, _ := st.Articles(true, ""); len(l) != 2 {
		t.Fatalf("trotz Fehler angelegt: %d", len(l))
	}
	rows := []ImportArticle{
		{2, Article{Number: "A-1", Name: "Doppelt per Nummer", PriceCents: 1}},
		{3, Article{Name: "ohne nummer", PriceCents: 1}},                // gleiche Bezeichnung ohne Nummer
		{4, Article{Number: "A-2", Name: "Ohne Nummer", PriceCents: 1}}, // mit Nummer: kein Konflikt mit der Bezeichnung
		{5, Article{Number: "A-2", Name: "Zweimal in der Datei", PriceCents: 1}},
		{6, Article{Name: "Neu", PriceCents: 11900, PriceGross: true, RateBP: 1900, Archived: true}},
		{7, Article{Name: "NEU", PriceCents: 1}},
	}
	res, rowErrs, err = st.ImportArticles(rows)
	if err != nil || len(rowErrs) != 0 || res.Created != 2 || len(res.Skipped) != 4 {
		t.Fatalf("Import: %+v %+v %v", res, rowErrs, err)
	}
	l, _ := st.Articles(true, "Neu")
	if len(l) != 1 || l[0].PriceCents != 11900 || !l[0].PriceGross || l[0].RateBP != 1900 || !l[0].Archived || l[0].Number != "" {
		t.Errorf("angelegt: %+v", l)
	}
}
