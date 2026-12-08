package store

import (
	"errors"
	"testing"
)

// Versandhinweise: nur für festgeschriebene, unversendete Rechnungen; ein Eintrag je
// Rechnung; verschwindet bei Versand, Verwerfen und Storno.
func TestPendingSends(t *testing.T) {
	st := invoiceStore(t, true)
	d := draft(t, st, "2026-11-02", true, Item{Description: "Abo", QtyMilli: 1000, PriceCents: 2000})
	if err := st.AddPendingSend(d.ID, "x"); err == nil {
		t.Error("Entwurf vorgemerkt")
	}
	if err := st.AddPendingSend(999, "x"); err == nil {
		t.Error("unbekannte Rechnung vorgemerkt")
	}
	a, err := st.Finalize(d.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := st.Finalize(draft(t, st, "2026-11-03", true, Item{Description: "Abo", QtyMilli: 1000, PriceCents: 2000}).ID, fakeRender)
	if err := st.AddPendingSend(a.ID, "keine E-Mail-Adresse des Kunden"); err != nil {
		t.Fatal(err)
	}
	if err := st.AddPendingSend(a.ID, "Versand fehlgeschlagen: 550"); err != nil { // ersetzt
		t.Fatal(err)
	}
	if err := st.AddPendingSend(b.ID, "keine E-Mail-Adresse des Kunden"); err != nil {
		t.Fatal(err)
	}
	list, err := st.PendingSends()
	if err != nil || len(list) != 2 || list[0].InvoiceID != a.ID || list[0].Problem != "Versand fehlgeschlagen: 550" ||
		list[0].Number != a.Number || list[0].CustName != "Kunde GmbH" || list[1].InvoiceID != b.ID {
		t.Fatalf("Liste: %v %+v", err, list)
	}

	// Versand erledigt den Hinweis, danach lässt er sich nicht neu anlegen
	if err := st.MarkSent(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PendingSendFor(a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("nach Versand: %v", err)
	}
	if err := st.AddPendingSend(a.ID, "x"); err == nil {
		t.Error("versendete Rechnung vorgemerkt")
	}

	// Storno: Hinweis ausgeblendet
	if _, err := st.Cancel(b.ID, fakeRender); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.PendingSends(); len(list) != 0 {
		t.Errorf("nach Storno: %+v", list)
	}
	if _, err := st.PendingSendFor(b.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Storno einzeln: %v", err)
	}

	// Verwerfen
	c, _ := st.Finalize(draft(t, st, "2026-11-04", true, Item{Description: "Abo", QtyMilli: 1000, PriceCents: 2000}).ID, fakeRender)
	st.AddPendingSend(c.ID, "x")
	if err := st.DismissPendingSend(c.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.PendingSends(); len(list) != 0 {
		t.Errorf("nach Verwerfen: %+v", list)
	}
}
