package web

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"billbird/internal/store"
)

// Projekt anlegen, Aufgabe, Zeiten nachtragen und stoppen, Wochenbericht, abrechnen, Projekt an Dokumenten.
func TestFlowProjectsAndTimes(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	cust := &store.Customer{Name: "Muster AG", Street: "Weg 1", Zip: "10115", City: "Berlin", Country: "DE"}
	if err := st.CreateCustomer(cust); err != nil {
		t.Fatal(err)
	}
	if _, body := c.get("/times"); !strings.Contains(body, "Noch kein aktives Projekt") {
		t.Error("Hinweis ohne Projekt fehlt")
	}

	// Projekt: Eingabefehler bleiben im Formular
	form := url.Values{"name": {"Relaunch"}, "customer_id": {fmt.Sprint(cust.ID)}, "status": {"active"}, "increment": {"15"},
		"rate": {"85,00"}, "budget": {"1.000,00"}, "budget_hours": {"0,33"}}
	if _, body, _ := c.post("/projects", form); !strings.Contains(body, "Stundenbudget: bitte in Stunden") || !strings.Contains(body, `value="Relaunch"`) {
		t.Errorf("Stundenbudget: %s", body[:200])
	}
	form.Set("budget_hours", "12,5")
	_, body, path := c.post("/projects", form)
	if !strings.Contains(flashOf(body), "Projekt gespeichert") {
		t.Fatalf("anlegen: %s", flashOf(body))
	}
	ps, _ := st.Projects(store.ProjectFilter{})
	if len(ps) != 1 || ps[0].BudgetMinutes != 750 || ps[0].HourlyRateCents != 8500 || ps[0].BudgetCents != 100000 || ps[0].IncrementMinutes != 15 {
		t.Fatalf("Projekt: %+v", ps)
	}
	p := ps[0]
	if path != fmt.Sprintf("/projects/%d", p.ID) {
		t.Errorf("Weiterleitung %s", path)
	}
	if _, body, _ := c.post(fmt.Sprintf("/projects/%d/tasks", p.ID), url.Values{"title": {"Konzept"}}); !strings.Contains(body, "Konzept") {
		t.Error("Aufgabe fehlt")
	}
	tasks, _ := st.Tasks(p.ID)

	// Zeiten nachtragen: Fehler zeigt Eingaben wieder
	entry := url.Values{"project_id": {fmt.Sprint(p.ID)}, "task_id": {fmt.Sprint(tasks[0].ID)}, "date": {"2026-12-07"}, "duration": {"1:5"},
		"note": {"Workshop"}, "billable": {"1"}}
	if _, body, _ := c.post("/times", entry); !strings.Contains(body, "nicht verstanden") || !strings.Contains(body, `value="Workshop"`) {
		t.Errorf("Dauer falsch: %s", flashOf(body))
	}
	entry.Set("duration", "0:50")
	if _, body, _ := c.post("/times", entry); !strings.Contains(flashOf(body), "Zeit gespeichert: 0:50") {
		t.Fatalf("nachtragen: %s", flashOf(body))
	}
	entry.Set("duration", "1,25")
	entry.Set("task_id", "0")
	entry.Set("note", "Abstimmung")
	c.post("/times", entry)

	// Stoppuhr: starten, Anzeige in Navigation, stoppen
	_, body, _ = c.post("/timer/start", url.Values{"project_id": {fmt.Sprint(p.ID)}, "note": {"Telefonat"}, "billable": {"1"}})
	if !strings.Contains(flashOf(body), "Stoppuhr läuft") || !strings.Contains(body, "timer-dot") || !strings.Contains(body, "data-started=") {
		t.Fatalf("Start: %s", flashOf(body))
	}
	if _, body, _ := c.post("/timer/stop", nil); !strings.Contains(flashOf(body), "Stoppuhr beendet: 0:01 Std. für Relaunch") {
		t.Fatalf("Stopp: %s", flashOf(body))
	}
	if _, body, _ := c.post("/timer/stop", nil); !strings.Contains(flashOf(body), "Es läuft keine Stoppuhr") {
		t.Error("zweiter Stopp")
	}

	// Wochenbericht KW 50/2026 (07.–13.12.): 50 + 75 min am Montag, Stoppuhr-Eintrag (heute) ggf. in anderer Woche
	_, body = c.get("/times?jahr=2026&kw=50")
	if !strings.Contains(body, "KW 50/2026") || !strings.Contains(body, "07.12.2026 – 13.12.2026") || !strings.Contains(body, "2:05") {
		t.Errorf("Wochenbericht fehlt")
	}
	if _, body := c.get("/times?jahr=2026&kw=1"); !strings.Contains(body, "29.12.2025 – 04.01.2026") || !strings.Contains(body, "jahr=2025&amp;kw=52") {
		t.Error("KW 1/2026 über den Jahreswechsel")
	}

	// Abrechnen: 50 → 60 min, 75 → 75 min, Stoppuhr 1 → 15 min (Takt 15) = 2,500 h × 85,00 = 212,50 netto
	_, body = c.get(fmt.Sprintf("/projects/%d/bill", p.ID))
	if !strings.Contains(body, "0,25") || !strings.Contains(body, "1,25") {
		t.Errorf("Abrechnungsseite: gerundete Stunden fehlen")
	}
	all, _ := st.TimeEntries(store.TimeFilter{ProjectID: p.ID})
	ids := url.Values{"group": {"total"}}
	for _, e := range all {
		ids.Add("entry", fmt.Sprint(e.ID))
	}
	_, body, path = c.post(fmt.Sprintf("/projects/%d/bill", p.ID), ids)
	if !strings.Contains(flashOf(body), "Rechnungsentwurf mit 3 Zeiteintrag") {
		t.Fatalf("abrechnen: %s", flashOf(body))
	}
	invs, _ := st.Invoices(store.InvoiceFilter{ProjectID: p.ID, Limit: -1})
	if len(invs) != 1 || invs[0].NetCents != 21250 || invs[0].GrossCents != 25288 || invs[0].CustName != "Muster AG" {
		t.Fatalf("Entwurf: %+v", invs)
	}
	inv, _ := st.Invoice(invs[0].ID)
	if inv.Items[0].QtyMilli != 2500 || inv.Items[0].Unit != "Std." {
		t.Errorf("Position: %+v", inv.Items[0])
	}
	if path != fmt.Sprintf("/invoices/%d", inv.ID) || !strings.Contains(body, fmt.Sprintf(`<option value="%d" selected>Relaunch`, p.ID)) {
		t.Errorf("Projekt im Entwurf nicht gewählt (%s)", path)
	}
	// nochmal abrechnen: nichts offen
	if _, body, _ := c.post(fmt.Sprintf("/projects/%d/bill", p.ID), ids); !strings.Contains(body, "schon abgerechnet") {
		t.Error("doppelt abgerechnet")
	}
	// Entwurf speichern ohne Projekt entfernt die Zuordnung, mit Projekt setzt sie
	draft := url.Values{"customer_id": {fmt.Sprint(cust.ID)}, "item_desc": {"Leistungen"}, "item_qty": {"2,5"}, "item_unit": {"Std."},
		"item_price": {"85"}, "item_rate": {"19"}, "project": {"0"}}
	c.post(fmt.Sprintf("/invoices/%d", inv.ID), draft)
	if st.DocProject("invoice", inv.ID) != 0 {
		t.Error("Zuordnung nicht entfernt")
	}
	draft.Set("project", fmt.Sprint(p.ID))
	c.post(fmt.Sprintf("/invoices/%d", inv.ID), draft)
	if st.DocProject("invoice", inv.ID) != p.ID {
		t.Error("Zuordnung nicht gesetzt")
	}
	// Entwurf löschen: Zeiten wieder offen
	c.post(fmt.Sprintf("/invoices/%d/delete", inv.ID), nil)
	if un, _ := st.TimeEntries(store.TimeFilter{ProjectID: p.ID, Unbilled: true}); len(un) != 3 {
		t.Errorf("nach Löschen offen: %d", len(un))
	}

	// neue Rechnung aus dem Projekt: vorausgewählt
	if _, body := c.get(fmt.Sprintf("/invoices/new?customer=%d&projekt=%d", cust.ID, p.ID)); !strings.Contains(body, fmt.Sprintf(`<option value="%d" selected>Relaunch`, p.ID)) {
		t.Error("Projekt bei neuer Rechnung nicht vorausgewählt")
	}
	// Beleg zuordnen über das Formular (multipart)
	code, body, _ := c.multipart("/receipts", url.Values{"kind": {"expense"}, "supplier": {"Druckerei"}, "date": {"2026-12-01"}, "category": {"sonstige"},
		"gross": {"119,00"}, "tax": {"19,00"}, "project": {fmt.Sprint(p.ID)}}, nil)
	rcs, _ := st.Receipts(store.ReceiptFilter{ProjectID: p.ID, Limit: -1})
	if code != 200 || len(rcs) != 1 {
		t.Fatalf("Beleg im Projekt: %d %s", len(rcs), flashOf(body))
	}
	// festgeschriebene Rechnung: Zuordnung über /projects/link
	c.post("/invoices", url.Values{"customer_id": {fmt.Sprint(cust.ID)}, "item_desc": {"X"}, "item_qty": {"1"}, "item_price": {"10"}, "item_rate": {"19"}})
	last, _ := st.Invoices(store.InvoiceFilter{Limit: 1})
	c.post(fmt.Sprintf("/invoices/%d/finalize", last[0].ID), nil)
	if _, body, _ := c.post("/projects/link", url.Values{"kind": {"invoice"}, "doc": {fmt.Sprint(last[0].ID)}, "project": {fmt.Sprint(p.ID)}}); !strings.Contains(flashOf(body), "Projekt zugeordnet") {
		t.Errorf("Zuordnung: %s", flashOf(body))
	}
	if _, body, _ := c.post("/projects/link", url.Values{"kind": {"mahnung"}, "doc": {"1"}, "project": {"1"}}); !strings.Contains(body, "unbekannte Dokumentart") {
		t.Error("unbekannte Art angenommen")
	}

	// Projektseite: Finanzen, Budget, Dokumente
	_, body = c.get(fmt.Sprintf("/projects/%d", p.ID))
	for _, want := range []string{"Konzept", "Workshop", "Druckerei", "Zeiten abrechnen", "von 12:30 Std.", "Ausgabe-Beleg", "100,00"} {
		if !strings.Contains(body, want) {
			t.Errorf("Projektseite ohne %q", want)
		}
	}
	// Löschen mit Inhalt abgelehnt
	if _, body, _ := c.post(fmt.Sprintf("/projects/%d/delete", p.ID), nil); !strings.Contains(flashOf(body), "abgeschlossen") {
		t.Errorf("Löschen: %s", flashOf(body))
	}
	// abgeschlossene Projekte: nicht in der Standardliste, aber in „alle“
	form.Set("status", "done")
	c.post(fmt.Sprintf("/projects/%d", p.ID), form)
	if _, body := c.get("/projects"); strings.Contains(body, "Relaunch") {
		t.Error("abgeschlossenes Projekt in der Standardliste")
	}
	if _, body := c.get("/projects?status=all"); !strings.Contains(body, "Relaunch") {
		t.Error("abgeschlossenes Projekt fehlt unter „alle“")
	}
}

// Rücksprungziele nur innerhalb der Anwendung.
func TestBackTo(t *testing.T) {
	for in, want := range map[string]string{"/projects/1": "/projects/1", "//evil.example": "/times", "https://evil.example": "/times", "": "/times", "/x\\y": "/times"} {
		r := httptest.NewRequest("POST", "/", nil)
		r.Form = url.Values{"back": {in}}
		if got := backTo(r, "/times"); got != want {
			t.Errorf("backTo(%q) = %q", in, got)
		}
	}
}
