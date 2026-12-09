package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Settings sind die Stammdaten der eigenen Firma (Absender jeder Rechnung).
type Settings struct {
	// Logo ist das Firmenlogo als PNG (nil = keins). Es liegt in einer eigenen Tabelle und gehört nicht
	// in den JSON-Datensatz bzw. den Absender-Schnappschuss festgeschriebener Rechnungen.
	Logo *Logo `json:"-"`
	// Design sind Briefpapier und eigene Schriften; nur von DocumentSettings und beim Festschreiben geladen.
	Design      *Design `json:"-"`
	CompanyName string  `json:"company_name"`
	Owner       string  `json:"owner"`
	Street      string  `json:"street"`
	Zip         string  `json:"zip"`
	City        string  `json:"city"`
	Country     string  `json:"country"`
	Email       string  `json:"email"`
	Phone       string  `json:"phone"`
	Website     string  `json:"website"`

	TaxNumber string `json:"tax_number"` // Steuernummer
	VatID     string `json:"vat_id"`     // USt-IdNr.
	Register  string `json:"register"`   // z. B. "Amtsgericht X, HRB 123"

	BankName string `json:"bank_name"`
	IBAN     string `json:"iban"`
	BIC      string `json:"bic"`
	// PaymentURL ist die Vorlage eines Zahlungslinks für das Kundenportal ("" = keiner), Platzhalter {nummer},
	// {betrag} und {cent} (siehe web.PaymentLink).
	PaymentURL string `json:"payment_url"`

	SmallBusiness    bool   `json:"small_business"` // § 19 UStG
	DefaultTaxRateBP int64  `json:"default_tax_rate_bp"`
	InvoicePrefix    string `json:"invoice_prefix"` // {JJJJ} wird durch das Jahr ersetzt
	NumberDigits     int    `json:"number_digits"`
	CustomerPrefix   string `json:"customer_prefix"`
	SupplierPrefix   string `json:"supplier_prefix"`
	PaymentDays      int    `json:"payment_days"`
	SkontoBP         int64  `json:"skonto_bp"`   // Standard-Skonto für neue Rechnungen, 0 = keins
	SkontoDays       int    `json:"skonto_days"` // Skontofrist in Tagen ab Rechnungsdatum
	// Vorgabe für den Hinweis bei 0-%-Positionen (z. B. Heilberufe, die nur steuerfrei abrechnen), siehe exempt.go
	TaxExemptCode string `json:"tax_exempt_code"`
	TaxExemptNote string `json:"tax_exempt_note"`

	IntroText   string `json:"intro_text"`
	ClosingText string `json:"closing_text"`
	ClosingPaid string `json:"closing_paid"` // für bereits bezahlte Rechnungen (z. B. aus Bankumsatz)

	EmailSubject string `json:"email_subject"`
	EmailBody    string `json:"email_body"`
	EmailBCC     bool   `json:"email_bcc"` // Kopie jeder versendeten Rechnung an die eigene Adresse

	// Angebote
	QuotePrefix       string `json:"quote_prefix"`        // {JJJJ} wird durch das Jahr ersetzt
	QuoteDays         int    `json:"quote_days"`          // Gültigkeit in Tagen
	QuoteIntro        string `json:"quote_intro"`         // Einleitung
	QuoteClosing      string `json:"quote_closing"`       // Schlusstext
	QuoteEmailSubject string `json:"quote_email_subject"` // E-Mail-Betreff
	QuoteEmailBody    string `json:"quote_email_body"`    // E-Mail-Text

	// Mahnwesen: Stufe 0 = Zahlungserinnerung, 1–3 = Mahnungen
	DunningDays int `json:"dunning_days"` // neue Zahlungsfrist in Tagen
	// Vorschlag in der Übersicht: so viele Tage nach Fälligkeit bzw. nach Ablauf der letzten Frist
	DunningWaitDays int       `json:"dunning_wait_days"`
	DunningFees     [4]int64  `json:"dunning_fees"`    // Mahngebühr je Stufe in Cent (keine Umsatzsteuer)
	DunningTexts    [4]string `json:"dunning_texts"`   // Brieftext je Stufe
	DunningSubject  string    `json:"dunning_subject"` // E-Mail-Betreff
	DunningBody     string    `json:"dunning_body"`    // E-Mail-Text

	// Gestaltung der Schreiben (Rechnung, Angebot, Mahnung): Inhaltsblöcke ausblenden, Standard = alles sichtbar.
	// Pflichtangaben bleiben immer: siehe LayoutError und invoice.newLetter.
	HideHeader     bool `json:"hide_header"`      // Firmendaten im Briefkopf oben rechts (und Kopfzeile der Folgeseiten)
	HideSenderLine bool `json:"hide_sender_line"` // Absenderzeile über dem Anschriftfeld
	HideFooter     bool `json:"hide_footer"`      // Fußzeile mit Firmenangaben; Steuernummer/USt-IdNr./Register bleiben als Zeile
	HideFooterBank bool `json:"hide_footer_bank"` // Bankverbindung in der Fußzeile
	HideGiroCode   bool `json:"hide_girocode"`    // GiroCode auf Rechnung und Mahnung
	// Font ist die Schrift der Dokumente: "" = Go Sans (eingebaut), "mono" = Go Mono (eingebaut),
	// "custom" = hochgeladene TrueType-Schrift (fehlt sie, gilt Go Sans).
	Font string `json:"font"`

	// NoAutoLearn: gelernte Zuordnungen nur vorschlagen, nicht automatisch verbuchen
	NoAutoLearn bool `json:"no_auto_learn"`

	// Stripe (nur wenn ERP_STRIPE_KEY gesetzt ist)
	StripeFrom        string `json:"stripe_from"`         // Bewegungen ab diesem Datum übernehmen (YYYY-MM-DD)
	StripeItemText    string `json:"stripe_item_text"`    // Leistungsbeschreibung, wenn die Zahlung keine hat
	StripeCategory    string `json:"stripe_category"`     // Erlöskategorie ("" = Umsatzerlöse)
	StripeFeeCategory string `json:"stripe_fee_category"` // Kategorie für Stripe-Gebühren ("" = Zahlungsgebühren)
	StripeDraftOnly   bool   `json:"stripe_draft_only"`   // Rechnungen nur als Entwurf anlegen
	StripeSendMail    bool   `json:"stripe_send_mail"`    // neue Rechnungen sofort per E-Mail an den Kunden
}

func DefaultSettings() Settings {
	return Settings{
		Country:           "DE",
		DefaultTaxRateBP:  1900,
		InvoicePrefix:     "RE-{JJJJ}-",
		NumberDigits:      4,
		CustomerPrefix:    "K-",
		SupplierPrefix:    "L-",
		PaymentDays:       14,
		IntroText:         "Sehr geehrte Damen und Herren,\n\nvielen Dank für Ihren Auftrag. Ich erlaube mir, folgende Leistungen in Rechnung zu stellen:",
		ClosingText:       "Bitte überweisen Sie den Rechnungsbetrag von {betrag} bis zum {faellig} unter Angabe der Rechnungsnummer {nummer} auf das unten genannte Konto.\n\nMit freundlichen Grüßen",
		ClosingPaid:       "Der Rechnungsbetrag wurde am {bezahlt} bereits beglichen. Vielen Dank!\n\nMit freundlichen Grüßen",
		EmailSubject:      "Rechnung {nummer}",
		EmailBody:         "Guten Tag,\n\nanbei erhalten Sie unsere Rechnung {nummer} vom {datum} über {betrag}.\n\nDie Rechnung liegt als PDF und zusätzlich als E-Rechnung (XML) bei.\n\nMit freundlichen Grüßen\n{firma}",
		EmailBCC:          true,
		QuotePrefix:       "AN-{JJJJ}-",
		QuoteDays:         30,
		QuoteIntro:        "Sehr geehrte Damen und Herren,\n\nvielen Dank für Ihre Anfrage. Gern biete ich Ihnen folgende Leistungen an:",
		QuoteClosing:      "Dieses Angebot gilt bis zum {gueltig}. Über Ihren Auftrag würde ich mich freuen.\n\nMit freundlichen Grüßen",
		QuoteEmailSubject: "Angebot {nummer}",
		QuoteEmailBody:    "Guten Tag,\n\nanbei erhalten Sie unser Angebot {nummer} vom {datum} über {betrag}. Es gilt bis zum {gueltig}.\n\nMit freundlichen Grüßen\n{firma}",
		DunningDays:       7,
		DunningWaitDays:   7,
		DunningTexts:      DefaultDunningTexts,
		DunningSubject:    "{stufe} zu Rechnung {nummer}",
		DunningBody:       "Guten Tag,\n\nanbei erhalten Sie unsere {stufe} zur Rechnung {nummer} vom {datum}. Offen sind noch {gesamt}; bitte überweisen Sie den Betrag bis zum {frist}.\n\nSollte sich Ihre Zahlung mit diesem Schreiben überschnitten haben, betrachten Sie es bitte als gegenstandslos.\n\nMit freundlichen Grüßen\n{firma}",
	}
}

// DefaultDunningTexts sind die Mustertexte je Mahnstufe (Platzhalter siehe ReplaceDunning).
var DefaultDunningTexts = [4]string{
	"Sehr geehrte Damen und Herren,\n\nsicher ist es Ihnen im Alltag entgangen: Unsere Rechnung {nummer} vom {datum} war am {faellig} fällig und ist bei uns noch nicht vollständig eingegangen. Wir bitten Sie, den offenen Betrag von {gesamt} bis zum {frist} zu überweisen.\n\nSollte sich Ihre Zahlung mit diesem Schreiben überschnitten haben, betrachten Sie es bitte als gegenstandslos.\n\nMit freundlichen Grüßen",
	"Sehr geehrte Damen und Herren,\n\nleider konnten wir zu unserer Rechnung {nummer} vom {datum}, fällig am {faellig}, bis heute keinen vollständigen Zahlungseingang feststellen. Bitte überweisen Sie den offenen Betrag von {gesamt} bis spätestens {frist}.\n\nSollte sich Ihre Zahlung mit diesem Schreiben überschnitten haben, betrachten Sie es bitte als gegenstandslos.\n\nMit freundlichen Grüßen",
	"Sehr geehrte Damen und Herren,\n\ntrotz unserer Mahnung ist die Rechnung {nummer} vom {datum} weiterhin offen. Wir fordern Sie auf, den Betrag von {gesamt} bis spätestens {frist} zu überweisen.\n\nMit freundlichen Grüßen",
	"Sehr geehrte Damen und Herren,\n\ntrotz mehrfacher Mahnung ist die Rechnung {nummer} vom {datum} noch immer offen. Dies ist unsere letzte Mahnung: Geht der Betrag von {gesamt} nicht bis zum {frist} bei uns ein, werden wir ohne weitere Ankündigung gerichtliche Schritte einleiten oder die Forderung an ein Inkassounternehmen übergeben. Die dadurch entstehenden Kosten gehen zu Ihren Lasten.\n\nMit freundlichen Grüßen",
}

// Complete meldet, ob die Pflichtangaben nach § 14 UStG vorhanden sind.
func (s Settings) Missing() []string {
	var m []string
	if s.CompanyName == "" {
		m = append(m, "Firmenname")
	}
	if s.Street == "" || s.Zip == "" || s.City == "" {
		m = append(m, "Anschrift")
	}
	if s.TaxNumber == "" && s.VatID == "" {
		m = append(m, "Steuernummer oder USt-IdNr.")
	}
	if s.IBAN == "" {
		m = append(m, "IBAN")
	}
	return m
}

// LayoutError prüft die Inhaltsblöcke: Name und Anschrift des Unternehmers müssen auf jedem Schreiben stehen
// (§ 14 Abs. 4 Nr. 1 UStG), also im Briefkopf, in der Absenderzeile oder in der Fußzeile ("" = in Ordnung).
func (s Settings) LayoutError() string {
	if s.HideHeader && s.HideSenderLine && s.HideFooter {
		return "Name und Anschrift deiner Firma müssen auf jeder Rechnung stehen: Briefkopf, Absenderzeile oder Fußzeile bitte eingeschaltet lassen."
	}
	return ""
}

// InvoiceNumberPrefix setzt das Jahr in das Präfix ein.
func (s Settings) InvoiceNumberPrefix(year string) string { return yearPrefix(s.InvoicePrefix, year) }

func (s Settings) FormatInvoiceNumber(year string, n int64) string {
	return fmt.Sprintf("%s%0*d", s.InvoiceNumberPrefix(year), s.digits(), n)
}

// QuoteNumberPrefix setzt das Jahr in das Präfix der Angebotsnummern ein.
func (s Settings) QuoteNumberPrefix(year string) string { return yearPrefix(s.QuotePrefix, year) }

func (s Settings) FormatQuoteNumber(year string, n int64) string {
	return fmt.Sprintf("%s%0*d", s.QuoteNumberPrefix(year), s.digits(), n)
}

func yearPrefix(p, year string) string {
	return strings.ReplaceAll(strings.ReplaceAll(p, "{JJJJ}", year), "{YYYY}", year)
}

func (s Settings) digits() int {
	if s.NumberDigits < 1 || s.NumberDigits > 10 {
		return 4
	}
	return s.NumberDigits
}

// fill ergänzt Felder, die in älteren gespeicherten Einstellungen fehlen.
func (s *Settings) fill() {
	d := DefaultSettings()
	if s.EmailSubject == "" {
		s.EmailSubject = d.EmailSubject
	}
	if s.EmailBody == "" {
		s.EmailBody = d.EmailBody
	}
	if s.QuotePrefix == "" {
		s.QuotePrefix = d.QuotePrefix
	}
	if s.QuoteDays <= 0 {
		s.QuoteDays = d.QuoteDays
	}
	if s.QuoteIntro == "" {
		s.QuoteIntro = d.QuoteIntro
	}
	if s.QuoteClosing == "" {
		s.QuoteClosing = d.QuoteClosing
	}
	if s.QuoteEmailSubject == "" {
		s.QuoteEmailSubject = d.QuoteEmailSubject
	}
	if s.QuoteEmailBody == "" {
		s.QuoteEmailBody = d.QuoteEmailBody
	}
	if s.DunningDays <= 0 {
		s.DunningDays = d.DunningDays
	}
	for k := range s.DunningTexts {
		if strings.TrimSpace(s.DunningTexts[k]) == "" {
			s.DunningTexts[k] = d.DunningTexts[k]
		}
	}
	if s.DunningSubject == "" {
		s.DunningSubject = d.DunningSubject
	}
	if s.DunningBody == "" {
		s.DunningBody = d.DunningBody
	}
}

func loadSettings(q interface {
	QueryRow(string, ...any) *sql.Row
}) (Settings, error) {
	st := DefaultSettings()
	var data string
	err := q.QueryRow("SELECT data FROM settings WHERE id = 1").Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		st.Logo, err = loadLogo(q)
		return st, err
	}
	if err != nil {
		return st, err
	}
	if err = json.Unmarshal([]byte(data), &st); err != nil {
		return st, err
	}
	st.fill()
	if v, ok := statusToday(q); ok { // Kleinunternehmer-Status von heute aus den eingetragenen Wechseln
		st.SmallBusiness = v
	}
	st.Logo, err = loadLogo(q)
	return st, err
}

func (s *Store) Settings() (Settings, error) { return loadSettings(s.db) }

// SaveSettings speichert die Einstellungen. Sind Kleinunternehmer-Wechsel eingetragen, bestimmen sie den Status;
// ändern lässt er sich dann nur über SetSmallBusiness bzw. AddSmallBusinessChange.
func (s *Store) SaveSettings(st Settings) error {
	if v, ok := statusToday(s.db); ok {
		st.SmallBusiness = v
	}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO settings(id, data) VALUES(1, ?) ON CONFLICT(id) DO UPDATE SET data = excluded.data`, string(b))
	return err
}
