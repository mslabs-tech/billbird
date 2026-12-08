package invoice

import (
	"encoding/xml"
	"strings"
	"testing"
)

// terms liest die Zahlungsbedingung (BT-20) so, wie ein Empfänger sie einliest (Zeilenumbruch steht im
// XML als &#xA;).
func terms(t *testing.T, x []byte) string {
	t.Helper()
	var d struct {
		Desc string `xml:"SupplyChainTradeTransaction>ApplicableHeaderTradeSettlement>SpecifiedTradePaymentTerms>Description"`
	}
	if err := xml.Unmarshal(x, &d); err != nil {
		t.Fatal(err)
	}
	return d.Desc
}

// sample(): 990,42 € brutto, Rechnungsdatum 07.12.2026, fällig 21.12.2026; 2 % = 19,8084 → 19,81, zu zahlen 970,61.
func TestSkontoDocuments(t *testing.T) {
	inv, s := sample()
	inv.SkontoBP, inv.SkontoDays = 200, 7
	mustContain(t, "PDF", pdfText(t, inv, s),
		"Bei Zahlung bis zum 14.12.2026 können Sie 2 % Skonto (19,81 €) abziehen und 970,61 € überweisen.")
	x, _ := BuildCII(inv, s)
	want := "#SKONTO#TAGE=7#PROZENT=2.00#\nBei Zahlung bis 14.12.2026 2 % Skonto (19,81 €), sonst zahlbar ohne Abzug bis 21.12.2026"
	if got := terms(t, x); got != want {
		t.Errorf("Zahlungsbedingung %q", got)
	}
	if got := ReplacePlaceholders("{skonto}", inv); !strings.HasPrefix(got, "Bei Zahlung bis zum 14.12.2026") {
		t.Errorf("Platzhalter: %q", got)
	}
	// 1,5 % mit Nachkommastelle
	inv.SkontoBP = 150
	x, _ = BuildCII(inv, s)
	if !strings.HasPrefix(terms(t, x), "#SKONTO#TAGE=7#PROZENT=1.50#\n") {
		t.Error("1,5 %")
	}
	// bezahlt oder ohne Skonto: kein Hinweis, Zahlungsbedingung wie bisher
	for name, f := range map[string]func(){
		"bezahlt":     func() { inv.PaidAt = "2026-12-08" },
		"ohne Skonto": func() { inv.PaidAt, inv.SkontoBP, inv.SkontoDays = "", 0, 0 },
	} {
		f()
		x, _ = BuildCII(inv, s)
		if strings.Contains(pdfText(t, inv, s), "Skonto") || strings.Contains(string(x), "SKONTO") {
			t.Errorf("%s: Skonto auf dem Beleg", name)
		}
	}
	if terms(t, x) != "Zahlbar ohne Abzug bis 21.12.2026" {
		t.Error("Zahlungsbedingung ohne Skonto")
	}
}
