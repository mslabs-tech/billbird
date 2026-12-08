package web

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"billbird/internal/auth"
	"billbird/internal/store"
)

func newInvoice(t *testing.T, c *client, extra url.Values) string {
	t.Helper()
	c.get("/invoices/new")
	f := url.Values{"customer_id": {"1"}, "item_desc": {"Beratung"}, "item_qty": {"3"}, "item_unit": {"Std."}, "item_price": {"99,99"}, "item_rate": {"19"}}
	for k, v := range extra {
		f[k] = v
	}
	code, body, path := c.post("/invoices", f)
	if code != 200 {
		t.Fatalf("Entwurf: %d %s", code, body)
	}
	return path
}

func multipartPost(t *testing.T, c *client, path string, fields map[string]string, fileName string, data []byte) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.WriteField("csrf", c.csrf)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	if fileName != "" {
		fw, _ := mw.CreateFormFile("file", fileName)
		fw.Write(data)
	}
	mw.Close()
	req, _ := http.NewRequest("POST", c.base+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", c.base)
	resp, err := c.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if m := csrfRe.FindSubmatch(b); m != nil {
		c.csrf = string(m[1])
	}
	return resp.StatusCode, resp.Request.URL.Path
}

// Rechnungsabläufe über die Oberfläche: Eingabefehler, Löschen, Kopieren, Export.
func TestFlowInvoices(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.post("/customers", url.Values{"name": {"Kunde AG"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})

	// 3 × 99,99 = 299,97; USt 19 % = 56,9943 → 56,99; brutto 356,96
	path := newInvoice(t, c, nil)
	inv, _ := st.Invoice(1)
	if path != "/invoices/1" || inv.NetCents != 29997 || inv.TaxCents != 5699 || inv.GrossCents != 35696 {
		t.Fatalf("Entwurf %s: %d/%d/%d", path, inv.NetCents, inv.TaxCents, inv.GrossCents)
	}

	// Eingabefehler: nichts wird gespeichert
	for name, f := range map[string]url.Values{
		"mehrdeutige Menge": {"item_qty": {"1.234"}},
		"Preis zu genau":    {"item_price": {"99,995"}},
		"Preis zu groß":     {"item_price": {"99999999999"}},
		"Satz unsinnig":     {"item_rate": {"150"}},
		"Text als Preis":    {"item_price": {"abc"}},
	} {
		c.get("/invoices/1")
		base := url.Values{"customer_id": {"1"}, "item_desc": {"Beratung"}, "item_qty": {"3"}, "item_unit": {"Std."}, "item_price": {"99,99"}, "item_rate": {"19"}}
		for k, v := range f {
			base[k] = v
		}
		code, body, _ := c.post("/invoices/1", base)
		// Formular bleibt mit Meldung stehen, Eingaben gehen nicht verloren
		if code != 200 || !strings.Contains(body, `class="flash error"`) || !strings.Contains(body, "Beratung") {
			t.Errorf("%s: %d ohne Fehlermeldung", name, code)
		}
		if got, _ := st.Invoice(1); got.GrossCents != 35696 {
			t.Errorf("%s: gespeichert %d", name, got.GrossCents)
		}
	}

	// Kopie eines Entwurfs, dann Entwurf löschen
	c.get("/invoices/1")
	if _, _, path := c.post("/invoices/1/copy", nil); path != "/invoices/2" {
		t.Fatalf("Kopie: %s", path)
	}
	cp, _ := st.Invoice(2)
	if cp.GrossCents != 35696 || len(cp.Items) != 1 || !cp.IsDraft() {
		t.Errorf("Kopie: %+v", cp)
	}
	c.get("/invoices/2")
	if _, _, path := c.post("/invoices/2/delete", nil); path != "/invoices" {
		t.Errorf("Löschen: %s", path)
	}
	if _, err := st.Invoice(2); err == nil {
		t.Error("Entwurf nicht gelöscht")
	}

	// XML gibt es erst nach dem Festschreiben
	if code, _ := c.get("/invoices/1/xml"); code != 400 {
		t.Errorf("XML für Entwurf: %d", code)
	}
	c.get("/invoices/1")
	c.post("/invoices/1/finalize", nil)
	inv, _ = st.Invoice(1)
	code, x := c.get("/invoices/1/xml")
	if code != 200 || !strings.Contains(x, "<ram:GrandTotalAmount>356.96</ram:GrandTotalAmount>") || !strings.Contains(x, "<ram:ID>"+inv.Number+"</ram:ID>") {
		t.Errorf("XML %d", code)
	}
	// festgeschrieben: löschen und bearbeiten verboten
	c.get("/invoices/1")
	if code, _, _ := c.post("/invoices/1/delete", nil); code != 400 {
		t.Errorf("Löschen festgeschrieben: %d", code)
	}
	if code, _, _ := c.post("/invoices/1", url.Values{"customer_id": {"1"}, "item_desc": {"X"}, "item_qty": {"1"}, "item_price": {"1"}, "item_rate": {"19"}}); code < 400 {
		t.Errorf("Bearbeiten festgeschrieben: %d", code)
	}
	if got, _ := st.Invoice(1); got.GrossCents != 35696 {
		t.Error("festgeschriebene Rechnung verändert")
	}

	// Kopie einer Stornorechnung ergibt wieder positive Mengen
	c.get("/invoices/1")
	_, _, stornoPath := c.post("/invoices/1/cancel", nil)
	c.get(stornoPath)
	_, _, path = c.post(stornoPath+"/copy", nil)
	c.get(path)
	cp2, _ := st.Invoice(pathIDOf(path))
	if cp2 == nil || cp2.GrossCents != 35696 || cp2.Kind != "invoice" || !cp2.IsDraft() {
		t.Errorf("Kopie der Stornorechnung: %s %+v", path, cp2)
	}

	// CSV-Export enthält nur festgeschriebene Rechnungen mit korrekten Beträgen
	code, csv := c.get("/invoices/export.csv")
	if code != 200 || !strings.Contains(csv, inv.Number) || !strings.Contains(csv, "356,96") || !strings.Contains(csv, "-356,96") {
		t.Errorf("CSV-Export %d:\n%s", code, csv)
	}
	if strings.Count(csv, "\n") != 3 { // Kopfzeile + Rechnung + Storno
		t.Errorf("CSV-Zeilen: %d\n%s", strings.Count(csv, "\n"), csv)
	}
}

// Kleinunternehmer-Umstellung: bestehende Entwürfe passen nicht mehr und werden beim Festschreiben abgewiesen.
func TestFlowSmallBusinessSwitch(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.post("/customers", url.Values{"name": {"Kunde AG"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	newInvoice(t, c, nil)
	set, _ := st.Settings()
	set.SmallBusiness = true
	st.SaveSettings(set)
	c.get("/invoices/1")
	c.post("/invoices/1/finalize", nil)
	if inv, _ := st.Invoice(1); !inv.IsDraft() {
		t.Fatal("Entwurf mit falscher Besteuerung festgeschrieben")
	}
	// erneut speichern übernimmt die Einstellung: keine Steuer mehr
	c.get("/invoices/1")
	c.post("/invoices/1", url.Values{"customer_id": {"1"}, "item_desc": {"Beratung"}, "item_qty": {"3"}, "item_price": {"99,99"}, "item_rate": {"19"}})
	c.get("/invoices/1")
	c.post("/invoices/1/finalize", nil)
	inv, _ := st.Invoice(1)
	if inv.IsDraft() || !inv.SmallBusiness || inv.TaxCents != 0 || inv.GrossCents != 29997 {
		t.Fatalf("Kleinunternehmer-Rechnung: draft=%v small=%v %d/%d", inv.IsDraft(), inv.SmallBusiness, inv.TaxCents, inv.GrossCents)
	}
	_, x, _ := st.Documents(1)
	if !bytes.Contains(x, []byte("<ram:CategoryCode>E</ram:CategoryCode>")) {
		t.Error("XML ohne Kategorie E")
	}
}

// Belege: Eingabeprüfung, Dateien, Bankzuordnung und Lösen der Zuordnung.
func TestFlowReceiptsAndBank(t *testing.T) {
	st, c := setup(t)
	login(t, c)

	c.get("/receipts/new")
	bad := url.Values{"kind": {"expense"}, "date": {"2026-03-01"}, "supplier": {"Hoster"}, "category": {"software"}, "gross": {"119,00"}, "rate": {"19"}, "tax": {"200"}}
	if code, body, _ := c.post("/receipts", bad); code == 303 || !strings.Contains(body, "Hoster") {
		t.Errorf("Steuer > Brutto akzeptiert: %d", code)
	}
	if rs, _ := st.Receipts(store.ReceiptFilter{Limit: -1}); len(rs) != 0 {
		t.Fatalf("ungültiger Beleg gespeichert: %d", len(rs))
	}
	// 119,00 brutto zu 19 % → 19,00 Steuer, 100,00 netto
	good := url.Values{"kind": {"expense"}, "date": {"2026-03-01"}, "supplier": {"Hoster"}, "category": {"software"}, "gross": {"119,00"}, "rate": {"19"}}
	c.get("/receipts/new")
	c.post("/receipts", good)
	rc, err := st.Receipt(1)
	if err != nil || rc.GrossCents != 11900 || rc.TaxCents != 1900 || rc.NetCents != 10000 || rc.Number != "B-2026-0001" || rc.PaidAt != "" {
		t.Fatalf("Beleg: %v %+v", err, rc)
	}

	// Dateien: PDF ja, HTML nein; Abruf mit nosniff
	c.get("/receipts/1")
	pdf := []byte("%PDF-1.4\n%test\n")
	if code, _ := multipartPost(t, c, "/receipts/1/files", nil, "rechnung.pdf", pdf); code != 200 {
		t.Fatalf("Upload %d", code)
	}
	multipartPost(t, c, "/receipts/1/files", nil, "boese.html", []byte("<html><script>alert(1)</script></html>"))
	rc, _ = st.Receipt(1)
	if len(rc.Files) != 1 || rc.Files[0].Mime != "application/pdf" {
		t.Fatalf("Dateien: %+v", rc.Files)
	}
	resp, _ := c.c.Get(c.base + "/receipts/files/" + itoa64(rc.Files[0].ID))
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Equal(body, pdf) || resp.Header.Get("Content-Type") != "application/pdf" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("Datei: %d %q %q", resp.StatusCode, resp.Header.Get("Content-Type"), resp.Header.Get("X-Content-Type-Options"))
	}

	// Bankbuchung zuordnen → Beleg bezahlt; Zuordnung lösen → wieder offen
	c.get("/bank")
	upload(t, c, "Buchungstag;Wert;Begünstigter / Auftraggeber;Verwendungszweck;IBAN / Kontonummer;Betrag;Währung\n"+
		"05.03.2026;05.03.2026;Hoster GmbH;Server März;DE00;-119,00;EUR\n")
	txs, _ := st.Transactions("", 0, 10)
	if len(txs) != 1 || txs[0].AmountCents != -11900 {
		t.Fatalf("Buchungen: %+v", txs)
	}
	txID := itoa64(txs[0].ID)
	if tx, _ := st.Transaction(txs[0].ID); tx.ReceiptID == 0 {
		c.get("/bank?status=new&dir=out")
		c.post("/bank/"+txID+"/assign-receipt", url.Values{"receipt_id": {"1"}})
	}
	rc, _ = st.Receipt(1)
	if rc.PaidAt != "2026-03-05" || rc.PaymentMethod != "bank" {
		t.Fatalf("Beleg nach Zuordnung: %q %q", rc.PaidAt, rc.PaymentMethod)
	}
	e, _ := st.EUR("2026", false)
	if e.ExpenseTotal != 11900 { // 100 Software + 19 Vorsteuer
		t.Errorf("EÜR-Ausgaben %d", e.ExpenseTotal)
	}
	c.get("/bank")
	c.post("/bank/"+txID+"/status", url.Values{"status": {"ignored"}})
	if rc, _ = st.Receipt(1); rc.PaidAt != "" {
		t.Errorf("Beleg nach Lösen noch bezahlt: %q", rc.PaidAt)
	}
	if code, _, _ := c.post("/bank/"+txID+"/status", url.Values{"status": {"matched"}}); code != 400 {
		t.Errorf("ungültiger Status: %d", code)
	}

	// Datei und Beleg löschen
	c.get("/receipts/1")
	c.post("/receipts/files/"+itoa64(rc.Files[0].ID)+"/delete", nil)
	if rc, _ = st.Receipt(1); len(rc.Files) != 0 {
		t.Error("Datei nicht gelöscht")
	}
	c.get("/receipts/1")
	c.post("/receipts/1/delete", nil)
	if _, err := st.Receipt(1); err == nil {
		t.Error("Beleg nicht gelöscht")
	}
}

// 10-Tage-Regel über die Oberfläche: Auswahl nur im Fenster, EÜR rechnet entsprechend.
func TestFlowTenDayRule(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.get("/receipts/new")
	c.post("/receipts", url.Values{"kind": {"expense"}, "date": {"2027-01-08"}, "supplier": {"Finanzamt"}, "category": {"ust_zahlung"},
		"gross": {"300"}, "rate": {"0"}, "paid_at": {"2027-01-08"}, "eur_year": {"2026"}})
	rc, err := st.Receipt(1)
	if err != nil || rc.EURYear != "2026" {
		t.Fatalf("EÜR-Jahr: %v %+v", err, rc)
	}
	if _, body := c.get("/receipts/1"); !strings.Contains(body, `name="eur_year"`) {
		t.Error("Auswahl fehlt im Fenster")
	}
	if _, body := c.get("/reports/euer?jahr=2026"); !strings.Contains(body, "10-Tage-Regel") || !strings.Contains(body, "300,00") {
		t.Error("EÜR 2026 ohne zugeordnete Zahlung")
	}
	// außerhalb des Fensters wird die Auswahl verworfen
	c.get("/receipts/1")
	c.post("/receipts/1", url.Values{"kind": {"expense"}, "date": {"2027-01-08"}, "supplier": {"Finanzamt"}, "category": {"ust_zahlung"},
		"gross": {"300"}, "rate": {"0"}, "paid_at": {"2027-01-15"}, "eur_year": {"2026"}})
	if rc, _ = st.Receipt(1); rc.EURYear != "" || rc.PaidAt != "2027-01-15" {
		t.Errorf("außerhalb des Fensters: %q %q", rc.EURYear, rc.PaidAt)
	}
	if _, body := c.get("/receipts/1"); strings.Contains(body, `name="eur_year"`) {
		t.Error("Auswahl außerhalb des Fensters angezeigt")
	}
}

// API: Lesen, PDF, Zahlung und Eingabeprüfung.
func TestFlowAPI(t *testing.T) {
	st, c := setup(t)
	tok := "erp_" + auth.RandomToken(32)
	st.CreateAPIToken("test", hashToken(tok))
	call := func(method, path, body string) (int, []byte) {
		req, _ := http.NewRequest(method, c.base+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	inv := func(items string) string {
		return `{"customer":{"name":"API Kunde"},"items":[` + items + `],"finalize":true}`
	}
	for name, items := range map[string]string{
		"Menge als Text":    `{"description":"x","quantity":"viel","unit_price_cents":100,"tax_rate":19}`,
		"Menge zu genau":    `{"description":"x","quantity":1.0005,"unit_price_cents":100,"tax_rate":19}`,
		"Satz negativ":      `{"description":"x","quantity":1,"unit_price_cents":100,"tax_rate":-7}`,
		"Preis zu groß":     `{"description":"x","quantity":1,"unit_price_cents":100000000000,"tax_rate":19}`,
		"ohne Beschreibung": `{"description":"","quantity":1,"unit_price_cents":100,"tax_rate":19}`,
		"Rabatt > 100":      `{"description":"x","quantity":1,"unit_price_cents":100,"tax_rate":19,"discount":100.01}`,
		"Rabatt zu genau":   `{"description":"x","quantity":1,"unit_price_cents":100,"tax_rate":19,"discount":2.125}`,
	} {
		if code, b := call("POST", "/api/v1/invoices", inv(items)); code != 400 {
			t.Errorf("%s: %d %s", name, code, b)
		}
	}
	if list, _ := st.Invoices(store.InvoiceFilter{}); len(list) != 0 {
		t.Fatalf("ungültige Rechnungen angelegt: %d", len(list))
	}
	// 2,5 × 33,33 = 83,325 → 83,33 netto (kaufmännisch), 7 % = 5,8331 → 5,83; brutto 89,16
	code, b := call("POST", "/api/v1/invoices", inv(`{"description":"Buch","quantity":2.5,"unit_price_cents":3333,"tax_rate":7}`))
	var out map[string]any
	json.Unmarshal(b, &out)
	if code != 201 || out["net_cents"].(float64) != 8333 || out["tax_cents"].(float64) != 583 || out["gross_cents"].(float64) != 8916 {
		t.Fatalf("Anlegen: %d %s", code, b)
	}
	id := itoa64(int64(out["id"].(float64)))
	if code, b := call("GET", "/api/v1/invoices/"+id, ""); code != 200 || !bytes.Contains(b, []byte(`"status":"open"`)) {
		t.Errorf("Lesen: %d %s", code, b)
	}
	if code, b := call("GET", "/api/v1/invoices/"+id+"/pdf", ""); code != 200 || !bytes.HasPrefix(b, []byte("%PDF")) {
		t.Errorf("PDF: %d", code)
	}
	if code, _ := call("POST", "/api/v1/invoices/"+id+"/paid", `{"paid_at":"07.12.2026"}`); code != 400 {
		t.Errorf("deutsches Datum akzeptiert: %d", code)
	}
	if code, b := call("POST", "/api/v1/invoices/"+id+"/paid", `{"paid_at":"2026-12-07"}`); code != 200 || !bytes.Contains(b, []byte(`"status":"paid"`)) {
		t.Errorf("bezahlt: %d %s", code, b)
	}
	if code, _ := call("GET", "/api/v1/invoices/999", ""); code != 404 {
		t.Errorf("unbekannte Rechnung: %d", code)
	}
}

// Einstellungen: Pflichtangaben werden geprüft, Kleinunternehmer lässt sich umschalten.
func TestFlowSettings(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	_, page := c.get("/settings")
	form := url.Values{}
	for _, m := range inputRe.FindAllStringSubmatch(page, -1) {
		form.Set(m[1], m[2])
	}
	form.Set("small_business", "1")
	form.Set("company_name", "Neue Firma")
	if code, _, _ := c.post("/settings", form); code != 200 {
		t.Fatalf("Speichern: %d", code)
	}
	set, _ := st.Settings()
	if !set.SmallBusiness || set.CompanyName != "Neue Firma" || set.TaxNumber != "123/456/78901" {
		t.Errorf("Einstellungen: %v %q %q", set.SmallBusiness, set.CompanyName, set.TaxNumber)
	}
	c.get("/settings")
	form.Del("small_business")
	form.Set("iban", "DE00 1234")
	c.post("/settings", form)
	if set, _ = st.Settings(); set.IBAN != "DE02120300000000202051" || !set.SmallBusiness {
		t.Errorf("ungültige IBAN gespeichert: %q (small=%v)", set.IBAN, set.SmallBusiness)
	}
}

// Einstellungen in Reitern: ein Formular für alle Felder mit genau einem Speichern-Knopf; Logo und Testmail sind
// eigene Formulare (mit CSRF) und gehören nicht zum Einstellungsformular.
func TestSettingsLayout(t *testing.T) {
	_, c := setup(t)
	login(t, c)
	_, page := c.get("/settings")
	for _, id := range []string{"firma", "steuer", "bank", "rechnungen", "email", "angebote", "mahnwesen", "buchhaltung"} {
		if !strings.Contains(page, `<a href="#`+id+`">`) || !strings.Contains(page, `id="`+id+`" data-panel`) {
			t.Errorf("Reiter %q fehlt", id)
		}
	}
	start := strings.Index(page, `id="settings-form"`)
	end := strings.Index(page[start:], "</form>") + start
	main := page[start:end]
	if n := strings.Count(main, "<button class=\"primary\">"); n != 1 {
		t.Errorf("Speichern-Knöpfe im Formular: %d", n)
	}
	if strings.Contains(main, "<form") {
		t.Error("verschachteltes Formular")
	}
	if !strings.Contains(main, `name="file" accept="image/png,image/jpeg,image/gif" required form="logo-upload"`) {
		t.Error("Logo-Feld gehört nicht zum Upload-Formular")
	}
	rest := page[end:]
	if !strings.Contains(rest, `action="/settings/logo" enctype="multipart/form-data" id="logo-upload">
  <input type="hidden" name="csrf"`) {
		t.Error("Upload-Formular ohne CSRF")
	}
}

var inputRe = regexp.MustCompile(`<input[^>]*name="([a-z_]+)"[^>]*value="([^"]*)"`)

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

func pathIDOf(p string) int64 {
	n, _ := strconv.ParseInt(p[strings.LastIndex(p, "/")+1:], 10, 64)
	return n
}

// Storno einer bezahlten Rechnung: offen bis zur Erstattung, Rückzahlung über die Bank zuordnen.
func TestFlowRefund(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.post("/customers", url.Values{"name": {"Kunde AG"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	newInvoice(t, c, nil) // 356,96 €
	c.get("/invoices/1")
	c.post("/invoices/1/finalize", nil)
	c.get("/invoices/1")
	c.post("/invoices/1/paid", url.Values{"paid": {"1"}, "paid_at": {"2026-03-02"}})
	c.get("/invoices/1")
	_, body, stornoPath := c.post("/invoices/1/cancel", nil)
	sto, _ := st.Invoice(pathIDOf(stornoPath))
	if sto == nil || !sto.RefundPending() || !strings.Contains(body, "Erstattung offen") || !strings.Contains(body, "Als erstattet markieren") {
		t.Fatalf("Storno %s: %+v", stornoPath, sto)
	}

	c.get("/bank")
	upload(t, c, "Buchungstag;Wert;Begünstigter / Auftraggeber;Verwendungszweck;IBAN / Kontonummer;Betrag;Währung\n"+
		"10.03.2026;10.03.2026;Kunde AG;Gutschrift;DE00;100,00;EUR\n"+
		"20.03.2026;20.03.2026;Kunde AG;Erstattung "+sto.Number+";DE00;-356,96;EUR\n")
	txs, _ := st.Transactions("", 0, 10)
	var in, out int64
	for _, tx := range txs {
		if tx.AmountCents > 0 {
			in = tx.ID
		} else {
			out = tx.ID
		}
	}
	// ein Zahlungseingang wird keinem Storno zugeordnet
	if s, _ := st.Invoice(sto.ID); !s.RefundPending() {
		t.Fatal("Eingang automatisch als Erstattung verbucht")
	}
	c.get("/bank?status=new&dir=out")
	c.post("/bank/"+itoa64(in)+"/assign", url.Values{"invoice_id": {itoa64(sto.ID)}})
	if s, _ := st.Invoice(sto.ID); !s.RefundPending() {
		t.Fatal("Eingang als Erstattung zugeordnet")
	}
	_, page := c.get("/bank?status=new&dir=out")
	if !strings.Contains(page, "als Erstattung zuordnen") {
		t.Error("Erstattung in der Bankliste nicht angeboten")
	}
	c.post("/bank/"+itoa64(out)+"/assign", url.Values{"invoice_id": {itoa64(sto.ID)}})
	s, _ := st.Invoice(sto.ID)
	if s.RefundPending() || s.PaidAt != "2026-03-20" {
		t.Fatalf("Erstattung: %s %q", s.Status, s.PaidAt)
	}
	// Zuordnung lösen öffnet die Erstattung wieder
	c.get("/bank")
	c.post("/bank/"+itoa64(out)+"/status", url.Values{"status": {"new"}})
	if s, _ = st.Invoice(sto.ID); !s.RefundPending() {
		t.Errorf("nach Lösen: %s %q", s.Status, s.PaidAt)
	}
	// von Hand: Datum vor dem Zahlungseingang wird mit Meldung abgelehnt
	c.get(stornoPath)
	_, body, _ = c.post(stornoPath+"/paid", url.Values{"paid": {"1"}, "paid_at": {"2026-03-01"}})
	if !strings.Contains(body, "nicht vor dem Zahlungseingang") {
		t.Error("keine Meldung bei Erstattung vor Zahlung")
	}
	c.get(stornoPath)
	c.post(stornoPath+"/paid", url.Values{"paid": {"1"}, "paid_at": {"2026-04-01"}})
	if s, _ = st.Invoice(sto.ID); s.PaidAt != "2026-04-01" {
		t.Errorf("von Hand erstattet: %q", s.PaidAt)
	}
}

func TestFlowProcDoc(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	code, body := c.get("/settings/verfahrensdoku")
	if code != 200 || !strings.Contains(body, "Noch keine Version gespeichert") {
		t.Fatalf("Seite: %d", code)
	}
	form := url.Values{"valid_from": {"2026-12-07"}, "legal_form": {"Einzelunternehmen"}, "activity": {"Beratung <b>fett</b>"},
		"responsible": {"Inhaberin"}, "paper_receipts": {"keep"}, "cash": {"keine"}}
	// Vorschau speichert nichts; Pflichtangaben fehlen → Meldung, keine Version
	form.Set("action", "preview")
	_, body, _ = c.post("/settings/verfahrensdoku", form)
	if !strings.Contains(body, "Vorschau") || !strings.Contains(body, "Beratung &lt;b&gt;fett&lt;/b&gt;") {
		t.Error("Vorschau fehlt oder nicht maskiert")
	}
	c.get("/settings/verfahrensdoku")
	form.Set("action", "save")
	_, body, _ = c.post("/settings/verfahrensdoku", form)
	if !strings.Contains(body, "Bitte noch ausfüllen") {
		t.Error("fehlende Angaben nicht gemeldet")
	}
	if vs, _ := st.ProcDocVersions(); len(vs) != 0 {
		t.Fatal("unvollständige Version gespeichert")
	}
	form.Set("hosting", "Eigener Server")
	form.Set("backup", "Täglich extern")
	c.get("/settings/verfahrensdoku")
	_, body, _ = c.post("/settings/verfahrensdoku", form)
	if !strings.Contains(body, "Version 1 gespeichert") {
		t.Fatalf("Speichern: %s", body[:min(len(body), 300)])
	}
	c.get("/settings/verfahrensdoku")
	_, body, _ = c.post("/settings/verfahrensdoku", form)
	if !strings.Contains(body, "Keine Änderung") {
		t.Error("doppelte Version")
	}
	// Formular ist mit den gespeicherten Angaben vorausgefüllt
	if _, body = c.get("/settings/verfahrensdoku"); !strings.Contains(body, "Eigener Server") || !strings.Contains(body, "Aktuelle Version 1") {
		t.Error("nicht vorausgefüllt")
	}
	resp, err := c.c.Get(c.base + "/settings/verfahrensdoku/1/pdf")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.HasPrefix(b, []byte("%PDF")) {
		t.Errorf("PDF %d", resp.StatusCode)
	}
	if code, _ := c.get("/settings/verfahrensdoku/99/pdf"); code != 404 {
		t.Errorf("unbekannte Version: %d", code)
	}
}
