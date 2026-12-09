// Package procdoc erzeugt eine Verfahrensdokumentation nach den GoBD
// (Grundsätze zur ordnungsmäßigen Führung und Aufbewahrung von Büchern,
// Aufzeichnungen und Unterlagen in elektronischer Form, Rz. 151 ff.).
//
// Allgemeine Teile beschreibt das Programm selbst; die betriebsindividuellen
// Angaben (Answers) gibt der Nutzer ein. Sie werden nur in seiner Datenbank
// gespeichert, nie im Code. Der Text ist eine Hilfe, keine Steuerberatung.
package procdoc

import (
	"fmt"
	"strings"
	"time"

	"billbird/internal/store"
)

// Answers sind die Angaben, die nur der Nutzer kennt.
type Answers struct {
	ValidFrom     string `json:"valid_from"`
	LegalForm     string `json:"legal_form"`
	Activity      string `json:"activity"`
	Responsible   string `json:"responsible"`
	TaxAdvisor    string `json:"tax_advisor"`
	Hosting       string `json:"hosting"`
	Backup        string `json:"backup"`
	OtherSystems  string `json:"other_systems"`
	PaperReceipts string `json:"paper_receipts"` // keep | scan | none
	ScanProcess   string `json:"scan_process"`
	Cash          string `json:"cash"`
	Notes         string `json:"notes"`
}

// Defaults liefert sinnvolle Vorgaben; persönliche Angaben bleiben leer.
func Defaults() Answers {
	return Answers{
		ValidFrom:     time.Now().In(store.Loc).Format("2006-01-02"),
		LegalForm:     "Einzelunternehmen",
		Responsible:   "Alle Aufgaben der Buchführung (Rechnungen schreiben, Belege erfassen, Zahlungen abgleichen, Datensicherung) erledigt der Inhaber bzw. die Inhaberin selbst.",
		PaperReceipts: "keep",
		ScanProcess:   "Papierbelege werden zeitnah, spätestens zum Monatsende, vollständig und lesbar gescannt oder fotografiert und als Datei am Beleg in Billbird gespeichert. Vor dem Vernichten des Originals wird geprüft, dass die Datei vollständig und lesbar ist und mit dem Original übereinstimmt. Belege, deren Original aus rechtlichen Gründen aufbewahrt werden muss, werden nicht vernichtet.",
		Cash:          "Es werden keine Bargeschäfte getätigt. Sollte ausnahmsweise bar bezahlt werden, wird der Beleg mit Zahlart „bar“ erfasst.",
	}
}

// Required meldet fehlende Pflichtangaben.
func (a Answers) Missing() []string {
	var m []string
	for _, f := range []struct{ name, v string }{
		{"Gültig ab", a.ValidFrom}, {"Tätigkeit", a.Activity}, {"Zuständigkeiten", a.Responsible},
		{"Betrieb von Billbird (Server/Hoster)", a.Hosting}, {"Datensicherung", a.Backup},
	} {
		if strings.TrimSpace(f.v) == "" {
			m = append(m, f.name)
		}
	}
	if a.PaperReceipts == "scan" && strings.TrimSpace(a.ScanProcess) == "" {
		m = append(m, "Ablauf beim Scannen")
	}
	return m
}

// Env beschreibt die Umgebung (aus der Konfiguration, ohne Geheimnisse).
type Env struct {
	MailEnabled bool
	BankAPI     bool
	BankSyncH   int
	Stripe      bool
	Version     string             // laufende Programmversion, z. B. "0.1.0" oder "dev (1a2b3c4)"
	Released    bool               // Version ist eine Release-Version
	Versions    []store.AppVersion // eingesetzte Release-Versionen mit erstem Start
}

// Build erzeugt den Text. Format: "# " Titel, "## " Abschnitt, "### " Unterabschnitt,
// "- " Aufzählung, Leerzeile trennt Absätze.
func Build(a Answers, s store.Settings, f store.ProcDocFacts, env Env) string {
	var b strings.Builder
	h := func(level int, t string) { fmt.Fprintf(&b, "\n%s %s\n\n", strings.Repeat("#", level), t) }
	p := func(t string, args ...any) {
		if len(args) > 0 {
			t = fmt.Sprintf(t, args...)
		}
		for _, para := range strings.Split(strings.TrimSpace(t), "\n\n") {
			b.WriteString(strings.Join(strings.Fields(strings.ReplaceAll(para, "\n", " ")), " ") + "\n\n")
		}
	}
	li := func(t string, args ...any) {
		if len(args) > 0 {
			t = fmt.Sprintf(t, args...)
		}
		b.WriteString("- " + strings.Join(strings.Fields(t), " ") + "\n")
	}
	user := func(t string) { // Nutzertext: Absätze erhalten
		for _, para := range strings.Split(strings.TrimSpace(strings.ReplaceAll(t, "\r\n", "\n")), "\n\n") {
			lines := strings.Split(para, "\n")
			for i := range lines {
				lines[i] = strings.TrimSpace(lines[i])
			}
			b.WriteString(strings.Join(lines, " ") + "\n\n")
		}
	}
	date := func(d string) string {
		if t, err := time.Parse("2006-01-02", d); err == nil {
			return t.Format("02.01.2006")
		}
		return d
	}
	name := s.CompanyName
	if name == "" {
		name = "(Firmenname fehlt in den Einstellungen)"
	}

	fmt.Fprintf(&b, "# Verfahrensdokumentation %s\n\n", name)
	p("Gültig ab %s. Beschreibt, wie Geschäftsvorfälle mit Billbird erfasst, verarbeitet, aufbewahrt und gesichert werden "+
		"(GoBD Rz. 151 ff.). Allgemeine Abschnitte wurden von Billbird erzeugt, betriebsindividuelle Angaben vom Unternehmen "+
		"ergänzt. Hilfe zur Erstellung – keine Steuerberatung; Inhalte bitte prüfen und bei Änderungen eine neue Version speichern.", date(a.ValidFrom))

	// 1 Allgemeine Beschreibung
	h(2, "1 Allgemeine Beschreibung")
	h(3, "1.1 Unternehmen")
	li("Name: %s", name)
	if s.Owner != "" {
		li("Inhaber/in: %s", s.Owner)
	}
	if addr := strings.TrimSpace(s.Street + ", " + strings.TrimSpace(s.Zip+" "+s.City)); addr != "," {
		li("Anschrift: %s", strings.Trim(addr, ", "))
	}
	if a.LegalForm != "" {
		li("Rechtsform: %s", a.LegalForm)
	}
	if s.TaxNumber != "" {
		li("Steuernummer: %s", s.TaxNumber)
	}
	if s.VatID != "" {
		li("USt-IdNr.: %s", s.VatID)
	}
	if s.SmallBusiness {
		li("Umsatzsteuer: Kleinunternehmerregelung nach § 19 UStG – Rechnungen ohne Umsatzsteuer mit entsprechendem Hinweis")
	} else {
		li("Umsatzsteuer: Regelbesteuerung – Umsatzsteuer und Vorsteuer werden je Rechnung bzw. Beleg ausgewiesen")
	}
	li("Gewinnermittlung: Einnahmen-Überschuss-Rechnung (§ 4 Abs. 3 EStG)")
	b.WriteString("\n")
	h(3, "1.2 Tätigkeit")
	user(a.Activity)
	h(3, "1.3 Zuständigkeiten")
	user(a.Responsible)
	if strings.TrimSpace(a.TaxAdvisor) != "" {
		p("Steuerliche Beratung:")
		user(a.TaxAdvisor)
	}

	// 2 Systeme
	h(2, "2 Eingesetzte Systeme")
	h(3, "2.1 Billbird")
	p(`Rechnungen, Belege, Bankumsätze und die Einnahmen-Überschuss-Rechnung werden mit Billbird geführt, einer selbst
		betriebenen Webanwendung. Alle Daten einschließlich der Rechnungsdokumente (PDF und E-Rechnung) und der Belegdateien
		liegen in einer einzigen SQLite-Datenbank; neben der Datenbank werden keine Dateien abgelegt.`)
	if env.Released {
		p("Eingesetzte Programmversion beim Erstellen dieser Dokumentation: Billbird %s. Die Änderungen je Version "+
			"beschreibt das Änderungsprotokoll (CHANGELOG.md) im Quelltext von Billbird.", env.Version)
	} else if env.Version != "" {
		p("Eingesetzte Programmversion beim Erstellen dieser Dokumentation: Billbird %s – ein Entwicklungsstand "+
			"ohne Versionsnummer, kein veröffentlichtes Release.", env.Version)
	}
	if len(env.Versions) > 0 {
		p("Billbird vermerkt beim Start jede neue Release-Version mit dem Zeitpunkt ihres ersten Starts (nicht änderbar):")
		for _, v := range env.Versions {
			started := v.FirstStartedAt
			if t, err := time.Parse(time.RFC3339, v.FirstStartedAt); err == nil {
				started = t.In(store.Loc).Format("02.01.2006")
			}
			li("Version %s seit %s", v.Version, started)
		}
		b.WriteString("\n")
	}
	h(3, "2.2 Betrieb")
	user(a.Hosting)
	h(3, "2.3 Zugriffsschutz")
	li("Zugang nur nach Anmeldung; %d Benutzerkonto(en), davon %d mit Zwei-Faktor-Anmeldung (TOTP)", f.Users, f.UsersTOTP)
	if f.UsersReader > 0 {
		li("davon %d mit reinem Lesezugang (ansehen und exportieren, keine Änderungen; serverseitig auf jeder Anfrage geprüft)", f.UsersReader)
	}
	if f.PortalLinks > 0 {
		li("Kundenportal: %d aktive geheime Link(s), über die Kunden ihre festgeschriebenen Rechnungen, Angebote und Mahnungen ohne Anmeldung abrufen; gespeichert ist nur eine Prüfsumme, jeder Link ist widerrufbar, Abrufe von Dokumenten werden protokolliert", f.PortalLinks)
	}
	li("Passwörter mindestens 12 Zeichen, gespeichert nur als Argon2id-Hash; Sperre nach wiederholten Fehlversuchen")
	li("Schutz jedes Formulars gegen fremde Absendung (CSRF-Token, Herkunftsprüfung); Zugriff nur über HTTPS")
	if f.APITokens > 0 {
		li("%d API-Token für andere Programme; jedes Token ist einzeln widerrufbar, Zugriffe werden protokolliert", f.APITokens)
	}
	b.WriteString("\n")
	h(3, "2.4 Weitere Systeme und Schnittstellen")
	if env.BankAPI {
		li("Kontoumsätze werden automatisch per PSD2-Kontoinformationsdienst (Lesezugriff) abgerufen, etwa alle %d Stunden; zusätzlich ist der Import von CSV- und CAMT.053-Dateien möglich", env.BankSyncH)
	} else {
		li("Kontoumsätze werden als CSV- oder CAMT.053-Datei aus dem Online-Banking exportiert und in Billbird importiert")
	}
	if env.MailEnabled {
		li("Rechnungen und Mahnschreiben werden aus Billbird per E-Mail versendet; jeder Versand wird mit Empfänger und Zeitpunkt protokolliert")
	}
	if env.Stripe {
		li("Zahlungen über den Zahlungsdienstleister Stripe werden über dessen Schnittstelle abgerufen (siehe Abschnitt 5)")
	}
	b.WriteString("\n")
	if strings.TrimSpace(a.OtherSystems) != "" {
		user(a.OtherSystems)
	}

	// 3 Ausgangsrechnungen
	h(2, "3 Ausgangsrechnungen")
	example := strings.ReplaceAll(s.InvoicePrefix, "{JJJJ}", time.Now().In(store.Loc).Format("2006")) + strings.Repeat("0", max(s.NumberDigits-1, 0)) + "1"
	p(`Rechnungen werden in Billbird als Entwurf erstellt und anschließend festgeschrieben. Erst beim Festschreiben vergibt
		Billbird die Rechnungsnummer – fortlaufend und lückenlos innerhalb einer Datenbanktransaktion (Format z. B. %s) –
		und erzeugt einmalig die E-Rechnung (XML nach EN 16931) und das PDF (PDF/A-3 mit eingebettetem XML, ZUGFeRD/Factur-X). Beide Dokumente werden gespeichert und später
		nie neu erzeugt.`, example)
	p(`Festgeschriebene Rechnungen sind unveränderbar; das erzwingt die Datenbank selbst (Trigger), auch bei direktem
		Zugriff. Entwürfe können gelöscht werden, festgeschriebene Rechnungen nicht. Korrekturen erfolgen ausschließlich
		durch eine Stornorechnung mit Bezug auf die ursprüngliche Rechnung und anschließend eine neue Rechnung.`)
	p(`Zahlungserinnerungen und Mahnungen werden ebenfalls einmal als PDF erzeugt und unveränderbar und unlöschbar
		gespeichert (Trigger); nur der Versandzeitpunkt wird nachgetragen. Angebote erhalten beim Ausstellen eine Nummer
		aus einem eigenen Nummernkreis und werden danach ebenso unveränderbar gespeichert; nur Status, Versand und die
		Verknüpfung zur daraus erstellten Rechnung ändern sich. Angebote sind keine Buchungsbelege.`)
	p(`Vor dem Festschreiben prüft Billbird Angaben nach § 14 Abs. 4 UStG: Name, Anschrift und Steuernummer bzw.
		USt-IdNr. des Unternehmens, Name des Empfängers und – bei Rechnungen über 250 € brutto – dessen vollständige
		Anschrift (darunter Kleinbetragsrechnung nach § 33 UStDV), mindestens eine Position mit Beschreibung, Menge,
		Preis und Steuersatz sowie die Plausibilität von Beträgen und Daten. Rechnungsdatum, Leistungszeitpunkt bzw.
		-zeitraum, Entgelt und Steuer je Steuersatz bzw. der Hinweis auf die Steuerbefreiung nach § 19 UStG werden
		automatisch auf die Rechnung gedruckt. Positionen mit 0 % Umsatzsteuer lassen sich nur mit einem Hinweis auf
		den Grund der Steuerbefreiung (§ 4 UStG) bzw. des Nullsteuersatzes festschreiben; er wird mitgedruckt. Beträge werden ausschließlich als ganze Cent berechnet; die Umsatzsteuer
		wird je Steuersatz gerundet.`)
	if f.Rules > 0 {
		p("Für wiederkehrende Zahlungseingänge sind %d Regel(n) hinterlegt, nach denen Billbird aus einem Zahlungseingang "+
			"eine bereits bezahlte Rechnung erstellt.", f.Rules)
	}
	if f.APITokens > 0 {
		p(`Andere Programme können über die Schnittstelle Rechnungen anlegen; doppelte Übermittlungen werden über eine
			externe Referenz erkannt und erzeugen keine zweite Rechnung.`)
	}

	// 4 Eingangsbelege
	h(2, "4 Eingangsbelege und sonstige Einnahmen")
	p(`Ausgaben und sonstige Einnahmen werden als Beleg in Billbird erfasst und erhalten eine fortlaufende Belegnummer je
		Jahr (B-JJJJ-0001 für Ausgaben, E-JJJJ-0001 für Einnahmen). Die Belegdatei (PDF, Bild oder E-Rechnung) wird
		unverändert in der Datenbank gespeichert; zu jeder Datei wird eine SHA-256-Prüfsumme abgelegt. Jeder Beleg wird
		einer Kategorie zugeordnet, die auf eine Position der Anlage EÜR verweist (%d Kategorien aktiv). Eingehende
		E-Rechnungen (XRechnung, ZUGFeRD) werden im Original gespeichert und ihre Daten übernommen. Ausgabenbelege
		werden über den Namen einem Lieferanten (Kontakt) zugeordnet; der Name auf dem Beleg bleibt dabei unverändert.`, f.Categories)
	switch a.PaperReceipts {
	case "scan":
		p("Papierbelege werden digitalisiert und anschließend vernichtet (ersetzendes Scannen):")
		user(a.ScanProcess)
	case "none":
		p("Es fallen ausschließlich elektronische Belege an; Papierbelege gibt es nicht.")
	default:
		p("Papierbelege werden im Original geordnet aufbewahrt; zusätzlich kann eine Kopie als Datei am Beleg in Billbird gespeichert werden.")
	}

	// 5 Zahlungsverkehr
	h(2, "5 Zahlungsverkehr")
	p(`Kontoumsätze werden in Billbird übernommen. Jede Buchung erhält je Quelle einen festen Schlüssel; bereits bekannte
		Buchungen werden auch bei überlappenden Importen oder aus anderen Quellen nicht doppelt angelegt. Zahlungseingänge
		werden anhand von Rechnungsnummer und Betrag offenen Rechnungen zugeordnet, Abbuchungen offenen Belegen.`)
	if f.ExpenseRules > 0 {
		p("Für wiederkehrende Abbuchungen sind %d Regel(n) hinterlegt, nach denen automatisch ein Beleg angelegt wird.", f.ExpenseRules)
	}
	p(`Aus früheren Zuordnungen schlägt Billbird Kategorien vor. Automatisch verbucht wird nur bei eindeutiger
		Übereinstimmung; alle übrigen Buchungen werden zur manuellen Prüfung angezeigt. Nicht zugeordnete Buchungen
		erscheinen vor dem Jahresabschluss in einer Prüfliste.`)
	if env.Stripe {
		p(`Über Stripe vereinnahmte Zahlungen werden als bezahlte Rechnungen mit dem Zahlungsdatum bei Stripe erfasst;
			Stripe-Gebühren als Ausgabe. Die gesammelten Auszahlungen von Stripe auf das Bankkonto sind reine
			Geldtransfers und werden der jeweiligen Auszahlung zugeordnet, nicht erneut als Einnahme erfasst.`)
	}
	p("Barzahlungen:")
	user(a.Cash)

	// 6 Gewinnermittlung
	h(2, "6 Einnahmen-Überschuss-Rechnung")
	p(`Billbird ermittelt die EÜR nach dem Zufluss- und Abflussprinzip (§ 11 EStG): maßgeblich ist das Zahlungsdatum.
		Regelmäßig wiederkehrende Zahlungen innerhalb von zehn Tagen um den Jahreswechsel können nach § 11 Abs. 1 Satz 2
		und Abs. 2 Satz 2 EStG dem wirtschaftlich zugehörigen Jahr zugeordnet werden; die Zuordnung wird je Zahlung
		gespeichert und angezeigt. Die Erstattung einer stornierten, bereits bezahlten Rechnung zählt erst mit dem
		tatsächlichen Abfluss. Teilzahlungen zählen jeweils an ihrem Tag und werden im Verhältnis der Rechnung in
		Nettobetrag und Umsatzsteuer aufgeteilt. Zieht ein Kunde vereinbartes Skonto ab, wird der Rest als Abzug
		gespeichert (anteilig Netto und Umsatzsteuer, § 17 UStG); er ist keine Einnahme, als Einnahme zählt nur die
		tatsächliche Zahlung. Anlagegüter werden nicht sofort als Ausgabe angesetzt, sondern ab dem Monat der
		Anschaffung abgeschrieben (linear monatsgenau oder als Sammelposten); Billbird führt dazu ein Anlageverzeichnis mit
		Buchwerten, Abgängen und Restbuchwerten.
		Vor dem Abschluss eines Jahres zeigt Billbird eine Prüfliste (offene Buchungen, unbezahlte Belege, Belege ohne Datei).`)

	// 7 IKS
	h(2, "7 Internes Kontrollsystem")
	li("Unveränderbarkeit festgeschriebener Rechnungen und der Versionen dieser Dokumentation durch die Datenbank")
	li("Änderungsprotokoll: wesentliche Vorgänge (Anlegen, Festschreiben, Storno, Zahlungen, Zuordnungen, Einstellungen, Anmeldungen) werden mit Zeitpunkt und Benutzer protokolliert")
	li("Eingabeprüfungen: unplausible oder mehrdeutige Beträge, Daten und Steuersätze werden abgewiesen statt gerundet oder geraten")
	li("Lückenloser Nummernkreis für Rechnungen; fortlaufende Belegnummern je Jahr")
	li("Belege bleiben änderbar; Anlegen, Ändern und Löschen eines Belegs wird mit Belegnummer und Betrag im Änderungsprotokoll festgehalten")
	li("Abgleich der Kontoumsätze mit Rechnungen und Belegen; Prüfliste vor dem Jahresabschluss")
	b.WriteString("\n")

	// 8 Datensicherung und Aufbewahrung
	h(2, "8 Datensicherung und Aufbewahrung")
	p(`Billbird erstellt auf Knopfdruck eine vollständige Sicherung der Datenbank (alle Daten und Dokumente, komprimiert)
		und kann eine Sicherung wieder einspielen; vor dem Einspielen wird der aktuelle Stand automatisch gesichert.
		Zugangsdaten (Mailserver, Bankzugang) liegen nicht in der Datenbank, sondern in der Serverkonfiguration.`)
	p("Ablauf der Datensicherung im Unternehmen:")
	user(a.Backup)
	p(`Aufbewahrungsfristen (Stand 2025, § 147 AO, § 14b UStG): Rechnungen und Buchungsbelege 8 Jahre; Bücher,
		Aufzeichnungen, Jahresabschlüsse bzw. Einnahmen-Überschuss-Rechnungen sowie Arbeitsanweisungen und
		Organisationsunterlagen – dazu gehört diese Verfahrensdokumentation – 10 Jahre; empfangene und versandte
		Handels- und Geschäftsbriefe 6 Jahre. Die Frist beginnt mit dem Schluss des Kalenderjahres, in dem die Unterlage
		entstanden ist. Billbird löscht keine festgeschriebenen Rechnungen und keine Versionen dieser Dokumentation.`)
	p(`Datenzugriff der Finanzverwaltung (§ 147 Abs. 6 AO): Für die Datenträgerüberlassung erzeugt Billbird je
		Kalenderjahr einen Export mit Rechnungen, Rechnungspositionen, Zahlungen, Abzügen, Belegen, Bankumsätzen und
		Stammdaten als CSV-Tabellen samt Beschreibung (index.xml nach dem Beschreibungsstandard für die
		Datenträgerüberlassung). Rechnungen, Belege und die EÜR können außerdem als CSV-Datei exportiert, Rechnungen und
		Belegdateien im Original (PDF, XML, Bild) heruntergeladen werden. Für den
		unmittelbaren Zugriff kann ein Benutzerkonto mit reinem Lesezugang angelegt werden, das alle Daten ansehen und
		exportieren, aber nichts ändern kann.`)

	if strings.TrimSpace(a.Notes) != "" {
		h(2, "9 Ergänzungen")
		user(a.Notes)
	}
	return strings.TrimSpace(b.String()) + "\n"
}

// Block ist ein Element des erzeugten Textes (für HTML und PDF).
type Block struct {
	Kind string // h1 | h2 | h3 | p | li
	Text string
}

// Blocks zerlegt den gespeicherten Text.
func Blocks(doc string) []Block {
	var out []Block
	for _, line := range strings.Split(doc, "\n") {
		line = strings.TrimRight(line, " ")
		switch {
		case line == "":
		case strings.HasPrefix(line, "### "):
			out = append(out, Block{"h3", line[4:]})
		case strings.HasPrefix(line, "## "):
			out = append(out, Block{"h2", line[3:]})
		case strings.HasPrefix(line, "# "):
			out = append(out, Block{"h1", line[2:]})
		case strings.HasPrefix(line, "- "):
			out = append(out, Block{"li", line[2:]})
		default:
			out = append(out, Block{"p", line})
		}
	}
	return out
}
