package web

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"net/url"
	"strings"
	"testing"
)

// Datenexport für die Betriebsprüfung über die Oberfläche: Seite, ZIP mit allen Dateien, Protokoll, Login.
func TestFlowGoBDExport(t *testing.T) {
	st, c := setup(t)
	if _, _, path := c.getPath("/gobd/export?jahr=2026"); path != "/login" {
		t.Errorf("Export ohne Login: %s", path)
	}
	login(t, c)
	c.post("/customers", url.Values{"name": {"Kunde; \"A\""}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	_, _, path := c.post("/invoices", url.Values{"customer_id": {"1"}, "issue_date": {"2026-03-02"}, "item_desc": {"Beratung\nvor Ort"},
		"item_qty": {"1,5"}, "item_price": {"80"}, "item_rate": {"19"}})
	var id int64
	fmt.Sscanf(path, "/invoices/%d", &id)
	c.post(fmt.Sprintf("/invoices/%d/finalize", id), nil)
	inv, _ := st.Invoice(id)

	if _, body := c.get("/gobd"); !strings.Contains(body, `<option selected>`) || !strings.Contains(body, "index.xml") {
		t.Error("Seite")
	}
	if _, body := c.get("/settings"); !strings.Contains(body, `href="/gobd"`) {
		t.Error("Verweis in den Einstellungen fehlt")
	}
	_, body, _ := c.getPath("/gobd/export?jahr=26")
	if !strings.Contains(flashOf(body), "Jahr ungültig") {
		t.Errorf("ungültiges Jahr: %s", flashOf(body))
	}
	resp, err := c.c.Get(c.base + "/gobd/export?jahr=2026")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/zip" ||
		resp.Header.Get("Content-Disposition") != `attachment; filename="gobd-export-2026.zip"` {
		t.Fatalf("Download: %d %v", resp.StatusCode, resp.Header)
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	var names []string
	for _, f := range zr.File {
		rc, _ := f.Open()
		data, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = string(data)
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "index.xml,gdpdu-01-09-2004.dtd,rechnungen.csv,rechnungspositionen.csv,zahlungen.csv,abzuege.csv,"+
		"belege.csv,bankumsaetze.csv,kunden.csv,lieferanten.csv,kategorien.csv" {
		t.Errorf("Dateien: %v", names)
	}
	// Position: 1,5 × 80,00 = 120,00 netto; Text mit Zeilenumbruch bleibt in Anführungszeichen
	if p := files["rechnungspositionen.csv"]; !strings.Contains(p, fmt.Sprintf("%d;1;\"Beratung\nvor Ort\";1,500;\"\";80,00;19,00;0,00;120,00\r\n", id)) {
		t.Errorf("Positionen:\n%q", p)
	}
	if r := files["rechnungen.csv"]; !strings.Contains(r, `"`+inv.Number+`";"Rechnung";"offen";02.03.2026`) || !strings.Contains(r, `"Kunde; ""A"""`) ||
		!strings.Contains(r, ";120,00;22,80;142,80;") {
		t.Errorf("Rechnungen:\n%s", r)
	}
	if x := files["index.xml"]; !strings.Contains(x, "<Name>Rechnungspositionen</Name>") || !strings.Contains(x, "<To>31.12.2026</To>") ||
		!strings.Contains(x, "<URL>kategorien.csv</URL>") {
		t.Error("index.xml")
	}
	if logs, _ := st.AuditLog(10); len(logs) == 0 || !strings.Contains(fmt.Sprint(logs), "datenexport betriebsprüfung") {
		t.Errorf("Protokoll: %v", logs)
	}
}
