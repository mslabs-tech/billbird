package procdoc

import (
	"bytes"
	"strings"
	"testing"

	"billbird/internal/store"
)

func settings(small bool) store.Settings {
	s := store.DefaultSettings()
	s.CompanyName, s.Owner, s.Street, s.Zip, s.City, s.TaxNumber = "Beispiel GmbH", "Erika Muster", "Weg 1", "12345", "Musterstadt", "12/345/67890"
	s.SmallBusiness = small
	return s
}

func answers() Answers {
	a := Defaults()
	a.ValidFrom, a.Activity, a.Hosting, a.Backup = "2026-12-07", "Verkauf von Software-Abos", "Server bei einem Hoster in Deutschland", "Wöchentlich auf externe Festplatte"
	return a
}

func TestBuild(t *testing.T) {
	doc := Build(answers(), settings(true), store.ProcDocFacts{Users: 2, UsersTOTP: 1, UsersReader: 1, PortalLinks: 2, Categories: 23}, Env{})
	for _, want := range []string{
		"# Verfahrensdokumentation Beispiel GmbH", "Gültig ab 07.12.2026", "keine Steuerberatung",
		"Inhaber/in: Erika Muster", "Steuernummer: 12/345/67890", "Kleinunternehmerregelung nach § 19 UStG",
		"Verkauf von Software-Abos", "Server bei einem Hoster in Deutschland", "Wöchentlich auf externe Festplatte",
		"2 Benutzerkonto(en), davon 1 mit Zwei-Faktor-Anmeldung", "davon 1 mit reinem Lesezugang", "Kundenportal: 2 aktive geheime Link(s)", "Benutzerkonto mit reinem Lesezugang angelegt werden", "RE-", "lückenlos", "Stornorechnung",
		"über 250 € brutto", "SHA-256", "23 Kategorien", "Papierbelege werden im Original", "CSV- oder CAMT.053-Datei",
		"§ 11 EStG", "Rechnungen und Buchungsbelege 8 Jahre", "Verfahrensdokumentation – 10 Jahre", "6 Jahre",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("fehlt: %q", want)
		}
	}
	for _, not := range []string{"Regelbesteuerung", "Stripe", "E-Mail versendet", "API-Token", "Ergänzungen"} {
		if strings.Contains(doc, not) {
			t.Errorf("unerwartet: %q", not)
		}
	}
	// Regelbesteuerung, Scannen, Schnittstellen
	a := answers()
	a.PaperReceipts, a.Notes = "scan", "Zusatz"
	doc = Build(a, settings(false), store.ProcDocFacts{APITokens: 2, Rules: 3}, Env{MailEnabled: true, BankAPI: true, BankSyncH: 8})
	for _, want := range []string{"Regelbesteuerung", "ersetzendes Scannen", "Vor dem Vernichten des Originals", "alle 8 Stunden",
		"per E-Mail versendet", "2 API-Token", "3 Regel(n)", "9 Ergänzungen", "Zusatz"} {
		if !strings.Contains(doc, want) {
			t.Errorf("fehlt: %q", want)
		}
	}
}

func TestMissing(t *testing.T) {
	if m := answers().Missing(); len(m) != 0 {
		t.Errorf("vollständig, aber fehlt: %v", m)
	}
	a := Defaults() // persönliche Angaben bleiben leer
	if m := a.Missing(); strings.Join(m, ",") != "Tätigkeit,Betrieb von Billbird (Server/Hoster),Datensicherung" {
		t.Errorf("Missing: %v", m)
	}
	a = answers()
	a.PaperReceipts, a.ScanProcess = "scan", " "
	if m := a.Missing(); len(m) != 1 {
		t.Errorf("Scan ohne Ablauf: %v", m)
	}
}

// Die Vorgaben enthalten keine persönlichen Angaben (Open Source, siehe CLAUDE.md).
func TestDefaultsNeutral(t *testing.T) {
	a := Defaults()
	if a.Activity != "" || a.Hosting != "" || a.Backup != "" || a.TaxAdvisor != "" || a.OtherSystems != "" {
		t.Errorf("Vorgaben enthalten individuelle Angaben: %+v", a)
	}
}

func TestBlocksAndPDF(t *testing.T) {
	doc := Build(answers(), settings(true), store.ProcDocFacts{}, Env{})
	bl := Blocks(doc)
	if bl[0].Kind != "h1" || bl[1].Kind != "p" {
		t.Fatalf("Blöcke: %+v", bl[:2])
	}
	var kinds = map[string]int{}
	for _, b := range bl {
		kinds[b.Kind]++
		if strings.Contains(b.Text, "\n") || strings.TrimSpace(b.Text) == "" {
			t.Errorf("Block mit Zeilenumbruch oder leer: %q", b.Text)
		}
	}
	if kinds["h2"] != 8 || kinds["li"] < 10 {
		t.Errorf("Gliederung: %v", kinds)
	}
	pdf, err := PDF(doc, "Version 1")
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatalf("PDF: %v", err)
	}
}

// Die Verfahrensdokumentation nennt die laufende Programmversion und seit wann welche Release-Version läuft.
func TestBuildVersions(t *testing.T) {
	env := Env{Version: "0.2.0", Released: true, Versions: []store.AppVersion{
		{Version: "0.1.0", FirstStartedAt: "2026-12-31T23:30:00Z"}, // in Berlin schon der 1.1.2027
		{Version: "0.2.0", FirstStartedAt: "2027-03-01T08:00:00Z"},
	}}
	doc := Build(answers(), settings(true), store.ProcDocFacts{}, env)
	for _, want := range []string{
		"Eingesetzte Programmversion beim Erstellen dieser Dokumentation: Billbird 0.2.0.", "CHANGELOG.md",
		"- Version 0.1.0 seit 01.01.2027\n- Version 0.2.0 seit 01.03.2027\n",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("fehlt: %q", want)
		}
	}
	dev := Build(answers(), settings(true), store.ProcDocFacts{}, Env{Version: "dev (1a2b3c4)"})
	if !strings.Contains(dev, "Billbird dev (1a2b3c4) – ein Entwicklungsstand") || strings.Contains(dev, "seit ") {
		t.Errorf("Entwicklungsstand:\n%s", dev)
	}
	// Absätze und Liste bleiben getrennte Blöcke
	for _, bl := range Blocks(doc) {
		if strings.Contains(bl.Text, "Version 0.1.0 seit") && strings.Contains(bl.Text, "vermerkt") {
			t.Errorf("Liste mit Absatz verschmolzen: %+v", bl)
		}
	}
}
