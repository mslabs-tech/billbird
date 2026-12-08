package web

import (
	"net/url"
	"strings"
	"testing"
)

// Artikel: Export → Import in eine leere Installation ergibt dieselben Werte; erneuter Import überspringt alles;
// fremde Spaltennamen, Preis netto/brutto, fehlerhafte Zeilen.
func TestArticleCSV(t *testing.T) {
	_, a := setup(t)
	if _, _, path := a.getPath("/articles/export.csv"); path != "/login" {
		t.Errorf("Export ohne Login: %s", path)
	}
	login(t, a)
	a.get("/articles/new")
	a.post("/articles", url.Values{"number": {"A-1"}, "name": {"Beratung"}, "unit": {"Std."}, "price": {"1234,50"}, "rate": {"19"},
		"description": {"Beratung\nvor Ort"}})
	a.post("/articles", url.Values{"name": {"=Formel"}, "price": {"10"}, "rate": {"7"}, "price_gross": {"1"}, "archived": {"1"}})
	csv := getCSV(t, a, "/articles/export.csv")
	if !strings.HasPrefix(csv, "\xef\xbb\xbfArtikelnummer;Bezeichnung;Positionstext;Einheit;Preis;Preisart;Steuersatz (%);Archiviert\n") ||
		!strings.Contains(csv, "A-1;Beratung;\"Beratung\nvor Ort\";Std.;1.234,50;netto;19;\n") ||
		!strings.Contains(csv, ";'=Formel;;;10,00;brutto;7;ja\n") {
		t.Fatalf("Export:\n%s", csv)
	}

	st, b := setup(t)
	login(t, b)
	b.get("/articles")
	_, body, _ := b.multipart("/articles/import", nil, map[string][]byte{"artikel.csv": []byte(csv)})
	if !strings.Contains(flashOf(body), "2 Artikel angelegt.") {
		t.Fatalf("Import: %s", flashOf(body))
	}
	list, _ := st.Articles(true, "")
	if len(list) != 2 {
		t.Fatalf("Artikel: %+v", list)
	}
	for _, x := range list {
		switch x.Name {
		case "Beratung":
			if x.Number != "A-1" || x.PriceCents != 123450 || x.PriceGross || x.RateBP != 1900 || x.Unit != "Std." || x.Description != "Beratung\nvor Ort" || x.Archived {
				t.Errorf("Beratung: %+v", x)
			}
		case "=Formel":
			if x.PriceCents != 1000 || !x.PriceGross || x.RateBP != 700 || !x.Archived || x.Number != "" {
				t.Errorf("Formel: %+v", x)
			}
		default:
			t.Errorf("unerwartet: %+v", x)
		}
	}
	b.get("/articles")
	if _, body, _ = b.multipart("/articles/import", nil, map[string][]byte{"artikel.csv": []byte(csv)}); !strings.Contains(flashOf(body), "0 Artikel angelegt, 2 übersprungen") {
		t.Errorf("erneut: %s", flashOf(body))
	}

	// fremde Datei: Komma als Trenner, Bruttopreis-Spalte, MwSt mit %, leerer Steuersatz = Vorgabe (19 %)
	foreign := "Artikelnr,Artikelname,Bruttopreis,MwSt,ME,Lager\nX-9,Hosting,\"11,90\",19 %,Monat,5\nX-10,Domain,\"1,19\",,Jahr,\n"
	_, body, _ = b.multipart("/articles/import", nil, map[string][]byte{"f.csv": []byte(foreign)})
	if !strings.Contains(flashOf(body), "2 Artikel angelegt.") || !strings.Contains(flashOf(body), "Nicht verwendete Spalten: Lager.") {
		t.Errorf("fremd: %s", flashOf(body))
	}
	if l, _ := st.Articles(true, "Hosting"); len(l) != 1 || l[0].PriceCents != 1190 || !l[0].PriceGross || l[0].RateBP != 1900 || l[0].Unit != "Monat" {
		t.Errorf("Hosting: %+v", l)
	}
	if l, _ := st.Articles(true, "Domain"); len(l) != 1 || l[0].RateBP != 1900 {
		t.Errorf("Domain: %+v", l)
	}

	// Fehler: nichts importiert, Zeilen genannt
	for name, c := range map[string]struct{ file, want string }{
		"ohne Bezeichnung":  {"Nummer;Preis\n1;2\n", "Spalte „Bezeichnung“ fehlt"},
		"Preis fehlt":       {"Bezeichnung;Preis\nGut;1\nOhne;\n", "Zeile 3: Preis fehlt"},
		"Preis ungültig":    {"Bezeichnung;Preis\nGut;1\nKomma;1,234\n", "Zeile 3: Preis „1,234“ ungültig"},
		"Preisart":          {"Bezeichnung;Preis;Preisart\nGut;1;netto\nX;1;inkl\n", "Zeile 3: Preisart"},
		"Steuersatz":        {"Bezeichnung;Preis;Steuersatz\nGut;1;19\nX;1;viel\n", "Zeile 3: Steuersatz „viel“ ungültig"},
		"Satz zu hoch":      {"Bezeichnung;Preis;Steuersatz\nGut;1;19\nX;1;101\n", "Zeile 3: Steuersatz ungültig"},
		"negativ":           {"Bezeichnung;Preis\nGut;1\nX;-5\n", "Zeile 3: Preis außerhalb"},
		"leere Bezeichnung": {"Bezeichnung;Preis\nGut;1\n;5\n", "Zeile 3: Bezeichnung fehlt"},
	} {
		_, body, _ := b.multipart("/articles/import", nil, map[string][]byte{"f.csv": []byte(c.file)})
		if !strings.Contains(flashOf(body), c.want) {
			t.Errorf("%s: %s", name, flashOf(body))
		}
	}
	if l, _ := st.Articles(true, "Gut"); len(l) != 0 {
		t.Error("trotz Fehler importiert")
	}
}

// Kleinunternehmer: Preise gelten als Endpreis, Steuersatz aus der Datei wird nicht verwendet.
func TestArticleCSVSmallBusiness(t *testing.T) {
	st, c := setup(t)
	set, _ := st.Settings()
	set.SmallBusiness = true
	st.SaveSettings(set)
	login(t, c)
	c.get("/articles")
	_, body, _ := c.multipart("/articles/import", nil, map[string][]byte{"f.csv": []byte("Bezeichnung;Preis;Preisart;Steuersatz\nLeistung;50;netto;19\n")})
	if !strings.Contains(flashOf(body), "1 Artikel angelegt") {
		t.Fatalf("Import: %s", flashOf(body))
	}
	if l, _ := st.Articles(true, ""); len(l) != 1 || !l[0].PriceGross || l[0].PriceCents != 5000 || l[0].RateBP != set.DefaultTaxRateBP {
		t.Errorf("Kleinunternehmer: %+v", l)
	}
}
