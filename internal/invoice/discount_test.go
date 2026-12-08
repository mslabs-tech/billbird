package invoice

import (
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"billbird/internal/money"
	"billbird/internal/store"
)

// ciiSums liest die für die Rechenregeln von EN 16931 nötigen Beträge aus dem XML.
type ciiAllowance struct {
	Percent string `xml:"CalculationPercent"`
	Basis   string `xml:"BasisAmount"`
	Amount  string `xml:"ActualAmount"`
	Reason  string `xml:"ReasonCode"`
	Cat     string `xml:"CategoryTradeTax>CategoryCode"`
	Rate    string `xml:"CategoryTradeTax>RateApplicablePercent"`
}

type ciiDoc struct {
	Lines []struct {
		Price string         `xml:"SpecifiedLineTradeAgreement>NetPriceProductTradePrice>ChargeAmount"`
		Qty   string         `xml:"SpecifiedLineTradeDelivery>BilledQuantity"`
		Rate  string         `xml:"SpecifiedLineTradeSettlement>ApplicableTradeTax>RateApplicablePercent"`
		Allow []ciiAllowance `xml:"SpecifiedLineTradeSettlement>SpecifiedTradeAllowanceCharge"`
		Net   string         `xml:"SpecifiedLineTradeSettlement>SpecifiedTradeSettlementLineMonetarySummation>LineTotalAmount"`
	} `xml:"SupplyChainTradeTransaction>IncludedSupplyChainTradeLineItem"`
	Taxes []struct {
		Tax   string `xml:"CalculatedAmount"`
		Basis string `xml:"BasisAmount"`
		Rate  string `xml:"RateApplicablePercent"`
	} `xml:"SupplyChainTradeTransaction>ApplicableHeaderTradeSettlement>ApplicableTradeTax"`
	Allow []ciiAllowance `xml:"SupplyChainTradeTransaction>ApplicableHeaderTradeSettlement>SpecifiedTradeAllowanceCharge"`
	Sum   struct {
		LineTotal  string `xml:"LineTotalAmount"`
		AllowTotal string `xml:"AllowanceTotalAmount"`
		TaxBasis   string `xml:"TaxBasisTotalAmount"`
		TaxTotal   string `xml:"TaxTotalAmount"`
		Grand      string `xml:"GrandTotalAmount"`
	} `xml:"SupplyChainTradeTransaction>ApplicableHeaderTradeSettlement>SpecifiedTradeSettlementHeaderMonetarySummation"`
}

func cents(t *testing.T, s string) int64 {
	t.Helper()
	if s == "" {
		return 0
	}
	v, err := money.Parse(strings.Replace(s, ".", ",", 1), 2)
	if err != nil {
		t.Fatalf("Betrag %q: %v", s, err)
	}
	return v
}

// checkEN16931 prüft die Rechenregeln BR-CO-10, -11, -13, -14, -15 und BR-S-08 (je Satz) sowie
// Prozent × Basis bei Nachlässen und Menge × Nettopreis − Nachlass = Zeilennetto (auf 1 Cent).
func checkEN16931(t *testing.T, name string, x []byte) ciiDoc {
	t.Helper()
	var d ciiDoc
	if err := xml.Unmarshal(x, &d); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var lines, allow int64
	perRate := map[string]int64{}
	checkAllow := func(a ciiAllowance) {
		if a.Reason != "95" {
			t.Errorf("%s: Grund %q", name, a.Reason)
		}
		if a.Percent != "" {
			bp, _ := money.Parse(strings.Replace(a.Percent, ".", ",", 1), 2)
			if want := money.RoundDiv(cents(t, a.Basis)*bp, 10000); want != cents(t, a.Amount) {
				t.Errorf("%s: %s %% von %s = %s, erwartet %d", name, a.Percent, a.Basis, a.Amount, want)
			}
		}
	}
	for k, l := range d.Lines {
		n := cents(t, l.Net)
		lines += n
		perRate[l.Rate] += n
		var la int64
		for _, a := range l.Allow {
			checkAllow(a)
			la += cents(t, a.Amount)
		}
		qty, _ := money.Parse(strings.Replace(l.Qty, ".", ",", 1), 3)
		price, _ := money.Parse(strings.Replace(l.Price, ".", ",", 1), 4)
		if diff := money.RoundDiv(qty*price, 100000) - la - n; diff > 1 || diff < -1 {
			t.Errorf("%s: Zeile %d: %s × %s − %d ≠ %s", name, k+1, l.Qty, l.Price, la, l.Net)
		}
	}
	for _, a := range d.Allow {
		checkAllow(a)
		allow += cents(t, a.Amount)
		perRate[a.Rate] -= cents(t, a.Amount)
	}
	var basis, tax int64
	for _, g := range d.Taxes {
		basis += cents(t, g.Basis)
		tax += cents(t, g.Tax)
		if perRate[g.Rate] != cents(t, g.Basis) {
			t.Errorf("%s: BR-S-08 Satz %s: Basis %s, Positionen − Nachlässe %d", name, g.Rate, g.Basis, perRate[g.Rate])
		}
	}
	switch {
	case lines != cents(t, d.Sum.LineTotal):
		t.Errorf("%s: BR-CO-10 %d ≠ %s", name, lines, d.Sum.LineTotal)
	case allow != cents(t, d.Sum.AllowTotal):
		t.Errorf("%s: BR-CO-11 %d ≠ %s", name, allow, d.Sum.AllowTotal)
	case cents(t, d.Sum.TaxBasis) != lines-allow || basis != lines-allow:
		t.Errorf("%s: BR-CO-13 %s ≠ %d − %d", name, d.Sum.TaxBasis, lines, allow)
	case cents(t, d.Sum.TaxTotal) != tax:
		t.Errorf("%s: BR-CO-14 %s ≠ %d", name, d.Sum.TaxTotal, tax)
	case cents(t, d.Sum.Grand) != lines-allow+tax:
		t.Errorf("%s: BR-CO-15 %s", name, d.Sum.Grand)
	}
	return d
}

func discountSample() (*store.Invoice, store.Settings) {
	inv, s := sample()
	inv.DiscountBP = 300
	inv.Items = []store.Item{
		{Description: "Konzeption", QtyMilli: 3000, Unit: "Std.", PriceCents: 9999, RateBP: 1900, DiscountBP: 1000},
		{Description: "Kleinteil", QtyMilli: 1000, Unit: "Stück", PriceCents: 5, RateBP: 1900, DiscountBP: 5000},
		{Description: "Buch", QtyMilli: 2500, Unit: "Stück", PriceCents: 333, RateBP: 700, DiscountBP: 1500},
	}
	inv.Recalc()
	return inv, s
}

// Werte wie in money.TestTotalsDiscount von Hand gerechnet.
func TestDiscountDocuments(t *testing.T) {
	inv, s := discountSample()
	if inv.NetCents != 26876 || inv.TaxCents != 5024 || inv.GrossCents != 31900 || inv.Subtotal() != 27707 || inv.TotalDiscount() != 831 {
		t.Fatalf("Summen: %d/%d/%d %d %d", inv.NetCents, inv.TaxCents, inv.GrossCents, inv.Subtotal(), inv.TotalDiscount())
	}
	if dir := os.Getenv("ERP_SAMPLE_DIR"); dir != "" {
		if pdf, _, err := Render(inv, s); err == nil {
			os.WriteFile(filepath.Join(dir, "sample-rabatt.pdf"), pdf, 0o644)
		}
	}
	txt := pdfText(t, inv, s)
	mustContain(t, "PDF", txt, "Rabatt", "10 %", "50 %", "15 %", "269,97 €", "0,02 €", "7,08 €",
		"Zwischensumme", "277,07 €", "abzgl. 3 % Rabatt", "8,31 €", "Summe netto", "268,76 €",
		"Umsatzsteuer 19 % auf 261,89 €", "49,76 €", "Umsatzsteuer 7 % auf 6,87 €", "0,48 €", "319,00 €")

	x, err := BuildCII(inv, s)
	if err != nil {
		t.Fatal(err)
	}
	d := checkEN16931(t, "netto", x)
	if len(d.Lines[0].Allow) != 1 || d.Lines[0].Allow[0] != (ciiAllowance{Percent: "10", Basis: "299.97", Amount: "30.00", Reason: "95"}) ||
		d.Lines[0].Net != "269.97" || d.Lines[0].Price != "99.99" {
		t.Errorf("Zeile 1: %+v", d.Lines[0])
	}
	if len(d.Allow) != 2 || d.Allow[0] != (ciiAllowance{Percent: "3", Basis: "269.99", Amount: "8.10", Reason: "95", Cat: "S", Rate: "19"}) ||
		d.Allow[1] != (ciiAllowance{Percent: "3", Basis: "7.08", Amount: "0.21", Reason: "95", Cat: "S", Rate: "7"}) {
		t.Errorf("Belegrabatt: %+v", d.Allow)
	}
	if d.Sum.LineTotal != "277.07" || d.Sum.AllowTotal != "8.31" || d.Sum.TaxBasis != "268.76" || d.Sum.Grand != "319.00" {
		t.Errorf("Summen: %+v", d.Sum)
	}

	// Storno: Gutschrift mit positiven Beträgen, Regeln gelten weiter
	inv.Kind, inv.CancelsNumber, inv.CancelsDate = "cancellation", "RE-2026-0041", "2026-11-30"
	for i := range inv.Items {
		inv.Items[i].QtyMilli = -inv.Items[i].QtyMilli
	}
	inv.Recalc()
	if inv.GrossCents != -31900 || inv.TotalDiscount() != -831 {
		t.Errorf("Storno: %d %d", inv.GrossCents, inv.TotalDiscount())
	}
	x, _ = BuildCII(inv, s)
	if d := checkEN16931(t, "Storno", x); d.Sum.Grand != "319.00" || d.Sum.AllowTotal != "8.31" {
		t.Errorf("Storno: %+v", d.Sum)
	}

	// Kleinunternehmer: Kategorie E, ein Nachlass zu 0 %; 277,07 × 3 % = 8,31
	inv, s = discountSample()
	inv.SmallBusiness = true
	inv.Recalc()
	x, _ = BuildCII(inv, s)
	d = checkEN16931(t, "Kleinunternehmer", x)
	if len(d.Allow) != 1 || d.Allow[0].Cat != "E" || d.Allow[0].Rate != "0" || d.Sum.Grand != "268.76" {
		t.Errorf("Kleinunternehmer: %+v %+v", d.Allow, d.Sum)
	}
	mustContain(t, "PDF KU", pdfText(t, inv, s), "Zwischensumme", "277,07 €", "abzgl. 3 % Rabatt", "8,31 €", "268,76 €")
}

// Bruttopreise: 119,00 mit 10 % und 2 × 10,70, 5 % auf alles (Werte aus money.TestTotalsGrossDiscount).
func TestDiscountGrossDocuments(t *testing.T) {
	inv, s := sample()
	inv.PricesGross, inv.DiscountBP = true, 500
	inv.Items = []store.Item{
		{Description: "Abo", QtyMilli: 1000, Unit: "Monat", PriceCents: 11900, RateBP: 1900, DiscountBP: 1000},
		{Description: "Buch", QtyMilli: 2000, Unit: "Stück", PriceCents: 1070, RateBP: 700},
	}
	inv.Recalc()
	if inv.NetCents != 10450 || inv.TaxCents != 1757 || inv.GrossCents != 12207 || inv.Subtotal() != 12850 || inv.TotalDiscount() != 643 {
		t.Fatalf("Summen: %d/%d/%d %d %d", inv.NetCents, inv.TaxCents, inv.GrossCents, inv.Subtotal(), inv.TotalDiscount())
	}
	mustContain(t, "PDF brutto", pdfText(t, inv, s), "Zwischensumme brutto", "128,50 €", "abzgl. 5 % Rabatt", "6,43 €",
		"Summe netto", "104,50 €", "Umsatzsteuer 19 % auf 85,50 €", "16,24 €", "Umsatzsteuer 7 % auf 19,00 €", "1,33 €", "122,07 €")
	x, _ := BuildCII(inv, s)
	d := checkEN16931(t, "brutto", x)
	// Zeile 1: Rabatt 11,90 brutto = 10,00 netto; Zeilennetto 90,00; Nettopreis 100,00
	if d.Lines[0].Net != "90.00" || len(d.Lines[0].Allow) != 1 || d.Lines[0].Allow[0].Amount != "10.00" || d.Lines[0].Allow[0].Percent != "" ||
		d.Lines[0].Price != "100.0000" {
		t.Errorf("Zeile 1: %+v", d.Lines[0])
	}
	if len(d.Allow) != 2 || d.Allow[0].Amount != "4.50" || d.Allow[1].Amount != "1.00" || d.Allow[0].Percent != "" {
		t.Errorf("Belegrabatt: %+v", d.Allow)
	}
	if d.Sum.LineTotal != "110.00" || d.Sum.AllowTotal != "5.50" || d.Sum.TaxBasis != "104.50" || d.Sum.Grand != "122.07" {
		t.Errorf("Summen: %+v", d.Sum)
	}
}

// Ohne Rabatt bleibt das XML wie bisher: kein Nachlass, keine Rabattspalte.
func TestNoDiscountUnchanged(t *testing.T) {
	inv, s := sample()
	x, _ := BuildCII(inv, s)
	if strings.Contains(string(x), "AllowanceCharge") || strings.Contains(string(x), "AllowanceTotalAmount") {
		t.Error("Nachlass ohne Rabatt")
	}
	checkEN16931(t, "ohne", x)
	if txt := pdfText(t, inv, s); strings.Contains(txt, "Rabatt") || strings.Contains(txt, "Zwischensumme") {
		t.Error(fmt.Sprint("Rabatt im PDF ohne Rabatt"))
	}
}
