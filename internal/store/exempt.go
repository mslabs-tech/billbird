package store

import "strings"

// Hinweis bei Positionen mit 0 % Umsatzsteuer auf Rechnungen von Unternehmen, die nicht Kleinunternehmer sind:
// § 14 Abs. 4 Satz 1 Nr. 8 UStG verlangt bei steuerfreien Umsätzen einen Hinweis auf die Steuerbefreiung.
// Die Liste nennt häufige Fälle; der Text lässt sich anpassen. Auslandsfälle (Reverse Charge, innergemeinschaftliche
// Lieferung, Ausfuhr) gehören nicht hierher, sie brauchen eigene Steuerkategorien.

// TaxExemption ist ein Grund für 0 % Umsatzsteuer.
type TaxExemption struct {
	Code     string // gespeichert in invoices.tax_exempt_code
	Label    string // Auswahl in der Oberfläche
	Text     string // Vorschlag für den Hinweis auf der Rechnung
	Category string // Steuerkategorie der E-Rechnung (UNTDID 5305): E = steuerbefreit, Z = Nullsatz
}

// TaxExemptions sind die wählbaren Gründe; "other" verlangt einen eigenen Text.
var TaxExemptions = []TaxExemption{
	{"4-8", "§ 4 Nr. 8 UStG – Finanzumsätze (z. B. Kredit- oder Anlagevermittlung)", "Steuerfreie Leistung nach § 4 Nr. 8 UStG.", "E"},
	{"4-11", "§ 4 Nr. 11 UStG – Versicherungsvertreter und -makler", "Steuerfreie Leistung nach § 4 Nr. 11 UStG.", "E"},
	{"4-12", "§ 4 Nr. 12 UStG – Vermietung und Verpachtung von Grundstücken", "Steuerfreie Vermietung nach § 4 Nr. 12 UStG.", "E"},
	{"4-14", "§ 4 Nr. 14 Buchst. a UStG – Heilbehandlung (z. B. Ärzte, Heilpraktiker, Physiotherapie)", "Steuerfreie Heilbehandlung nach § 4 Nr. 14 Buchst. a UStG.", "E"},
	{"4-16", "§ 4 Nr. 16 UStG – Betreuungs- und Pflegeleistungen", "Steuerfreie Leistung nach § 4 Nr. 16 UStG.", "E"},
	{"4-20", "§ 4 Nr. 20 UStG – kulturelle Leistungen (mit Bescheinigung der Landesbehörde)", "Steuerfreie Leistung nach § 4 Nr. 20 UStG.", "E"},
	{"4-21", "§ 4 Nr. 21 UStG – Schul- und Bildungsleistungen", "Steuerfreie Bildungsleistung nach § 4 Nr. 21 UStG.", "E"},
	{"4-22", "§ 4 Nr. 22 UStG – Vorträge, Kurse, Veranstaltungen gemeinnütziger Einrichtungen", "Steuerfreie Leistung nach § 4 Nr. 22 UStG.", "E"},
	{"12-3", "§ 12 Abs. 3 UStG – Nullsteuersatz (z. B. Photovoltaikanlagen)", "Steuersatz 0 % nach § 12 Abs. 3 UStG.", "Z"},
	{"other", "anderer Grund – eigener Hinweistext", "", "E"},
}

// TaxExemptionByCode liefert den Grund zum Code (ok = false bei unbekanntem Code).
func TaxExemptionByCode(code string) (TaxExemption, bool) {
	for _, e := range TaxExemptions {
		if e.Code == code {
			return e, true
		}
	}
	return TaxExemption{}, false
}

// HasZeroRate: mindestens eine Position mit 0 % Umsatzsteuer.
func (i *Invoice) HasZeroRate() bool {
	for _, it := range i.Items {
		if it.RateBP == 0 {
			return true
		}
	}
	return false
}

// NeedsExemption: Rechnung (keine Kleinunternehmer-Rechnung) mit 0-%-Positionen braucht einen Hinweis.
func (i *Invoice) NeedsExemption() bool { return !i.SmallBusiness && i.HasZeroRate() }

// ExemptCategory ist die Steuerkategorie der 0-%-Positionen in der E-Rechnung ("" ohne Grund).
func (i *Invoice) ExemptCategory() string {
	if e, ok := TaxExemptionByCode(i.TaxExemptCode); ok {
		return e.Category
	}
	return ""
}

// NormalizeExemption prüft Code und Text; ein leerer Text wird mit dem Vorschlag gefüllt.
func (i *Invoice) NormalizeExemption() error {
	i.TaxExemptNote = strings.TrimSpace(i.TaxExemptNote)
	if i.TaxExemptCode == "" {
		i.TaxExemptNote = ""
		return nil
	}
	e, ok := TaxExemptionByCode(i.TaxExemptCode)
	if !ok {
		return invalidf("Grund für 0 %% Umsatzsteuer unbekannt")
	}
	if i.TaxExemptNote == "" {
		i.TaxExemptNote = e.Text
	}
	if i.TaxExemptNote == "" {
		return invalidf("bitte einen Hinweistext für die Steuerbefreiung angeben")
	}
	if len([]rune(i.TaxExemptNote)) > 300 {
		return invalidf("der Hinweis zur Steuerbefreiung ist zu lang (höchstens 300 Zeichen)")
	}
	return nil
}
