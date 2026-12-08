package invoice

import (
	"encoding/xml"
	"strings"
	"testing"

	"billbird/internal/store"
)

type taxBreakdown struct {
	Category, Reason, Basis, Rate, Tax string
}

// breakdown liest die Umsatzsteueraufschlüsselung (BG-23) und die Kategorien der Positionen.
func breakdown(t *testing.T, x []byte) (groups []taxBreakdown, lines []string, notes []string) {
	t.Helper()
	var d struct {
		Notes []string `xml:"ExchangedDocument>IncludedNote>Content"`
		Lines []struct {
			Cat string `xml:"SpecifiedLineTradeSettlement>ApplicableTradeTax>CategoryCode"`
		} `xml:"SupplyChainTradeTransaction>IncludedSupplyChainTradeLineItem"`
		Taxes []struct {
			Calc   string `xml:"CalculatedAmount"`
			Reason string `xml:"ExemptionReason"`
			Basis  string `xml:"BasisAmount"`
			Cat    string `xml:"CategoryCode"`
			Rate   string `xml:"RateApplicablePercent"`
		} `xml:"SupplyChainTradeTransaction>ApplicableHeaderTradeSettlement>ApplicableTradeTax"`
	}
	if err := xml.Unmarshal(x, &d); err != nil {
		t.Fatal(err)
	}
	for _, g := range d.Taxes {
		groups = append(groups, taxBreakdown{g.Cat, g.Reason, g.Basis, g.Rate, g.Calc})
	}
	for _, l := range d.Lines {
		lines = append(lines, l.Cat)
	}
	return groups, lines, d.Notes
}

// sample() + steuerfreier Vortrag 200,00 € (0 %): 19 % auf 787,50 = 149,63; 7 % auf 49,80 = 3,49;
// 0 % auf 200,00 = 0,00; brutto 990,42 + 200,00 = 1.190,42.
func TestExemptDocuments(t *testing.T) {
	inv, s := sample()
	inv.Items = append(inv.Items, store.Item{Description: "Vortrag an der Volkshochschule", QtyMilli: 1000, Unit: "Stück", PriceCents: 20000, RateBP: 0})
	inv.TaxExemptCode, inv.TaxExemptNote = "4-21", "Steuerfreie Bildungsleistung nach § 4 Nr. 21 UStG."
	inv.Recalc()
	if inv.GrossCents != 119042 || inv.TaxCents != 15312 {
		t.Fatalf("Summen: %d %d", inv.GrossCents, inv.TaxCents)
	}
	mustContain(t, "PDF", pdfText(t, inv, s), "Steuerfreie Bildungsleistung nach § 4 Nr. 21 UStG.", "1.190,42")
	x, err := BuildCII(inv, s)
	if err != nil {
		t.Fatal(err)
	}
	groups, lines, notes := breakdown(t, x)
	want := map[string]taxBreakdown{
		"19": {"S", "", "787.50", "19", "149.63"},
		"7":  {"S", "", "49.80", "7", "3.49"},
		"0":  {"E", "Steuerfreie Bildungsleistung nach § 4 Nr. 21 UStG.", "200.00", "0", "0.00"},
	}
	if len(groups) != 3 {
		t.Fatalf("Gruppen: %+v", groups)
	}
	for _, g := range groups {
		if w := want[g.Rate]; g != w {
			t.Errorf("Gruppe %s: %+v, erwartet %+v", g.Rate, g, w)
		}
	}
	if strings.Join(lines, ",") != "S,S,S,E" {
		t.Errorf("Positionen: %v", lines)
	}
	if !strings.Contains(strings.Join(notes, "|"), "§ 4 Nr. 21 UStG") {
		t.Errorf("Hinweis fehlt in den Notizen: %v", notes)
	}

	// Nullsatz § 12 Abs. 3: Kategorie Z ohne Befreiungsgrund (BR-Z-10), Hinweis trotzdem auf dem PDF
	inv.TaxExemptCode, inv.TaxExemptNote = "12-3", "Steuersatz 0 % nach § 12 Abs. 3 UStG."
	x, _ = BuildCII(inv, s)
	groups, lines, _ = breakdown(t, x)
	for _, g := range groups {
		if g.Rate == "0" && (g.Category != "Z" || g.Reason != "") {
			t.Errorf("Nullsatz: %+v", g)
		}
	}
	if lines[3] != "Z" {
		t.Errorf("Position Nullsatz: %s", lines[3])
	}
	mustContain(t, "PDF Nullsatz", pdfText(t, inv, s), "Steuersatz 0 % nach § 12 Abs. 3 UStG.")

	// Kleinunternehmer: weiter der § 19-Hinweis, kein eigener Befreiungstext
	inv.SmallBusiness, inv.TaxExemptCode, inv.TaxExemptNote = true, "", ""
	for k := range inv.Items {
		inv.Items[k].RateBP = 0
	}
	inv.Recalc()
	x, _ = BuildCII(inv, s)
	groups, _, _ = breakdown(t, x)
	if len(groups) != 1 || groups[0].Category != "E" || !strings.Contains(groups[0].Reason, "§ 19 UStG") {
		t.Errorf("Kleinunternehmer: %+v", groups)
	}
}
