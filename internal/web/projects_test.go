package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"billbird/internal/auth"
	billmail "billbird/internal/mail"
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
	for _, want := range []string{"Konzept", "Workshop", "Druckerei", "Abrechnen", "von 12:30 Std.", "Ausgabe-Beleg", "100,00"} {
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

// projectWithTimes legt Kunde, Projekt (85,00 €/h, Takt 15) und zwei Einträge an (50 und 20 min).
func projectWithTimes(t *testing.T, st *store.Store) (*store.Project, *store.Customer) {
	t.Helper()
	cust := &store.Customer{Name: "Muster AG", Street: "Weg 1", Zip: "10115", City: "Berlin", Country: "DE", Email: "kunde@muster.example"}
	if err := st.CreateCustomer(cust); err != nil {
		t.Fatal(err)
	}
	p := &store.Project{Name: "Relaunch", CustomerID: cust.ID, Status: "active", HourlyRateCents: 8500, IncrementMinutes: 15}
	if err := st.SaveProject(p); err != nil {
		t.Fatal(err)
	}
	for _, e := range []store.TimeEntry{{Date: "2026-12-01", Minutes: 50, Note: "Workshop; Planung", Billable: true}, {Date: "2026-12-02", Minutes: 20, Note: "=Formel", Billable: false}} {
		e.ProjectID = p.ID
		if err := st.SaveTimeEntry(&e); err != nil {
			t.Fatal(err)
		}
	}
	return p, cust
}

// Stundennachweis: Vorschau beim Entwurf, beim Festschreiben gespeichert, als Anhang versendet, im Portal abrufbar.
func TestFlowTimesheet(t *testing.T) {
	port, mails := fakeSMTP(t)
	st, c := setupWith(t, func(cfg *Config) {
		cfg.Mail = billmail.Config{Host: "127.0.0.1", Port: port, From: "rechnung@test.example", Mode: "none"}
	})
	login(t, c)
	p, cust := projectWithTimes(t, st)
	all, _ := st.TimeEntries(store.TimeFilter{ProjectID: p.ID})
	var billable int64
	for _, e := range all {
		if e.Billable {
			billable = e.ID
		}
	}
	_, body, path := c.post(fmt.Sprintf("/projects/%d/bill", p.ID), url.Values{"entry": {fmt.Sprint(billable)}, "group": {"entry"}})
	var id int64
	fmt.Sscanf(path, "/invoices/%d", &id)
	if id == 0 || !strings.Contains(body, "Stundennachweis-Vorschau") {
		t.Fatalf("Entwurf: %s %s", path, flashOf(body))
	}
	resp, err := c.c.Get(c.base + fmt.Sprintf("/invoices/%d/stundennachweis", id))
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/pdf" {
		t.Fatalf("Vorschau: %v %v", err, resp.Status)
	}
	resp.Body.Close()
	c.post(fmt.Sprintf("/invoices/%d/finalize", id), nil)
	inv, _ := st.Invoice(id)
	if inv.IsDraft() {
		t.Fatal("nicht festgeschrieben")
	}
	stored, err := st.TimesheetPDF(id)
	if err != nil || !bytes.HasPrefix(stored, []byte("%PDF-")) {
		t.Fatalf("nicht gespeichert: %v", err)
	}
	if _, body := c.get(fmt.Sprintf("/invoices/%d", id)); !strings.Contains(body, fmt.Sprintf(`href="/invoices/%d/stundennachweis"`, id)) {
		t.Error("Knopf Stundennachweis fehlt")
	}
	resp, _ = c.c.Get(c.base + fmt.Sprintf("/invoices/%d/stundennachweis", id))
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(got, stored) {
		t.Error("ausgeliefert ≠ gespeichert")
	}
	// Rechnung ohne Zeiten: 404
	other := portalInvoice(t, c, fmt.Sprint(cust.ID))
	if code, _ := c.get(fmt.Sprintf("/invoices/%d/stundennachweis", other)); code != 404 {
		t.Errorf("ohne Zeiten: %d", code)
	}
	// Versand: drei Anhänge
	c.get(fmt.Sprintf("/invoices/%d", id))
	if _, body, _ := c.post(fmt.Sprintf("/invoices/%d/send", id), url.Values{"to": {"kunde@muster.example"}, "subject": {"Rechnung"}, "body": {"Hallo"}}); !strings.Contains(flashOf(body), "versendet") {
		t.Fatalf("Versand: %s", flashOf(body))
	}
	raw := <-mails
	for _, want := range []string{inv.Number + ".pdf", inv.Number + ".xml", "Stundennachweis-" + inv.Number + ".pdf"} {
		if !strings.Contains(raw, want) {
			t.Errorf("Anhang %s fehlt", want)
		}
	}
	// Portal
	_, body, _ = c.post("/portal/links", url.Values{"kind": {"customer"}, "id": {fmt.Sprint(cust.ID)}})
	link := portalURLRe.FindString(body)
	token := link[strings.LastIndex(link, "/")+1:]
	_, page := anon(t, c.base+"/p/"+token)
	if !strings.Contains(page, fmt.Sprintf("/p/%s/rechnung/%d/stundennachweis", token, id)) || strings.Contains(page, fmt.Sprintf("/rechnung/%d/stundennachweis", other)) {
		t.Error("Portal: Link zum Stundennachweis")
	}
	r, data := anon(t, c.base+fmt.Sprintf("/p/%s/rechnung/%d/stundennachweis", token, id))
	if r.StatusCode != 200 || data != string(stored) {
		t.Errorf("Portal-Download: %d", r.StatusCode)
	}
	if r, _ := anon(t, c.base+fmt.Sprintf("/p/%s/rechnung/%d/stundennachweis", token, other)); r.StatusCode != 404 {
		t.Errorf("Portal ohne Nachweis: %d", r.StatusCode)
	}
}

func TestTimesCSV(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	p, _ := projectWithTimes(t, st)
	code, body := c.get(fmt.Sprintf("/times/export.csv?von=2026-12-01&bis=2026-12-31&projekt=%d", p.ID))
	want := "\ufeffDatum;Projekt;Kunde;Aufgabe;Kommentar;Dauer (h:mm);Minuten;Stunden;Abrechenbar;Berechnet (Minuten, nach Takt);Rechnung\n" +
		"2026-12-01;Relaunch;Muster AG;;Workshop; Planung;0:50;50;0,833;ja;60;\n" +
		"2026-12-02;Relaunch;Muster AG;;'=Formel;0:20;20;0,333;nein;;\n"
	want = strings.Replace(want, "Workshop; Planung", `"Workshop; Planung"`, 1)
	if code != 200 || body != want {
		t.Errorf("CSV:\n%q\nwant\n%q", body, want)
	}
	if _, body := c.get("/times/export.csv?von=2026-12-02"); strings.Count(body, "\n") != 2 {
		t.Errorf("ab 02.12.: %q", body)
	}
	for _, q := range []string{"von=2026-13-01", "von=2026-12-31&bis=2026-12-01"} {
		if code, _ := c.get("/times/export.csv?" + q); code != 400 {
			t.Errorf("%s: %d", q, code)
		}
	}
}

func apiDo(t *testing.T, c *client, tok, method, path, body string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, c.base+path, strings.NewReader(body))
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestAPIProjects(t *testing.T) {
	st, c := setup(t)
	tok := "erp_" + auth.RandomToken(32)
	st.CreateAPIToken("test", hashToken(tok))
	if code, _ := apiDo(t, c, "", "GET", "/api/v1/projects", ""); code != 401 {
		t.Errorf("ohne Token: %d", code)
	}
	if code, out := apiDo(t, c, tok, "POST", "/api/v1/projects", `{"name":"API-Projekt","hourly_rate_cents":9000,"increment_minutes":7}`); code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "Abrechnungstakt") {
		t.Errorf("Takt 7: %d %v", code, out)
	}
	if code, _ := apiDo(t, c, tok, "POST", "/api/v1/projects", `{"name":"X","rate":1}`); code != 400 {
		t.Errorf("unbekanntes Feld: %d", code)
	}
	code, out := apiDo(t, c, tok, "POST", "/api/v1/projects", `{"name":"API-Projekt","hourly_rate_cents":9000,"increment_minutes":15}`)
	if code != 201 || out["status"] != "active" || out["hourly_rate_cents"].(float64) != 9000 {
		t.Fatalf("anlegen: %d %v", code, out)
	}
	pid := int64(out["id"].(float64))
	times := fmt.Sprintf("/api/v1/projects/%d/times", pid)
	code, out = apiDo(t, c, tok, "POST", times, `{"date":"2026-12-03","minutes":50,"note":"Ticket 12","external_ref":"tick-12"}`)
	if code != 201 || out["billable"] != true || out["minutes"].(float64) != 50 {
		t.Fatalf("Zeit: %d %v", code, out)
	}
	// wiederholt: vorhandener Eintrag, kein zweiter
	code, out = apiDo(t, c, tok, "POST", times, `{"date":"2026-12-03","minutes":50,"note":"Ticket 12","external_ref":"tick-12"}`)
	if code != 200 || out["existing"] != true {
		t.Errorf("wiederholt: %d %v", code, out)
	}
	apiDo(t, c, tok, "POST", times, `{"date":"2026-12-04","minutes":30,"billable":false}`)
	for name, body := range map[string]string{
		"Dauer":       `{"date":"2026-12-03","minutes":0}`,
		"24 Stunden":  `{"date":"2026-12-03","minutes":1441}`,
		"YYYY-MM-DD":  `{"date":"03.12.2026","minutes":10}`,
		"JSON":        `{"date":"2026-12-03","minutes":"10"}`,
		"Projekt ...": `{"date":"2026-12-03","minutes":10,"task_id":99}`,
	} {
		if code, out := apiDo(t, c, tok, "POST", times, body); code != 400 {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	// external_ref aus anderem Projekt
	_, out2 := apiDo(t, c, tok, "POST", "/api/v1/projects", `{"name":"Zweites"}`)
	if code, _ := apiDo(t, c, tok, "POST", fmt.Sprintf("/api/v1/projects/%d/times", int64(out2["id"].(float64))), `{"minutes":5,"external_ref":"tick-12"}`); code != 409 {
		t.Errorf("fremde external_ref: %d", code)
	}
	code, out = apiDo(t, c, tok, "GET", times+"?unbilled=true", "")
	if list := out["times"].([]any); code != 200 || len(list) != 2 || list[0].(map[string]any)["date"] != "2026-12-03" {
		t.Errorf("Liste: %d %v", code, out)
	}
	code, out = apiDo(t, c, tok, "GET", fmt.Sprintf("/api/v1/projects/%d", pid), "")
	// 50 min → 60 min (Takt 15) × 90,00 = 90,00
	fin := out["finance"].(map[string]any)
	if code != 200 || out["minutes"].(float64) != 80 || out["unbilled_minutes"].(float64) != 50 || fin["unbilled_billed_minutes"].(float64) != 60 || fin["unbilled_cents"].(float64) != 9000 {
		t.Errorf("Projekt: %d %v", code, out)
	}
	if code, out := apiDo(t, c, tok, "GET", "/api/v1/projects?status=all", ""); code != 200 || len(out["projects"].([]any)) != 2 {
		t.Errorf("alle Projekte: %d %v", code, out)
	}
	if code, _ := apiDo(t, c, tok, "GET", "/api/v1/projects?status=x", ""); code != 400 {
		t.Errorf("Status x: %d", code)
	}
	if code, _ := apiDo(t, c, tok, "GET", "/api/v1/projects/999", ""); code != 404 {
		t.Errorf("unbekannt: %d", code)
	}
}

// Beleg von der Belegseite an einen Kunden weiterberechnen.
func TestFlowReceiptRebill(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	p, cust := projectWithTimes(t, st)
	r := &store.Receipt{Kind: "expense", Date: "2026-12-01", Supplier: "Druckerei", Description: "Flyer", Category: "sonstige", NetCents: 20000, TaxCents: 3800, GrossCents: 23800}
	st.SaveReceipt(r)
	st.SetDocProject("receipt", r.ID, p.ID)
	back := fmt.Sprintf("/receipts/%d", r.ID)
	if _, body := c.get(back); !strings.Contains(body, "/rebill") {
		t.Fatal("Formular fehlt")
	}
	if _, body, _ := c.post(back+"/rebill", url.Values{"customer_id": {fmt.Sprint(cust.ID)}, "markup": {"150"}}); !strings.Contains(flashOf(body), "Aufschlag") {
		t.Errorf("Aufschlag 150: %s", flashOf(body))
	}
	_, body, path := c.post(back+"/rebill", url.Values{"customer_id": {fmt.Sprint(cust.ID)}, "markup": {"7,5"}})
	if !strings.Contains(flashOf(body), "Rechnungsentwurf mit Beleg") {
		t.Fatalf("weiterberechnen: %s", flashOf(body))
	}
	var id int64
	fmt.Sscanf(path, "/invoices/%d", &id)
	inv, _ := st.Invoice(id)
	// 200,00 + 7,5 % = 215,00 netto, 19 % = 40,85, brutto 255,85
	if inv.NetCents != 21500 || inv.GrossCents != 25585 || st.DocProject("invoice", id) != p.ID {
		t.Errorf("Entwurf: %d/%d Projekt %d", inv.NetCents, inv.GrossCents, st.DocProject("invoice", id))
	}
	if _, body := c.get(back); !strings.Contains(body, "Weiterberechnet mit") || strings.Contains(body, "/rebill") {
		t.Error("Belegseite nach Weiterberechnung")
	}
	if _, body, _ := c.post(back+"/rebill", url.Values{"customer_id": {fmt.Sprint(cust.ID)}}); !strings.Contains(flashOf(body), "schon weiterberechnet") {
		t.Errorf("doppelt: %s", flashOf(body))
	}
	// Projekt-Abrechnung mit Beleg nach Löschen des Entwurfs
	c.post(fmt.Sprintf("/invoices/%d/delete", id), nil)
	if _, body := c.get(fmt.Sprintf("/projects/%d/bill", p.ID)); !strings.Contains(body, "Belege weiterberechnen") || !strings.Contains(body, "Druckerei") {
		t.Error("Beleg fehlt auf der Abrechnungsseite")
	}
	_, body, _ = c.post(fmt.Sprintf("/projects/%d/bill", p.ID), url.Values{"receipt": {fmt.Sprint(r.ID)}})
	if !strings.Contains(flashOf(body), "0 Zeiteintrag/-einträgen und 1 Beleg") {
		t.Errorf("Projekt nur Beleg: %s", flashOf(body))
	}
}

func TestTimesReportPage(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	projectWithTimes(t, st) // 01.12.2026: 50 min abrechenbar, 02.12.2026: 20 min nicht abrechenbar
	_, body := c.get("/times/report?jahr=2026")
	for _, want := range []string{"Zeiten 2026", "Relaunch", "1:10", "jahr=2026&amp;monat=12", "?jahr=2025", "davon abrechenbar 0:50"} {
		if !strings.Contains(body, want) {
			t.Errorf("Jahr ohne %q", want)
		}
	}
	_, body = c.get("/times/report?jahr=2026&monat=12")
	for _, want := range []string{"Zeiten Dezember 2026", "<td class=\"num\">1:10</td><td class=\"num\">0:50</td><td class=\"num\">0:00</td>", "?jahr=2027&monat=1", "von=2026-12-01&amp;bis=2026-12-31"} {
		if !strings.Contains(body, strings.ReplaceAll(want, "?jahr=2027&monat=1", "?jahr=2027&amp;monat=1")) {
			t.Errorf("Monat ohne %q", want)
		}
	}
	if _, body := c.get("/times/report?jahr=2026&monat=1"); !strings.Contains(body, "Keine Zeiten im Zeitraum 01.01.2026 – 31.01.2026") {
		t.Error("leerer Monat")
	}
	for _, q := range []string{"jahr=abc", "jahr=2026&monat=13"} {
		if code, _ := c.get("/times/report?" + q); code != 400 {
			t.Errorf("%s: %d", q, code)
		}
	}
}
