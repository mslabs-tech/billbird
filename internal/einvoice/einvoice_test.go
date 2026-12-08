package einvoice

import (
	"testing"

	"billbird/internal/invoice"
	"billbird/internal/store"
)

func sample() (*store.Invoice, store.Settings) {
	s := store.DefaultSettings()
	s.CompanyName, s.Street, s.Zip, s.City = "Lieferant GmbH", "Weg 1", "12345", "Berlin"
	s.VatID, s.TaxNumber, s.IBAN = "DE123456789", "12/345/67890", "DE02120300000000202051"
	inv := &store.Invoice{Number: "LF-77", Kind: "invoice", IssueDate: "2026-11-30", ServiceFrom: "2026-11-01", ServiceTo: "2026-11-30",
		DueDate: "2026-12-14", CustName: "Meine Firma", Currency: "EUR",
		Items: []store.Item{{Description: "Hosting", QtyMilli: 1000, Unit: "Monat", PriceCents: 2000, RateBP: 1900},
			{Description: "Buch", QtyMilli: 1000, PriceCents: 1000, RateBP: 700}}}
	inv.Recalc()
	return inv, s
}

func TestRoundTripCIIAndPDF(t *testing.T) {
	inv, s := sample()
	pdf, x, err := invoice.Render(inv, s)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"xml": x, "pdf": pdf} {
		got, _, err := Parse(data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.Format != "CII" || got.Number != "LF-77" || got.SellerName != "Lieferant GmbH" || got.SellerVatID != "DE123456789" ||
			got.IssueDate != "2026-11-30" || got.DueDate != "2026-12-14" || got.NetCents != 3000 || got.TaxCents != 450 ||
			got.GrossCents != 3450 || got.IBAN != "DE02120300000000202051" || len(got.Lines) != 2 || len(got.Taxes) != 2 ||
			got.ServiceFrom != "2026-11-01" || got.ServiceTo != "2026-11-30" {
			t.Fatalf("%s: %+v", name, got)
		}
	}
}

func TestUBL(t *testing.T) {
	x := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<ubl:Invoice xmlns:ubl="urn:oasis:names:specification:ubl:schema:xsd:Invoice-2" xmlns:cac="urn:oasis:names:specification:ubl:schema:xsd:CommonAggregateComponents-2" xmlns:cbc="urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2">
<cbc:CustomizationID>urn:cen.eu:en16931:2017#compliant#urn:xeinkauf.de:kosit:xrechnung_3.0</cbc:CustomizationID>
<cbc:ID>R-123</cbc:ID><cbc:IssueDate>2026-10-05</cbc:IssueDate><cbc:DueDate>2026-10-19</cbc:DueDate>
<cbc:InvoiceTypeCode>380</cbc:InvoiceTypeCode><cbc:DocumentCurrencyCode>EUR</cbc:DocumentCurrencyCode>
<cac:AccountingSupplierParty><cac:Party><cac:PostalAddress><cbc:StreetName>Str. 1</cbc:StreetName><cbc:CityName>Köln</cbc:CityName><cbc:PostalZone>50667</cbc:PostalZone><cac:Country><cbc:IdentificationCode>DE</cbc:IdentificationCode></cac:Country></cac:PostalAddress>
<cac:PartyTaxScheme><cbc:CompanyID>DE999999999</cbc:CompanyID><cac:TaxScheme><cbc:ID>VAT</cbc:ID></cac:TaxScheme></cac:PartyTaxScheme>
<cac:PartyLegalEntity><cbc:RegistrationName>Telko AG</cbc:RegistrationName></cac:PartyLegalEntity></cac:Party></cac:AccountingSupplierParty>
<cac:PaymentMeans><cbc:PaymentMeansCode>58</cbc:PaymentMeansCode><cac:PayeeFinancialAccount><cbc:ID>DE89370400440532013000</cbc:ID></cac:PayeeFinancialAccount></cac:PaymentMeans>
<cac:TaxTotal><cbc:TaxAmount currencyID="EUR">7.60</cbc:TaxAmount><cac:TaxSubtotal><cbc:TaxableAmount currencyID="EUR">40.00</cbc:TaxableAmount><cbc:TaxAmount currencyID="EUR">7.60</cbc:TaxAmount><cac:TaxCategory><cbc:ID>S</cbc:ID><cbc:Percent>19</cbc:Percent></cac:TaxCategory></cac:TaxSubtotal></cac:TaxTotal>
<cac:LegalMonetaryTotal><cbc:LineExtensionAmount currencyID="EUR">40.00</cbc:LineExtensionAmount><cbc:TaxExclusiveAmount currencyID="EUR">40.00</cbc:TaxExclusiveAmount><cbc:TaxInclusiveAmount currencyID="EUR">47.60</cbc:TaxInclusiveAmount><cbc:PayableAmount currencyID="EUR">47.60</cbc:PayableAmount></cac:LegalMonetaryTotal>
<cac:InvoiceLine><cbc:ID>1</cbc:ID><cbc:InvoicedQuantity unitCode="MON">1</cbc:InvoicedQuantity><cbc:LineExtensionAmount currencyID="EUR">40.00</cbc:LineExtensionAmount><cac:Item><cbc:Name>Glasfaser 500</cbc:Name><cac:ClassifiedTaxCategory><cbc:ID>S</cbc:ID><cbc:Percent>19</cbc:Percent></cac:ClassifiedTaxCategory></cac:Item></cac:InvoiceLine>
</ubl:Invoice>`)
	got, _, err := Parse(x)
	if err != nil {
		t.Fatal(err)
	}
	if got.Format != "UBL" || got.Number != "R-123" || got.SellerName != "Telko AG" || got.SellerVatID != "DE999999999" ||
		got.NetCents != 4000 || got.TaxCents != 760 || got.GrossCents != 4760 || got.IBAN != "DE89370400440532013000" ||
		len(got.Lines) != 1 || got.Lines[0].Name != "Glasfaser 500" || got.SellerAddress != "Str. 1, 50667 Köln, DE" {
		t.Fatalf("%+v", got)
	}
}

func TestNotEInvoice(t *testing.T) {
	if _, _, err := Parse([]byte("%PDF-1.4 nichts")); err != ErrNotEInvoice {
		t.Fatal(err)
	}
	if _, _, err := Parse([]byte("<html></html>")); err != ErrNotEInvoice {
		t.Fatal(err)
	}
}
