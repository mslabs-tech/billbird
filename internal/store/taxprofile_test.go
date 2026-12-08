package store

import "testing"

func TestTaxProfile(t *testing.T) {
	st := openTest(t)
	if p, err := st.TaxProfile(2026); err != nil || p.Saved || p.Year != 2026 || p.Joint || p.Deductions != 0 {
		t.Fatalf("leer: %v %+v", err, p)
	}
	for _, bad := range []TaxProfile{
		{Year: 2026, ChurchBP: 700},
		{Year: 2026, Deductions: -1},
		{Year: 2026, Prepaid: maxTaxCents + 1},
		{Year: 1999},
	} {
		if err := st.SaveTaxProfile(bad); err == nil {
			t.Errorf("angenommen: %+v", bad)
		}
	}
	if err := st.SaveTaxProfile(TaxProfile{Year: 2025, Joint: true, ChurchBP: 900, OtherIncome: 100, Deductions: 650_000, Prepaid: 120_000}); err != nil {
		t.Fatal(err)
	}
	// Folgejahr: Vorgabe aus 2025, aber ohne Vorauszahlungen
	p, _ := st.TaxProfile(2026)
	if p.Saved || !p.Joint || p.ChurchBP != 900 || p.OtherIncome != 100 || p.Deductions != 650_000 || p.Prepaid != 0 || p.Year != 2026 {
		t.Errorf("Vorgabe: %+v", p)
	}
	// früheres Jahr kennt nichts Späteres
	if p, _ := st.TaxProfile(2024); p.Joint || p.Saved {
		t.Errorf("2024: %+v", p)
	}
	p.Prepaid = 50_000
	if err := st.SaveTaxProfile(p); err != nil {
		t.Fatal(err)
	}
	if p, _ = st.TaxProfile(2026); !p.Saved || p.Prepaid != 50_000 {
		t.Errorf("gespeichert: %+v", p)
	}
	if p, _ = st.TaxProfile(2025); p.Prepaid != 120_000 {
		t.Errorf("2025 verändert: %+v", p)
	}
}
