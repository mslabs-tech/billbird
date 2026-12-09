package web

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"billbird/internal/store"
)

// Die Kachel „Einnahmen“ der Startseite rechnet wie die Auswertungen und die EÜR: alle Einnahmen nach
// Zahlungsdatum, aus Rechnungen und Einnahme-Belegen. Unbezahlte Rechnungen zählen nicht.
// Früher zeigte sie nur den Rechnungsumsatz nach Rechnungsdatum (hier 599,94 €).
func TestDashboardIncomeTile(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	today := time.Now().In(store.Loc).Format("2006-01-02")
	year := today[:4]
	c.post("/customers", url.Values{"name": {"Kunde AG"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})

	// zwei Rechnungen je 3 × 99,99 = 299,97 netto + 56,99 USt = 356,96 brutto; nur die erste ist bezahlt
	for _, id := range []string{"1", "2"} {
		newInvoice(t, c, nil)
		c.get("/invoices/" + id)
		c.post("/invoices/"+id+"/finalize", nil)
	}
	c.get("/invoices/1")
	c.post("/invoices/1/paid", url.Values{"paid": {"1"}, "paid_at": {today}, "amount": {"356,96"}})
	// sonstige Einnahme 50,00 netto + 9,50 USt
	if err := st.SaveReceipt(&store.Receipt{Kind: "income", Date: today, PaidAt: today, PaymentMethod: "bank",
		Category: "einnahme_sonstige", Supplier: "Plattform Ltd", Description: "Auszahlung",
		NetCents: 5000, TaxCents: 950, GrossCents: 5950}); err != nil {
		t.Fatal(err)
	}
	// Ausgabe ändert die Einnahmen nicht
	if err := st.SaveReceipt(&store.Receipt{Kind: "expense", Date: today, PaidAt: today, PaymentMethod: "bank",
		Category: "gebuehren", Supplier: "Bank", Description: "Kontoführung", NetCents: 990, GrossCents: 990}); err != nil {
		t.Fatal(err)
	}

	_, body := c.get("/")
	// Regelbesteuerung: netto. 299,97 + 50,00 = 349,97
	for _, want := range []string{"Einnahmen " + year + " (netto)", "349,97 €", "davon 299,97 € aus Rechnungen", `href="/reports"`} {
		if !strings.Contains(body, want) {
			t.Errorf("Startseite: %q fehlt", want)
		}
	}
	if strings.Contains(body, "Umsatz "+year) || strings.Contains(body, "599,94 €") {
		t.Error("Startseite zeigt noch den Rechnungsumsatz nach Rechnungsdatum")
	}
	// gleiche Zahl wie die Auswertungen
	if _, rep := c.get("/reports"); !strings.Contains(rep, "349,97 €") {
		t.Error("Auswertungen zeigen andere Einnahmen")
	}

	// Kleinunternehmer (hier ohne Wechsel-Datum, gilt also für alle Zeiträume): Belege brutto wie in der EÜR. Die
	// Rechnung wurde aber mit Umsatzsteuer gestellt und zählt nach ihrem eigenen Kennzeichen netto:
	// 299,97 + 59,50 = 359,47
	set, _ := st.Settings()
	set.SmallBusiness = true
	st.SaveSettings(set)
	_, body = c.get("/")
	for _, want := range []string{"Einnahmen " + year + "</span>", "359,47 €", "davon 299,97 € aus Rechnungen"} {
		if !strings.Contains(body, want) {
			t.Errorf("Startseite Kleinunternehmer: %q fehlt", want)
		}
	}
}
