package web

import (
	"io"
	"net/url"
	"strings"
	"testing"

	"billbird/internal/store"
)

func getCSV(t *testing.T, c *client, path string) string {
	t.Helper()
	resp, err := c.c.Get(c.base + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/csv") {
		t.Fatalf("%s: %d %s", path, resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	return string(b)
}

// Kunden: Export → Import in eine leere Installation ergibt dieselben Daten (neue Nummern);
// erneuter Import überspringt alles; fehlerhafte Datei importiert nichts.
func TestCustomerCSVRoundTrip(t *testing.T) {
	_, a := setup(t)
	if _, _, path := a.getPath("/customers/export.csv"); path != "/login" {
		t.Errorf("Export ohne Login: %s", path)
	}
	login(t, a)
	a.post("/customers", url.Values{"name": {"=HYPERLINK(\"x\") AG"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"},
		"email": {"info@a.example"}, "vat_id": {"DE 123456789"}, "payment_days": {"30"}, "skonto_mode": {"own"}, "skonto": {"2,5"}, "skonto_days": {"10"}})
	a.post("/customers", url.Values{"name": {"Kunde; mit \"Zeichen\""}, "city": {"Köln"}, "notes": {"Zeile 1\nZeile 2"},
		"skonto_mode": {"none"}, "archived": {"1"}})
	csv := getCSV(t, a, "/customers/export.csv")
	if !strings.HasPrefix(csv, "\xef\xbb\xbfNummer;Name;Ansprechpartner;Straße;PLZ;Ort;Land;E-Mail;USt-IdNr.;Leitweg-ID;Notizen;Archiviert;Zahlungsziel (Tage);Skonto (%);Skontofrist (Tage)\n") ||
		!strings.Contains(csv, `K-00001;"'=HYPERLINK(""x"") AG";;Weg 1;10115;Berlin;DE;info@a.example;DE123456789;;;;30;2,5;10`) ||
		!strings.Contains(csv, `;ja;;kein;`) {
		t.Fatalf("Export:\n%s", csv)
	}

	st, b := setup(t)
	login(t, b)
	b.post("/customers", url.Values{"name": {"Schon da"}}) // belegt K-00001 in der neuen Installation
	b.get("/customers")
	_, body, _ := b.multipart("/customers/import", nil, map[string][]byte{"kunden.csv": []byte(csv)})
	// K-00001 gibt es hier schon (anderer Kunde) → als Dublette übersprungen; K-00002 neu
	if !strings.Contains(body, "1 Kunde(n) angelegt, 1 übersprungen (schon vorhanden): =HYPERLINK(&#34;x&#34;) AG (Nummer K-00001 vorhanden)") {
		t.Errorf("Meldung: %s", flashOf(body))
	}
	list, _ := st.Customers(true, "")
	var got *store.Customer
	for i := range list {
		if strings.HasPrefix(list[i].Name, "Kunde;") {
			got = &list[i]
		}
	}
	if got == nil || got.Number != "K-00002" || got.Name != `Kunde; mit "Zeichen"` || got.City != "Köln" || got.Notes != "Zeile 1\nZeile 2" ||
		!got.Archived || got.SkontoMode != "none" || got.OwnPaymentDays {
		t.Fatalf("importiert: %+v", got)
	}

	// ohne die Nummernspalte: erkannt über Name und Ort; Zahlungsbedingungen übernommen
	noNum := strings.Replace(csv, "Nummer;", "Alt;", 1)
	b.get("/customers")
	_, body, _ = b.multipart("/customers/import", nil, map[string][]byte{"k.csv": []byte(noNum)})
	if !strings.Contains(body, "1 Kunde(n) angelegt, 1 übersprungen") || !strings.Contains(body, "Nicht verwendete Spalten: Alt.") {
		t.Errorf("ohne Nummer: %s", flashOf(body))
	}
	list, _ = st.Customers(true, "HYPERLINK")
	if len(list) != 1 || list[0].Name != `=HYPERLINK("x") AG` || list[0].VatID != "DE123456789" || !list[0].OwnPaymentDays || list[0].PaymentDays != 30 ||
		list[0].SkontoMode != "own" || list[0].SkontoBP != 250 || list[0].SkontoDays != 10 || list[0].Number != "K-00003" {
		t.Fatalf("Bedingungen: %+v", list)
	}

	// fehlerhafte Zeilen: nichts importiert, Zeilennummern genannt
	bad := "Name;PLZ;Ort;Archiviert;Skonto (%);Skontofrist (Tage);Zahlungsziel (Tage)\n" +
		"Gut GmbH;1;A;;;;\n" +
		";2;B;;;;\n" +
		"Vielleicht AG;3;C;vielleicht;;;\n" +
		"Skonto AG;4;D;;3;20;10\n"
	b.get("/customers")
	_, body, _ = b.multipart("/customers/import", nil, map[string][]byte{"k.csv": []byte(bad)})
	if !strings.Contains(body, "Nichts importiert") || !strings.Contains(body, "Zeile 4: „Archiviert“: ja oder nein") {
		t.Errorf("Fehler Zeile 4: %s", flashOf(body))
	}
	bad = strings.Replace(bad, "vielleicht", "nein", 1)
	_, body, _ = b.multipart("/customers/import", nil, map[string][]byte{"k.csv": []byte(bad)})
	if !strings.Contains(body, "Zeile 3: Name fehlt") || !strings.Contains(body, "Zeile 5: Die Skontofrist (20 Tage) ist länger als das Zahlungsziel (10 Tage)") {
		t.Errorf("Fehler Zeile 3/5: %s", flashOf(body))
	}
	if list, _ := st.Customers(true, "Gut GmbH"); len(list) != 0 {
		t.Error("trotz Fehler teilweise importiert")
	}
	// falsches CSRF-Token
	good := b.csrf
	b.csrf = "falsch"
	if code, _, _ := b.multipart("/customers/import", nil, map[string][]byte{"k.csv": []byte(bad)}); code != 403 {
		t.Errorf("CSRF: %d", code)
	}
	b.csrf = good
}

// Fremde Datei: Komma, Windows-1252, andere Spaltennamen, Dublette innerhalb der Datei.
func TestCustomerCSVForeign(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	// „Müller“ und „Straße“ in Windows-1252 (ü = 0xFC, ß = 0xDF), € = 0x80 in den Notizen
	data := []byte("Firma,Strasse,Postleitzahl,Stadt,E-Mail,Bemerkung,Umsatz\r\n" +
		"M\xfcller GmbH,Hauptstra\xdfe 5,50667,K\xf6ln,info@mueller.example,Rabatt 5 \x80,123\r\n" +
		"\"Meier, Schulz & Co\",Ring 1,80331,M\xfcnchen,,,\r\n" +
		"M\xfcller GmbH,Hauptstra\xdfe 5,50667,k\xf6ln,,,\r\n" +
		",,,,,,\r\n")
	c.get("/customers")
	_, body, _ := c.multipart("/customers/import", nil, map[string][]byte{"export.csv": data})
	if !strings.Contains(body, "2 Kunde(n) angelegt, 1 übersprungen (schon vorhanden): Müller GmbH (gleicher Name und Ort vorhanden).") ||
		!strings.Contains(body, "Nicht verwendete Spalten: Umsatz.") {
		t.Errorf("Meldung: %s", flashOf(body))
	}
	list, _ := st.Customers(true, "Müller")
	if len(list) != 1 || list[0].Street != "Hauptstraße 5" || list[0].City != "Köln" || list[0].Notes != "Rabatt 5 €" || list[0].Country != "DE" {
		t.Fatalf("Müller: %+v", list)
	}
	if list, _ := st.Customers(true, "Meier"); len(list) != 1 || list[0].Name != "Meier, Schulz & Co" || list[0].City != "München" {
		t.Errorf("Meier: %+v", list)
	}
	for _, tc := range []struct{ name, data, want string }{
		{"ohne Name", "PLZ;Ort\n1;A\n", "Spalte „Name“ fehlt"},
		{"leer", "", "leer oder keine CSV-Datei"},
		{"nur Kopf", "Name;Ort\n", "keine Datenzeilen"},
	} {
		c.get("/customers")
		if _, body, _ := c.multipart("/customers/import", nil, map[string][]byte{"x.csv": []byte(tc.data)}); !strings.Contains(body, tc.want) {
			t.Errorf("%s: %s", tc.name, flashOf(body))
		}
	}
}

// Lieferanten: Export/Import, Dubletten über Name und Alias, IBAN-Prüfung.
func TestSupplierCSV(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.post("/suppliers", url.Values{"name": {"Hosting AG"}, "iban": {"DE89 3704 0044 0532 0130 00"}, "phone": {"+49 30 123"}, "city": {"Berlin"}})
	csv := getCSV(t, c, "/suppliers/export.csv")
	if !strings.Contains(csv, "Nummer;Name;Ansprechpartner;Straße;PLZ;Ort;Land;E-Mail;Telefon;USt-IdNr.;IBAN;Notizen;Archiviert") ||
		!strings.Contains(csv, "L-00001;Hosting AG;;;;Berlin;DE;;'+49 30 123;;DE89370400440532013000;;") {
		t.Fatalf("Export:\n%s", csv)
	}
	c.get("/suppliers")
	_, body, _ := c.multipart("/suppliers/import", nil, map[string][]byte{"l.csv": []byte("Name;IBAN\nPapier GmbH;DE00 1234\n")})
	if !strings.Contains(body, "Nichts importiert") || !strings.Contains(body, "Zeile 2: IBAN ungültig") {
		t.Errorf("IBAN: %s", flashOf(body))
	}
	_, body, _ = c.multipart("/suppliers/import", nil, map[string][]byte{"l.csv": []byte(
		"Name;Telefon;IBAN\nhosting ag;1;\nPapier GmbH;'+49 89 1;DE02120300000000202051\nPapier GmbH;;\n")})
	if !strings.Contains(body, "1 Lieferant(en) angelegt, 2 übersprungen (schon vorhanden): hosting ag (Name vorhanden); Papier GmbH (Name vorhanden).") {
		t.Errorf("Meldung: %s", flashOf(body))
	}
	list, _ := st.Suppliers(true, "Papier", 0)
	if len(list) != 1 || list[0].Phone != "+49 89 1" || list[0].IBAN != "DE02120300000000202051" || list[0].Number != "L-00002" {
		t.Errorf("Papier: %+v", list)
	}
}
