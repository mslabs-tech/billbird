package invoice

import (
	"bytes"
	"encoding/xml"
	"os"
	"testing"

	"billbird/internal/store"
)

func sample() (*store.Invoice, store.Settings) {
	s := store.DefaultSettings()
	s.CompanyName, s.Owner, s.Street, s.Zip, s.City = "Muster Wetterdienst", "Max Muster", "Hauptstraße 1", "12345", "Musterstadt"
	s.Email, s.Phone, s.TaxNumber, s.VatID = "rechnung@example.com", "0123 456789", "123/456/78901", "DE123456789"
	s.IBAN, s.BIC = "DE02120300000000202051", "BYLADEM1001"
	inv := &store.Invoice{
		Number: "RE-2026-0042", Kind: "invoice", IssueDate: "2026-12-07", ServiceFrom: "2026-11-01", ServiceTo: "2026-11-30", DueDate: "2026-12-21",
		CustNumber: "K-00007", CustName: "Beispiel Medien GmbH", CustContact: "z. Hd. Frau Schmidt", CustStreet: "Am Markt 5", CustZip: "54321", CustCity: "Köln", CustCountry: "DE",
		Intro: s.IntroText, Closing: s.ClosingText, Currency: "EUR",
		Items: []store.Item{
			{Description: "Werbebanner Startseite, Laufzeit November\nPlatzierung oben, alle Geräte", QtyMilli: 1000, Unit: "Monat", PriceCents: 49000, RateBP: 1900},
			{Description: "Individuelle Wetterprognose für Veranstaltung", QtyMilli: 3500, Unit: "Std.", PriceCents: 8500, RateBP: 1900},
			{Description: "Fachbuch Meteorologie", QtyMilli: 2000, Unit: "Stück", PriceCents: 2490, RateBP: 700},
		},
	}
	inv.Recalc()
	return inv, s
}

func TestRender(t *testing.T) {
	inv, s := sample()
	pdf, x, err := Render(inv, s)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatal("kein PDF")
	}
	if err := xml.Unmarshal(x, new(struct{})); err != nil {
		t.Fatalf("XML nicht wohlgeformt: %v", err)
	}
	if p := os.Getenv("ERP_SAMPLE_DIR"); p != "" {
		os.WriteFile(p+"/sample.pdf", pdf, 0o644)
		os.WriteFile(p+"/sample.xml", x, 0o644)
	}
}
